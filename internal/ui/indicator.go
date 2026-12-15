// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/client"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/fleet"
	"github.com/fraser-isbester/bosun/internal/model"
	"github.com/fraser-isbester/bosun/internal/render"
)

// StatusIndicator represents the compact 1-row Bosun Bridge Bar when the
// expanded 7-row header deck is collapsed.
type StatusIndicator struct {
	*tview.TextView

	app       *App
	styles    *config.Styles
	permanent string
	cancel    context.CancelFunc
}

// NewStatusIndicator returns a new status indicator.
func NewStatusIndicator(app *App, styles *config.Styles) *StatusIndicator {
	s := StatusIndicator{
		TextView: tview.NewTextView(),
		app:      app,
		styles:   styles,
	}
	s.SetTextAlign(tview.AlignLeft)
	s.SetBorderPadding(0, 0, 1, 1)
	s.SetTextColor(styles.FgColor())
	s.SetBackgroundColor(styles.Table().Header.BgColor.Color())
	s.SetDynamicColors(true)
	styles.AddListener(&s)

	return &s
}

// StylesChanged notifies the skins changed.
func (s *StatusIndicator) StylesChanged(styles *config.Styles) {
	s.styles = styles
	s.SetBackgroundColor(styles.Table().Header.BgColor.Color())
	s.SetTextColor(styles.FgColor())
}

// ClusterInfoUpdated notifies the cluster meta was updated.
func (s *StatusIndicator) ClusterInfoUpdated(data *model.ClusterMeta) {
	s.app.QueueUpdateDraw(func() {
		s.SetPermanent(s.formatBridgeBar(nil, data))
	})
}

// ClusterInfoChanged notifies the cluster meta was changed.
func (s *StatusIndicator) ClusterInfoChanged(prev, cur *model.ClusterMeta) {
	if !s.app.IsRunning() {
		return
	}
	s.app.QueueUpdateDraw(func() {
		s.SetPermanent(s.formatBridgeBar(prev, cur))
	})
}

func (s *StatusIndicator) formatBridgeBar(prev, cur *model.ClusterMeta) string {
	muted := s.styles.Bosun.Info.FgColor.String()
	sep := fmt.Sprintf(" [%s::]·[-::-] ", muted)

	var b strings.Builder
	fmt.Fprintf(&b, "[%s::b]BOSUN[-::-]", s.styles.Body().LogoColor.String())
	b.WriteString(sep)
	b.WriteString(s.identityText(cur))

	if s.app != nil && s.app.Config != nil && s.app.Config.IsReadOnly() {
		fmt.Fprintf(&b, " [%s::b][RO][-::-]", s.styles.Frame().Status.ErrorColor.String())
	}

	b.WriteString(sep)
	b.WriteString(s.telemetryText(prev, cur))

	if cur.BosunVer != "" {
		b.WriteString(sep)
		fmt.Fprintf(&b, "[%s::]%s[-::-]", s.styles.Bosun.Info.BosunRevColor.String(), cur.BosunVer)
	}

	b.WriteString(sep)
	fmt.Fprintf(&b, "[%s::]? help  ^e deck[-::-]", muted)

	return b.String()
}

func (s *StatusIndicator) identityText(m *model.ClusterMeta) string {
	sec := s.styles.Bosun.Info.SectionColor.String()
	muted := s.styles.Bosun.Info.FgColor.String()
	if m.Fleet != nil {
		ready, total := m.Fleet.Ready(), len(m.Fleet.Members)
		color := s.fleetReadyColor(m.Fleet, ready, total)
		return fmt.Sprintf("[%s::b]%s[-::-] [%s::b](%d/%d)[-::-]", sec, m.Fleet.Label(), color, ready, total)
	}

	name := m.Context
	if name == "" {
		name = m.Cluster
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%s::b]%s[-::-]", sec, name)
	if m.Cluster != "" && m.Cluster != name {
		fmt.Fprintf(&b, "[%s::]:%s[-::-]", muted, m.Cluster)
	}
	if m.K8sVer != "" {
		fmt.Fprintf(&b, " [%s::]%s[-::-]", muted, m.K8sVer)
	}

	return b.String()
}

func (s *StatusIndicator) fleetReadyColor(f *model.FleetMeta, ready, total int) string {
	status := s.styles.Frame().Status
	if ready == total {
		return status.NewColor.String()
	}
	for i := range f.Members {
		if f.Members[i].Health == fleet.Failed {
			return status.ErrorColor.String()
		}
	}

	return status.PendingColor.String()
}

