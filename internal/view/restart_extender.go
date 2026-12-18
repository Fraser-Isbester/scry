// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/derailed/tcell/v2"
	"github.com/fraser-isbester/bosun/internal/dao"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/fraser-isbester/bosun/internal/ui/dialog"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RestartExtender represents a restartable resource.
type RestartExtender struct {
	ResourceViewer
}

// NewRestartExtender returns a new extender.
func NewRestartExtender(v ResourceViewer) ResourceViewer {
	r := RestartExtender{ResourceViewer: v}
	v.AddBindKeysFn(r.bindKeys)

	return &r
}

// bindKeys adds the restart action unless the context is read-only.
func (r *RestartExtender) bindKeys(aa *ui.KeyActions) {
	if r.App().Config.IsReadOnly() {
		return
	}
	aa.Add(ui.KeyR, ui.NewKeyActionWithOpts("Restart", r.restartCmd,
		ui.ActionOpts{
			Visible:   true,
			Dangerous: true,
			Groups:    ui.GroupFleet,
		},
	))
}

func (r *RestartExtender) restartCmd(*tcell.EventKey) *tcell.EventKey {
	orig := r.GetTable().GetSelectedItems()
	if len(orig) == 0 || orig[0] == "" {
		return nil
	}
	paths, clusters, ok := r.App().expandGroupSelections(r.GetTable().GetModel(), orig)
	if !ok {
		return nil
	}
	if r.App().refuseReadOnly("restart", paths...) {
		return nil
	}

	r.Stop()
	defer r.Start()
	var msg string
	switch {
	case len(clusters) > 0:
		msg = groupConfirmMsg("Restart", singularize(r.GVR().R()), orig, paths, clusters)
	case len(paths) > 1:
		msg = fmt.Sprintf("Restart %d %s?", len(paths), r.GVR().R())
	default:
		msg = fmt.Sprintf("Restart %s %s?", singularize(r.GVR().R()), r.App().displayPath(paths[0]))
	}
	msg = r.App().appendDegradedWarning(msg, paths...)
	d := r.App().Styles.Dialog()

	opts := dialog.RestartDialogOpts{
		Title:        "Confirm Restart",
		Message:      msg,
		FieldManager: "kubectl-rollout",
		Ack: func(opts *metav1.PatchOptions) bool {
			_, errs := r.App().perRow("restart", paths, func(ref rowRef, path string) error {
				ctx, cancel := context.WithTimeout(context.Background(), ref.Conn.Config().CallTimeout())
				defer cancel()
				if err := r.restartRollout(ctx, &ref, opts); err != nil {
					return err
				}
				r.App().Flash().Infof("Restart in progress for `%s...", r.App().displayPath(path))

				return nil
			})
			if len(errs) > 0 {
				r.App().Flash().Err(errors.New(joinErrs(errs)))
			}

			return true
		},
		Cancel: func() {},
	}
	dialog.ShowRestart(&d, r.App().Content.Pages, &opts)

	return nil
}

func (r *RestartExtender) restartRollout(ctx context.Context, ref *rowRef, opts *metav1.PatchOptions) error {
	res, err := dao.AccessorFor(ref.Factory, r.GVR())
	if err != nil {
		return err
	}
	s, ok := res.(dao.Restartable)
	if !ok {
		return errors.New("resource is not restartable")
	}

	return s.Restart(ctx, ref.Path, opts)
}

func singularize(s string) string {
	return strings.TrimSuffix(s, "s")
}
