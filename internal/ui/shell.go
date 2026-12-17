package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/p10node/k10s/internal/theme"
	"github.com/p10node/k10s/internal/vt"
)

// An interactive shell rendered inside the main panel.
//
// The alternative — handing the whole terminal over with tea.Exec — means
// the rest of k10s disappears while you are in a pod. Keeping the shell in
// its pane means the resource list, the header and the status bar stay
// visible, at the cost of running a small terminal emulator (vt10x) over
// the exec stream.
//
// detachKey is how you get out. ctrl+] is the long-standing telnet/docker
// convention and, unlike esc or ctrl+c, is not something a shell or the
// program running in it wants for itself.
const detachKey = "ctrl+]"

// shellOutMsg carries a chunk of terminal output; shellEndMsg says the
// session finished on its own (the shell exited, the pod died).
type shellOutMsg struct {
	gen  int
	data []byte
	ok   bool
}

// startShellSession opens an in-panel shell, sized to the pane it will be
// drawn in.
func (m *Model) startShellSession(kind, ns, name string) tea.Cmd {
	m.backToTable()
	session, view, release := m.connGen, m.viewGen, m.leaseSource()
	cols, rows := m.shellSize()
	src := m.src
	m.startBusy("shell " + name)

	return func() tea.Msg {
		sess, err := src.ShellSession(kind, ns, name, cols, rows)
		if err != nil || sess == nil {
			if sess != nil {
				_ = sess.Close()
			}
			release()
			sess = nil
		} else {
			owned := sess
			sess = &leasedShell{ShellSession: owned, stop: leasedStop(func() { _ = owned.Close() }, release)}
		}
		return shellStartMsg{session: session, view: view, kind: kind, ns: ns, name: name, sess: sess, cols: cols, rows: rows, err: err}
	}
}

// shellSize is the emulator geometry for the current layout — the main
// panel's interior, minus the status row the viewer adds.
func (m *Model) shellSize() (cols, rows int) {
	l := m.layout()
	cols = maxi(20, l.mainW-2)
	rows = maxi(5, l.midH-3)
	return cols, rows
}

func waitShellOut(gen int, ch <-chan []byte) tea.Cmd {
	return func() tea.Msg {
		b, ok := <-ch
		return shellOutMsg{gen: gen, data: b, ok: ok}
	}
}

// handleShellKey forwards a keystroke to the running shell. Everything goes
// through except the detach key and the local scrollback keys — inside a
// shell, the shell owns the keyboard.
func (m *Model) handleShellKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case detachKey:
		m.closeShell("detached — the session was ended")
		return nil
	case "shift+up":
		m.scrollShellBy(1)
		return nil
	case "shift+down":
		m.scrollShellBy(-1)
		return nil
	case "shift+home":
		if m.shellTerm != nil && m.shellTerm.Mode()&vt.ModeAltScreen == 0 {
			m.shellScroll = m.shellTerm.HistoryLen()
		}
		return nil
	case "shift+end":
		m.shellScroll = 0
		return nil
	}
	if m.shellSess == nil {
		return nil
	}
	if b := keyBytes(msg); len(b) > 0 {
		m.shellScroll = 0
		if _, err := m.shellSess.Write(b); err != nil {
			m.closeShell("shell input: " + err.Error())
		}
	}
	return nil
}

// scrollShellBy moves the local scrollback offset by lines (positive = older,
// negative = newer toward live). No-op on the alternate screen.
func (m *Model) scrollShellBy(lines int) {
	m.clearTextSel()
	if m.shellTerm == nil || m.shellTerm.Mode()&vt.ModeAltScreen != 0 {
		return
	}
	m.shellScroll = clamp(m.shellScroll+lines, 0, m.shellTerm.HistoryLen())
}

