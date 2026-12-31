package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p10node/k10s/internal/domain"
	"github.com/p10node/k10s/internal/mock"
)

// A log or a describe opens when the cluster answers, and by then you may be
// typing somewhere else. The rest of the word belongs there. In the main pane
// it would run as action keys: the r in "error" is Rollout Restart, and the
// enter after the word confirms it.

// onDeployments returns a model with the Deployments table in the main pane.
func onDeployments(t *testing.T, src domain.Source) *Model {
	t.Helper()
	m := newTestModel(t, src)
	dismissOnboarding(m)
	m.gotoKind("deployments", "")
	t.Cleanup(m.backToTable) // ends a log that is still streaming
	return m
}

func typeWord(m *Model, word string) {
	for _, r := range word {
		m.handleKey(key(string(r)))
	}
}

func TestTypingGoesOnWhenAViewOpens(t *testing.T) {
	views := []struct {
		name, key string
		mode      mainMode
	}{
		{"logs", "l", modeLogs},
		{"describe", "d", modeText},
	}
	boxes := []struct {
		name, key   string
		focus       focusPane
		first, rest string
		text        func(*Model) string
	}{
		{"command box", ":", focusPrompt, "er", "ror", func(m *Model) string { return strings.TrimPrefix(m.input.Value(), ":") }},
		{"resource list", "shift+tab", focusList, "de", "ploy", func(m *Model) string { return m.search }},
		{"table search", "f", focusMainSearch, "er", "ror", func(m *Model) string { return m.rowSearch }},
	}
	for _, v := range views {
		for _, b := range boxes {
			t.Run(v.name+" and the "+b.name, func(t *testing.T) {
				m := onDeployments(t, mock.New(""))
				view := m.handleKey(key(v.key))
				m.handleKey(key(b.key))
				typeWord(m, b.first)
				_, next := m.Update(view()) // the answer arrives in the middle of the word
				typeWord(m, b.rest)

				if m.confirm != nil {
					t.Fatalf("typing %q opened the %q dialog", b.first+b.rest, m.confirm.title)
				}
				if got := b.text(m); got != b.first+b.rest || m.focus != b.focus {
					t.Fatalf("typed %q: the box holds %q, focus = %v, want %v", b.first+b.rest, got, m.focus, b.focus)
				}
				if b.focus == focusMainSearch {
					// The view would replace the table and its box, so it
					// waits until you leave the box.
					if m.mode != modeTable {
						t.Fatalf("mode = %v while typing in the table's search box, want the table", m.mode)
					}
					m.handleKey(key("enter"))
					m.Update(next())
					if m.focus != focusMain || m.confirm != nil {
						t.Fatalf("after enter: focus = %v, dialog open = %v", m.focus, m.confirm != nil)
					}
				}
				if m.mode != v.mode {
					t.Fatalf("mode = %v, want the view that was asked for (%v)", m.mode, v.mode)
				}
			})
		}
	}
}

// A kind without logs opens its describe instead. That is a second request,
// but it answers the same key, so it leaves the keyboard alone as well.
func TestTypingGoesOnWhenADescribeOpensForALog(t *testing.T) {
	m := onDeployments(t, mock.New(""))
	m.handleKey(key("l"))
	m.handleKey(key(":"))
	typeWord(m, "er")
	_, describe := m.Update(logStartMsg{
		session: m.connGen, view: m.viewGen,
		kind: "deployments", ns: m.curNamespace(), name: m.curName(), err: domain.ErrNoLogs,
	})
	m.Update(describe())
	typeWord(m, "ror")
	if got := m.input.Value(); got != ":error" || m.focus != focusPrompt || m.mode != modeText {
		t.Fatalf("the command box holds %q, focus = %v, mode = %v, want %q typed on with the describe open", got, m.focus, m.mode, ":error")
	}
}

// A click is enough to move on: the command box has the keyboard before the
// first letter is typed there.
func TestAViewLeavesTheKeyboardWhereYouClicked(t *testing.T) {
	m := onDeployments(t, mock.New(""))
	view := m.handleKey(key("l"))
	if !clickZone(m, "prompt") {
		t.Fatal("no command box to click")
	}
	m.Update(view())
	if m.mode != modeLogs || m.focus != focusPrompt {
		t.Fatalf("mode = %v, focus = %v, want the logs open and the command box still focused", m.mode, m.focus)
	}
}

// With no key or click in between, a view takes the keyboard from wherever it
// was, so the arrows scroll the log and not the resource list.
func TestAViewTakesTheKeyboardWhenYouWaitForIt(t *testing.T) {
	for _, from := range []string{"shift+tab", "f"} { // the resource list, the table's search box
		t.Run(from, func(t *testing.T) {
			m := onDeployments(t, mock.New(""))
			m.handleKey(key(from))
			if m.focus == focusMain || !renderSettled(m) {
				t.Fatal("the main pane should not have the keyboard yet")
			}
			z := waitZone("act:" + domain.ALogs)
			if z == nil {
				t.Fatal("no Logs action to click")
			}
			click := m.handleMouse(clickAt(z.StartX, z.StartY))
			if click == nil {
				t.Fatal("clicking Logs did nothing")
			}
			clicked, ok := click().(tea.BatchMsg)
			if !ok {
				t.Fatal("clicking Logs should light the action and start the logs")
			}
			for _, cmd := range clicked {
				m.Update(cmd())
			}
			if m.mode != modeLogs || m.focus != focusMain {
				t.Fatalf("mode = %v, focus = %v, want the logs with the keyboard", m.mode, m.focus)
			}
		})
	}
}

// A log that waits for the search box says so once, and leaves later messages
// alone. It also holds a stream, which going somewhere else has to close.
func TestALogThatWaitsIsClosedWhenYouMoveOn(t *testing.T) {
	session := &uiPinnedLogs{ch: make(chan string)}
	m := onDeployments(t, &uiLogOpener{Source: mock.New(""), session: session})
	view := m.handleKey(key("l"))
	m.handleKey(key("f"))
	_, next := m.Update(view())
	if session.closed || m.mode != modeTable {
		t.Fatalf("stream closed = %v, mode = %v, want the log to wait with its stream open", session.closed, m.mode)
	}
	if !strings.Contains(m.toast, "ready") {
		t.Errorf("status = %q, want it to say the log is ready", m.toast)
	}
	m.toast = "✗ delete failed"
	_, next = m.Update(next())
	if m.toast != "✗ delete failed" {
		t.Errorf("the waiting log replaced the message with %q", m.toast)
	}
	m.gotoKind("pods", "")
	m.Update(next())
	if !session.closed || m.mode != modeTable {
		t.Fatalf("stream closed = %v, mode = %v, want it closed and the table on screen", session.closed, m.mode)
	}
}
