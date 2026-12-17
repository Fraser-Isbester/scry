// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package view

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/derailed/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// slashSpec is what the input knows of a slash command: enough to hint and
// complete it, nothing to run it.
type slashSpec struct {
	name string // without the slash
	args string // the argument form, empty when it takes none
	desc string
}

// form is the command as the user would type it, with its argument form.
func (s slashSpec) form() string {
	if s.args == "" {
		return "/" + s.name
	}

	return "/" + s.name + " " + s.args
}

// completion is the text Tab leaves in the input: the command, and a space
// when an argument may follow.
func (s slashSpec) completion() string {
	if s.args == "" {
		return "/" + s.name
	}

	return "/" + s.name + " "
}

// slashHints returns the commands to hint for text. While text is a lone
// "/word" they are those whose name starts with word, the one it names first,
// and completing is true.
// Once the word is followed by a space it is the command it names, so its
// argument form stays in sight. Anything else, a second line or a message that
// merely begins with a slash, gets none.
func slashHints(specs []slashSpec, text string) (matches []slashSpec, completing bool) {
	if !strings.HasPrefix(text, "/") || strings.ContainsRune(text, '\n') {
		return nil, false
	}
	word, _, spaced := strings.Cut(text[1:], " ")
	if strings.IndexFunc(word, unicode.IsSpace) >= 0 {
		return nil, false
	}
	word = strings.ToLower(word)
	if spaced {
		for _, s := range specs {
			if s.name == word && s.args != "" {
				return []slashSpec{s}, false
			}
		}

		return nil, false
	}
	for _, s := range specs {
		switch {
		case s.name == word:
			// First, or Tab on a whole "/mode" would complete to "/model".
			matches = append([]slashSpec{s}, matches...)
		case strings.HasPrefix(s.name, word):
			matches = append(matches, s)
		}
	}

	return matches, len(matches) > 0
}

// hints returns the slash commands to show for what is typed, and which of
// them is selected.
func (in *agentInput) hints() (matches []slashSpec, sel int, completing bool) {
	if in.disabled || len(in.slash) == 0 {
		return nil, 0, false
	}
	matches, completing = slashHints(in.slash, string(in.buf))
	if len(matches) == 0 {
		return nil, 0, false
	}

	return matches, in.sel % len(matches), completing
}

// complete replaces a partly typed slash command with the selected one, as Tab
// does in the command prompt, or else finishes the name being typed. It
// returns false when there is nothing to complete.
func (in *agentInput) complete() bool {
	if mm, sel, completing := in.hints(); completing {
		in.SetText(mm[sel].completion())

		return true
	}
	if in.disabled || in.cur != len(in.buf) {
		return false
	}
	w, n := wordMatch(in.words, string(in.buf))
	if n == "" {
		return false
	}
	// The name as it is spelled, not as it was typed: Staging-EU, not staging-EU.
	in.deleteRange(in.cur-utf8.RuneCountInString(w), in.cur)
	in.insert([]rune(n)...)

	return true
}

// ghostWord is the rest of the name being typed, when the cursor is at its end.
func (in *agentInput) ghostWord() string {
	if in.disabled || in.cur != len(in.buf) {
		return ""
	}

	return wordGhost(in.words, string(in.buf))
}

// cycle moves the selection among the hinted commands. It leaves Up and Down
// to the history while it is being browsed, so a recalled "/new" does not trap
// them.
func (in *agentInput) cycle(delta int) bool {
	mm, sel, completing := in.hints()
	if !completing || len(mm) < 2 || in.pos != len(in.hist) {
		return false
	}
	in.sel = (sel + delta + len(mm)) % len(mm)

	return true
}

// drawGhost shows, after the cursor, the rest of what Tab would complete to:
// the command, or the name.
func (in *agentInput) drawGhost(screen tcell.Screen, x, y, w int) {
	if in.cur != len(in.buf) {
		return
	}
	mm, sel, completing := in.hints()
	if !completing {
		printAt(screen, x, y, w, in.ghostWord(), in.theme.dim)

		return
	}
	if typed := len(in.buf) - 1; typed < len(mm[sel].name) {
		printAt(screen, x, y, w, mm[sel].name[typed:], in.theme.dim)
	}
}

// slashHintRows is the most hints shown at once; the list scrolls past it.
const slashHintRows = 6

// drawSlashHints lists the hinted commands, one a row, the selected one lit,
// in rows rows from y. The forms line up under the typed text.
func (p *agentPanel) drawSlashHints(screen tcell.Screen, x, y, w, rows int) {
	mm, sel, completing := p.in.hints()
	if rows <= 0 || len(mm) == 0 {
		return
	}
	pw := runewidth.StringWidth(p.in.prefix)
	formW := 0
	for _, s := range mm {
		formW = max(formW, runewidth.StringWidth(s.form()))
	}
	first := max(sel-rows+1, 0)
	th := p.th
	for i := range min(rows, len(mm)-first) {
		s := mm[first+i]
		fst, dst := th.base, th.dim
		if completing && first+i == sel {
			fst, dst = th.user, th.base
		}
		form := s.form()
		n := printAt(screen, x+pw, y+i, w-pw, form, fst)
		if n < runewidth.StringWidth(form) {
			continue
		}
		col := pw + formW + 2
		printAt(screen, x+col, y+i, w-col, s.desc, dst)
	}
}
