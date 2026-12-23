package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/p10node/k10s/internal/config"
	"github.com/p10node/k10s/internal/mock"
	"github.com/p10node/k10s/internal/plugin"
)

func openLogsLines(t *testing.T, lines ...string) *Model {
	t.Helper()
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)
	m.textLines, m.logMore, m.logLoading = append([]string(nil), lines...), false, false
	m.logFollow, m.logScroll = true, 0
	return m
}

func logText(m *Model, styled bool) string {
	l := m.layout()
	s := strings.Join(m.logBody(l.mainW-2, l.midH-2), "\n")
	if !styled {
		s = stripANSI(s)
	}
	return s
}

func logHas(t *testing.T, m *Model, wants ...string) string {
	t.Helper()
	body := logText(m, false)
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("log body missing %q:\n%s", want, body)
		}
	}
	return body
}

func typeLogQuery(m *Model, q string) {
	for _, r := range q {
		m.handleKey(key(string(r)))
	}
}

func openLogFind(m *Model, q string) {
	m.handleKey(key("f"))
	typeLogQuery(m, q)
}

func logHighlight(m *Model, s string) string {
	th := m.th()
	return lipgloss.NewStyle().Background(th.SelBg).Foreground(th.SelFg).Bold(true).Render(s)
}

func TestLogFindOpensAndKeepsFollowing(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)
	m.handleKey(key("f"))
	if m.mode != modeLogs || !m.logFollow || m.focus != focusLogSearch {
		t.Fatalf("f should focus find and keep following: mode=%v focus=%v follow=%v", m.mode, m.focus, m.logFollow)
	}
	logHas(t, m, " find ")
	m.handleKey(key("esc"))
	if !m.logFollow {
		t.Error("closing an empty find box should leave the log following")
	}
	if m.mode != modeLogs || strings.Contains(logText(m, false), " find ") {
		t.Fatalf("first esc should clear the find box and keep logs open, mode=%v", m.mode)
	}
	m.handleKey(key("esc"))
	if m.mode != modeTable {
		t.Errorf("second esc should close logs, mode=%v", m.mode)
	}
}

func TestLogFindTypingJumpsAndHighlights(t *testing.T) {
	m := openLogsLines(t, "INFO app started", "ERROR upstream timeout", "INFO app healthy", "ERROR upstream timeout", "INFO app done")
	openLogFind(m, "TIMEOUT")
	logHas(t, m, "TIMEOUT", "2/2")
	if m.logFollow || m.logScroll != 0 {
		t.Errorf("a match on screen should pause without moving the view: follow=%v scroll=%d", m.logFollow, m.logScroll)
	}
	if !strings.Contains(logText(m, true), logHighlight(m, "timeout")) {
		t.Error("matched text should be highlighted")
	}
}

func TestLogFindJumpsToNearestWhenPaused(t *testing.T) {
	lines := make([]string, 100)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %02d", i)
		if i == 5 || i == 50 || i == 95 {
			lines[i] += " needle"
		}
	}
	m := openLogsLines(t, lines...)
	m.logScroll, m.logFollow = 49, false
	openLogFind(m, "needle")
	logHas(t, m, "2/3")
	if m.logScroll != 49 {
		t.Errorf("logScroll = %d, want 49", m.logScroll)
	}
}

func TestLogFindStepsAndEscLayers(t *testing.T) {
	m := openLogsLines(t, "first match", "middle MATCH", "no hit here", "newest match")
	openLogFind(m, "match")
	logHas(t, m, "3/3")
	for _, st := range [][2]string{
		{"up", "2/3"}, {"down", "3/3"}, {"down", "1/3"},
		{"enter", "1/3"}, {"n", "2/3"}, {"N", "1/3"}, {"G", "1/3"},
	} {
		m.handleKey(key(st[0]))
		logHas(t, m, st[1])
		if m.logScroll != 0 {
			t.Errorf("%s: the whole log is on screen, but the view moved by %d", st[0], m.logScroll)
		}
	}
	if m.mode != modeLogs || !m.logFollow {
		t.Fatalf("enter/G should keep logs open and resume follow: mode=%v follow=%v", m.mode, m.logFollow)
	}
	m.handleKey(key("esc"))
	if m.mode != modeLogs || strings.Contains(logText(m, false), " find ") {
		t.Fatalf("first esc should clear active search, mode=%v", m.mode)
	}
	m.handleKey(key("esc"))
	if m.mode != modeTable {
		t.Errorf("second esc should close logs, mode=%v", m.mode)
	}
}

