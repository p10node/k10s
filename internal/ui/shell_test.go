package ui

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p10node/k10s/internal/domain"
	"github.com/p10node/k10s/internal/mock"
)

// fakeShell is a ShellSession that records what was typed and lets a test
// push output back, standing in for a real exec stream.
type fakeShell struct {
	mu     sync.Mutex
	typed  []byte
	out    chan []byte
	closed bool
	cols   int
	rows   int
}

func newFakeShell() *fakeShell { return &fakeShell{out: make(chan []byte, 8)} }

func (f *fakeShell) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.typed = append(f.typed, p...)
	return len(p), nil
}
func (f *fakeShell) Output() <-chan []byte { return f.out }
func (f *fakeShell) Resize(c, r int)       { f.mu.Lock(); f.cols, f.rows = c, r; f.mu.Unlock() }
func (f *fakeShell) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.out)
	}
	return nil
}
func (f *fakeShell) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *fakeShell) sent() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return string(f.typed)
}

// shellSource wraps the demo backend with a shell that actually opens.
type shellSource struct {
	domain.Source
	sh *fakeShell
}

func (s shellSource) ShellSession(kind, ns, name string, cols, rows int) (domain.ShellSession, error) {
	s.sh.Resize(cols, rows)
	return s.sh, nil
}

func openShell(t *testing.T, m *Model, sh *fakeShell) {
	t.Helper()
	// Deliberately not drainCmd: the command Update returns here waits on
	// the output stream, which would block a test with nothing to read.
	msg := m.startShellSession("pods", "default", "web-1")()
	m.Update(msg)
	if m.mode != modeShell {
		t.Fatalf("expected shell mode, got %v", m.mode)
	}
}

func newShellModel(t *testing.T) (*Model, *fakeShell) {
	t.Helper()
	sh := newFakeShell()
	m := newTestModel(t, shellSource{mock.New(""), sh})
	dismissOnboarding(m)
	return m, sh
}

func TestShellRendersInsideTheMainPanel(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)

	// Feed the emulator some output and let the model consume it.
	m.Update(shellOutMsg{gen: m.shellGen, data: []byte("hello from the pod"), ok: true})

	view := stripANSI(m.viewMain(70, 16).String())
	if !strings.Contains(view, "hello from the pod") {
		t.Errorf("shell output not rendered in the panel:\n%s", view)
	}
	if !strings.Contains(view, "shell") {
		t.Error("the panel should be titled as a shell")
	}
	if !strings.Contains(view, detachKey) {
		t.Error("the panel should say how to detach")
	}

	// The rest of the UI is still there — that is the whole point of not
	// handing the terminal over.
	full := stripANSI(m.View())
	if !strings.Contains(full, "Resources") {
		t.Error("the resource pane should remain visible during a shell")
	}
}

func TestShellForwardsKeystrokes(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)

	for _, r := range "ls -la" {
		m.handleKey(key(string(r)))
	}
	m.handleKey(tea.KeyMsg{Type: tea.KeyEnter})

	if got := sh.sent(); got != "ls -la\r" {
		t.Errorf("sent %q, want %q", got, "ls -la\\r")
	}
}

func TestShellKeysAreNotAppShortcuts(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)

	// "q" would normally quit and "/" would open the prompt; inside a shell
	// they belong to the program running in the pod.
	m.handleKey(key("q"))
	m.handleKey(key("/"))
	if m.mode != modeShell {
		t.Error("app shortcuts must not fire while a shell has the keyboard")
	}
	if got := sh.sent(); got != "q/" {
		t.Errorf("sent %q, want the keys forwarded verbatim", got)
	}
}

func TestDetachKeyClosesTheSession(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)

	m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
	if m.mode != modeTable {
		t.Errorf("%s should return to the table, mode = %v", detachKey, m.mode)
	}
	if m.shellSess != nil {
		t.Error("detaching should drop the session")
	}
	if !sh.isClosed() {
		t.Error("detaching should close the remote session, not leak it")
	}
}

// ctrl+c is the single most common thing you press in a shell — interrupting
// whatever is running in the pod. It must not quit k10s.
func TestCtrlCGoesToThePodNotTheApp(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)

	if cmd := m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlC}); cmd != nil {
		t.Error("ctrl+c inside a shell must not quit k10s")
	}
	if m.mode != modeShell {
		t.Error("ctrl+c should leave the shell open")
	}
	if got := sh.sent(); got != "\x03" {
		t.Errorf("sent %q, want the interrupt byte forwarded to the pod", got)
	}
}

