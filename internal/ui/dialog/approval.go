// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package dialog

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
	"github.com/fraser-isbester/bosun/internal/config"
	"github.com/fraser-isbester/bosun/internal/ui"
	"github.com/mattn/go-runewidth"
)

const (
	approvalKey = "agent-approval"
	// approvalArmDelay is how long the dialog ignores Enter after it shows, so
	// that a keystroke meant for something else cannot approve a change.
	approvalArmDelay = 300 * time.Millisecond
	approvalMaxWidth = 100
	// approvalHeadRows is how many rows a value above the change may take. What
	// does not fit is repeated in full with the change, which scrolls.
	approvalHeadRows = 3
	approvalWrapMark = "… "
)

// ApprovalOpen tells whether an approval waits for its answer.
func ApprovalOpen(pages *ui.Pages) bool { return pages.HasPage(approvalKey) }

// ApprovalChoice is what the user answered.
type ApprovalChoice int

// The answers to an approval dialog.
const (
	ApprovalDeny ApprovalChoice = iota
	ApprovalApprove
	ApprovalTrust
)

// ApprovalSpec describes the change the user is asked to approve.
type ApprovalSpec struct {
	Title        string
	Verb         string
	Object       string
	Cluster      string
	ClusterColor string // a tview color, blank for none
	Summary      string
	Reason       string // why the user is asked, if there is something to say
	Detail       string
	TrustLabel   string // blank: no trust button
	Danger       bool   // the change can't be taken back
	AddColor     tcell.Color
	DelColor     tcell.Color
	DimColor     tcell.Color
}

type approvalButton struct {
	label  string
	choice ApprovalChoice
	x, y   int
	w      int
}

type approvalDialog struct {
	*tview.Box

	st      *config.Dialog
	spec    *ApprovalSpec
	raw     []string // the lines of the change
	lines   []string // raw, wrapped to the width of the dialog
	from    []int    // the raw line that each of lines is of
	wrapped int      // the width that lines is wrapped to
	added   int      // how many of raw repeat what is cut above the change
	done    func(ApprovalChoice)
	once    sync.Once
	pages   *ui.Pages
	buttons []approvalButton
	focus   int
	scroll  int
	armedAt time.Time
	now     func() time.Time
	rows    int
}

// IsModal marks the dialog as one that takes the keyboard from the application.
func (*approvalDialog) IsModal() {}

// ShowApproval asks the user to approve a change. Deny has the focus, Esc
// denies, and Enter is ignored for a moment after the dialog appears. done is
// called once, with the answer, after the dialog is gone. It returns the dialog
// so that the caller can give it the focus.
func ShowApproval(st *config.Dialog, pages *ui.Pages, spec *ApprovalSpec, done func(ApprovalChoice)) tview.Primitive {
	d := newApproval(st, spec, done)
	d.pages = pages
	pages.AddPage(approvalKey, d, true, false)
	pages.ShowPage(approvalKey)

	return d
}

// DismissApproval removes the approval dialog without answering it.
func DismissApproval(pages *ui.Pages) {
	pages.RemovePage(approvalKey)
}

func newApproval(st *config.Dialog, spec *ApprovalSpec, done func(ApprovalChoice)) *approvalDialog {
	d := &approvalDialog{
		Box:  tview.NewBox(),
		st:   st,
		spec: spec,
		done: done,
		now:  time.Now,
	}
	d.armedAt = d.now().Add(approvalArmDelay)
	d.SetBackgroundColor(st.BgColor.Color())
	d.buttons = []approvalButton{{label: "Deny", choice: ApprovalDeny}, {label: "Approve once", choice: ApprovalApprove}}
	if spec.TrustLabel != "" {
		d.buttons = append(d.buttons, approvalButton{label: ui.PlainText(spec.TrustLabel), choice: ApprovalTrust})
	}
	if detail := strings.TrimRight(ui.PlainText(spec.Detail), "\n"); detail != "" {
		d.raw = strings.Split(strings.ReplaceAll(detail, "\t", "    "), "\n")
	}

	return d
}

func (d *approvalDialog) answer(c ApprovalChoice) {
	d.once.Do(func() {
		if d.pages != nil {
			DismissApproval(d.pages)
		}
		d.done(c)
	})
}

func (d *approvalDialog) armed() bool {
	return !d.now().Before(d.armedAt)
}

