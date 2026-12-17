// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/client/prom"
	"github.com/fraser-isbester/bosun/internal/fleet"
)

const (
	defaultPromLimit   = 50
	defaultPromStep    = time.Minute
	defaultPromTimeout = 10 * time.Second
)

type promPoint struct {
	At    string  `json:"at"`
	Value float64 `json:"value"`
}

type promSeries struct {
	Labels map[string]string `json:"labels,omitempty"`
	Value  *float64          `json:"value,omitempty"`
	At     string            `json:"at,omitempty"`
	Points []promPoint       `json:"points,omitempty"`
}

type promClusterResult struct {
	Cluster   string       `json:"cluster"`
	Series    []promSeries `json:"series,omitempty"`
	Warnings  []string     `json:"warnings,omitempty"`
	Truncated bool         `json:"truncated,omitempty"`
	Error     string       `json:"error,omitempty"`
}

func readPromQuery(cc *callCtx) (*output, error) {
	q := strings.TrimSpace(cc.a.Query)
	if q == "" {
		return nil, errors.New("query is required")
	}

	sessions, err := cc.r.resolveTargetSessions(cc.a.Cluster, cc.a.Clusters, false)
	if err != nil {
		return nil, err
	}

	isRange := strings.TrimSpace(cc.a.Start) != ""
	var start, end time.Time
	var step time.Duration
	if isRange {
		now := cc.r.o.Now()
		end, err = parsePromTime(cc.a.End, now, now)
		if err != nil {
			return nil, fmt.Errorf("invalid end: %w", err)
		}
		start, err = parsePromTime(cc.a.Start, end, now)
		if err != nil {
			return nil, fmt.Errorf("invalid start: %w", err)
		}
		if !start.Before(end) {
			return nil, errors.New("start must be before end")
		}
		step = defaultPromStep
		if strings.TrimSpace(cc.a.Step) != "" {
			step, err = time.ParseDuration(strings.TrimSpace(cc.a.Step))
			if err != nil || step <= 0 {
				return nil, fmt.Errorf("invalid step %q: must be a positive duration", cc.a.Step)
			}
		}
	}

	limit := min(limitOr(cc.a.Limit, defaultPromLimit), maxLimit)

	return fanOut(sessions, func(r promClusterResult) string { return r.Cluster }, func(sess *fleet.Session) promClusterResult {
		return cc.r.queryClusterProm(cc.ctx, sess, q, isRange, start, end, step, limit)
	})
}

func (r *Registry) queryClusterProm(
	ctx context.Context,
	sess *fleet.Session,
	q string,
	isRange bool,
	start, end time.Time,
	step time.Duration,
	limit int,
) promClusterResult {
	res := promClusterResult{Cluster: sess.Context()}
	if msg := unavailable(sess); msg != "" {
		res.Error = msg
		return res
	}

	qctx, cancel := context.WithTimeout(ctx, defaultPromTimeout)
	defer cancel()

	if r.o.PromClient != nil {
		pc, perr := r.o.PromClient(sess)
		if perr != nil {
			res.Error = perr.Error()
			return res
		}
		if isRange {
			m, warns, err := pc.Range(qctx, q, start, end, step)
			if err != nil {
				res.Error = err.Error()
				return res
			}
			res.Warnings = warns
			res.Series, res.Truncated = formatMatrix(m, limit)
			return res
		}
		vec, warns, err := pc.Instant(qctx, q, time.Time{})
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Warnings = warns
		res.Series, res.Truncated = formatVector(vec, limit)
		return res
	}

	if sess.Conn() == nil {
		res.Error = errClusterNotConnected
		return res
	}

	if err := prom.Scoped(q, promScope(sess)); err != nil {
		res.Error = "the metrics source of this cluster serves others too: " + err.Error()
		return res
	}

	if !isRange {
		vec, err := client.DialMetrics(sess.Conn()).Query(qctx, q)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Series, res.Truncated = formatVector(vec, limit)
		return res
	}

	// Range query through the transport the metrics spec selects.
	m, warns, err := client.DialMetrics(sess.Conn()).QueryRange(qctx, q, start, end, step)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Warnings = warns
	res.Series, res.Truncated = formatMatrix(m, limit)
	return res
}

func formatVector(vec prom.Vector, limit int) ([]promSeries, bool) {
	truncated := len(vec) > limit
	if truncated {
		vec = vec[:limit]
	}
	out := make([]promSeries, 0, len(vec))
	for _, s := range vec {
		v := s.Value
		ps := promSeries{
			Labels: s.Labels,
			Value:  &v,
		}
		if !s.At.IsZero() {
			ps.At = s.At.UTC().Format(time.RFC3339)
		}
		out = append(out, ps)
	}
	return out, truncated
}

