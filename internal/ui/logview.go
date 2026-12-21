package ui

import (
	"fmt"
	"strings"
	"unicode"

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
	return renderLogLineMatches(th, s, "")
}

// renderLogLineMatches is renderLogLine with query occurrences highlighted.
func renderLogLineMatches(th theme.Theme, s, query string) string {
	bg := th.Bg
	st := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(bg).Foreground(c)
	}
	matchStyle := lipgloss.NewStyle().Background(th.SelBg).Foreground(th.SelFg).Bold(true)
	ranges := logMatchRanges(s, query)
	write := func(b *strings.Builder, text string, start int, base lipgloss.Style) {
		if text == "" {
			return
		}
		if len(ranges) == 0 {
			b.WriteString(base.Render(text))
			return
		}
		end, cur := start+len(text), 0
		for _, r := range ranges {
			a, c := max(r[0], start), min(r[1], end)
			if a >= c {
				continue
			}
			if a-start > cur {
				b.WriteString(base.Render(text[cur : a-start]))
			}
			b.WriteString(matchStyle.Render(text[a-start : c-start]))
			cur = c - start
		}
		if cur < len(text) {
			b.WriteString(base.Render(text[cur:]))
		}
	}

	fields := strings.Fields(s)
	if len(fields) == 0 {
		var b strings.Builder
		write(&b, s, 0, st(th.Fg))
		return b.String()
	}
	var b strings.Builder
	rest, pos := s, 0
	for _, f := range fields[:min(len(fields), 3)] {
		idx := strings.Index(rest, f)
		if idx < 0 {
			break
		}
		write(&b, rest[:idx], pos, st(th.Fg))
		pos += idx
		rest = rest[idx+len(f):]
		switch {
		case looksLikeTimestamp(f):
			write(&b, f, pos, st(th.Subtle))
		default:
			if col, ok := logLevelStyle(th, f); ok {
				write(&b, f, pos, lipgloss.NewStyle().Background(bg).Foreground(col).Bold(true))
			} else {
				write(&b, f, pos, st(th.Fg))
			}
		}
		pos += len(f)
	}
	write(&b, rest, pos, st(th.Fg))
	return b.String()
}

// logMatchRanges finds non-overlapping case-insensitive occurrences of query
// in s and returns their byte offsets.
func logMatchRanges(s, query string) [][2]int {
	if s == "" || query == "" {
		return nil
	}
	q := []rune(strings.ToLower(query))
	var rs []rune
	var starts []int
	for i, r := range s {
		rs = append(rs, unicode.ToLower(r))
		starts = append(starts, i)
	}
	if len(q) == 0 || len(rs) < len(q) {
		return nil
	}
	var out [][2]int
	for i := 0; i+len(q) <= len(rs); {
		hit := true
		for j := range q {
			if rs[i+j] != q[j] {
				hit = false
				break
			}
		}
		if hit {
			end := len(s)
			if i+len(q) < len(starts) {
				end = starts[i+len(q)]
			}
			out = append(out, [2]int{starts[i], end})
			i += len(q)
		} else {
			i++
		}
	}
	return out
}

func logLineMatches(s, query string) bool { return len(logMatchRanges(s, query)) > 0 }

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
	showSearch := m.focus == focusLogSearch || m.logSearch != ""
	if showSearch {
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
		num  int    // bottom-relative log-line number, 0 for continuations
		text string // one wrapped segment
	}
	var stack []drow

	skip := m.logScroll // how many display rows are hidden below the view
	for i := len(m.textLines) - 1; i >= 0 && len(stack) < viewRows+skip; i-- {
		segs := wrapLine(m.textLines[i], textW)
		num := len(m.textLines) - i
		// Segments belong to one line; emit them bottom-up so the first
		// segment (carrying the number) ends up on top.
		for j := len(segs) - 1; j >= 0; j-- {
			n := 0
			if j == 0 {
				n = num
			}
			stack = append(stack, drow{num: n, text: segs[j]})
		}
	}
	if skip > len(stack) {
		skip = len(stack)
	}
	stack = stack[skip:]
	if len(stack) > viewRows {
		stack = stack[:viewRows]
	}

	out := make([]string, 0, rows)
	for i := len(stack) - 1; i >= 0; i-- {
		d := stack[i]
		gutter := strings.Repeat(" ", numW)
		if d.num > 0 {
			gutter = fmt.Sprintf("%*d", numW, d.num)
		}
		out = append(out, s(th.Border).Render(" "+gutter+" ")+renderLogLineMatches(th, d.text, m.logSearch))
	}
	for len(out) < viewRows {
		out = append([]string{""}, out...)
	}

	if showSearch {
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
}