func (d *approvalDialog) activate() {
	if !d.armed() {
		return
	}
	d.answer(d.buttons[d.focus].choice)
}

func (d *approvalDialog) moveFocus(delta int) {
	d.focus = (d.focus + delta + len(d.buttons)) % len(d.buttons)
}

func (d *approvalDialog) scrollBy(delta int) {
	d.scroll = max(0, min(d.scroll+delta, len(d.lines)-max(d.rows, 1)))
}

// InputHandler handles the keys of the dialog.
func (d *approvalDialog) InputHandler() func(*tcell.EventKey, func(tview.Primitive)) {
	return d.WrapInputHandler(func(evt *tcell.EventKey, _ func(tview.Primitive)) {
		switch evt.Key() {
		case tcell.KeyEscape:
			d.answer(ApprovalDeny)
		case tcell.KeyEnter:
			d.activate()
		case tcell.KeyTab, tcell.KeyRight:
			d.moveFocus(1)
		case tcell.KeyBacktab, tcell.KeyLeft:
			d.moveFocus(-1)
		case tcell.KeyUp:
			d.scrollBy(-1)
		case tcell.KeyDown:
			d.scrollBy(1)
		case tcell.KeyPgUp:
			d.scrollBy(-max(d.rows-1, 1))
		case tcell.KeyPgDn:
			d.scrollBy(max(d.rows-1, 1))
		case tcell.KeyHome:
			d.scroll = 0
		case tcell.KeyEnd:
			d.scrollBy(len(d.lines))
		case tcell.KeyRune:
			switch evt.Rune() {
			case 'l':
				d.moveFocus(1)
			case 'h':
				d.moveFocus(-1)
			case 'j':
				d.scrollBy(1)
			case 'k':
				d.scrollBy(-1)
			}
		}
	})
}

// MouseHandler lets a click choose a button and the wheel scroll the change.
func (d *approvalDialog) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return d.WrapMouseHandler(func(action tview.MouseAction, evt *tcell.EventMouse, setFocus func(tview.Primitive)) (bool, tview.Primitive) {
		x, y := evt.Position()
		switch action {
		case tview.MouseLeftClick:
			setFocus(d)
			for i, b := range d.buttons {
				if y == b.y && x >= b.x && x < b.x+b.w {
					d.focus = i
					d.activate()

					return true, nil
				}
			}
		case tview.MouseScrollUp:
			d.scrollBy(-3)
			return true, nil
		case tview.MouseScrollDown:
			d.scrollBy(3)
			return true, nil
		}

		return false, nil
	})
}

// Draw draws the dialog in the middle of its rectangle.
func (d *approvalDialog) Draw(screen tcell.Screen) {
	sx, sy, sw, sh := d.GetRect()
	width := min(sw-4, approvalMaxWidth)
	if width < 24 {
		width = sw
	}
	inner := width - 4
	stacked := d.buttonsWidth()+2 > inner

	headRows := approvalHeadRows
	if sh < 24 {
		headRows = 1
	}
	head := d.layout(inner, headRows)
	btnRows := 1
	if stacked {
		btnRows = len(d.buttons)
	}
	fixed := 2 + 1 + len(head) + 1 + btnRows + 1 // border, pad, header, gap, buttons, pad
	d.rows = 0
	extra := 0
	if len(d.lines) > 0 {
		extra = 1 // the rule above the change
		d.rows = max(min(len(d.lines), sh-2-fixed-extra), 0)
		if d.rows < 3 && len(d.lines) >= 3 {
			d.rows = 3
		}
		d.rows = min(d.rows, len(d.lines))
	}
	height := min(fixed+extra+d.rows, sh)
	x, y := sx+(sw-width)/2, sy+(sh-height)/2
	d.scrollBy(0)

	bg := d.st.BgColor.Color()
	fg := d.st.FgColor.Color()
	base := tcell.StyleDefault.Foreground(fg).Background(bg)
	dim := base
	if c := d.spec.DimColor; c != tcell.ColorDefault {
		dim = dim.Foreground(c)
	}
	dim = dim.Dim(true)

	frame := tview.NewBox().SetBackgroundColor(bg).SetBorder(true)
	frame.SetRect(x, y, width, height)
	bc := d.st.LabelFgColor.Color()
	tc := d.st.FieldFgColor.Color()
	if d.spec.Danger && d.spec.DelColor != tcell.ColorDefault {
		bc, tc = d.spec.DelColor, d.spec.DelColor
	}
	frame.SetBorderColor(bc).SetTitle(" " + tview.Escape(ui.PlainText(d.spec.Title)) + " ").SetTitleColor(tc)
	frame.Draw(screen)

	cx, cw := x+2, inner
	row := y + 2
	for _, h := range head {
		d.drawLabel(screen, cx, row, h.label, base)
		put(screen, cx+10, row, cw-10, h.value, h.style)
		row++
	}
	row++
	if len(d.lines) > 0 {
		d.drawRule(screen, cx, row, cw, dim)
		row++
		for i := range d.rows {
			ln := d.lines[d.scroll+i]
			put(screen, cx, row+i, cw, ln, d.lineStyle(d.raw[d.from[d.scroll+i]], base, dim))
		}
		d.drawScrollHint(screen, cx, row-1, cw, dim)
		row += d.rows
	}
	row++
	d.drawButtons(screen, cx, row, cw, stacked, base)
}

