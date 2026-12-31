package ui

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	"github.com/aymanbagabas/go-osc52/v2"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// selPane identifies which panel owns the active mouse selection.
type selPane int

const (
	selPaneNone selPane = iota
	selPaneMain
	selPaneList
	selPaneActions
	selPanePrompt
)

// selRect holds inclusive screen coordinates strictly inside a panel's border.
type selRect struct {
	x0, y0, x1, y1 int
}

func (r selRect) contains(x, y int) bool {
	return x >= r.x0 && x <= r.x1 && y >= r.y0 && y <= r.y1
}

// textSelection tracks an in-app drag selection confined to a single panel.
type textSelection struct {
	pane             selPane
	rect             selRect
	anchorX, anchorY int
	endX, endY       int
	dragging         bool
	active           bool
}

// normalized returns the selection endpoints clamped to rect and ordered so
// (sx, sy) precedes (ex, ey).
func (s textSelection) normalized() (sx, sy, ex, ey int) {
	ax := clamp(s.anchorX, s.rect.x0, s.rect.x1)
	ay := clamp(s.anchorY, s.rect.y0, s.rect.y1)
	bx := clamp(s.endX, s.rect.x0, s.rect.x1)
	by := clamp(s.endY, s.rect.y0, s.rect.y1)

	if ay > by || (ay == by && ax > bx) {
		return bx, by, ax, ay
	}
	return ax, ay, bx, by
}

// rowRange returns the inclusive column range [c0, c1] selected on screen row y,
// strictly clamped within the panel's inner rectangle.
func (s textSelection) rowRange(y int) (c0, c1 int, ok bool) {
	if !s.active {
		return 0, 0, false
	}
	sx, sy, ex, ey := s.normalized()
	if y < sy || y > ey {
		return 0, 0, false
	}
	c0, c1 = s.rect.x0, s.rect.x1
	if y == sy {
		c0 = sx
	}
	if y == ey {
		c1 = ex
	}
	if c0 > c1 {
		return 0, 0, false
	}
	return c0, c1, true
}

// selRectFor computes the selectable interior rectangle of pane for the current
// layout and view mode, excluding panel borders and viewer chrome.
func (m *Model) selRectFor(pane selPane) (selRect, bool) {
	l := m.layout()
	switch pane {
	case selPaneMain:
		if l.mainW < 3 || l.midH < 3 {
			return selRect{}, false
		}
		r := selRect{
			x0: l.leftW + 1,
			x1: l.leftW + l.mainW - 2,
			y0: l.midY + 1,
			y1: l.midY + l.midH - 2,
		}
		if !m.connecting && !m.busy {
			switch m.mode {
			case modeShell:
				if m.shellTerm != nil && r.y1 > r.y0 {
					r.y1--
				}
			case modeLogs:
				if r.y1 > r.y0 {
					r.y1-- // the status line
				}
				if m.logSearching() && r.y1 > r.y0 {
					r.y1-- // the find box
				}
				gutter := m.logGutterWidth() + 2
				if r.x0+gutter <= r.x1 {
					r.x0 += gutter
				}
			case modeText:
				if len(m.textLines) > l.midH-2 && r.y1 > r.y0 {
					r.y1--
				}
				if r.x0+1 <= r.x1 {
					r.x0++
				}
			}
		}
		return r, true

	case selPaneList:
		if m.zoomed || l.leftW < 3 || l.midH < 3 {
			return selRect{}, false
		}
		return selRect{
			x0: 1,
			x1: l.leftW - 2,
			y0: l.midY + 1,
			y1: l.midY + l.midH - 2,
		}, true

	case selPaneActions:
		if m.zoomed || l.rightW < 3 || l.midH < 3 {
			return selRect{}, false
		}
		return selRect{
			x0: l.leftW + l.mainW + 1,
			x1: m.w - 2,
			y0: l.midY + 1,
			y1: l.midY + l.midH - 2,
		}, true

	case selPanePrompt:
		if l.promptH < 3 || m.w < 3 {
			return selRect{}, false
		}
		return selRect{
			x0: 1,
			x1: m.w - 2,
			y0: l.promptY + 1,
			y1: l.promptY + l.promptH - 2,
		}, true
	}
	return selRect{}, false
}

// selPaneAt reports which panel's interior contains screen coordinates (x, y)
// and returns its selectable rectangle.
func (m *Model) selPaneAt(x, y int) (selPane, selRect, bool) {
	l := m.layout()
	if l.mainW >= 3 && l.midH >= 3 {
		box := selRect{
			x0: l.leftW + 1,
			x1: l.leftW + l.mainW - 2,
			y0: l.midY + 1,
			y1: l.midY + l.midH - 2,
		}
		if box.contains(x, y) {
			rect, ok := m.selRectFor(selPaneMain)
			if !ok || y > rect.y1 {
				return selPaneNone, selRect{}, false
			}
			return selPaneMain, rect, true
		}
	}
	for _, pane := range []selPane{selPaneList, selPaneActions, selPanePrompt} {
		if rect, ok := m.selRectFor(pane); ok && rect.contains(x, y) {
			return pane, rect, true
		}
	}
	return selPaneNone, selRect{}, false
}

