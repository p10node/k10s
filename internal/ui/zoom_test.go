package ui

import (
	"testing"

	"github.com/p10node/k10s/internal/config"
	"github.com/p10node/k10s/internal/mock"
)

// Zooming is a layout choice that should outlive the session, like folding
// a group: the next launch opens the way the last one was left.
func TestZoomPersists(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)

	m.setZoomed(true)
	if !m.zoomed {
		t.Fatal("setZoomed(true) did not zoom")
	}
	c, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if !c.Zoomed {
		t.Error("the saved config does not record the zoom")
	}

	restarted := New(mock.New(""))
	if !restarted.zoomed {
		t.Error("zoom was lost after a restart")
	}

	restarted.setZoomed(false)
	c, err = config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if c.Zoomed {
		t.Error("restoring the panes did not clear the saved zoom")
	}
}

// Zoomed, tab and shift+tab step over the off-screen resource list.
func TestTabWhileZoomedSkipsTheResourceList(t *testing.T) {
	for _, k := range []string{"tab", "shift+tab"} {
		t.Run(k, func(t *testing.T) {
			m := newTestModel(t, mock.New(""))
			dismissOnboarding(m)
			m.focus = focusMain
			m.setZoomed(true)

			for i, w := range []focusPane{focusPrompt, focusMain, focusPrompt} {
				m.handleKey(key(k))
				if m.focus != w {
					t.Fatalf("%s #%d while zoomed landed on %v, want %v", k, i+1, m.focus, w)
				}
			}
		})
	}
}

// Zooming from the resource list leaves the keyboard on the main pane, not on
// a list nobody can see.
func TestZoomFromTheResourceListFocusesTheMainPane(t *testing.T) {
	m := newTestModel(t, mock.New(""))
	dismissOnboarding(m)
	m.focus = focusList

	m.handleKey(key("ctrl+z"))
	if !m.zoomed || m.focus != focusMain {
		t.Errorf("after ctrl+z in the list: zoomed %v, focus %v; want zoomed on focusMain", m.zoomed, m.focus)
	}
}