func TestShellEndsWhenTheStreamCloses(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)

	m.Update(shellOutMsg{gen: m.shellGen, ok: false})
	if m.mode != modeTable {
		t.Error("a finished shell should return to the table")
	}
	if !strings.Contains(m.toast, "ended") {
		t.Errorf("toast = %q, want it to say the session ended", m.toast)
	}
	_ = sh
}

func TestStaleShellOutputIsIgnored(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)
	stale := m.shellGen

	m.closeShell("")
	// Output from the session we just left must not resurrect the view.
	m.Update(shellOutMsg{gen: stale, data: []byte("late"), ok: true})
	if m.mode == modeShell {
		t.Error("stale output should not reopen the shell")
	}
}

func TestShellSizedToThePanel(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)

	wantCols, wantRows := m.shellSize()
	sh.mu.Lock()
	gotCols, gotRows := sh.cols, sh.rows
	sh.mu.Unlock()
	if gotCols != wantCols || gotRows != wantRows {
		t.Errorf("session sized %dx%d, want the panel's %dx%d", gotCols, gotRows, wantCols, wantRows)
	}
}

// The table is hidden behind the shell, so the wheel over the pane must not
// move its selection: detaching would land on a different row.
func TestWheelOverTheShellLeavesTheTableAlone(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)
	kind := m.curKind().Key
	rowBefore, memBefore := m.rowIdx, m.rowMem[kind]

	l := m.layout()
	m.handleMouse(wheel(l.leftW+5, l.midY+4, false))
	m.handleMouse(wheel(l.leftW+5, l.midY+4, false))

	if m.rowIdx != rowBefore || m.rowMem[kind] != memBefore {
		t.Errorf("wheel over the shell moved the table: row %d -> %d", rowBefore, m.rowIdx)
	}
	if m.mode != modeShell {
		t.Errorf("mode = %v, want the shell to stay open", m.mode)
	}
}

func TestNoShellFallsBackToAToast(t *testing.T) {
	m := newTestModel(t, mock.New("")) // demo backend has no shell
	dismissOnboarding(m)

	drainCmd(m, m.startShellSession("pods", "default", "web-1"))
	if m.mode == modeShell {
		t.Error("no shell should not open a shell panel")
	}
	if strings.HasPrefix(m.toast, "✗") {
		t.Errorf("toast = %q — a backend without a shell is not an error", m.toast)
	}
}

func TestKeyBytesMapsControlCodes(t *testing.T) {
	cases := []struct {
		msg  tea.KeyMsg
		want string
	}{
		{tea.KeyMsg{Type: tea.KeyCtrlC}, "\x03"},
		{tea.KeyMsg{Type: tea.KeyCtrlD}, "\x04"},
		{tea.KeyMsg{Type: tea.KeyEnter}, "\r"},
		{tea.KeyMsg{Type: tea.KeyTab}, "\t"},
		{tea.KeyMsg{Type: tea.KeyBackspace}, "\x7f"},
		{tea.KeyMsg{Type: tea.KeyUp}, "\x1b[A"},
	}
	for _, c := range cases {
		if got := string(keyBytes(c.msg)); got != c.want {
			t.Errorf("keyBytes(%v) = %q, want %q", c.msg.Type, got, c.want)
		}
	}
}

func feedShellLines(m *Model, start, count int) {
	var b strings.Builder
	for i := start; i < start+count; i++ {
		fmt.Fprintf(&b, "line-%04d\r\n", i)
	}
	m.Update(shellOutMsg{gen: m.shellGen, data: []byte(b.String()), ok: true})
}

