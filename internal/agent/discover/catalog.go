// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package discover

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fraser-isbester/bosun/internal/agent"
	"github.com/fraser-isbester/bosun/internal/config"
)

const (
	// maxChecks is how many models a lookup tries. Each costs a request.
	maxChecks     = 3
	lookupTimeout = 30 * time.Second
	// retryAfter is how long a failed lookup is answered from memory.
	retryAfter = 30 * time.Second
)

// Choice is the model picked for a candidate.
type Choice struct {
	Model string
	// Refused are the better ranked models the credentials may not use.
	Refused []string
}

// Listing is what can be picked by hand for a candidate, best first.
type Listing struct {
	Models []string
	// Default is the model Pick chose, blank until it did.
	Default string
}

// listed is what an endpoint lists: first the ranked models, best first, then
// those of a kind this version does not know, which are never tried unasked.
type listed struct {
	ids    []string
	light  []string // see RankLight
	ranked int
}

// Catalog remembers, for the life of the process, what endpoints list and
// which model was picked for them. Lookups are shared between callers.
type Catalog struct {
	env *Env
	now func() time.Time

	mx      sync.Mutex
	lists   map[string]*lookup[listed]
	choices map[string]*lookup[Choice]
}

// NewCatalog returns an empty catalog. The environment needs Key and Check.
func NewCatalog(e *Env) *Catalog {
	return &Catalog{env: e, now: time.Now, lists: map[string]*lookup[listed]{}, choices: map[string]*lookup[Choice]{}}
}

// lookup is a value being fetched, or the outcome of it once done is closed.
type lookup[T any] struct {
	done chan struct{}
	val  T
	err  error
	at   time.Time
}

// share returns the remembered value for key, or fetches it once for all who
// ask. A failure is remembered for retryAfter, unless the caller wants a retry.
// The fetch does not stop when a caller gives up: the next one may want it.
func share[T any](ctx context.Context, c *Catalog, m map[string]*lookup[T], key string, retry bool, fetch func(context.Context) (T, error)) (T, error) {
	c.mx.Lock()
	l := m[key]
	if l != nil {
		select {
		case <-l.done:
			if l.err != nil && (retry || c.now().Sub(l.at) >= retryAfter) {
				l = nil
			}
		default:
		}
	}
	if l == nil {
		l = &lookup[T]{done: make(chan struct{})}
		m[key] = l
		go func() {
			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookupTimeout)
			defer cancel()
			l.val, l.err = fetch(fctx)
			l.at = c.now()
			close(l.done)
		}()
	}
	c.mx.Unlock()

	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	select {
	case <-l.done:
		return l.val, l.err
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

func keyOf(c *Candidate) string {
	k := c.ID + "|" + c.Config.BaseURL
	if v := c.Config.Vertex; v != nil {
		k += "|" + v.Project + "|" + v.Region
	}

	return k
}

func (c *Catalog) models(ctx context.Context, cand *Candidate, retry bool) (listed, error) {
	cc := *cand
	return share(ctx, c, c.lists, keyOf(cand), retry, func(ctx context.Context) (listed, error) {
		mm, err := c.env.List(ctx, &cc)
		if err != nil {
			return listed{}, err
		}
		ids := Rank(mm)
		var rest []string
		for _, m := range mm {
			if !slices.Contains(ids, m.ID) {
				rest = append(rest, m.ID)
			}
		}
		slices.Sort(rest)

		return listed{ids: append(ids, slices.Compact(rest)...), light: RankLight(mm), ranked: len(ids)}, nil
	})
}

// Models lists what can be picked for a candidate. It calls the network, so it
// must not run on the UI goroutine.
func (c *Catalog) Models(ctx context.Context, cand *Candidate, retry bool) (Listing, error) {
	ll, err := c.models(ctx, cand, retry)
	if err != nil {
		return Listing{}, err
	}
	l := Listing{Models: slices.Clone(ll.ids)}
	c.mx.Lock()
	p := c.choices[keyOf(cand)]
	c.mx.Unlock()
	if p != nil {
		select {
		case <-p.done:
			if p.err == nil {
				l.Default = p.val.Model
			}
		default:
		}
	}

	return l, nil
}

// Pick chooses the model of a candidate: the one it is set to, else the best
// ranked one that answers. It calls the network, so it must not run on the UI
// goroutine.
func (c *Catalog) Pick(ctx context.Context, cand *Candidate, retry bool) (Choice, error) {
	if m := cand.Config.Model; m != "" {
		return Choice{Model: m}, nil
	}
	cc := *cand

	return share(ctx, c, c.choices, keyOf(cand), retry, func(ctx context.Context) (Choice, error) {
		return c.pick(ctx, &cc, retry)
	})
}

func (c *Catalog) pick(ctx context.Context, cand *Candidate, retry bool) (Choice, error) {
	ll, err := c.models(ctx, cand, retry)
	if err != nil {
		return Choice{}, err
	}
	if ll.ranked == 0 {
		return Choice{}, fmt.Errorf("%w for %s: it lists none that bosun knows", ErrNoModel, cand.Label)
	}
	var (
		ch   Choice
		last error
	)
	for _, id := range ll.ids[:ll.ranked] {
		if len(ch.Refused) == maxChecks {
			break
		}
		cfg := cand.Config
		cfg.Model = id
		err := c.check(ctx, &cfg)
		if err == nil {
			ch.Model = id
			return ch, nil
		}
		if !refused(err, id) {
			return Choice{}, fmt.Errorf("trying %s on %s: %w", id, cand.Label, err)
		}
		ch.Refused, last = append(ch.Refused, id), err
	}

	return Choice{}, fmt.Errorf("%w for %s: no access to %s: %w", ErrNoModel, cand.Label, strings.Join(ch.Refused, ", "), last)
}

func (c *Catalog) check(ctx context.Context, cfg *config.Agent) error {
	if c.env.Check == nil {
		return errors.New("no way to check the access to a model")
	}
	cp := *cfg
	if err := cp.Validate(); err != nil {
		return err
	}

	return c.env.Check(ctx, &cp)
}

// refused tells an error about one model from one about the account, the
// endpoint or the network, where trying another model would only hide it.
func refused(err error, id string) bool {
	var pe *agent.ProviderError
	if !errors.As(err, &pe) {
		return false
	}
	switch pe.Status {
	case http.StatusNotFound:
		return true
	case http.StatusForbidden:
		return strings.Contains(pe.Message, id)
	}

	return false
}