func TestLogFindNoMatchesReopenAndEdit(t *testing.T) {
	m := openLogsLines(t, "alpha match", "beta match")
	openLogFind(m, "match")
	logHas(t, m, "2/2")
	m.handleKey(key("enter"))
	m.handleKey(key("f"))
	m.handleKey(tea.KeyMsg{Type: tea.KeyBackspace})
	logHas(t, m, "matc█", "2/2")
	typeLogQuery(m, "x")
	logHas(t, m, "matcx", "no matches")
	if m.logFollow {
		t.Error("reopening find should keep following paused")
	}
	for _, k := range []string{"up", "down", "enter", "n", "N"} {
		m.handleKey(key(k))
	}
	if m.mode != modeLogs {
		t.Fatalf("no-match stepping should keep logs open, mode=%v", m.mode)
	}
}

func TestLogFindHandlesWrappedLines(t *testing.T) {
	long := "2026-08-25T08:12:00.000Z INFO  worker " + strings.Repeat("padding ", 30) + "needle-token end"
	m := openLogsLines(t, "before", long, "after")
	if segs := wrapLine(long, m.logCurrentWidth()); len(segs) < 3 || strings.Contains(segs[0], "needle-token") {
		t.Fatalf("test line must wrap past the first segment, got %d", len(segs))
	}
	openLogFind(m, "needle-token")
	logHas(t, m, "1/1", "needle-token")
	if !strings.Contains(logText(m, true), logHighlight(m, "needle-token")) {
		t.Error("wrapped match should be highlighted")
	}
}

func TestLogFindViewHoldsStillAsLinesArrive(t *testing.T) {
	m := openLogsLines(t, "older", "MATCH line", "after one", "after two")
	openLogFind(m, "match")
	before := logText(m, false)
	at := strings.Index(before, "MATCH line")
	if at < 0 {
		t.Fatalf("matched line not visible:\n%s", before)
	}
	row := strings.Count(before[:at], "\n")
	beforeScroll := m.logScroll
	m.Update(logLineMsg{gen: m.logGen, line: "brand new", ok: true})
	after := logText(m, false)
	at = strings.Index(after, "MATCH line")
	if m.logFollow || m.logScroll != beforeScroll+1 || at < 0 || strings.Count(after[:at], "\n") != row {
		t.Errorf("matched view shifted: follow=%v scroll=%d want %d\n%s", m.logFollow, m.logScroll, beforeScroll+1, after)
	}
	if strings.Contains(after, "brand new") {
		t.Errorf("live line should stay below the paused view:\n%s", after)
	}
	logHas(t, m, "1/1")
}

func TestLogFindLeavingAndSlashPrompt(t *testing.T) {
	m := openLogsLines(t, "alpha needle", "beta")
	openLogFind(m, "needle")
	logHas(t, m, " find ")
	m.handleKey(key("enter"))
	m.handleKey(key("/"))
	if m.focus != focusPrompt || m.input.Value() != "/" {
		t.Fatalf("slash out of find should open the prompt pre-filled, focus=%v value=%q", m.focus, m.input.Value())
	}
	m.backToTable()
	openLogs(t, m)
	body := logText(m, false)
	if strings.Contains(body, " find ") || strings.Contains(body, "no matches") {
		t.Errorf("leaving logs should clear the search:\n%s", body)
	}
}

func TestLogFindControlIsClickable(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)
	if !clickZone(m, "log:find") {
		t.Fatal("no find row in the Actions pane")
	}
	if !m.logFollow || !strings.Contains(logText(m, false), " find ") {
		t.Error("clicking find should open the find box and keep following")
	}
	typeLogQuery(m, "zzz")
	logHas(t, m, "zzz", "no matches")
}

// numbered returns n log lines, with add appended to the ones in at.
func numbered(n int, add string, at ...int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %04d", i)
		if slices.Contains(at, i) {
			lines[i] += " " + add
		}
	}
	return lines
}

func TestLogFindBoxTakesTheCursorBackOnClick(t *testing.T) {
	m := openLogsLines(t, "alpha", "beta")
	openLogFind(m, "al")
	m.handleKey(key("enter"))
	if !clickZone(m, "logsearch") {
		t.Fatal("the find box has no click zone")
	}
	typeLogQuery(m, "pha")
	if m.focus != focusLogSearch || m.logSearch != "alpha" || m.confirm != nil {
		t.Errorf("typing after a click: focus=%v query=%q confirm=%v", m.focus, m.logSearch, m.confirm != nil)
	}
	// A click elsewhere in the pane leaves the cursor in the box.
	l := m.layout()
	m.focusPaneAt(l.leftW+2, l.midY+2)
	if m.focus != focusLogSearch {
		t.Errorf("a click in the log took the cursor out of the box, focus=%v", m.focus)
	}
}

