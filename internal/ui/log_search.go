package ui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The log viewer's find box: plain text over the loaded lines.

// logClosedLine is what k10s adds when a stream ends. It is not part of the
// log, so a search skips it.
const logClosedLine = "── stream closed"

// logView is a place in the log to come back to.
type logView struct {
	scroll int
	follow bool
}

// logMoved makes the view on screen the one typing searches from. Every move
// calls it except the jump typing itself makes, so a word typed letter by
// letter ends where the same word pasted does.
func (m *Model) logMoved() { m.logFrom = logView{m.logScroll, m.logFollow} }

// logSearching reports whether the find box is on screen.
func (m *Model) logSearching() bool {
	return m.focus == focusLogSearch || m.logSearch != ""
}

// logScan returns the lines from index from on that match the search. The
// result is kept in logHits: a frame must not search the whole log again.
func (m *Model) logScan(from int) []int {
	if m.logSearch == "" {
		return nil
	}
	q := strings.ToLower(m.logSearch)
	var out []int
	for i := max(0, from); i < len(m.textLines); i++ {
		if ln := m.textLines[i]; ln != logClosedLine && logLineMatches(ln, q) {
			out = append(out, i)
		}
	}
	return out
}

// logDropHits follows the n oldest lines out of the buffer, so the current
// match stays the current one.
func (m *Model) logDropHits(n int) {
	gone, _ := slices.BinarySearch(m.logHits, n)
	m.logHits = m.logHits[gone:]
	for i := range m.logHits {
		m.logHits[i] -= n
	}
	m.logSearchIdx = max(-1, m.logSearchIdx-gone)
}

// logMatchRows returns the rows the first match of a line covers, counted up
// from the bottom of the log. below is how many rows the newer lines take.
func (m *Model) logMatchRows(line, below int) (bottom, top int) {
	segs := wrapLine(m.textLines[line], m.logCurrentWidth())
	first := below + len(segs) - 1
	marks := logMarks(m.textLines[line], segs, strings.ToLower(m.logSearch))
	if len(marks) == 0 {
		return first, first
	}
	last := marks[0]
	for _, k := range marks {
		if k.match == marks[0].match {
			last = k
		}
	}
	return first - last.row, first - marks[0].row
}

// logShowMatch makes hit the current match and pauses on it. The view moves
// only when the match is not on screen already, and then puts it in the
// middle, so that what follows it in the log shows too.
func (m *Model) logShowMatch(hit, below int) {
	m.logSearchIdx = hit
	m.logFollow = false
	bottom, top := m.logMatchRows(m.logHits[hit], below)
	view := m.visibleRows()
	if bottom >= m.logScroll && top < m.logScroll+view {
		return
	}
	scroll := maxi(0, (bottom+top)/2-view/2)
	// Near the oldest line there is less than half a view above the match.
	w, total := m.logCurrentWidth(), below
	for i := m.logHits[hit]; i >= 0 && total < scroll+view; i-- {
		total += len(wrapLine(m.textLines[i], w))
	}
	m.logScroll = min(scroll, maxi(0, total-view))
}

// logNearestMatch picks the match nearest to the view, the newer on a tie.
func (m *Model) logNearestMatch() {
	type candidate struct{ hit, below int }
	var near []candidate
	view, w, below := m.visibleRows(), m.logCurrentWidth(), 0
	for i, h := len(m.textLines)-1, len(m.logHits)-1; i >= 0 && h >= 0; i-- {
		rows := len(wrapLine(m.textLines[i], w))
		if m.logHits[h] == i {
			if below+rows <= m.logScroll {
				near = near[:0] // below the view, and nearer than the last one
			}
			near = append(near, candidate{h, below})
			if below >= m.logScroll+view {
				break // above the view: the rest are further up
			}
			h--
		}
		below += rows
	}
	best, bestDist := -1, 0
	for i, c := range near {
		bottom, top := m.logMatchRows(m.logHits[c.hit], c.below)
		dist := max(0, m.logScroll-bottom, top-(m.logScroll+view-1))
		if best < 0 || dist < bestDist {
			best, bestDist = i, dist
		}
	}
	if best >= 0 {
		m.logShowMatch(near[best].hit, near[best].below)
	}
}

func (m *Model) setLogSearch(query string) {
	m.logSearch = query
	m.logHits, m.logSearchIdx = m.logScan(0), -1
	m.logScroll, m.logFollow = m.logFrom.scroll, m.logFrom.follow
	m.logNearestMatch()
	if m.logFollow { // nothing to stop at
		m.logResume()
	}
}

// typeLogSearch adds typed or pasted text to the query. The box is one row
// and a match is within one line, so a paste ends at its first line break.
func (m *Model) typeLogSearch(msg tea.KeyMsg) {
	text := string(msg.Runes)
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		text = text[:i]
	}
	text = strings.ReplaceAll(ansi.Strip(text), "\t", "    ")
	if text != "" {
		m.setLogSearch(m.logSearch + text)
	}
}

// openLogSearch puts the cursor in the find box. The log keeps following
// until there is a match to stop at.
func (m *Model) openLogSearch() {
	if m.focus != focusLogSearch {
		m.focus = focusLogSearch
		m.logMoved()
	}
}

func (m *Model) clearLogSearch() {
	m.logSearch, m.logHits, m.logSearchIdx = "", nil, -1
	if m.focus == focusLogSearch {
		m.focus = focusMain
	}
}

