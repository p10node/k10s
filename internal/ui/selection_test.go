package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/p10node/k10s/internal/mock"
	"github.com/p10node/k10s/internal/vt"
)

func dragMouse(m *Model, x0, y0, x1, y1 int) {
	m.handleMouse(tea.MouseMsg{X: x0, Y: y0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.handleMouse(tea.MouseMsg{X: x1, Y: y1, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m.handleMouse(tea.MouseMsg{X: x1, Y: y1, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
}

func assertLineWidths(t *testing.T, view string, wantW int) {
	t.Helper()
	for i, line := range strings.Split(view, "\n") {
		if w := ansi.StringWidth(line); w != wantW {
			t.Fatalf("line %d visual width = %d, want %d (plain=%q)", i, w, wantW, stripANSI(line))
		}
	}
}

func captureCopy(m *Model) *string {
	var copied string
	m.copyFn = func(s string) error {
		copied = s
		return nil
	}
	return &copied
}

func TestSelectionTableSingleLinePodsAndNamespaces(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 44})
	copied := captureCopy(m)

	_ = m.View()
	rect, ok := m.selRectFor(selPaneMain)
	if !ok {
		t.Fatal("expected main pane rect")
	}

	// Row 0 of pods table sits at rect.y0 + 2 (header + divider).
	y := rect.y0 + 2
	plainLine := stripANSI(strings.Split(m.lastFrame, "\n")[y])
	target := m.curName()
	idx := strings.Index(plainLine, target)
	if idx < 0 {
		t.Fatalf("expected pod name %q in row line %q", target, plainLine)
	}
	col := ansi.StringWidth(plainLine[:idx])
	dragMouse(m, col, y, col+ansi.StringWidth(target)-1, y)
	if *copied != target {
		t.Fatalf("pods copied = %q, want %q", *copied, target)
	}

	// Switch to namespaces and select a namespace name.
	for i, k := range m.kinds() {
		if k.Key == "namespaces" {
			m.selectResource(i)
			break
		}
	}
	_ = m.View()
	y = rect.y0 + 3
	plainLine = stripANSI(strings.Split(m.lastFrame, "\n")[y])
	nsName := m.tableRowName(1)
	idx = strings.Index(plainLine, nsName)
	if idx < 0 {
		t.Fatalf("expected namespace %q in row line %q", nsName, plainLine)
	}
	col = ansi.StringWidth(plainLine[:idx])
	dragMouse(m, col, y, col+ansi.StringWidth(nsName)-1, y)
	if *copied != nsName {
		t.Fatalf("namespaces copied = %q, want %q", *copied, nsName)
	}
}

func (m *Model) tableRowName(row int) string {
	cols, rows := m.tableData()
	for ci, c := range cols {
		if c == "NAME" && row < len(rows) && ci < len(rows[row]) {
			return rows[row][ci]
		}
	}
	return ""
}

func TestSelectionTableMultiLineConfinedInsideMainBox(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	copied := captureCopy(m)
	_ = m.View()

	rect, ok := m.selRectFor(selPaneMain)
	if !ok {
		t.Fatal("expected main pane rect")
	}

	// Start in main table and drag far outside into header/left/right/prompt.
	m.handleMouse(tea.MouseMsg{X: rect.x0 + 5, Y: rect.y0 + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.handleMouse(tea.MouseMsg{X: m.w - 1, Y: m.h - 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})

	view := m.View()
	assertLineWidths(t, view, m.w)

	// Borders and adjacent sidebars must never be highlighted.
	viewLines := strings.Split(view, "\n")
	rawLines := strings.Split(m.lastFrame, "\n")
	for y := 0; y < len(viewLines); y++ {
		if y <= rect.y0+1 || y > rect.y1 {
			if viewLines[y] != rawLines[y] {
				t.Fatalf("row %d outside clamped main selection changed", y)
			}
			continue
		}
		if stripANSI(ansi.Truncate(viewLines[y], rect.x0, "")) != stripANSI(ansi.Truncate(rawLines[y], rect.x0, "")) {
			t.Fatalf("left border or Resources sidebar modified on row %d", y)
		}
		if stripANSI(ansi.TruncateLeft(viewLines[y], rect.x1+1, "")) != stripANSI(ansi.TruncateLeft(rawLines[y], rect.x1+1, "")) {
			t.Fatalf("right border or Actions sidebar modified on row %d", y)
		}
	}

	m.handleMouse(tea.MouseMsg{X: m.w - 1, Y: m.h - 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if *copied == "" {
		t.Fatal("expected multi-line copy output")
	}
	for _, forbidden := range []string{"│", "Workloads", "Resources", "Actions", "Describe"} {
		if strings.Contains(*copied, forbidden) {
			t.Fatalf("copied text leaked %q outside main box:\n%s", forbidden, *copied)
		}
	}
}

func TestSelectionTextViewPreservesIndentationAndExcludesScrollbar(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	copied := captureCopy(m)

	var lines []string
	lines = append(lines, "apiVersion: v1", "kind: Pod", "metadata:", "  name: web-1", "  namespace: default")
	for i := 0; i < 60; i++ {
		lines = append(lines, fmt.Sprintf("  key-%02d: val-%02d", i, i))
	}
	m.showText("yaml po/web-1", strings.Join(lines, "\n"))
	_ = m.View()

	rect, ok := m.selRectFor(selPaneMain)
	if !ok {
		t.Fatal("expected main pane rect")
	}
	if rect.y1 != m.layout().midY+m.layout().midH-3 {
		t.Fatalf("text view with scrollbar y1 = %d, want bottom bar excluded (%d)", rect.y1, m.layout().midY+m.layout().midH-3)
	}

	// Drag from row 2 ("metadata:") through row 4 ("  namespace: default") and far outside right/bottom.
	dragMouse(m, rect.x0-1, rect.y0+2, m.w-1, m.h-1)
	gotLines := strings.Split(*copied, "\n")
	if len(gotLines) < 3 {
		t.Fatalf("expected multi-line YAML selection, got %q", *copied)
	}
	if gotLines[0] != "metadata:" || gotLines[1] != "  name: web-1" || gotLines[2] != "  namespace: default" {
		t.Fatalf("unexpected YAML lines copied: %#v", gotLines[:3])
	}
	if strings.Contains(*copied, "scroll") || strings.Contains(*copied, "│") {
		t.Fatalf("copied YAML leaked scrollbar or border: %q", *copied)
	}
}

func TestSelectionLogsExcludesGutterAndStatusAndPausesFollow(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	copied := captureCopy(m)

	m.mode = modeLogs
	m.focus = focusMain
	m.logFollow = true
	m.logGen = 1
	m.textTitle = "logs -f web-1"
	m.textLines = []string{
		"2026-01-01T00:00:01Z INFO line alpha",
		"2026-01-01T00:00:02Z WARN line beta",
		"2026-01-01T00:00:03Z ERROR line gamma",
	}
	_ = m.View()

	rect, ok := m.selRectFor(selPaneMain)
	if !ok {
		t.Fatal("expected main pane rect")
	}

	// Start drag on the gutter (left of rect.x0) across the bottom 3 log rows and down into status bar.
	m.handleMouse(tea.MouseMsg{X: rect.x0 - 2, Y: rect.y1 - 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m.handleMouse(tea.MouseMsg{X: rect.x1 + 10, Y: rect.y1 + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})

	// Incoming log line mid-drag must pause follow rather than shifting or clearing selection.
	m.Update(logLineMsg{gen: m.logGen, ok: true, line: "2026-01-01T00:00:04Z INFO line delta"})
	if m.logFollow {
		t.Fatal("expected logFollow to pause when new log line arrives mid-drag")
	}
	if !m.textSel.dragging {
		t.Fatal("expected drag selection to stay active when log stream pauses")
	}

	m.handleMouse(tea.MouseMsg{X: rect.x1 + 10, Y: rect.y1 + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	want := strings.Join(m.textLines[:3], "\n")
	if *copied != want {
		t.Fatalf("logs copied = %q, want %q", *copied, want)
	}
}

func TestSelectionShellExcludesStatusAndBorders(t *testing.T) {
	m, sh := newShellModel(t)
	copied := captureCopy(m)
	openShell(t, m, sh)

	m.Update(shellOutMsg{gen: m.shellGen, data: []byte("root@pod:/# ls\r\napp.go\r\ngo.mod\r\n"), ok: true})
	_ = m.View()

	rect, ok := m.selRectFor(selPaneMain)
	if !ok {
		t.Fatal("expected main pane rect")
	}

	dragMouse(m, rect.x0, rect.y0, m.w-1, rect.y1+5)
	if !strings.Contains(*copied, "root@pod:/# ls") || !strings.Contains(*copied, "app.go") {
		t.Fatalf("expected shell output in copied text, got %q", *copied)
	}
	if strings.Contains(*copied, "shell") && strings.Contains(*copied, "detach") {
		t.Fatalf("copied shell text leaked status bar: %q", *copied)
	}
	if strings.Contains(*copied, "│") {
		t.Fatalf("copied shell text leaked border: %q", *copied)
	}
}

func TestCopyModeAllowsAllPanesWithoutClicksAndKeepsMouseEnabled(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	copied := captureCopy(m)

	cmd := m.toggleMouse()
	if !m.mouseOff {
		t.Fatal("ctrl+s should enable copy mode")
	}
	if cmd == nil || fmt.Sprintf("%T", cmd()) != "tea.enableMouseCellMotionMsg" {
		t.Fatalf("toggleMouse in copy mode should keep mouse cell motion enabled")
	}

	m.input.SetValue("kubectl get pods -A")
	_ = m.View()

	startRow := m.rowIdx
	for _, pane := range []selPane{selPaneMain, selPaneList, selPaneActions, selPanePrompt} {
		rect, ok := m.selRectFor(pane)
		if !ok {
			t.Fatalf("expected rect for pane %v", pane)
		}
		*copied = ""
		dragMouse(m, rect.x0, rect.y0, rect.x1, min(rect.y1, rect.y0+1))
		if *copied == "" {
			t.Fatalf("expected non-empty copy in pane %v", pane)
		}
		if strings.Contains(*copied, "│") {
			t.Fatalf("pane %v leaked border: %q", pane, *copied)
		}
	}
	if m.rowIdx != startRow || m.mode != modeTable {
		t.Fatal("copy mode drag must not click rows or fire actions")
	}
}

func TestSelectionInteractionsBackwardsEscResizeScrollAndWideChars(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	copied := captureCopy(m)

	m.showText("wide text", "a\nbạn khỏe không 🚀\n1234567890")
	_ = m.View()

	rect, _ := m.selRectFor(selPaneMain)

	// Backwards drag on row 1.
	dragMouse(m, rect.x0+10, rect.y0+1, rect.x0+4, rect.y0+1)
	if *copied == "" {
		t.Fatal("expected backwards drag to copy")
	}

	// Highlighted frame with wide chars must preserve exact terminal width m.w.
	view := m.View()
	assertLineWidths(t, view, m.w)

	// Esc clears selection without closing text view.
	m.handleKey(key("esc"))
	if m.textSel.active {
		t.Fatal("esc should clear active selection")
	}
	if m.mode != modeText {
		t.Fatal("first esc with active selection should keep modeText open")
	}

	// Drag again and verify wheel scroll clears selection.
	dragMouse(m, rect.x0, rect.y0, rect.x0+2, rect.y0+2)
	if !m.textSel.active {
		t.Fatal("expected active selection before scroll")
	}

	// Scroll clears selection.
	m.handleMouse(tea.MouseMsg{X: rect.x0, Y: rect.y0, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if m.textSel.active {
		t.Fatal("wheel scroll should clear selection")
	}

	// Single click without drag does not copy; double click on table row still opens.
	m.backToTable()
	_ = m.View()
	tRect, _ := m.selRectFor(selPaneMain)
	*copied = ""
	dragMouse(m, tRect.x0+3, tRect.y0+2, tRect.x0+3, tRect.y0+2)
	if *copied != "" {
		t.Fatalf("single click without drag should not copy, got %q", *copied)
	}
	m.lastClickAt = m.lastClickAt.Add(0) // ensure double-click window active from previous press
	if cmd := m.handleMouse(tea.MouseMsg{X: tRect.x0 + 3, Y: tRect.y0 + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress}); cmd == nil {
		t.Fatal("second click within double-click window should open selected row")
	}
	m.handleMouse(tea.MouseMsg{X: tRect.x0 + 3, Y: tRect.y0 + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	m.backToTable()
	_ = m.View()

	// Resize clears selection.
	dragMouse(m, tRect.x0+3, tRect.y0+2, tRect.x0+10, tRect.y0+2)
	if !m.textSel.active {
		t.Fatal("expected active selection before resize")
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if m.textSel.active {
		t.Fatal("window resize should clear selection")
	}

	// Verify highlightLine keeps width even with ANSI styles + wide characters.
	styled := lipgloss.NewStyle().Background(m.th().Bg).Foreground(m.th().Fg).Render("héllo 世界 🎉 end")
	hl := highlightLine(styled, 2, 9, lipgloss.NewStyle().Background(m.th().Fg).Foreground(m.th().Bg))
	if ansi.StringWidth(hl) != ansi.StringWidth(styled) {
		t.Fatalf("highlightLine width = %d, want %d", ansi.StringWidth(hl), ansi.StringWidth(styled))
	}
	if got := vt.DefaultBG; got == vt.DefaultFG {
		t.Fatal("sanity")
	}
}