func TestLogFindSurvivesASecondEnter(t *testing.T) {
	m := openLogsLines(t, "alpha", "beta")
	openLogFind(m, "alpha")
	for range 3 {
		drainCmd(m, m.handleKey(key("enter")))
	}
	if m.logSearch != "alpha" || len(m.textLines) != 2 {
		t.Errorf("enter opened the logs again: query=%q lines=%d", m.logSearch, len(m.textLines))
	}
}

func TestLogFindKeepsShortcuts(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  tea.KeyMsg
		ok   func(m *Model) bool
	}{
		{"tab", key("tab"), func(m *Model) bool { return m.focus == nextFocus(focusMain, 1) }},
		{"shift+tab", key("shift+tab"), func(m *Model) bool { return m.focus == nextFocus(focusMain, -1) }},
		{"ctrl+p", key("ctrl+p"), func(m *Model) bool { return m.palOpen }},
		{"ctrl+s", key("ctrl+s"), func(m *Model) bool { return m.mouseOff }},
		{"ctrl+z", tea.KeyMsg{Type: tea.KeyCtrlZ}, func(m *Model) bool { return m.zoomed }},
		{"pgup", tea.KeyMsg{Type: tea.KeyPgUp}, func(m *Model) bool { return m.logScroll > 0 && m.logLoading }},
		{"end", tea.KeyMsg{Type: tea.KeyEnd}, func(m *Model) bool { return m.logFollow && m.logScroll == 0 }},
		{"plugin", tea.KeyMsg{Type: tea.KeyCtrlG}, func(m *Model) bool { return m.confirm != nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := openLogsLines(t, numbered(60, "needle", 30)...)
			m.plugins = []plugin.Named{{Name: "p", Plugin: plugin.Plugin{
				ShortCut: "Ctrl-G", Description: "p", Scopes: []string{"all"}, Command: "true", Confirm: true,
			}}}
			openLogFind(m, "needle")
			m.logMore = true
			m.handleKey(tc.key)
			if !tc.ok(m) {
				t.Errorf("%s did nothing in the find box", tc.name)
			}
			if m.logSearch != "needle" {
				t.Errorf("%s changed the query to %q", tc.name, m.logSearch)
			}
		})
	}
}

func TestLogFindPasteEndsAtTheFirstLineBreak(t *testing.T) {
	for _, paste := range []string{"beta\n", "beta\r\ngamma", "beta\rgamma"} {
		m := openLogsLines(t, "alpha", "beta", "gamma")
		m.handleKey(key("f"))
		m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(paste), Paste: true})
		if m.logSearch != "beta" {
			t.Errorf("pasting %q searched for %q", paste, m.logSearch)
		}
		logHas(t, m, "1/1")
	}
}

func TestLogFindPutsAnOffScreenMatchInTheMiddle(t *testing.T) {
	m := openLogsLines(t, numbered(200, "panic", 2, 100)...)
	openLogFind(m, "panic")
	view := m.visibleRows()
	if want := 99 - view/2; m.logScroll != want {
		t.Errorf("logScroll = %d, want %d", m.logScroll, want)
	}
	logHas(t, m, "line 0100 panic", "line 0101", "line 0105", "line 0095")
	// Near the oldest line the view stops at the top of the log.
	m.handleKey(key("up"))
	if want := 200 - view; m.logScroll != want {
		t.Errorf("logScroll = %d at the oldest match, want %d", m.logScroll, want)
	}
}

func TestLogFindShowsWhichMatchIsCurrent(t *testing.T) {
	m := openLogsLines(t, "needle a", "needle b")
	openLogFind(m, "needle")
	for _, want := range []string{"b", "a"} {
		var got string
		for _, row := range strings.Split(logText(m, true), "\n") {
			if strings.Contains(row, logHighlight(m, "needle")) {
				got += strings.TrimSpace(stripANSI(row))
			}
		}
		if !strings.HasSuffix(got, "needle "+want) || strings.Count(got, "needle") != 1 {
			t.Errorf("current match on %q, want only needle %s", got, want)
		}
		m.handleKey(key("up"))
	}
}