// scrollShellAt handles a mouse wheel tick over the shell pane. Programs that
// enabled mouse reporting receive SGR/X10 wheel events with pane-relative
// coordinates; alternate-screen programs without mouse mode receive three
// arrow keys (xterm alternate-scroll); otherwise the local scrollback moves.
func (m *Model) scrollShellAt(x, y, delta int) {
	if m.shellTerm == nil || delta == 0 {
		return
	}
	mode := m.shellTerm.Mode()
	alt := mode&vt.ModeAltScreen != 0
	mouse := mode&vt.ModeMouseMask != 0

	if mouse {
		if m.shellSess == nil {
			return
		}
		l := m.layout()
		cols, rows := m.shellTerm.Size()
		col := clamp(x-l.leftW, 1, cols)
		row := clamp(y-l.midY, 1, rows)
		btn := 64
		if delta > 0 {
			btn = 65
		}
		var b []byte
		if mode&vt.ModeMouseSgr != 0 {
			b = []byte(fmt.Sprintf("\x1b[<%d;%d;%dM", btn, col, row))
		} else {
			cx := min(col, 223)
			cy := min(row, 223)
			b = []byte{0x1b, '[', 'M', byte(32 + btn), byte(32 + cx), byte(32 + cy)}
		}
		if _, err := m.shellSess.Write(b); err != nil {
			m.closeShell("shell input: " + err.Error())
		}
		return
	}

	if alt {
		if m.shellSess == nil {
			return
		}
		var seq string
		switch {
		case delta < 0 && mode&vt.ModeAppCursor != 0:
			seq = "\x1bOA"
		case delta < 0:
			seq = "\x1b[A"
		case mode&vt.ModeAppCursor != 0:
			seq = "\x1bOB"
		default:
			seq = "\x1b[B"
		}
		if _, err := m.shellSess.Write([]byte(seq + seq + seq)); err != nil {
			m.closeShell("shell input: " + err.Error())
		}
		return
	}

	m.scrollShellBy(-delta)
}

// keyBytes turns a bubbletea key event into the bytes a terminal would have
// sent. bubbletea has already decoded them, so this maps back.
func keyBytes(msg tea.KeyMsg) []byte {
	switch msg.Type {
	case tea.KeyRunes:
		s := string(msg.Runes)
		if msg.Alt {
			return append([]byte{0x1b}, s...)
		}
		return []byte(s)
	case tea.KeySpace:
		return []byte(" ")
	case tea.KeyEnter:
		return []byte("\r")
	case tea.KeyTab:
		return []byte("\t")
	case tea.KeyBackspace:
		return []byte{0x7f}
	case tea.KeyDelete:
		return []byte("\x1b[3~")
	case tea.KeyEsc:
		return []byte{0x1b}
	case tea.KeyUp:
		return []byte("\x1b[A")
	case tea.KeyDown:
		return []byte("\x1b[B")
	case tea.KeyRight:
		return []byte("\x1b[C")
	case tea.KeyLeft:
		return []byte("\x1b[D")
	case tea.KeyHome:
		return []byte("\x1b[H")
	case tea.KeyEnd:
		return []byte("\x1b[F")
	case tea.KeyPgUp:
		return []byte("\x1b[5~")
	case tea.KeyPgDown:
		return []byte("\x1b[6~")
	}
	// Ctrl combinations map to their control codes: ctrl+a is 0x01 and so
	// on, which is what the terminal driver would have produced.
	if s := msg.String(); strings.HasPrefix(s, "ctrl+") && len(s) == 6 {
		c := s[5]
		if c >= 'a' && c <= 'z' {
			return []byte{c - 'a' + 1}
		}
	}
	return nil
}

// closeShell tears down the session and returns to the table.
func (m *Model) closeShell(toast string) {
	m.clearTextSel()
	if m.shellSess != nil {
		if err := m.shellSess.Close(); err != nil {
			toast = "close shell: " + err.Error()
		}
		m.shellSess = nil
	}
	m.shellTerm = nil
	m.shellScroll = 0
	m.shellGen++
	m.mode = modeTable
	if toast != "" {
		m.toast = toast
	}
}

// ---- rendering -----------------------------------------------------------

