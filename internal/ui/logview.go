package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/p10node/k10s/internal/theme"
)

// The log viewer.
//
// Three behaviours make it feel like `tail -f` rather than a text dump:
//
//   - newest is at the bottom and the view opens pinned there;
//   - line numbers count *up from the bottom*, so the newest line is always
//     1 and a number keeps meaning the same thing as new lines arrive;
//   - scrolling up unpins ("follow off"), scrolling back to the bottom pins
//     again — the behaviour every log tool has.
//
// Long lines wrap rather than being cut off with an ellipsis: a truncated
// log line is often exactly the part you needed.

// logInitial is what the viewer opens with: the newest 200 lines. Enough to
// see what a pod is doing right now, and small enough that the view is up
// and pinned to the bottom immediately rather than after a long fetch.
const logInitial = 200

// logChunk is the paging size: each scroll back past the oldest loaded line
// asks for this many more, indefinitely.
const logChunk = 500

// wrapLine breaks s into segments of at most w cells, splitting on spaces
// where possible so words survive. Returns at least one segment.
func wrapLine(s string, w int) []string {
	if w < 8 {
		w = 8
	}
	if lipgloss.Width(s) <= w {
		return []string{s}
	}

	var out []string
	for lipgloss.Width(s) > w {
		cut := breakPoint(s, w)
		out = append(out, strings.TrimRight(s[:cut], " "))
		s = strings.TrimLeft(s[cut:], " ")
		if s == "" {
			break
		}
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}

// breakPoint finds where to split a line: the last space inside the width
// if there is a reasonable one, otherwise a hard cut at the width.
func breakPoint(s string, w int) int {
	// Byte index of the w'th cell. Log lines are overwhelmingly ASCII, and
	// a hard cut on a multi-byte boundary is corrected by the rune scan.
	limit := w
	if limit > len(s) {
		limit = len(s)
	}
	for limit > 0 && limit < len(s) && !isRuneStart(s[limit]) {
		limit--
	}
	if sp := strings.LastIndexByte(s[:limit], ' '); sp > w/2 {
		return sp
	}
	return limit
}

func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }

// logLevelStyle colours just the level token, not the whole line — the
// message is what you read; the level is what you scan for.
func logLevelStyle(th theme.Theme, tok string) (lipgloss.Color, bool) {
	switch strings.ToUpper(strings.Trim(tok, "[]():")) {
	case "ERROR", "ERR", "FATAL", "PANIC", "CRITICAL":
		return th.Err, true
	case "WARN", "WARNING":
		return th.Warn, true
	case "INFO", "NOTICE":
		return th.Ok, true
	case "DEBUG", "TRACE":
		return th.Subtle, true
	}
	return "", false
}

// renderLogLine colours the level token and dims the leading timestamp,
// leaving the message itself in the normal foreground.
func renderLogLine(th theme.Theme, s string) string {
	bg := th.Bg
	st := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(bg).Foreground(c)
	}

	fields := strings.Fields(s)
	if len(fields) == 0 {
		return st(th.Fg).Render(s)
	}

	var b strings.Builder
	rest := s
	for _, f := range fields[:min(len(fields), 3)] {
		idx := strings.Index(rest, f)
		if idx < 0 {
			break
		}
		b.WriteString(st(th.Fg).Render(rest[:idx]))
		rest = rest[idx+len(f):]

		switch {
		case looksLikeTimestamp(f):
			b.WriteString(st(th.Subtle).Render(f))
		default:
			if col, ok := logLevelStyle(th, f); ok {
				b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(col).Bold(true).Render(f))
			} else {
				b.WriteString(st(th.Fg).Render(f))
			}
		}
	}
	b.WriteString(st(th.Fg).Render(rest))
	return b.String()
}

// looksLikeTimestamp is a cheap shape test — enough to dim the leading
// RFC3339-ish stamp kubectl prepends, without parsing dates on every line.
func looksLikeTimestamp(f string) bool {
	if len(f) < 8 {
		return false
	}
	digits := 0
	for i := 0; i < len(f); i++ {
		if f[i] >= '0' && f[i] <= '9' {
			digits++
		}
	}
	return digits >= 6 && (strings.Count(f, ":") >= 2 || strings.Count(f, "-") >= 2)
}