func TestLogFindTypingEndsWhereAPasteDoes(t *testing.T) {
	lines := numbered(300, "er", 280, 200)
	lines[120] += " error"
	lines[20] += " error"
	typed, pasted := openLogsLines(t, lines...), openLogsLines(t, lines...)
	for _, m := range []*Model{typed, pasted} {
		m.logScrollBy(100)
		m.handleKey(key("f"))
	}
	typeLogQuery(typed, "error")
	pasted.handleKey(key("error"))
	if typed.logSearchIdx != pasted.logSearchIdx || typed.logScroll != pasted.logScroll {
		t.Errorf("typed: match %d at %d, pasted: match %d at %d",
			typed.logSearchIdx, typed.logScroll, pasted.logSearchIdx, pasted.logScroll)
	}
	// A line that arrives meanwhile is below the view, which holds its place.
	typed.Update(logLineMsg{gen: typed.logGen, line: "new", ok: true})
	typeLogQuery(typed, "x")
	if typed.logScroll != 101 {
		t.Errorf("a query without matches left the view at %d, want 101", typed.logScroll)
	}
}

func TestLogFindPrefersAMatchOnScreen(t *testing.T) {
	m := openLogsLines(t)
	view := m.visibleRows()
	// One match on the second row from the top, one two rows below the view.
	m.textLines = numbered(200, "needle", 199-(50+view-2), 199-48)
	m.logScrollBy(50)
	openLogFind(m, "needle")
	logHas(t, m, "1/2")
	if m.logScroll != 50 {
		t.Errorf("the match was on screen, but the view moved to %d", m.logScroll)
	}
}

func TestLogFindOnAFillingLogKeepsShowingIt(t *testing.T) {
	m := openLogsLines(t)
	m.handleKey(key("f"))
	feed := func(from, to int) {
		for i := from; i < to; i++ {
			m.Update(logLineMsg{gen: m.logGen, line: fmt.Sprintf("line %04d needle", i), ok: true})
		}
	}
	feed(0, 100)
	logHas(t, m, "line 0099")
	typeLogQuery(m, "needle")
	logHas(t, m, "100/100", "line 0099")
	// Lines that arrive during a typo do not lose the place, or the follow.
	feed(100, 200)
	logHas(t, m, "100/200", "line 0099")
	typeLogQuery(m, "x")
	logHas(t, m, "no matches in 200 lines", "line 0199")
	if !m.logFollow {
		t.Error("with nothing to stop at, the log should follow again")
	}
}

func TestLogFindKeepsItsPlaceWhenLinesChange(t *testing.T) {
	m := openLogsLines(t, numbered(100, "needle", 10, 50, 90)...)
	m.logKind, m.logNS, m.logName = "pods", "default", "pod"
	openLogFind(m, "needle")
	m.handleKey(key("up"))
	logHas(t, m, "2/3", "line 0050 needle")

	older := append([]string{"old needle", "old"}, m.textLines...)
	m.Update(logOlderMsg{session: m.connGen, gen: m.logGen, kind: "pods", ns: "default", name: "pod", lines: older})
	logHas(t, m, "3/4", "line 0050 needle")

	m.logLimits = config.Logs{MaxLines: 100, MaxBytes: 1 << 20}
	for i := range 20 {
		m.Update(logLineMsg{gen: m.logGen, line: fmt.Sprintf("new needle %d", i), ok: true})
	}
	// The two oldest matches are gone, 20 new ones came in.
	logHas(t, m, "1/22", "line 0050 needle")
	if got := m.textLines[m.logHits[m.logSearchIdx]]; got != "line 0050 needle" {
		t.Errorf("current match is now %q", got)
	}
	for i := range 40 {
		m.Update(logLineMsg{gen: m.logGen, line: fmt.Sprintf("plain %d", i), ok: true})
	}
	logHas(t, m, "-/21") // the current match itself was dropped
}

func TestLogFindShowsAMatchTheWrapSplits(t *testing.T) {
	m := openLogsLines(t, numbered(201, "")...)
	w := m.logCurrentWidth()
	m.textLines[100] = strings.Repeat("a", w-3) + "needle" + strings.Repeat("b", 2*w)
	openLogFind(m, "needle")
	logHas(t, m, "1/1")
	body := logText(m, true)
	for _, part := range []string{"nee", "dle"} {
		if !strings.Contains(body, logHighlight(m, part)) {
			t.Errorf("%q is not highlighted", part)
		}
	}
	// 100 newer lines below, then the line's four rows: the match is on the
	// upper two.
	if bottom, top := m.logMatchRows(100, 100); bottom != 102 || top != 103 {
		t.Errorf("match rows = %d..%d, want 102..103", bottom, top)
	}
}