func TestShellScrollbackWithWheelAndSnapToLive(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)

	_, rows := m.shellSize()
	total := rows + 50
	feedShellLines(m, 1, total)

	l := m.layout()
	// Live view shows the tail, not line-0001.
	liveView := stripANSI(m.viewMain(l.mainW, l.midH).String())
	if strings.Contains(liveView, "line-0001") {
		t.Fatalf("expected line-0001 to have scrolled off the live view:\n%s", liveView)
	}

	// Wheel up enough ticks (2 lines per tick) to reach the oldest line.
	for i := 0; i < 40; i++ {
		m.handleMouse(wheel(l.leftW+5, l.midY+4, true))
	}

	scrolled := stripANSI(m.viewMain(l.mainW, l.midH).String())
	if !strings.Contains(scrolled, "line-0001") {
		t.Errorf("expected line-0001 visible after wheeling up:\n%s", scrolled)
	}
	if !strings.Contains(scrolled, "lines back") || !strings.Contains(scrolled, "any key returns") {
		t.Errorf("expected scrolled status line indicator:\n%s", scrolled)
	}

	// New output arriving while scrolled must keep the current scrolled view.
	feedShellLines(m, total+1, 5)
	stillScrolled := stripANSI(m.viewMain(l.mainW, l.midH).String())
	if !strings.Contains(stillScrolled, "line-0001") {
		t.Errorf("new output while scrolled shifted the viewport away from line-0001:\n%s", stillScrolled)
	}

	// Any forwarded keystroke snaps back to live and restores the normal status line.
	m.handleKey(key("a"))
	if got := sh.sent(); got != "a" {
		t.Errorf("sent %q, want %q", got, "a")
	}
	backLive := stripANSI(m.viewMain(l.mainW, l.midH).String())
	if strings.Contains(backLive, "line-0001") {
		t.Errorf("forwarded key should have snapped back to live:\n%s", backLive)
	}
	if !strings.Contains(backLive, "keys go to the pod") {
		t.Errorf("expected normal status line after snapping to live:\n%s", backLive)
	}
}

func TestShellScrollKeysDoNotForwardToPod(t *testing.T) {
	m, sh := newShellModel(t)
	openShell(t, m, sh)

	_, rows := m.shellSize()
	feedShellLines(m, 1, rows+20)
	l := m.layout()

	m.handleKey(tea.KeyMsg{Type: tea.KeyShiftUp})
	v1 := stripANSI(m.viewMain(l.mainW, l.midH).String())
	if !strings.Contains(v1, "1 line back") {
		t.Errorf("shift+up should scroll 1 line back:\n%s", v1)
	}

	m.handleKey(tea.KeyMsg{Type: tea.KeyShiftDown})
	vLive := stripANSI(m.viewMain(l.mainW, l.midH).String())
	if !strings.Contains(vLive, "keys go to the pod") {
		t.Errorf("shift+down should return to live:\n%s", vLive)
	}

	m.handleKey(tea.KeyMsg{Type: tea.KeyShiftHome})
	vTop := stripANSI(m.viewMain(l.mainW, l.midH).String())
	if !strings.Contains(vTop, "line-0001") {
		t.Errorf("shift+home should jump to the top of scrollback:\n%s", vTop)
	}

	m.handleKey(tea.KeyMsg{Type: tea.KeyShiftEnd})
	vEnd := stripANSI(m.viewMain(l.mainW, l.midH).String())
	if !strings.Contains(vEnd, "keys go to the pod") {
		t.Errorf("shift+end should jump back to live:\n%s", vEnd)
	}

	if got := sh.sent(); got != "" {
		t.Errorf("scroll keys must not be forwarded to the pod, sent %q", got)
	}
}

