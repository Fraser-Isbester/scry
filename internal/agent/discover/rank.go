// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package discover

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
)

// Model is a model an endpoint lists.
type Model struct {
	ID string
	// Line is the tier, where the endpoint says it (Anthropic does).
	Line string
}

// class is how soon a tier is tried as the default.
type class int

const (
	everyday class = iota // and tiers this version of bosun does not know
	light
	top // the dearest: a default only when nothing else can be used
)

type tier struct {
	class class
	order int // among the known tiers of a class
}

const unknownOrder = 100

// family is how one vendor names its chat models.
type family struct {
	// rx matches whole ids, so that image, audio and other variants, which
	// carry more words, are left out. Where the tier is optional, having none
	// is tried first: "preview" is not one.
	rx    *regexp.Regexp
	tiers map[string]tier
}

// suffix is a preview marker or the date of a snapshot, in either order.
const suffix = `(?P<preview>-preview)?(?P<date>[-@](?:\d{8}|\d{4}-\d{2}-\d{2}))?$`

var (
	families = []family{
		{
			rx: regexp.MustCompile(`^claude-(?P<tier>[a-z]+)-(?P<major>\d{1,2})(?:-(?P<minor>\d{1,2}))?` + suffix),
			tiers: map[string]tier{
				"opus": {everyday, 0}, "sonnet": {everyday, 1},
				"haiku": {light, 0},
				"fable": {top, 0}, "mythos": {top, 1},
			},
		},
		{
			rx: regexp.MustCompile(`^gemini-(?P<major>\d+)(?:\.(?P<minor>\d+))?(?:-(?P<tier>flash-lite|[a-z]+))??` + suffix),
			tiers: map[string]tier{
				"neon": {everyday, 0}, "pro": {everyday, 1},
				"hydrogen": {light, 0}, "flash": {light, 1}, "flash-lite": {light, 2},
				"carbon": {top, 0}, "argon": {top, 1},
			},
		},
		{
			rx: regexp.MustCompile(`^gpt-(?P<major>\d+)(?:\.(?P<minor>\d+))?(?:-(?P<tier>[a-z]+))??` + suffix),
			tiers: map[string]tier{
				"sol": {everyday, 0}, "": {everyday, 1},
				"terra": {light, 0}, "luna": {light, 1}, "mini": {light, 2}, "nano": {light, 3},
				"astra": {top, 0}, "pro": {top, 1},
			},
		},
	}

	// notTiers are the one-word variants that are not a size of chat model.
	notTiers = []string{"audio", "codex", "embedding", "healthcare", "image", "instruct", "live", "oss", "realtime", "search", "transcribe", "tts", "vision"}
)

type ranked struct {
	id             string
	tier           tier
	major, minor   int
	preview, dated bool
}

// Rank orders models by how well they suit as the default, best first. Models
// that are not chat models of a known shape are dropped. See
// "Which model is used" in the README.
func Rank(mm []Model) []string {
	rr := make([]ranked, 0, len(mm))
	for _, m := range mm {
		if r, ok := parse(m); ok {
			rr = append(rr, r)
		}
	}
	slices.SortFunc(rr, func(a, b ranked) int {
		return cmp.Or(
			cmp.Compare(a.tier.class, b.tier.class),
			cmp.Compare(b.major, a.major),
			cmp.Compare(a.tier.order, b.tier.order),
			cmp.Compare(b.minor, a.minor),
			compareBool(a.preview, b.preview),
			compareBool(a.dated, b.dated),
			cmp.Compare(b.id, a.id), // the later snapshot
		)
	})
	return idsOf(rr)
}

func idsOf(rr []ranked) []string {
	ids := make([]string, 0, len(rr))
	for i := range rr {
		ids = append(ids, rr[i].id)
	}

	return slices.Compact(ids)
}

func parse(m Model) (ranked, bool) {
	for _, f := range families {
		match := f.rx.FindStringSubmatch(m.ID)
		if match == nil {
			continue
		}
		group := func(name string) string { return match[f.rx.SubexpIndex(name)] }
		name := group("tier")
		if slices.Contains(notTiers, name) {
			return ranked{}, false
		}
		t, ok := f.tiers[name]
		if !ok && m.Line != "" {
			t, ok = f.tiers[m.Line]
		}
		if !ok {
			t = tier{everyday, unknownOrder}
		}
		major, _ := strconv.Atoi(group("major"))
		minor, _ := strconv.Atoi(group("minor"))

		return ranked{
			id: m.ID, tier: t, major: major, minor: minor,
			preview: group("preview") != "", dated: group("date") != "",
		}, true
	}

	return ranked{}, false
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	}

	return 1
}