// layout wraps the text of the dialog to a width. It returns the rows above the
// change. Nothing is dropped: a value that takes too many rows is cut there and
// comes in full before the change.
func (d *approvalDialog) layout(w, headRows int) []approvalRow {
	var head []approvalRow
	var full []string
	for _, h := range d.headerRows() {
		rr := wrapWords(h.value, w-10, headRows)
		if len(rr) > headRows {
			full = append(full, h.label+": "+h.value)
			rr = rr[:headRows]
			rr[headRows-1] = runewidth.Truncate(rr[headRows-1], max(w-11, 1), "") + "…"
		}
		for i, v := range rr {
			row := approvalRow{value: v, style: h.style}
			if i == 0 {
				row.label = h.label
			}
			head = append(head, row)
		}
	}
	// The height counts too: a lower terminal cuts more of the header.
	if d.wrapped == w && slices.Equal(full, d.raw[:d.added]) {
		return head
	}
	d.wrapped = w
	d.raw = slices.Concat(full, d.raw[d.added:])
	d.added = len(full)
	d.lines, d.from = nil, nil
	for i, ln := range d.raw {
		for _, s := range wrapCells(ln, w, approvalWrapMark) {
			d.lines, d.from = append(d.lines, s), append(d.from, i)
		}
	}

	return head
}

// wrapCells cuts a line into rows of at most w columns. The rows after the
// first start with mark, so that they cannot pass for lines of their own.
func wrapCells(s string, w int, mark string) []string {
	w = max(w, runewidth.StringWidth(mark)+2)
	var out []string
	var b strings.Builder
	col := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if col+rw > w {
			out = append(out, b.String())
			b.Reset()
			b.WriteString(mark)
			col = runewidth.StringWidth(mark)
		}
		b.WriteRune(r)
		col += rw
	}

	return append(out, b.String())
}

// firstCells is how many bytes of a text fit in w columns.
func firstCells(s string, w int) int {
	col := 0
	for i, r := range s {
		if col += runewidth.RuneWidth(r); col > max(w, 2) {
			return i
		}
	}

	return len(s)
}

// wrapWords cuts a line into rows of at most w columns, between words where it
// can. It stops after one row more than limit: there is no need to know how many.
func wrapWords(s string, w, limit int) []string {
	var out []string
	for len(out) <= limit {
		row := s[:firstCells(s, w)]
		if len(row) == len(s) {
			return append(out, s)
		}
		if i := strings.LastIndexByte(row, ' '); i > 0 && s[len(row)] != ' ' {
			row = row[:i]
		}
		out = append(out, row)
		s = strings.TrimLeft(s[len(row):], " ")
	}

	return out
}

type approvalRow struct {
	label, value string
	style        tcell.Style
}