func formatMatrix(m prom.Matrix, limit int) ([]promSeries, bool) {
	truncated := len(m) > limit
	if truncated {
		m = m[:limit]
	}
	out := make([]promSeries, 0, len(m))
	for _, s := range m {
		pts := make([]promPoint, 0, len(s.Points))
		for _, p := range s.Points {
			pts = append(pts, promPoint{
				At:    p.At.UTC().Format(time.RFC3339),
				Value: p.Value,
			})
		}
		out = append(out, promSeries{
			Labels: s.Labels,
			Points: pts,
		})
	}
	return out, truncated
}

func parsePromTime(raw string, ref, now time.Time) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "now") {
		return now, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if d, err := time.ParseDuration(s); err == nil {
		if d < 0 {
			d = -d
		}
		return ref.Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("expected RFC3339 timestamp or duration, got %q", raw)
}

type fleetMetricSummary struct {
	Cluster       string `json:"cluster"`
	Health        string `json:"health"`
	MetricsSource string `json:"metricsSource,omitempty"`
	MetricsState  string `json:"metricsState,omitempty"`
	TargetsUp     *int   `json:"targetsUp,omitempty"`
	TargetsTotal  *int   `json:"targetsTotal,omitempty"`
	Error         string `json:"error,omitempty"`
}

func readFleetMetrics(cc *callCtx) (*output, error) {
	sessions, err := cc.r.resolveTargetSessions("", cc.a.Clusters, true)
	if err != nil {
		return nil, err
	}

	return fanOut(sessions, func(s fleetMetricSummary) string { return s.Cluster }, func(sess *fleet.Session) fleetMetricSummary {
		return cc.r.summarizeClusterMetrics(cc.ctx, sess)
	})
}

func (r *Registry) summarizeClusterMetrics(ctx context.Context, sess *fleet.Session) fleetMetricSummary {
	sum := fleetMetricSummary{
		Cluster: sess.Context(),
		Health:  sess.Health().String(),
	}
	if sess.Health() == fleet.Offline || sess.Health() == fleet.Connecting {
		sum.Error = reason(sess)
		return sum
	}

	qctx, cancel := context.WithTimeout(ctx, defaultPromTimeout)
	defer cancel()

	// If a custom PromClient is wired (e.g. in tests), query basic telemetry from it.
	if r.o.PromClient != nil {
		pc, err := r.o.PromClient(sess)
		if err != nil {
			sum.MetricsSource = noneWord
			sum.Error = err.Error()
			return sum
		}
		sum.MetricsSource = "prom"
		if vec, _, err := pc.Instant(qctx, "up", time.Time{}); err == nil {
			up, total := countUp(vec)
			sum.TargetsUp = &up
			sum.TargetsTotal = &total
		} else {
			sum.Error = err.Error()
		}
		return sum
	}

	if sess.Conn() == nil {
		sum.Error = "not connected"
		return sum
	}

	ms := client.DialMetrics(sess.Conn())
	upQuery := "up"
	if scope := promScope(sess); scope != "" {
		upQuery = "up{" + scope + "}"
	}
	vec, err := ms.Query(qctx, upQuery)
	// Read after the query, which is what settles it.
	st := ms.Status()
	sum.MetricsSource = st.Short()
	if st.Err != nil {
		sum.Error = st.Err.Error()
	}
	switch {
	case err == nil:
		up, total := countUp(vec)
		sum.TargetsUp = &up
		sum.TargetsTotal = &total
	case errors.Is(err, client.ErrNoQuerySource):
		// metrics-server runs no queries: nothing to report.
	case sum.Error == "":
		sum.Error = err.Error()
	}

	return sum
}

// countUp tells how many targets of an "up" vector are up, and how many there are.
func countUp(vec prom.Vector) (up, total int) {
	for _, s := range vec {
		if s.Value > 0 {
			up++
		}
	}

	return up, len(vec)
}

// promScope is the label matchers that tell the series of a cluster from those
// of the others on a metrics source they share. It is empty for a source that
// is the cluster's own.
func promScope(sess *fleet.Session) string {
	if sess.Conn() == nil {
		return ""
	}
	spec := client.DialMetrics(sess.Conn()).Spec()
	if spec == nil {
		return ""
	}

	return strings.TrimSpace(spec.Matchers)
}
