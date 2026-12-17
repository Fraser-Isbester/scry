// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/fraser-isbester/bosun/internal/fleet"
)

// noneWord is what stands in for a list that has nothing in it.
const noneWord = "none"

// resolve finds the session of a cluster the model named. It is strict: a
// blank, unknown, unconnected or unhealthy cluster is an error that names it,
// and there is never a fall back to the current context's cluster. A degraded cluster
// can be read, with a note, but not written.
func (r *Registry) resolve(name string, write bool) (sess *fleet.Session, notes []string, err error) {
	if strings.TrimSpace(name) == "" {
		return nil, nil, fmt.Errorf("cluster is required; one of: %s", r.known())
	}
	sess, err = r.sessionOf(name)
	if err != nil {
		return nil, nil, err
	}
	switch sess.Health() {
	case fleet.Offline:
		return nil, nil, fmt.Errorf("cluster %q is unhealthy: %s", name, reason(sess))
	case fleet.Connecting:
		return nil, nil, fmt.Errorf("cluster %q is still connecting", name)
	case fleet.Stale:
		if write {
			return nil, nil, fmt.Errorf("cluster %q is degraded, changes are refused until it recovers: %s", name, reason(sess))
		}
		notes = append(notes, fmt.Sprintf("cluster %q is degraded: %s; the data may be stale or incomplete", name, reason(sess)))
	case fleet.Live:
	}
	if sess.Conn() == nil || sess.Factory() == nil {
		return nil, nil, fmt.Errorf("cluster %q is not connected: %s", name, reason(sess))
	}

	return sess, notes, nil
}

// sessionOf returns the session of a context, or says what the known ones are.
func (r *Registry) sessionOf(name string) (*fleet.Session, error) {
	if r.o.Fleet == nil {
		return nil, fmt.Errorf("cluster %q is not in this session: there are no clusters", name)
	}
	if s, ok := r.o.Fleet.Get(fleet.ClusterName(name)); ok {
		return s, nil
	}
	for ctxName, alias := range r.o.Aliases() {
		if alias == name {
			return nil, fmt.Errorf("cluster %q is not in this session: %q is the alias of %q, pass the context name (known: %s)", name, name, ctxName, r.known())
		}
	}

	return nil, fmt.Errorf("cluster %q is not in this session (known: %s)", name, r.known())
}

func (r *Registry) known() string {
	if r.o.Fleet == nil {
		return noneWord
	}
	var names []string
	for _, s := range r.o.Fleet.Sessions() {
		names = append(names, s.Context())
	}
	slices.Sort(names)
	if len(names) == 0 {
		return noneWord
	}

	return strings.Join(names, ", ")
}

// unavailable tells why a session cannot be queried, or is empty if it can.
func unavailable(s *fleet.Session) string {
	if h := s.Health(); h == fleet.Offline || h == fleet.Connecting {
		return fmt.Sprintf("cluster is %s: %s", h, reason(s))
	}

	return ""
}

// fanOut runs a query on each session at once and tells the answers as JSON,
// ordered by cluster.
func fanOut[R any](sessions []*fleet.Session, cluster func(R) string, run func(*fleet.Session) R) (*output, error) {
	results := make([]R, len(sessions))
	var wg sync.WaitGroup
	for i, s := range sessions {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = run(s)
		}()
	}
	wg.Wait()

	slices.SortFunc(results, func(a, b R) int { return strings.Compare(cluster(a), cluster(b)) })

	raw, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return nil, err
	}

	return &output{text: string(raw), note: fmt.Sprintf("%d cluster(s)", len(results))}, nil
}

// resolveTargetSessions returns the clusters a call names, one or several, or
// every cluster of the fleet when it names none: the fleet is the default scope.
func (r *Registry) resolveTargetSessions(single string, list []string) ([]*fleet.Session, error) {
	if r.o.Fleet == nil {
		return nil, errors.New("no clusters in this session")
	}
	if single != "" && len(list) > 0 {
		return nil, errors.New("pass either cluster or clusters, not both")
	}
	if single != "" {
		sess, err := r.sessionOf(single)
		if err != nil {
			return nil, err
		}
		return []*fleet.Session{sess}, nil
	}
	if len(list) == 0 {
		return r.o.Fleet.Sessions(), nil
	}
	out := make([]*fleet.Session, 0, len(list))
	seen := make(map[string]bool, len(list))
	for _, name := range list {
		if name == "*" {
			return r.o.Fleet.Sessions(), nil
		}
		if seen[name] {
			continue
		}
		sess, err := r.sessionOf(name)
		if err != nil {
			return nil, err
		}
		seen[name] = true
		out = append(out, sess)
	}
	return out, nil
}

func reason(s *fleet.Session) string {
	if err := s.Err(); err != nil {
		return err.Error()
	}

	return "no error reported"
}

// readOnlyErr is the refusal for a read-only context, worded as the views word it.
func readOnlyErr(contextName string) error {
	return fmt.Errorf("context %q is read-only", contextName)
}

// writable says whether the session allows changes to a context.
func (r *Registry) writable(contextName string) error {
	if !r.o.Writes {
		return fmt.Errorf("changes are disabled in this session, so %q cannot be changed", contextName)
	}
	if r.o.AllowedWrites != nil && !r.o.AllowedWrites[contextName] {
		allowed := make([]string, 0, len(r.o.AllowedWrites))
		for k := range r.o.AllowedWrites {
			allowed = append(allowed, k)
		}
		slices.Sort(allowed)

		return fmt.Errorf("changes to %q are not allowed in this session (changes are allowed on: %s)", contextName, strings.Join(allowed, ", "))
	}

	return nil
}