// logBody renders the visible window of the log, bottom-anchored, with
// wrapped lines and bottom-relative numbering.
func (m *Model) logBody(inner, rows int) []string {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}

	// One row is spent on the status line at the bottom, and another on the
	// find box while a search is open or active.
	viewRows := maxi(1, rows-1)
	if m.logSearching() {
		viewRows = maxi(1, viewRows-1)
	}

	// Numbers count up from the newest line, so the gutter width follows
	// the oldest number on screen rather than the total.
	numW := m.logGutterWidth()
	textW := m.logTextWidth(inner)

	// Build display rows newest-first, then reverse: wrapping means one log
	// line can occupy several rows, so the window has to be filled from the
	// bottom to keep the newest line pinned to the last row.
	type drow struct {
		num     int       // bottom-relative log-line number, 0 for continuations
		text    string    // one wrapped segment
		marks   []logMark // the search matches on this row
		current bool      // they belong to the current match
	}
	var stack []drow

	skip := m.logScroll // how many display rows are hidden below the view
	for i := len(m.textLines) - 1; i >= 0 && len(stack) < viewRows+skip; i-- {
		segs := wrapLine(m.textLines[i], textW)
		num := len(m.textLines) - i
		var marks []logMark
		hit, ok := slices.BinarySearch(m.logHits, i)
		if ok && len(stack)+len(segs) > skip {
			marks = logMarks(m.textLines[i], segs, strings.ToLower(m.logSearch))
		}
		// Segments belong to one line; emit them bottom-up so the first
		// segment (carrying the number) ends up on top.
		for j := len(segs) - 1; j >= 0; j-- {
			n := 0
			if j == 0 {
				n = num
			}
			d := drow{num: n, text: segs[j], current: hit == m.logSearchIdx}
			k := len(marks)
			for k > 0 && marks[k-1].row == j {
				k--
			}
			d.marks, marks = marks[k:], marks[:k]
			stack = append(stack, d)
		}
	}
	if skip > len(stack) {
		skip = len(stack)
	}
	stack = stack[skip:]
	if len(stack) > viewRows {
		stack = stack[:viewRows]
	}

	current := lipgloss.NewStyle().Background(th.SelBg).Foreground(th.SelFg).Bold(true)
	other := s(th.Fg).Background(th.Border)
	out := make([]string, 0, rows)
	for i := len(stack) - 1; i >= 0; i-- {
		d := stack[i]
		gutter := strings.Repeat(" ", numW)
		if d.num > 0 {
			gutter = fmt.Sprintf("%*d", numW, d.num)
		}
		text := renderLogLine(th, d.text)
		if d.current {
			text = highlightMarks(text, d.marks, current)
		} else {
			text = highlightMarks(text, d.marks, other)
		}
		out = append(out, s(th.Border).Render(" "+gutter+" ")+text)
	}
	for len(out) < viewRows {
		out = append([]string{""}, out...)
	}

	if m.logSearching() {
		out = append(out, m.logSearchBox(inner))
	}
	out = append(out, m.logStatusLine(inner))
	return out
}

// logGutterWidth is the width of the line-number column, which grows with
// the number of loaded lines.
func (m *Model) logGutterWidth() int {
	return clamp(len(fmt.Sprint(len(m.textLines))), 2, 6)
}

// logTextWidth is the column the log text itself is rendered into: the
// panel's inner width less the gutter. Passing inner explicitly lets the
// renderer use the width it was handed; logCurrentWidth derives it for the
// scroll bookkeeping, which runs outside a render.
func (m *Model) logTextWidth(inner int) int {
	return maxi(8, inner-m.logGutterWidth()-3)
}

// logCurrentWidth is the text width the log panel is being drawn at right
// now, matching what viewMain hands logBody.
func (m *Model) logCurrentWidth() int {
	return m.logTextWidth(m.layout().mainW - 2)
}