func (m *Model) logSearchMatches() []int {
	if m.logSearch == "" {
		return nil
	}
	var out []int
	for i, ln := range m.textLines {
		if logLineMatches(ln, m.logSearch) {
			out = append(out, i)
		}
	}
	return out
}

// logWrapped wraps loaded lines and counts display rows below each line.
func (m *Model) logWrapped() (segs [][]string, below []int, total int) {
	w := m.logCurrentWidth()
	n := len(m.textLines)
	segs, below = make([][]string, n), make([]int, n)
	for i := n - 1; i >= 0; i-- {
		segs[i] = wrapLine(m.textLines[i], w)
		below[i] = total
		total += len(segs[i])
	}
	return segs, below, total
}

func (m *Model) logMatchRow(segs [][]string, below []int, lineIdx int) int {
	for j, seg := range segs[lineIdx] {
		if logLineMatches(seg, m.logSearch) {
			return below[lineIdx] + len(segs[lineIdx]) - 1 - j
		}
	}
	return below[lineIdx] + len(segs[lineIdx]) - 1
}

func (m *Model) logSelectMatch(idx int, matches []int, segs [][]string, below []int, total int) {
	m.logSearchIdx = clamp(idx, 0, len(matches)-1)
	row := m.logMatchRow(segs, below, matches[m.logSearchIdx])
	m.logScroll = clamp(row, 0, maxi(0, total-1))
	m.logFollow = false
}

// logSearchRefresh jumps to the nearest match, newer on a tie.
func (m *Model) logSearchRefresh() {
	m.logSearchIdx = 0
	matches := m.logSearchMatches()
	if len(matches) == 0 {
		return
	}
	segs, below, total := m.logWrapped()
	viewTop := m.logScroll + maxi(1, m.layout().midH-4) - 1
	bestIdx, bestDist := 0, -1
	for k, lineIdx := range matches {
		row := m.logMatchRow(segs, below, lineIdx)
		dist := max(0, max(m.logScroll-row, row-viewTop))
		if bestDist < 0 || dist <= bestDist {
			bestDist, bestIdx = dist, k
		}
	}
	m.logSelectMatch(bestIdx, matches, segs, below, total)
}

func (m *Model) setLogSearch(query string) {
	m.logSearch = query
	m.logSearchIdx = 0
	m.logFollow = false
	if query != "" {
		m.logSearchRefresh()
	}
}

func (m *Model) openLogSearch() {
	m.focus = focusLogSearch
	m.logFollow = false
	if n := len(m.logSearchMatches()); n > 0 {
		m.logSearchIdx = clamp(m.logSearchIdx, 0, n-1)
	} else {
		m.logSearchIdx = 0
	}
}

func (m *Model) clearLogSearch() {
	m.logSearch, m.logSearchIdx = "", 0
	m.focus = focusMain
}

// stepLogMatch moves to the next (+1, newer) or previous (-1, older) match.
func (m *Model) stepLogMatch(delta int) {
	matches := m.logSearchMatches()
	if len(matches) == 0 {
		m.logSearchIdx = 0
		return
	}
	cur := clamp(m.logSearchIdx, 0, len(matches)-1)
	cur = (cur + delta) % len(matches)
	if cur < 0 {
		cur += len(matches)
	}
	segs, below, total := m.logWrapped()
	m.logSelectMatch(cur, matches, segs, below, total)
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
	return []logControl{
		toggle,
		{id: "find", key: "f", label: "find"},
		{id: "close", key: "esc", label: "close logs"},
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
	case "follow":
		m.logScroll = 0
		m.logFollow = true
	case "find":
		m.openLogSearch()
	case "close":
		m.backToTable()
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

// logSearchBox renders the find box: query, cursor, and match position.
func (m *Model) logSearchBox(inner int) string {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}
	focused := m.focus == focusLogSearch
	qCol, curCol := th.Subtle, th.Border
	if focused {
		qCol, curCol = th.Fg, th.Accent
	}
	count, countCol := "", th.Subtle
	if matches := m.logSearchMatches(); len(matches) > 0 {
		idx := clamp(m.logSearchIdx, 0, len(matches)-1)
		count = fmt.Sprintf("%d/%d", idx+1, len(matches))
	} else if m.logSearch != "" {
		count, countCol = "no matches", th.Err
	}
	label := " find "
	avail := maxi(1, inner-lipgloss.Width(label)-lipgloss.Width(count)-2)
	row := s(th.Accent).Render(label) + s(qCol).Render(trunc(m.logSearch, avail))
	if focused {
		row += s(curCol).Render("█")
	}
	if count != "" {
		gap := maxi(1, inner-lipgloss.Width(row)-lipgloss.Width(count)-1)
		row += s(th.Bg).Render(spaces(gap)) + s(countCol).Render(count)
	}
	return padBG(row, inner, th.Bg)
}
