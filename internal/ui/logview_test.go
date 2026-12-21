package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/p10node/k10s/internal/domain"
	"github.com/p10node/k10s/internal/mock"
	"github.com/p10node/k10s/internal/theme"
)

// openLogs drives the real log-open path and resolves its async command.
func openLogs(t *testing.T, m *Model) {
	t.Helper()
	cmd := m.startLogs(m.curKind().Key, m.curNamespace(), m.curName())
	if cmd == nil {
		t.Fatal("startLogs returned no command")
	}
	drainCmd(m, cmd)
	if m.mode != modeLogs {
		t.Fatalf("expected the log viewer, mode = %v", m.mode)
	}
}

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

// ---- wrapping ------------------------------------------------------------

func TestWrapLineKeepsEverything(t *testing.T) {
	line := "2026-08-25T08:12:12.775Z ERROR upstream dial tcp 10.96.14.77:8080: i/o timeout attempt=1/3"
	segs := wrapLine(line, 40)

	if len(segs) < 2 {
		t.Fatalf("expected the line to wrap, got %d segment(s)", len(segs))
	}
	for i, s := range segs {
		if len(s) > 40 {
			t.Errorf("segment %d is %d cells, over the 40 limit: %q", i, len(s), s)
		}
	}
	// Nothing may be lost — that is the whole point of wrapping over
	// truncating.
	joined := strings.Join(segs, " ")
	for _, word := range strings.Fields(line) {
		if !strings.Contains(joined, word) {
			t.Errorf("wrapping dropped %q", word)
		}
	}
	if strings.Contains(joined, "…") {
		t.Error("wrapped output should never contain an ellipsis")
	}
}

func TestWrapLineShortLineUntouched(t *testing.T) {
	if got := wrapLine("short", 40); len(got) != 1 || got[0] != "short" {
		t.Errorf("wrapLine(short) = %v, want it unchanged", got)
	}
}

func TestWrapLineHandlesUnbreakableText(t *testing.T) {
	long := strings.Repeat("x", 100)
	segs := wrapLine(long, 20)
	if len(segs) < 5 {
		t.Fatalf("expected several segments, got %d", len(segs))
	}
	if strings.Join(segs, "") != long {
		t.Error("a word with no spaces must still be split without loss")
	}
}

// ---- level colouring -----------------------------------------------------

func TestLogLevelTokensRecognised(t *testing.T) {
	th := themeFor(t)
	for _, tok := range []string{"ERROR", "error", "WARN", "warning", "INFO", "DEBUG"} {
		if _, ok := logLevelStyle(th, tok); !ok {
			t.Errorf("%q should be recognised as a level", tok)
		}
	}
	for _, tok := range []string{"upstream", "http", "2026-08-25T08:12:01.442Z"} {
		if _, ok := logLevelStyle(th, tok); ok {
			t.Errorf("%q should not be treated as a level", tok)
		}
	}
}

func TestRenderLogLineColoursOnlyTheLevel(t *testing.T) {
	th := themeFor(t)
	out := renderLogLine(th, "2026-08-25T08:12:01.442Z ERROR upstream dial failed")

	// The message text survives intact...
	plain := stripANSI(out)
	if !strings.Contains(plain, "upstream dial failed") {
		t.Errorf("message text lost: %q", plain)
	}

	// ...and the level is styled differently from a non-level word, which is
	// the actual requirement. Comparing two renders avoids asserting on
	// whichever escape encoding lipgloss picks.
	warn := renderLogLine(th, "2026-08-25T08:12:01.442Z WARN  upstream dial failed")
	if out == warn {
		t.Error("ERROR and WARN should not render identically")
	}
	plainWord := renderLogLine(th, "2026-08-25T08:12:01.442Z plain upstream dial failed")
	if styledPrefix(out) == styledPrefix(plainWord) {
		t.Error("a level token should be styled differently from an ordinary word")
	}
}

// ---- bottom-relative numbering & follow ----------------------------------

