// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package discover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/config"
)

const (
	vertexPublishers = "https://aiplatform.googleapis.com/v1beta1/publishers"
	anthropicVersion = "2023-06-01"
	authorization    = "Authorization"
	// maxPages bounds a listing whose endpoint never says it is done.
	maxPages = 20
)

// List lists the models of a candidate's endpoint, as the endpoint orders
// them. Being listed does not mean the credentials may use a model.
func (e *Env) List(ctx context.Context, c *Candidate) ([]Model, error) {
	mm, err := e.list(ctx, &c.Config)
	if err != nil {
		return nil, fmt.Errorf("listing the models of %s: %w", c.Label, err)
	}
	if len(mm) == 0 {
		return nil, fmt.Errorf("%w for %s", ErrNoModel, c.Label)
	}

	return mm, nil
}

func (e *Env) list(ctx context.Context, cfg *config.Agent) ([]Model, error) {
	if e.Key == nil {
		return nil, errors.New("no way to read the credentials")
	}
	key, err := e.Key(ctx, cfg)
	if err != nil {
		return nil, err
	}
	page := e.openAIPage
	switch {
	case cfg.Vertex != nil:
		page = e.vertexPage
	case cfg.Provider == config.AgentProviderAnthropic:
		page = e.anthropicPage
	}

	var out []Model
	next := ""
	for range maxPages {
		var mm []Model
		mm, next, err = page(ctx, cfg, key, next)
		if err != nil {
			return nil, err
		}
		out = append(out, mm...)
		if next == "" {
			break
		}
	}

	return out, nil
}

func (e *Env) anthropicPage(ctx context.Context, cfg *config.Agent, key, after string) (mm []Model, next string, err error) {
	q := url.Values{"limit": {"1000"}}
	if after != "" {
		q.Set("after_id", after)
	}
	h := http.Header{"Anthropic-Version": {anthropicVersion}}
	setKey(h, cfg, key, "x-api-key", "")
	var body struct {
		Data []struct {
			ID   string `json:"id"`
			Line string `json:"line"`
		} `json:"data"`
		HasMore bool   `json:"has_more"`
		LastID  string `json:"last_id"`
	}
	if err := e.getJSON(ctx, baseURL(cfg, "https://api.anthropic.com")+"/v1/models", q, h, cfg, key, &body); err != nil {
		return nil, "", err
	}
	for _, m := range body.Data {
		mm = append(mm, Model{ID: strings.TrimPrefix(m.ID, "models/"), Line: m.Line})
	}
	if body.HasMore {
		next = body.LastID
	}

	return mm, next, nil
}

func (e *Env) openAIPage(ctx context.Context, cfg *config.Agent, key, _ string) (mm []Model, next string, err error) {
	h := http.Header{}
	setKey(h, cfg, key, authorization, "Bearer ")
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := e.getJSON(ctx, baseURL(cfg, "https://api.openai.com/v1")+"/models", url.Values{}, h, cfg, key, &body); err != nil {
		return nil, "", err
	}
	for _, m := range body.Data {
		mm = append(mm, Model{ID: strings.TrimPrefix(m.ID, "models/")})
	}

	return mm, "", nil
}

// vertexPage reads Google's catalog, which is the same for every project.
func (e *Env) vertexPage(ctx context.Context, cfg *config.Agent, key, token string) (mm []Model, next string, err error) {
	base, publisher := e.VertexPublishers, "google"
	if base == "" {
		base = vertexPublishers
	}
	if cfg.Provider == config.AgentProviderAnthropic {
		publisher = "anthropic"
	}
	q := url.Values{"pageSize": {"200"}}
	if token != "" {
		q.Set("pageToken", token)
	}
	h := http.Header{authorization: {"Bearer " + key}}
	if cfg.Vertex.Project != "" {
		// User credentials need a project to bill the call to.
		h.Set("X-Goog-User-Project", cfg.Vertex.Project)
	}
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"publisherModels"`
		Next string `json:"nextPageToken"`
	}
	if err := e.getJSON(ctx, base+"/"+publisher+"/models", q, h, cfg, key, &body); err != nil {
		return nil, "", err
	}
	for _, m := range body.Models {
		mm = append(mm, Model{ID: m.Name[strings.LastIndexByte(m.Name, '/')+1:]})
	}

	return mm, body.Next, nil
}

func baseURL(cfg *config.Agent, def string) string {
	if cfg.BaseURL == "" {
		return def
	}

	return strings.TrimRight(cfg.BaseURL, "/")
}

// setKey signs a request the way conversations with the endpoint are signed.
func setKey(h http.Header, cfg *config.Agent, key, defHeader, defPrefix string) {
	switch {
	case key == "":
	case cfg.AuthHeader == "":
		h.Set(defHeader, defPrefix+key)
	case cfg.AuthScheme != "":
		h.Set(cfg.AuthHeader, cfg.AuthScheme+" "+key)
	default:
		h.Set(cfg.AuthHeader, key)
	}
}

// getJSON reads a url. Its errors carry neither the key nor the url, which may
// hold credentials in its query.
func (e *Env) getJSON(ctx context.Context, u string, q url.Values, h http.Header, cfg *config.Agent, key string, v any) error {
	for k, s := range cfg.QueryParams {
		q.Set(k, s)
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return errors.New("invalid endpoint url")
	}
	for k, s := range cfg.Headers {
		req.Header.Set(k, s)
	}
	for k := range h {
		req.Header.Set(k, h.Get(k))
	}
	hc := *e.HTTP
	hc.CheckRedirect = agent.SameOrigin
	resp, err := hc.Do(req)
	if err != nil {
		return errors.New("the endpoint did not answer")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		// The APIs explain a refusal in error.message.
		var b struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&b) == nil && b.Error.Message != "" {
			msg := b.Error.Message
			if key != "" {
				msg = strings.ReplaceAll(msg, key, "[redacted]")
			}
			return fmt.Errorf("the endpoint answered %s: %s", resp.Status, msg)
		}
		return fmt.Errorf("the endpoint answered %s", resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return errors.New("the endpoint gave an answer that is not a list of models")
	}

	return nil
}