func TestShellWheelForwardsToAltScreenAndMousePrograms(t *testing.T) {
	t.Run("alt screen with SGR mouse", func(t *testing.T) {
		m, sh := newShellModel(t)
		openShell(t, m, sh)
		m.Update(shellOutMsg{gen: m.shellGen, data: []byte("\x1b[?1049h\x1b[?1000h\x1b[?1006h"), ok: true})

		l := m.layout()
		m.handleMouse(wheel(l.leftW+5, l.midY+4, true))
		m.handleMouse(wheel(l.leftW+5, l.midY+4, false))

		want := "\x1b[<64;5;4M\x1b[<65;5;4M"
		if got := sh.sent(); got != want {
			t.Errorf("sent %q, want %q", got, want)
		}
	})

	t.Run("alt screen with X10 mouse", func(t *testing.T) {
		m, sh := newShellModel(t)
		openShell(t, m, sh)
		m.Update(shellOutMsg{gen: m.shellGen, data: []byte("\x1b[?1049h\x1b[?1000h"), ok: true})

		l := m.layout()
		m.handleMouse(wheel(l.leftW+5, l.midY+4, true))

		want := string([]byte{0x1b, '[', 'M', 32 + 64, 32 + 5, 32 + 4})
		if got := sh.sent(); got != want {
			t.Errorf("sent %q, want %q", got, want)
		}
	})

	t.Run("alt screen without mouse mode uses arrow keys", func(t *testing.T) {
		m, sh := newShellModel(t)
		openShell(t, m, sh)
		m.Update(shellOutMsg{gen: m.shellGen, data: []byte("\x1b[?1049h"), ok: true})

		l := m.layout()
		m.handleMouse(wheel(l.leftW+5, l.midY+4, true))
		m.handleMouse(wheel(l.leftW+5, l.midY+4, false))

		want := "\x1b[A\x1b[A\x1b[A\x1b[B\x1b[B\x1b[B"
		if got := sh.sent(); got != want {
			t.Errorf("sent %q, want %q", got, want)
		}
	})

	t.Run("alt screen with app cursor mode uses SS3 arrows", func(t *testing.T) {
		m, sh := newShellModel(t)
		openShell(t, m, sh)
		m.Update(shellOutMsg{gen: m.shellGen, data: []byte("\x1b[?1049h\x1b[?1h"), ok: true})

		l := m.layout()
		m.handleMouse(wheel(l.leftW+5, l.midY+4, true))
		m.handleMouse(wheel(l.leftW+5, l.midY+4, false))

		want := "\x1bOA\x1bOA\x1bOA\x1bOB\x1bOB\x1bOB"
		if got := sh.sent(); got != want {
			t.Errorf("sent %q, want %q", got, want)
		}
	})

	t.Run("normal screen with mouse mode forwards report instead of scrolling", func(t *testing.T) {
		m, sh := newShellModel(t)
		openShell(t, m, sh)
		_, rows := m.shellSize()
		feedShellLines(m, 1, rows+20)
		m.Update(shellOutMsg{gen: m.shellGen, data: []byte("\x1b[?1000h\x1b[?1006h"), ok: true})

		l := m.layout()
		m.handleMouse(wheel(l.leftW+5, l.midY+4, true))

		want := "\x1b[<64;5;4M"
		if got := sh.sent(); got != want {
			t.Errorf("sent %q, want %q", got, want)
		}
		v := stripANSI(m.viewMain(l.mainW, l.midH).String())
		if !strings.Contains(v, "keys go to the pod") {
			t.Errorf("wheel should forward to mouse program rather than scroll locally:\n%s", v)
		}
	})
}

func TestShellDetachAndEndWorkWhenScrolled(t *testing.T) {
	t.Run("ctrl+] detaches while scrolled", func(t *testing.T) {
		m, sh := newShellModel(t)
		openShell(t, m, sh)
		_, rows := m.shellSize()
		feedShellLines(m, 1, rows+20)
		m.handleKey(tea.KeyMsg{Type: tea.KeyShiftHome})

		m.handleKey(tea.KeyMsg{Type: tea.KeyCtrlCloseBracket})
		if m.mode != modeTable || !sh.isClosed() {
			t.Fatalf("ctrl+] from scrolled position failed: mode=%v closed=%v", m.mode, sh.isClosed())
		}
	})

	t.Run("detach button works while scrolled", func(t *testing.T) {
		m, sh := newShellModel(t)
		openShell(t, m, sh)
		_, rows := m.shellSize()
		feedShellLines(m, 1, rows+20)
		m.handleKey(tea.KeyMsg{Type: tea.KeyShiftHome})
		_ = m.View() // register bubblezone bounds for [ detach ]

		if !clickZone(m, "close") {
			t.Fatal("[ detach ] zone not found")
		}
		if m.mode != modeTable || !sh.isClosed() {
			t.Fatalf("[ detach ] from scrolled position failed: mode=%v closed=%v", m.mode, sh.isClosed())
		}
	})

	t.Run("session ending on its own works while scrolled", func(t *testing.T) {
		m, sh := newShellModel(t)
		openShell(t, m, sh)
		_, rows := m.shellSize()
		feedShellLines(m, 1, rows+20)
		m.handleKey(tea.KeyMsg{Type: tea.KeyShiftHome})

		m.Update(shellOutMsg{gen: m.shellGen, ok: false})
		if m.mode != modeTable {
			t.Fatalf("session end from scrolled position failed: mode=%v", m.mode)
		}
		_ = sh
	})
}