func TestLogNumbersCountFromBottom(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	body := strings.Join(m.logBody(120, 12), "\n")
	plain := stripANSI(body)

	// The newest line sits last and carries number 1.
	lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
	last := lines[len(lines)-2] // -1 is the status line
	if !strings.Contains(last, " 1 ") {
		t.Errorf("bottom log row should be numbered 1, got %q", last)
	}
}

func TestLogOpensFollowingAtBottom(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	if !m.logFollow {
		t.Error("the log view should open following")
	}
	if m.logScroll != 0 {
		t.Errorf("logScroll = %d, want 0 (pinned to newest)", m.logScroll)
	}
}

func TestScrollUpPausesAndBottomResumes(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	m.move(-5) // up the screen
	if m.logFollow {
		t.Error("scrolling up should pause following")
	}
	if m.logScroll == 0 {
		t.Error("scrolling up should move away from the bottom")
	}

	m.handleKey(key("G"))
	if !m.logFollow {
		t.Error("End should resume following")
	}
	if m.logScroll != 0 {
		t.Errorf("logScroll = %d, want 0 after End", m.logScroll)
	}
}

func TestPausedViewHoldsStillAsLinesArrive(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	m.move(-5)
	before := m.logScroll
	m.Update(logLineMsg{gen: m.logGen, line: "new entry", ok: true})

	if m.logScroll != before+1 {
		t.Errorf("logScroll = %d, want %d — a new line must not shift a paused view",
			m.logScroll, before+1)
	}
	if m.logFollow {
		t.Error("a new line should not silently resume following")
	}
}

// A wrapped line takes several display rows, and the paused offset counts
// display rows — so it has to grow by all of them or the view creeps.
func TestPausedViewHoldsStillForWrappedLines(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	m.move(-5)
	before := m.logScroll

	long := strings.Repeat("wrapped line content ", 40)
	want := len(wrapLine(long, m.logCurrentWidth()))
	if want < 2 {
		t.Fatalf("test line only occupies %d row(s) — it must wrap", want)
	}
	m.Update(logLineMsg{gen: m.logGen, line: long, ok: true})

	if m.logScroll != before+want {
		t.Errorf("logScroll = %d, want %d — a wrapped line must push by every row it takes",
			m.logScroll, before+want)
	}
}

func TestFollowingAppendsAtBottom(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	m.Update(logLineMsg{gen: m.logGen, line: "brand new", ok: true})
	if m.logScroll != 0 {
		t.Errorf("logScroll = %d, want 0 while following", m.logScroll)
	}
	if m.textLines[len(m.textLines)-1] != "brand new" {
		t.Error("a new line should land at the bottom")
	}
}

// ---- infinite scroll-back ------------------------------------------------

func TestScrollingUpLoadsOlderLines(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	if !m.logMore {
		t.Skip("demo log is not deep enough to page")
	}
	before := len(m.textLines)

	// Scroll near the top of what is loaded, then let the fetch run.
	m.logScroll = len(m.textLines) - 10
	cmd := m.maybeLoadOlder()
	if cmd == nil {
		t.Fatal("reaching the top should request older lines")
	}
	drainCmd(m, cmd)

	if len(m.textLines) <= before {
		t.Errorf("older lines were not prepended: %d -> %d", before, len(m.textLines))
	}
}

func TestOlderLinesArePrependedNotAppended(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)
	if !m.logMore {
		t.Skip("demo log is not deep enough to page")
	}

	newest := m.textLines[len(m.textLines)-1]

	m.logScroll = len(m.textLines) - 10
	drainCmd(m, m.maybeLoadOlder())

	if got := m.textLines[len(m.textLines)-1]; got != newest {
		t.Errorf("newest line changed to %q — older entries must go on top", got)
	}
}