func (s *StatusIndicator) telemetryText(prev, cur *model.ClusterMeta) string {
	muted := s.styles.Bosun.Info.FgColor.String()
	status := s.styles.Frame().Status

	if cur.Fleet == nil && cur.Metrics.Custom {
		short := cur.Metrics.Short()
		if cur.Metrics.State == client.MetricsFailed || cur.Metrics.Unread || !cur.MetricsAvailable {
			return fmt.Sprintf("[%s::]cpu —  mem — [%s::b]·%s[-::-]", muted, status.ErrorColor.String(), short)
		}
		cpu, mem := formatCPUMem(prev, cur)
		srcColor := muted
		srcStyle := ""
		if cur.Metrics.State != client.MetricsOK {
			srcColor = status.PendingColor.String()
			srcStyle = "b"
		}
		return fmt.Sprintf("[%s::]cpu [%s::]%s  [%s::]mem [%s::]%s [%s::%s]·%s[-::-]",
			muted,
			s.styles.Bosun.Info.CPUColor.String(), cpu,
			muted,
			s.styles.Bosun.Info.MEMColor.String(), mem,
			srcColor, srcStyle, short,
		)
	}

	if !hasIndicatorMetrics(cur) {
		return fmt.Sprintf("[%s::]cpu —  mem —[-::-]", muted)
	}

	cpu, mem := formatCPUMem(prev, cur)
	var b strings.Builder
	fmt.Fprintf(&b, "[%s::]cpu [%s::]%s  [%s::]mem [%s::]%s[-::-]",
		muted,
		s.styles.Bosun.Info.CPUColor.String(), cpu,
		muted,
		s.styles.Bosun.Info.MEMColor.String(), mem,
	)
	if cur.Fleet != nil {
		if cur.Fleet.MetricsStale() || cur.Fleet.Late > 0 {
			fmt.Fprintf(&b, " [%s::b]stale[-::-]", status.PendingColor.String())
		}
		if total := len(cur.Fleet.Members); cur.Fleet.Measured < total {
			fmt.Fprintf(&b, " [%s::](%d/%d)[-::-]", muted, cur.Fleet.Measured, total)
		}
	}

	return b.String()
}

func formatCPUMem(prev, cur *model.ClusterMeta) (cpu, mem string) {
	if prev != nil {
		return AsPercDelta(prev.Cpu, cur.Cpu), AsPercDelta(prev.Mem, cur.Mem)
	}

	return render.PrintPerc(cur.Cpu), render.PrintPerc(cur.Mem)
}

func hasIndicatorMetrics(m *model.ClusterMeta) bool {
	if m.Fleet != nil {
		return m.Fleet.Measured > 0
	}

	return m.MetricsAvailable && !m.Metrics.Unread
}

// SetPermanent sets permanent title to be reset to after updates.
func (s *StatusIndicator) SetPermanent(info string) {
	s.permanent = info
	s.SetText(info)
}

// Reset clears out the logo view and resets colors.
func (s *StatusIndicator) Reset() {
	s.Clear()
	s.SetPermanent(s.permanent)
}

// Err displays a log error state.
func (s *StatusIndicator) Err(msg string) {
	s.update(msg, s.styles.Frame().Status.ErrorColor.String())
}

// Warn displays a log warning state.
func (s *StatusIndicator) Warn(msg string) {
	s.update(msg, s.styles.Frame().Status.PendingColor.String())
}

// Info displays a log info state.
func (s *StatusIndicator) Info(msg string) {
	s.update(msg, s.styles.Frame().Status.NewColor.String())
}

func (s *StatusIndicator) update(msg, c string) {
	s.setText(fmt.Sprintf("[%s::b]%s[-::-]", c, msg))
}

func (s *StatusIndicator) setText(msg string) {
	if s.cancel != nil {
		s.cancel()
	}
	s.SetText(msg)

	var ctx context.Context
	ctx, s.cancel = context.WithCancel(context.Background())
	go func(ctx context.Context) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
			s.app.QueueUpdateDraw(func() {
				s.Reset()
			})
		}
	}(ctx)
}

// Helpers...

// AsPercDelta represents a percentage with a delta indicator.
func AsPercDelta(ov, nv int) string {
	prev, cur := render.IntToStr(ov), render.IntToStr(nv)
	return cur + "%" + Deltas(prev, cur)
}