// vtColor maps a terminal colour onto the active theme. Default fg/bg follow
// the theme so an idle shell doesn't punch a differently-coloured hole in
// the UI; the 16 ANSI colours map onto theme colours where there is an
// obvious counterpart, and 256-colour indices fall back to the theme's
// foreground rather than guessing.
func vtColor(th theme.Theme, c vt.Color, isBG bool) lipgloss.Color {
	switch c {
	case vt.DefaultBG:
		return th.Bg
	case vt.DefaultFG, vt.DefaultCursor:
		return th.Fg
	}
	switch c {
	case vt.Black:
		return th.Bg
	case vt.Red, vt.LightRed:
		return th.Err
	case vt.Green, vt.LightGreen:
		return th.Ok
	case vt.Yellow, vt.LightYellow:
		return th.Warn
	case vt.Blue, vt.LightBlue:
		return th.Accent
	case vt.Magenta, vt.LightMagenta:
		return th.Accent2
	case vt.Cyan, vt.LightCyan:
		return th.Accent2
	case vt.LightGrey, vt.DarkGrey:
		return th.Subtle
	case vt.White:
		return th.Fg
	}
	if isBG {
		return th.Bg
	}
	return th.Fg
}

// shellBody renders the emulator's screen (or scrolled-back history + screen)
// into panel lines.
func (m *Model) shellBody(inner, rows int) []string {
	th := m.th()
	if m.shellTerm == nil {
		return []string{lipgloss.NewStyle().Background(th.Bg).Foreground(th.Subtle).Render(" starting shell…")}
	}

	viewRows := maxi(1, rows-1)
	cols, trows := m.shellTerm.Size()
	cur := m.shellTerm.Cursor()
	alt := m.shellTerm.Mode()&vt.ModeAltScreen != 0
	histLen := 0
	scroll := 0
	if !alt {
		histLen = m.shellTerm.HistoryLen()
		scroll = clamp(m.shellScroll, 0, histLen)
	}
	showCur := scroll == 0 && m.shellTerm.CursorVisible()

	out := make([]string, 0, rows)
	for y := 0; y < trows && len(out) < viewRows; y++ {
		v := histLen - scroll + y
		var b strings.Builder
		for x := 0; x < cols && x < inner; x++ {
			var g vt.Glyph
			if v < histLen {
				g = m.shellTerm.HistoryCell(v, x)
			} else {
				g = m.shellTerm.Cell(x, v-histLen)
			}
			ch := g.Char
			if ch == 0 {
				ch = ' '
			}
			fg, bg := vtColor(th, g.FG, false), vtColor(th, g.BG, true)
			// Draw the cursor as a block so you can see where typing lands.
			if showCur && x == cur.X && y == cur.Y {
				fg, bg = th.Bg, th.Accent
			}
			b.WriteString(lipgloss.NewStyle().Background(bg).Foreground(fg).Render(string(ch)))
		}
		out = append(out, padBG(b.String(), inner, th.Bg))
	}
	for len(out) < viewRows {
		out = append(out, "")
	}

	out = append(out, m.shellStatusLine(inner))
	return out
}

func (m *Model) shellStatusLine(inner int) string {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}
	left := s(th.Ok).Bold(true).Render(" ● shell") +
		s(th.Subtle).Render("  keys go to the pod")
	if m.shellScroll > 0 && m.shellTerm != nil && m.shellTerm.Mode()&vt.ModeAltScreen == 0 {
		scroll := clamp(m.shellScroll, 0, m.shellTerm.HistoryLen())
		if scroll > 0 {
			unit := "lines"
			if scroll == 1 {
				unit = "line"
			}
			left = s(th.Warn).Bold(true).Render(fmt.Sprintf(" ↑ %d %s back", scroll, unit)) +
				s(th.Subtle).Render(" · any key returns")
		}
	}
	right := detachKey + " to detach"
	gap := inner - lipgloss.Width(left) - len(right) - 1
	if gap < 1 {
		gap = 1
	}
	return left + s(th.Bg).Render(spaces(gap)) + s(th.Warn).Render(right) + s(th.Bg).Render(" ")
}