// logRows is how many screen rows a log line occupies once wrapped. Scroll
// offsets are counted in display rows, not log lines, so a wrapped line has
// to count for every row it takes up.
func (m *Model) logRows(s string) int {
	return len(wrapLine(s, m.logCurrentWidth()))
}

// logTotalRows is the height of the whole loaded log in display rows.
func (m *Model) logTotalRows() int {
	w := m.logCurrentWidth()
	n := 0
	for _, ln := range m.textLines {
		n += len(wrapLine(ln, w))
	}
	return n
}

// logScrollBy moves the log view, managing follow state. delta > 0 moves
// toward older entries (up the screen). Reaching the top of what is loaded
// asks for more, which is what makes scrolling up feel endless.
func (m *Model) logScrollBy(delta int) {
	maxScroll := maxi(0, m.logTotalRows()-1)
	m.logScroll = clamp(m.logScroll+delta, 0, maxScroll)
	// Pinned to the bottom means following; anywhere else means paused.
	m.logFollow = m.logScroll == 0
	m.logMoved()
}

// logResume goes back to the newest line and follows it. A search stays on.
func (m *Model) logResume() {
	m.logScroll, m.logFollow = 0, true
	m.logMoved()
}

// logControl is a row the Actions pane shows while the log viewer is open,
// so pausing, resuming and closing it can be found without already knowing
// that scrolling up pauses the stream.
type logControl struct {
	id, key, label string
}

// logControls lists the log viewer's rows for the Actions pane. Pause and
// follow take turns, so only the one that would change something is shown.
func (m *Model) logControls() []logControl {
	toggle := logControl{id: "pause", key: "↑", label: "pause"}
	if !m.logFollow {
		toggle = logControl{id: "follow", key: "end", label: "follow"}
	}
	esc := "close logs"
	if m.logSearching() {
		esc = "clear find"
	}
	return []logControl{
		toggle,
		{id: "find", key: "f", label: "find"},
		{id: "close", key: "esc", label: esc},
	}
}

// runLogControl does what a clicked log control row says, like its key.
func (m *Model) runLogControl(id string) {
	switch id {
	case "pause":
		// A click pauses where the view is rather than scrolling one line
		// like ↑ does. Lines arriving below grow the offset as for any
		// paused view, so what is on screen stays put.
		m.logFollow = false
		m.logMoved()
	case "follow":
		m.logResume()
	case "find":
		m.openLogSearch()
	case "close":
		if m.logSearching() {
			m.clearLogSearch()
		} else {
			m.backToTable()
		}
	}
}

// logNeedsOlder reports whether the view has reached the oldest loaded line
// and should pull the next page.
//
// The check fires slightly before the very top (prefetch) so the next 500
// are usually already there by the time you get there — scrolling back
// stays continuous instead of stalling at each page boundary.
func (m *Model) logNeedsOlder() bool {
	const prefetch = 40
	return m.logMore && !m.logLoading &&
		m.logScroll+m.visibleRows()+prefetch >= m.logTotalRows()
}

// logStatusLine reports follow state, how much is loaded, and whether older
// entries are still available.
func (m *Model) logStatusLine(inner int) string {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}

	var left string
	if m.logFollow {
		left = s(th.Ok).Bold(true).Render(" ● following") + s(th.Subtle).Render("  newest at bottom")
	} else {
		left = s(th.Warn).Bold(true).Render(" ⏸ paused") +
			s(th.Subtle).Render(fmt.Sprintf("  %d row(s) below · end resumes", m.logScroll))
	}

	right := fmt.Sprintf("%d loaded", len(m.textLines))
	switch {
	case m.logLoading:
		right = "loading older…"
	case m.logMore:
		right += " · ↑ for older"
	default:
		right += " · start of log"
	}

	gap := inner - lipgloss.Width(left) - len(right) - 1
	if gap < 1 {
		gap = 1
	}
	return left + s(th.Bg).Render(spaces(gap)) + s(th.Subtle).Render(right) + s(th.Bg).Render(" ")
}