func (m *Model) beginTextSel(pane selPane, rect selRect, x, y int) {
	ax := clamp(x, rect.x0, rect.x1)
	ay := clamp(y, rect.y0, rect.y1)
	m.textSel = textSelection{
		pane:     pane,
		rect:     rect,
		anchorX:  ax,
		anchorY:  ay,
		endX:     ax,
		endY:     ay,
		dragging: true,
		active:   false,
	}
}

func (m *Model) updateTextSel(x, y int) {
	if !m.textSel.dragging {
		return
	}
	m.textSel.endX = clamp(x, m.textSel.rect.x0, m.textSel.rect.x1)
	m.textSel.endY = clamp(y, m.textSel.rect.y0, m.textSel.rect.y1)
	if m.textSel.endX != m.textSel.anchorX || m.textSel.endY != m.textSel.anchorY {
		m.textSel.active = true
		m.lastClickAt = time.Time{}
	}
}

func (m *Model) finishTextSel(x, y int) tea.Cmd {
	if !m.textSel.dragging {
		return nil
	}
	m.updateTextSel(x, y)
	m.textSel.dragging = false
	if !m.textSel.active || (m.textSel.anchorX == m.textSel.endX && m.textSel.anchorY == m.textSel.endY) {
		m.clearTextSel()
		return nil
	}
	text := m.selectedText()
	if text == "" {
		m.clearTextSel()
		return nil
	}
	m.copySelection(text)
	return nil
}

func (m *Model) clearTextSel() {
	m.textSel = textSelection{}
}

// highlightLine overlays selStyle across inclusive visual columns [c0, c1] of
// an ANSI-styled line while preserving surrounding styles and line width.
func highlightLine(line string, c0, c1 int, selStyle lipgloss.Style) string {
	mid := ansi.Strip(ansi.Cut(line, c0, c1+1))
	if mid == "" {
		return line
	}
	left := ansi.Truncate(line, c0, "")
	right := ansi.TruncateLeft(line, c1+1, "")
	return left + "\x1b[0m" + selStyle.Render(mid) + right
}

func (m *Model) applySelectionHighlight(scanned string) string {
	if !m.textSel.active {
		return scanned
	}
	th := m.th()
	selStyle := lipgloss.NewStyle().Background(th.Fg).Foreground(th.Bg)
	lines := strings.Split(scanned, "\n")
	for y := range lines {
		if c0, c1, ok := m.textSel.rowRange(y); ok {
			lines[y] = highlightLine(lines[y], c0, c1, selStyle)
		}
	}
	return strings.Join(lines, "\n")
}

// selectedText extracts the plain text covered by the active selection from the
// most recently rendered frame.
func (m *Model) selectedText() string {
	if !m.textSel.active {
		return ""
	}
	frame := m.lastFrame
	if frame == "" {
		frame = m.renderScannedFrame()
	}
	lines := strings.Split(frame, "\n")
	_, sy, _, ey := m.textSel.normalized()
	var picked []string
	for y := sy; y <= ey && y < len(lines); y++ {
		c0, c1, ok := m.textSel.rowRange(y)
		if !ok {
			continue
		}
		seg := ansi.Strip(ansi.Cut(lines[y], c0, c1+1))
		picked = append(picked, strings.TrimRight(seg, " "))
	}
	out := strings.Join(picked, "\n")
	if strings.TrimSpace(out) == "" {
		return ""
	}
	return out
}

func useOSC52() bool {
	if runtime.GOOS != "windows" {
		return true
	}
	return os.Getenv("WT_SESSION") != "" || os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != ""
}

func copyToClipboard(text string, termOut io.Writer) error {
	nativeErr := clipboard.WriteAll(text)
	var oscErr error
	oscAttempted := false
	if useOSC52() && termOut != nil {
		oscAttempted = true
		seq := osc52.New(text)
		if os.Getenv("TMUX") != "" {
			seq = seq.Tmux()
		} else if os.Getenv("STY") != "" {
			seq = seq.Screen()
		}
		_, oscErr = seq.WriteTo(termOut)
	}
	if nativeErr == nil || (oscAttempted && oscErr == nil) {
		return nil
	}
	if nativeErr != nil {
		return nativeErr
	}
	return oscErr
}

func (m *Model) copySelection(text string) {
	var err error
	if m.copyFn != nil {
		err = m.copyFn(text)
	} else {
		err = copyToClipboard(text, m.termStderr)
	}
	if err != nil {
		m.toast = "✗ copy failed: " + err.Error()
		return
	}
	if strings.Contains(text, "\n") {
		nLines := strings.Count(text, "\n") + 1
		nChars := len([]rune(text))
		m.toast = fmt.Sprintf("copied %d lines (%d chars)", nLines, nChars)
		return
	}
	preview := strings.TrimSpace(text)
	rs := []rune(preview)
	if len(rs) > 40 {
		preview = string(rs[:39]) + "…"
	}
	m.toast = fmt.Sprintf("copied %q", preview)
}