func TestLogFindSearchesTheTextOnScreen(t *testing.T) {
	for _, tc := range []struct{ line, query, shown string }{
		{"a\tb", "a    b", "a    b"},
		{"\x1b[31mERR\x1b[0mOR: x", "error:", "ERROR:"},
		{"日本 Ünïcode", "ünï", "Ünï"},
		{"\tat main.go", "at main", "at main"},
	} {
		m := openLogsLines(t, tc.line)
		openLogFind(m, tc.query)
		logHas(t, m, "1/1")
		if !strings.Contains(logText(m, true), logHighlight(m, tc.shown)) {
			t.Errorf("%q in %q: %q is not highlighted", tc.query, tc.line, tc.shown)
		}
	}
	m := openLogsLines(t, "\x1b[31mred")
	openLogFind(m, "31")
	logHas(t, m, "no matches") // an escape code is not on screen
	m = openLogsLines(t, "a", logClosedLine)
	openLogFind(m, "closed")
	logHas(t, m, "no matches") // k10s wrote that line, not the pod
}

// A frame draws the matches that were kept: searching thousands of lines
// again for each one is what makes a full log lag.
func TestLogFindFrameDoesNotSearchAgain(t *testing.T) {
	m := openLogsLines(t, "needle a", "needle b", "c")
	openLogFind(m, "needle")
	m.textLines = []string{"needle a", "needle b", "needle c"} // behind its back
	logHas(t, m, "2/2")
	m.Update(logLineMsg{gen: m.logGen, line: "needle d", ok: true})
	logHas(t, m, "2/3") // a new line is searched when it arrives
}

// Highlighting restyles a row and changes nothing else about it, however many
// matches the row has.
func TestHighlightMarksKeepsTheRow(t *testing.T) {
	th := newTestModel(t, mock.New("")).th()
	st := lipgloss.NewStyle().Background(th.SelBg).Foreground(th.SelFg)
	line := "2026-08-25T08:12:00Z ERROR \x1b[36m日本\x1b[0m\t" + strings.Repeat("ee ", 40)
	row := renderLogLine(th, line)
	for _, q := range []string{"e", "error", "5t08:12:00z error 日", "日本    e"} {
		got := highlightMarks(row, logMarks(line, []string{line}, q), st)
		if stripANSI(got) != stripANSI(row) || len(got) > 20*len(row) {
			t.Errorf("%q: the row changed (%d bytes from %d):\n%s", q, len(got), len(row), stripANSI(got))
		}
	}
	// The text after a match goes back to the style it had.
	got := highlightMarks(row, logMarks(line, []string{line}, "err"), st)
	level := lipgloss.NewStyle().Background(th.Bg).Foreground(th.Err).Bold(true).Render("OR")
	if !strings.Contains(got, st.Render("ERR")+level) {
		t.Errorf("the rest of the level lost its colour: %q", got)
	}
}

func TestLogFindSelectionLeavesOutTheBox(t *testing.T) {
	m := openLogsLines(t, "alpha")
	before, _ := m.selRectFor(selPaneMain)
	openLogFind(m, "alpha")
	after, _ := m.selRectFor(selPaneMain)
	if after.y1 != before.y1-1 {
		t.Errorf("selection ends on row %d with the find box, %d without", after.y1, before.y1)
	}
}

func TestLogFindEscRowSaysWhatEscDoes(t *testing.T) {
	m := openLogsLines(t, "alpha")
	openLogFind(m, "alpha")
	m.handleKey(key("enter"))
	if pane := stripANSI(m.viewActions(30, 30).String()); !strings.Contains(pane, "[esc] clear find") {
		t.Errorf("the esc row should clear the search first:\n%s", pane)
	}
	if !clickZone(m, "log:close") || m.mode != modeLogs || m.logSearch != "" {
		t.Errorf("clicking it: mode=%v query=%q", m.mode, m.logSearch)
	}
}

func TestLeavingLogsTakesTheCursorOutOfFind(t *testing.T) {
	m := openLogsLines(t, "alpha")
	openLogFind(m, "alpha")
	m.backToTable()
	if m.focus != focusMain || m.logSearching() {
		t.Errorf("focus=%v searching=%v after leaving the logs", m.focus, m.logSearching())
	}
}
