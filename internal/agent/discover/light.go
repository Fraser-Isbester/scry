// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package discover

import (
	"cmp"
	"context"
	"fmt"
	"slices"
)

// RankLight orders the light models by how well they suit small, frequent
// questions: the newest generation first, and in it the smallest tier. The
// endpoints do not list prices, so the order of the tiers stands for them.
func RankLight(mm []Model) []string {
	rr := make([]ranked, 0, len(mm))
	for _, m := range mm {
		if r, ok := parse(m); ok && r.tier.class == light {
			rr = append(rr, r)
		}
	}
	slices.SortFunc(rr, func(a, b ranked) int {
		return cmp.Or(
			cmp.Compare(b.major, a.major),
			cmp.Compare(b.tier.order, a.tier.order),
			cmp.Compare(b.minor, a.minor),
			compareBool(a.preview, b.preview),
			compareBool(a.dated, b.dated),
			cmp.Compare(b.id, a.id),
		)
	})
	ids := make([]string, 0, len(rr))
	for i := range rr {
		ids = append(ids, rr[i].id)
	}

	return slices.Compact(ids)
}

// Light chooses the cheapest light model of a candidate that answers, whatever
// model the candidate is set to. It fails with ErrNoModel if there is none. It
// calls the network, so it must not run on the UI goroutine.
func (c *Catalog) Light(ctx context.Context, cand *Candidate) (string, error) {
	cc := *cand
	ch, err := share(ctx, c, c.choices, keyOf(cand)+"|light", false, func(ctx context.Context) (Choice, error) {
		ll, err := c.models(ctx, &cc, false)
		if err != nil {
			return Choice{}, err
		}
		for i, id := range ll.light {
			if i == maxChecks {
				break
			}
			cfg := cc.Config
			cfg.Model = id
			err := c.check(ctx, &cfg)
			if err == nil {
				return Choice{Model: id}, nil
			}
			if !refused(err, id) {
				return Choice{}, fmt.Errorf("trying %s on %s: %w", id, cc.Label, err)
			}
		}

		return Choice{}, fmt.Errorf("%w for %s: no light one", ErrNoModel, cc.Label)
	})

	return ch.Model, err
}