func TestPagingStopsAtStartOfLog(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	// Page until the backend says there is nothing older.
	for i := 0; i < 10 && m.logMore; i++ {
		m.logScroll = len(m.textLines) - 10
		cmd := m.maybeLoadOlder()
		if cmd == nil {
			break
		}
		drainCmd(m, cmd)
	}
	if m.logMore {
		t.Skip("backend still reports more history after 10 pages")
	}

	// With nothing older left, no further request is made.
	m.logScroll = len(m.textLines) - 1
	if cmd := m.maybeLoadOlder(); cmd != nil {
		t.Error("no more requests should be made once the log start is reached")
	}
	if !strings.Contains(stripANSI(m.logStatusLine(120)), "start of log") {
		t.Error("the status line should say the start of the log has been reached")
	}
}

func TestLogStatusLineShowsFollowState(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	if got := stripANSI(m.logStatusLine(120)); !strings.Contains(got, "following") {
		t.Errorf("status = %q, want it to say following", got)
	}
	m.move(-3)
	if got := stripANSI(m.logStatusLine(120)); !strings.Contains(got, "paused") {
		t.Errorf("status = %q, want it to say paused", got)
	}
}

func TestLogFindOpensAndPausesFollow(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)
	m.handleKey(key("f"))
	if m.mode != modeLogs || m.logFollow || m.focus == focusMain {
		t.Fatalf("f should focus find in logs and pause: mode=%v focus=%v follow=%v", m.mode, m.focus, m.logFollow)
	}
	logHas(t, m, " find ")
	m.handleKey(key("esc"))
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
	if m.logFollow || m.logScroll != 1 {
		t.Errorf("typing should pause on the newest match with one line below: follow=%v scroll=%d", m.logFollow, m.logScroll)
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
	steps := []struct {
		key, count string
		scroll     int
	}{
		{"up", "2/3", 2}, {"down", "3/3", 0}, {"down", "1/3", 3},
		{"enter", "1/3", 3}, {"n", "2/3", 2}, {"N", "1/3", 3}, {"G", "1/3", 0},
	}
	for _, st := range steps {
		m.handleKey(key(st.key))
		logHas(t, m, st.count)
		if m.logScroll != st.scroll || (st.key == "G" && !m.logFollow) {
			t.Errorf("%s: scroll=%d want %d follow=%v", st.key, m.logScroll, st.scroll, m.logFollow)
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
	if m.logFollow || !strings.Contains(logText(m, false), " find ") {
		t.Error("clicking find should pause and open the find box")
	}
	typeLogQuery(m, "zzz")
	logHas(t, m, "zzz", "no matches")
}

// ---- describe fallback ---------------------------------------------------

func TestLogsOnKindWithoutLogsFallsBackToDescribe(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	for i, k := range m.kinds() {
		if k.Key == "secrets" {
			m.selectResource(i)
		}
	}
	if m.curKind().Can(domain.ALogs) {
		t.Skip("secrets unexpectedly advertise logs")
	}

	drainCmd(m, m.startLogs("secrets", m.curNamespace(), m.curName()))

	if strings.Contains(m.toast, "✗") {
		t.Errorf("toast = %q — a kind without logs is not an error", m.toast)
	}
	if !strings.Contains(m.textTitle, "describe") {
		t.Errorf("title = %q, want it to have fallen back to describe", m.textTitle)
	}
}

func TestNoLogsIsNotReportedAsAnError(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	m.Update(logStartMsg{kind: "secrets", ns: "default", name: "db-credentials", err: domain.ErrNoLogs})
	if strings.Contains(m.toast, "logs are only available") {
		t.Errorf("toast = %q — that message should be gone", m.toast)
	}
	if strings.HasPrefix(m.toast, "✗") {
		t.Errorf("toast = %q, want an informational message not an error", m.toast)
	}
}

// ---- namespace chooser returns to where you were -------------------------

func TestNamespaceChooserReturnsToPreviousKind(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	for i, k := range m.kinds() {
		if k.Key == "services" {
			m.selectResource(i)
		}
	}

	m.showNamespaceChooser()
	if m.curKind().Key != "namespaces" {
		t.Fatal("chooser did not open")
	}
	m.rowIdx = 0 // "all"
	m.openSelected()

	if got := m.curKind().Key; got != "services" {
		t.Errorf("returned to %q, want services — the view you came from", got)
	}
}

func TestNamespaceChooserFromPodsStillReturnsToPods(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	m.showNamespaceChooser()
	m.rowIdx = 1
	m.openSelected()

	if got := m.curKind().Key; got != "pods" {
		t.Errorf("returned to %q, want pods", got)
	}
}

// ---- "all" is row 0 ------------------------------------------------------

func TestAllNamespaceRowIsNumberedZero(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	m.showNamespaceChooser()

	nums := gutterNumbers(m, 80, 12)
	if len(nums) < 2 {
		t.Fatalf("expected several namespace rows, got %v", nums)
	}
	if nums[0] != "0" {
		t.Errorf("the all row should be numbered 0, got %q", nums[0])
	}
	if nums[1] != "1" {
		t.Errorf("the first real namespace should be 1, got %q", nums[1])
	}
}

func TestOtherKindsStillStartAtOne(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	// Check the gutter specifically: cell values elsewhere in the row can
	// legitimately be "0" (RESTARTS, for one).
	nums := gutterNumbers(m, 100, 8)
	if len(nums) == 0 {
		t.Fatal("no rows rendered")
	}
	if nums[0] != "1" {
		t.Errorf("first gutter number = %q, want 1", nums[0])
	}
	for _, n := range nums {
		if n == "0" {
			t.Error("only the namespaces table has a row 0")
		}
	}
}

// styledPrefix returns the escape sequence introducing the third field, so
// two renders can be compared on styling rather than on text.
func styledPrefix(s string) string {
	i := strings.Index(s, "upstream")
	if i < 0 {
		return s
	}
	return s[:i]
}

// gutterNumbers returns the row number printed in each table row's gutter.
func gutterNumbers(m *Model, w, rows int) []string {
	var out []string
	// The first two lines are the header and its rule.
	for _, ln := range m.tableBody(w, rows)[2:] {
		f := strings.Fields(stripANSI(ln))
		if len(f) == 0 {
			continue
		}
		// A selected row leads with the ▌ marker.
		if f[0] == "▌" {
			f = f[1:]
		}
		if len(f) > 0 {
			out = append(out, f[0])
		}
	}
	return out
}

// helpers

func themeFor(t *testing.T) theme.Theme {
	t.Helper()
	m := newTestModel(t, mock.New(""))
	return m.th()
}

// stripANSI removes CSI sequences: both SGR colour codes (…m) and
// bubblezone's own markers (…z). Scanning only for 'm' would run past a
// zone marker and swallow real text up to the next literal "m".
func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && (s[i] < 0x40 || s[i] > 0x7E) {
				i++ // parameter bytes
			}
			i++ // the final byte
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// ---- busy indicator ------------------------------------------------------

func TestActionShowsLoadingWhileInFlight(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	cmd := m.fireAction(Actions[0]) // describe
	if !m.busy {
		t.Fatal("firing an action should mark the panel busy")
	}
	view := stripANSI(m.viewMain(84, 14).String())
	if !strings.Contains(view, "describe") {
		t.Errorf("the busy panel should name the action, got:\n%s", view)
	}

	drainCmd(m, cmd)
	if m.busy {
		t.Error("the result should clear the busy state")
	}
}

func TestEnterAndDoubleClickShowLoading(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	// Use a kind whose enter falls back to describe — logs deliberately skip
	// the spinner (see TestLogsOpenWithoutALoadingFlash).
	for i, k := range m.kinds() {
		if k.Key == "configmaps" {
			m.selectResource(i)
		}
	}

	m.handleKey(key("enter"))
	if !m.busy {
		t.Error("enter should show a loading state while the fetch runs")
	}

	m.busy = false
	m.View() // register zones
	l := m.layout()
	x, y := l.leftW+5, l.midY+3
	m.handleMouse(clickAt(x, y))
	m.handleMouse(clickAt(x, y)) // double click
	if !m.busy {
		t.Error("a double click should show a loading state too")
	}
}

// Logs open already scrolled to the newest line, so flashing a spinner
// first just made entering them look like the view jumped.
func TestLogsOpenWithoutALoadingFlash(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	cmd := m.startLogs("pods", "default", "web-1")
	if m.busy {
		t.Error("opening logs should not show the busy spinner")
	}
	drainCmd(m, cmd)

	if m.mode != modeLogs {
		t.Fatalf("mode = %v, want the log viewer", m.mode)
	}
	if m.logScroll != 0 || !m.logFollow {
		t.Error("logs should open pinned to the newest line, already at the bottom")
	}
}

// Each scroll back past the top pulls exactly one more page.
func TestEachPageBackLoadsAnotherChunk(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	if len(m.textLines) != logInitial {
		t.Fatalf("opened with %d lines, want the newest %d", len(m.textLines), logInitial)
	}
	if !m.logMore {
		t.Skip("demo log is not deep enough to page")
	}

	m.logScroll = len(m.textLines) - 5
	drainCmd(m, m.maybeLoadOlder())
	if got := len(m.textLines); got != logInitial+logChunk {
		t.Errorf("after one page back: %d lines, want %d", got, logInitial+logChunk)
	}
}

func TestToastOnlyActionsAlsoShowLoading(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	// Port-forward's only visible result is a toast, which is exactly the
	// case where silence looked like nothing had happened.
	for _, a := range Actions {
		if a.ID == domain.APortFwd {
			m.fireAction(a)
		}
	}
	if !m.busy {
		t.Error("an action whose result is only a toast should still show loading")
	}
}

// While logs are open, the Actions pane lists the viewer's own keys above
// the resource actions, and the pause row turns into follow once paused.
func TestActionsPaneListsLogControls(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	if pane := stripANSI(m.viewActions(30, 30).String()); strings.Contains(pane, "close logs") {
		t.Errorf("log controls shown with no logs open:\n%s", pane)
	}

	openLogs(t, m)
	pane := stripANSI(m.viewActions(30, 30).String())
	for _, want := range []string{"[↑] pause", "[f] find", "[esc] close logs", "Describe"} {
		if !strings.Contains(pane, want) {
			t.Errorf("pane is missing %q while following:\n%s", want, pane)
		}
	}
	if strings.Contains(pane, "follow") {
		t.Errorf("follow offered while already following:\n%s", pane)
	}

	m.move(-3)
	pane = stripANSI(m.viewActions(30, 30).String())
	if !strings.Contains(pane, "[end] follow") || strings.Contains(pane, "pause") {
		t.Errorf("paused, the pane should offer follow instead of pause:\n%s", pane)
	}
}

// Each log control row does what its key does when clicked.
func TestLogControlRowsAreClickable(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	openLogs(t, m)

	if !clickZone(m, "log:pause") {
		t.Fatal("no pause row in the Actions pane")
	}
	if m.logFollow {
		t.Error("clicking pause should stop following")
	}
	before := m.logScroll
	m.Update(logLineMsg{gen: m.logGen, line: "new entry", ok: true})
	if m.logScroll != before+1 {
		t.Errorf("logScroll = %d, want %d: the paused view should hold still", m.logScroll, before+1)
	}

	if !clickZone(m, "log:follow") {
		t.Fatal("no follow row in the Actions pane once paused")
	}
	if !m.logFollow || m.logScroll != 0 {
		t.Errorf("follow = %v, logScroll = %d, want following at the bottom", m.logFollow, m.logScroll)
	}

	if !clickZone(m, "log:close") {
		t.Fatal("no close row in the Actions pane")
	}
	if m.mode != modeTable {
		t.Errorf("mode = %v, want the table after close", m.mode)
	}
}