func (d *approvalDialog) headerRows() []approvalRow {
	bg := d.st.BgColor.Color()
	val := tcell.StyleDefault.Foreground(d.st.FieldFgColor.Color()).Background(bg)
	var rr []approvalRow
	if d.spec.Cluster != "" {
		st := val.Bold(true)
		if c := d.spec.ClusterColor; c != "" {
			if col := tcell.GetColor(c); col != tcell.ColorDefault {
				st = st.Foreground(col)
			}
		}
		rr = append(rr, approvalRow{label: "Cluster", value: "⎈ " + ui.PlainText(d.spec.Cluster), style: st})
	}
	verb := ui.PlainText(d.spec.Verb)
	obj := strings.TrimSpace(verb + " " + ui.PlainText(d.spec.Object))
	ost := val.Bold(true)
	if d.spec.Danger && d.spec.DelColor != tcell.ColorDefault {
		ost = ost.Foreground(d.spec.DelColor)
	}
	rr = append(rr, approvalRow{label: "Object", value: obj, style: ost})
	if s := ui.PlainText(d.spec.Summary); s != "" {
		rr = append(rr, approvalRow{label: "Change", value: firstLine(s), style: val})
	}
	if s := ui.PlainText(d.spec.Reason); s != "" {
		rr = append(rr, approvalRow{label: "Why asked", value: strings.Join(strings.Fields(s), " "), style: val})
	}

	return rr
}

func (d *approvalDialog) drawLabel(screen tcell.Screen, x, y int, s string, base tcell.Style) {
	put(screen, x, y, 9, s, base.Foreground(d.st.LabelFgColor.Color()))
}

func (*approvalDialog) drawRule(screen tcell.Screen, x, y, w int, dim tcell.Style) {
	label := " change "
	put(screen, x, y, w, strings.Repeat("─", w), dim)
	put(screen, x+1, y, w-1, label, dim)
}

func (d *approvalDialog) drawScrollHint(screen tcell.Screen, x, y, w int, dim tcell.Style) {
	if len(d.lines) <= d.rows {
		return
	}
	s := " " + strconv.Itoa(d.scroll+1) + "–" + strconv.Itoa(d.scroll+d.rows) + " of " + strconv.Itoa(len(d.lines)) + " ↑↓ "
	put(screen, x+w-runewidth.StringWidth(s)-1, y, w, s, dim)
}

func (d *approvalDialog) lineStyle(ln string, base, dim tcell.Style) tcell.Style {
	switch {
	case strings.HasPrefix(ln, "+++"), strings.HasPrefix(ln, "---"), strings.HasPrefix(ln, "@@"):
		return dim
	case strings.HasPrefix(ln, "+") && d.spec.AddColor != tcell.ColorDefault:
		return base.Foreground(d.spec.AddColor)
	case strings.HasPrefix(ln, "-") && d.spec.DelColor != tcell.ColorDefault:
		return base.Foreground(d.spec.DelColor)
	}

	return base
}

func (d *approvalDialog) buttonsWidth() int {
	w := 0
	for _, b := range d.buttons {
		w += runewidth.StringWidth(b.label) + 4
	}

	return w + 2*(len(d.buttons)-1)
}

func (d *approvalDialog) drawButtons(screen tcell.Screen, x, y, w int, stacked bool, base tcell.Style) {
	cx, cy := x+(w-d.buttonsWidth())/2, y
	for i := range d.buttons {
		b := &d.buttons[i]
		b.w = runewidth.StringWidth(b.label) + 4
		if stacked {
			b.w = w
			cx = x
		}
		st := base.Foreground(d.st.ButtonFgColor.Color()).Background(d.st.ButtonBgColor.Color())
		if i == d.focus {
			st = base.Foreground(d.st.ButtonFocusFgColor.Color()).Background(d.st.ButtonFocusBgColor.Color()).Bold(true)
		}
		label := " " + b.label + " "
		pad := b.w - runewidth.StringWidth(label)
		left := pad / 2
		text := strings.Repeat(" ", left) + label + strings.Repeat(" ", pad-left)
		put(screen, cx, cy, b.w, text, st)
		b.x, b.y = cx, cy
		if stacked {
			cy++
		} else {
			cx += b.w + 2
		}
	}
}

// put prints s on one row from x, cut with an ellipsis at w columns.
func put(screen tcell.Screen, x, y, w int, s string, st tcell.Style) {
	if w <= 0 {
		return
	}
	if runewidth.StringWidth(s) > w {
		s = runewidth.Truncate(s, w, "…")
	}
	col := 0
	for _, r := range s {
		rw := runewidth.RuneWidth(r)
		if rw == 0 {
			continue
		}
		screen.SetContent(x+col, y, r, nil, st)
		for i := 1; i < rw; i++ {
			screen.SetContent(x+col+i, y, ' ', nil, st)
		}
		col += rw
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}

	return s
}