// stepLogMatch moves to the next (+1, newer) or previous (-1, older) match,
// or to the nearest one when there is no current match.
func (m *Model) stepLogMatch(delta int) {
	n := len(m.logHits)
	if n == 0 {
		return
	}
	if m.logSearchIdx < 0 {
		m.logNearestMatch()
	} else {
		hit := (m.logSearchIdx + delta + n) % n
		w, below := m.logCurrentWidth(), 0
		for _, ln := range m.textLines[m.logHits[hit]+1:] {
			below += len(wrapLine(ln, w))
		}
		m.logShowMatch(hit, below)
	}
	m.logMoved()
}

// shownLine is a log line as it shows on screen: tabs expanded, escape codes
// dropped. Searching this rather than the raw line finds a phrase typed the
// way it looks.
type shownLine struct {
	runes []rune // lower case
	at    []int  // byte of the raw line each rune comes from
	col   []int  // column each rune starts at, then the width of the line
}

func newShownLine(s string) shownLine {
	var t shownLine
	col := 0
	add := func(text string, at, w int) {
		for _, r := range text {
			t.runes = append(t.runes, unicode.ToLower(r))
			t.at = append(t.at, at)
			t.col = append(t.col, col)
		}
		col += w
	}
	var state byte
	for i := 0; i < len(s); {
		if s[i] == '\t' {
			for range 4 {
				add(" ", i, 1)
			}
			i++
			continue
		}
		seq, w, n, next := ansi.DecodeSequence(s[i:], state, nil)
		if w > 0 {
			add(seq, i, w)
		}
		state = next
		i += max(n, 1)
	}
	t.col = append(t.col, col)
	return t
}

// find returns the rune ranges of t that hold q, which is in lower case.
func (t shownLine) find(q []rune) [][2]int {
	var out [][2]int
	for i := 0; len(q) > 0 && i+len(q) <= len(t.runes); {
		if slices.Equal(t.runes[i:i+len(q)], q) {
			out = append(out, [2]int{i, i + len(q)})
			i += len(q)
		} else {
			i++
		}
	}
	return out
}

// logLineMatches reports whether a line shows q, which is in lower case.
// Plain ASCII shows as it is, so most lines skip the decoding.
func logLineMatches(s, q string) bool {
	for i := range len(s) {
		if s[i] < ' ' || s[i] > '~' {
			return len(newShownLine(s).find([]rune(q))) > 0
		}
	}
	return strings.Contains(strings.ToLower(s), q)
}

// logMark is the part of one match that falls on one wrapped row.
type logMark struct {
	match, row int
	c0, c1     int // inclusive columns
}

// logMarks places every match of q in s on the rows s wraps to. A match that
// the wrap splits gets a mark on each row it touches.
func logMarks(s string, segs []string, q string) []logMark {
	t := newShownLine(s)
	hits := t.find([]rune(q))
	var out []logMark
	at, h := 0, 0
	for row, seg := range segs {
		// wrapLine drops the spaces around a break.
		for row > 0 && at < len(s) && s[at] == ' ' {
			at++
		}
		lo, _ := slices.BinarySearch(t.at, at)
		at += len(seg)
		hi, _ := slices.BinarySearch(t.at, at)
		for h < len(hits) && hits[h][1] <= lo {
			h++
		}
		for k := h; k < len(hits) && hits[k][0] < hi; k++ {
			a, b := t.col[max(hits[k][0], lo)], t.col[min(hits[k][1], hi)]
			if a < b {
				out = append(out, logMark{match: k, row: row, c0: a - t.col[lo], c1: b - t.col[lo] - 1})
			}
		}
	}
	return out
}

// highlightMarks draws the marks of one row over its rendered text. It does
// them all in one pass: highlightLine repeats every escape code of the row on
// both sides of its cut, so calling it per match doubles the row each time.
func highlightMarks(line string, marks []logMark, st lipgloss.Style) string {
	if len(marks) == 0 {
		return line
	}
	var b, mid strings.Builder
	active := "" // the style codes to go back to after a mark
	flush := func() {
		b.WriteString("\x1b[0m" + st.Render(mid.String()) + active)
		mid.Reset()
		marks = marks[1:]
	}
	var state byte
	for col := 0; line != ""; {
		seq, w, n, next := ansi.DecodeSequence(line, state, nil)
		line, state = line[max(n, 1):], next
		if w == 0 {
			switch {
			case seq == "\x1b[0m" || seq == "\x1b[m":
				active = ""
			case strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m"):
				active += seq
			}
			if mid.Len() == 0 {
				b.WriteString(seq)
			}
			continue
		}
		for len(marks) > 0 && col > marks[0].c1 {
			flush()
		}
		if len(marks) > 0 && col >= marks[0].c0 {
			mid.WriteString(seq)
		} else {
			b.WriteString(seq)
		}
		col += w
	}
	if mid.Len() > 0 {
		flush()
	}
	return b.String()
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
	switch {
	case m.logSearch == "":
	case len(m.logHits) == 0:
		// Only the loaded lines are searched, so say how many that is.
		count, countCol = fmt.Sprintf("no matches in %d lines", len(m.textLines)), th.Err
	case m.logSearchIdx < 0:
		count = fmt.Sprintf("-/%d", len(m.logHits))
	default:
		count = fmt.Sprintf("%d/%d", m.logSearchIdx+1, len(m.logHits))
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
	return m.mark("logsearch", padBG(row, inner, th.Bg))
}
