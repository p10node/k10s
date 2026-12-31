package ui

import (
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p10node/k10s/internal/domain"
	"github.com/p10node/k10s/internal/mock"
	"github.com/p10node/k10s/internal/plugin"
)

// rowsSource is the demo backend with rows that come and go, noting which
// object each request is for.
type rowsSource struct {
	*mock.Source
	above   map[string][][]string // rows to show above the others, by kind
	filling bool                  // the first list is still coming in
	sh      *fakeShell
	asked   []string
}

func (s *rowsSource) Rows(kind, ns string) ([]string, [][]string) {
	cols, rows := s.Source.Rows(kind, ns)
	return cols, append(slices.Clone(s.above[kind]), rows...)
}
func (s *rowsSource) Synced(string) bool { return !s.filling }
func (s *rowsSource) ask(what, name string) {
	s.asked = append(s.asked, what+" "+name)
}
func (s *rowsSource) Describe(_, _, name string) (string, error) {
	s.ask("describe", name)
	return "Name: " + name, nil
}
func (s *rowsSource) YAML(_, _, name string) (string, error) { s.ask("yaml", name); return "", nil }
func (s *rowsSource) TopPod(_, name string) (string, error)  { s.ask("top", name); return "", nil }
func (s *rowsSource) Delete(_, _, name string) error         { s.ask("delete", name); return nil }
func (s *rowsSource) LogsTail(kind, ns, name string, n int) ([]string, bool, error) {
	s.ask("logs", name)
	return s.Source.LogsTail(kind, ns, name, n)
}
func (s *rowsSource) Shell(_, _, name string) (tea.ExecCommand, error) {
	s.ask("terminal", name)
	return nil, domain.ErrNoShell
}
func (s *rowsSource) ShellSession(_, _, name string, _, _ int) (domain.ShellSession, error) {
	s.ask("shell", name)
	return s.sh, nil
}
func (s *rowsSource) PortForward(_, _, name string) (string, func(), error) {
	s.ask("forward", name)
	return "", nil, nil
}
func (s *rowsSource) Scale(_, _, name string, n int) (int, error) {
	s.ask("scale", name)
	return n, nil
}
func (s *rowsSource) Cordon(name string, off bool) error {
	s.ask(map[bool]string{true: "cordon", false: "uncordon"}[off], name)
	return s.Source.Cordon(name, off)
}

// gone removes an object from the table, as a deletion elsewhere would.
func (s *rowsSource) gone(kind, name string) { _ = s.Source.Delete(kind, "default", name) }

// newPod adds a pod that sorts above all the others. Under :ns all, the cells
// start with its namespace.
func (s *rowsSource) newPod(cells ...string) {
	row := append(cells, "1/1", "Running", "0", "1m", "1Mi", "node", "1s")
	s.above["pods"] = append([][]string{row}, s.above["pods"]...)
}

// onRow is a table of kind on screen with the highlight on row i.
func onRow(t *testing.T, kind string, i int) (*Model, *rowsSource, []string) {
	t.Helper()
	src := &rowsSource{Source: mock.New(""), above: map[string][][]string{}, sh: newFakeShell()}
	m := newTestModel(t, src)
	dismissOnboarding(m)
	m.gotoKind(kind, "")
	m.View()
	for range i {
		m.Update(key("down"))
		m.View()
	}
	cols, rows := m.tableData()
	var names []string
	for _, row := range rows {
		names = append(names, row[identityColumn(cols, kind)])
	}
	return m, src, names
}

func actionByID(t *testing.T, id string) Action {
	t.Helper()
	i := slices.IndexFunc(Actions, func(a Action) bool { return a.ID == id })
	if i < 0 {
		t.Fatalf("no action %q", id)
	}
	return Actions[i]
}

// act runs an action to its end, confirming its dialog, and returns what the
// backend was asked for.
func act(t *testing.T, m *Model, src *rowsSource, id string) string {
	t.Helper()
	src.asked = nil
	cmd := m.fireAction(actionByID(t, id))
	if m.confirm != nil {
		cmd, m.confirm = m.confirm.onOK(m), nil
	}
	if cmd == nil {
		return "nothing: " + m.toast
	}
	if msg, ok := cmd().(editFetchedMsg); ok {
		_ = os.Remove(msg.path)
	}
	return strings.Join(src.asked, ", ")
}

// highlighted draws the table and returns its highlighted row.
func highlighted(m *Model) string {
	for _, line := range m.tableBody(160, 40) {
		if line = stripANSI(line); strings.Contains(line, "▌") {
			return line
		}
	}
	return ""
}

// views are the ways to put one pod in the main panel.
var views = []string{domain.ALogs, domain.ADescribe, domain.AYAML, domain.ATop, domain.AShell}

func TestActionsHitTheObjectOfTheOpenView(t *testing.T) {
	const row = 2
	for change, apply := range map[string]func(m *Model, src *rowsSource, pods []string){
		"a pod above it goes away": func(_ *Model, src *rowsSource, pods []string) { src.gone("pods", pods[0]) },
		"it goes away itself":      func(_ *Model, src *rowsSource, pods []string) { src.gone("pods", pods[row]) },
		"a row filter hides it":    func(m *Model, _ *rowsSource, _ []string) { m.runSlash(":filter redis") },
	} {
		for _, view := range views {
			t.Run(view+"/"+change, func(t *testing.T) {
				m, src, pods := onRow(t, "pods", row)
				m.Update(m.fireAction(actionByID(t, view))())
				if m.mode == modeTable {
					t.Fatalf("no view opened: %q", m.toast)
				}
				apply(m, src, pods)
				m.View()
				if pane := stripANSI(m.viewActions(60, 40).String()); !strings.Contains(pane, "po/"+pods[row]) {
					t.Errorf("the Actions pane does not name %s:\n%s", pods[row], pane)
				}
				if got := act(t, m, src, domain.ADelete); got != "delete "+pods[row] {
					t.Errorf("Delete with the view of %s open: %s", pods[row], got)
				}
			})
		}
	}
}

func TestEveryActionHitsTheObjectOfTheOpenLog(t *testing.T) {
	const row = 2
	for id, verb := range map[string]string{
		domain.ADescribe: "describe", domain.AYAML: "yaml", domain.ALogs: "logs", domain.AShell: "shell",
		domain.AShellOut: "terminal", domain.APortFwd: "forward", domain.AEdit: "yaml", domain.ATop: "top",
		domain.ADelete: "delete",
	} {
		t.Run(id, func(t *testing.T) {
			m, src, pods := onRow(t, "pods", row)
			m.Update(m.fireAction(actionByID(t, domain.ALogs))())
			src.gone("pods", pods[0])
			m.View()
			if got := act(t, m, src, id); got != verb+" "+pods[row] {
				t.Errorf("%s with the log of %s open: %s", id, pods[row], got)
			}
		})
	}
}

// The highlight can move between the key and the cluster's answer: the view
// is still of the pod that was asked for.
func TestActionsHitTheViewNotTheHighlightThatMovedOn(t *testing.T) {
	for _, view := range views {
		t.Run(view, func(t *testing.T) {
			m, src, pods := onRow(t, "pods", 2)
			answer := m.fireAction(actionByID(t, view))()
			m.Update(key("down"))
			m.Update(answer)
			m.View()
			if got := act(t, m, src, domain.ADelete); got != "delete "+pods[2] {
				t.Errorf("Delete with the view of %s open: %s", pods[2], got)
			}
		})
	}
}

func TestEnterInALogReopensThatLog(t *testing.T) {
	m, src, pods := onRow(t, "pods", 2)
	m.Update(m.handleKey(key("l"))())
	src.gone("pods", pods[0])
	m.View()
	m.Update(m.handleKey(key("enter"))())
	if !strings.HasSuffix(m.textTitle, pods[2]) {
		t.Errorf("enter in the log of %s opened %q", pods[2], m.textTitle)
	}
}

// A kind without logs answers with a describe, which is of the same object.
func TestDescribeInPlaceOfALogKeepsItsObject(t *testing.T) {
	m, src, pods := onRow(t, "pods", 3)
	drainCmd(m, func() tea.Msg {
		return logStartMsg{session: m.connGen, view: m.viewGen, kind: "pods", ns: "default", name: pods[2], err: domain.ErrNoLogs}
	})
	if m.mode != modeText {
		t.Fatalf("no describe opened: %q", m.toast)
	}
	if got := act(t, m, src, domain.ADelete); got != "delete "+pods[2] {
		t.Errorf("Delete with the describe of %s open: %s", pods[2], got)
	}
}

// Help shows no object, so the keys act on the highlighted row, and the
// Actions pane has to say so. The same goes for the table after the context
// list was opened over a describe and left again.
func TestViewsWithoutAnObjectLeaveTheHighlightedRow(t *testing.T) {
	for name, leave := range map[string]func(m *Model){
		"help":             func(m *Model) { m.runSlash("/help") },
		"the context list": func(m *Model) { m.runSlash(":ctx"); m.Update(key("esc")) },
	} {
		t.Run(name, func(t *testing.T) {
			m, src, pods := onRow(t, "pods", 2)
			answer := m.fireAction(actionByID(t, domain.ADescribe))()
			m.Update(key("down"))
			m.Update(answer)
			leave(m)
			m.View()
			if pane := stripANSI(m.viewActions(60, 40).String()); !strings.Contains(pane, "po/"+pods[3]) {
				t.Errorf("the Actions pane does not name %s:\n%s", pods[3], pane)
			}
			if got := act(t, m, src, domain.ADelete); got != "delete "+pods[3] {
				t.Errorf("Delete with %s highlighted: %s", pods[3], got)
			}
		})
	}
}

func TestCordonReadsTheNodeOfTheOpenView(t *testing.T) {
	m, src, nodes := onRow(t, "nodes", 1)
	_ = src.Source.Cordon(nodes[1], true)
	answer := m.fireAction(actionByID(t, domain.ADescribe))()
	m.Update(key("down"))
	m.Update(answer)
	if pane := stripANSI(m.viewActions(60, 40).String()); !strings.Contains(pane, "Uncordon") {
		t.Errorf("%s is cordoned, but the pane offers:\n%s", nodes[1], pane)
	}
	if got := act(t, m, src, domain.ACordon); got != "uncordon "+nodes[1] {
		t.Errorf("cordon key with the describe of the cordoned %s open: %s", nodes[1], got)
	}
}

func TestPluginGetsTheRowOfTheOpenView(t *testing.T) {
	m, src, pods := onRow(t, "pods", 2)
	cols, rows := m.tableData()
	want := rows[2]
	m.Update(m.handleKey(key("l"))())
	src.gone("pods", pods[0])
	m.runSlash(":filter redis")
	vars := m.pluginVars()
	if vars.Name != pods[2] || vars.Namespace != "default" {
		t.Errorf("plugin gets %s/%s with the log of %s open", vars.Namespace, vars.Name, pods[2])
	}
	for i, col := range cols {
		if vars.Columns[col] != want[i] {
			t.Errorf("$COL-%s = %q, want %q", col, vars.Columns[col], want[i])
		}
	}
}

func TestPluginIsRefusedWithoutItsRow(t *testing.T) {
	item := plugin.Named{Name: "p", Plugin: plugin.Plugin{Scopes: []string{"po"}, Command: "true", Background: true}}
	for _, view := range []string{domain.ALogs, "the table"} {
		t.Run(view, func(t *testing.T) {
			m, src, pods := onRow(t, "pods", 2)
			if view != "the table" {
				m.Update(m.fireAction(actionByID(t, view))())
			}
			src.gone("pods", pods[2])
			if cmd := m.firePlugin(item); cmd != nil || !strings.Contains(m.toast, pods[2]+" is gone") {
				t.Errorf("a plugin ran for %s, which is gone: toast %q", pods[2], m.toast)
			}
		})
	}
}

// Two custom resources can share a name, so the view has to know which it is.
func TestCustomResourceViewKeepsItsReference(t *testing.T) {
	for _, id := range []string{domain.ADelete, domain.AYAML, domain.AEdit} {
		t.Run(id, func(t *testing.T) {
			m, s := identityUIFixture(t)
			dismissOnboarding(m)
			m.rowIdx = 1
			m.View()
			m.Update(m.fireAction(actionByID(t, domain.ADescribe))())
			m.runSlash(":filter alpha.test")
			m.View()
			s.calls = nil
			cmd := m.fireAction(actionByID(t, id))
			if m.confirm != nil {
				cmd = m.confirm.onOK(m)
			}
			if cmd == nil {
				t.Fatalf("no command: %q", m.toast)
			}
			if msg, ok := cmd().(editFetchedMsg); ok {
				_ = os.Remove(msg.path)
			}
			if len(s.calls) != 1 || s.calls[0].Group != "beta.test" {
				t.Errorf("%s with the describe of beta.test open went to %v", id, s.calls)
			}
		})
	}
}

// A new custom resource of the same name looks just like the one it replaced.
// So when the selected one is gone, its actions are refused until you select
// one again, even if there is only one, or until it is back.
func TestGoneCustomResourceIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		row  int // the one that goes away
		then func(m *Model, s *identityUISource, all []domain.ResourceRow)
		want string
	}{
		"an arrow key": {0, func(m *Model, _ *identityUISource, _ []domain.ResourceRow) { m.Update(key("down")) }, "beta.test"},
		"a click": {0, func(m *Model, _ *identityUISource, _ []domain.ResourceRow) {
			renderSettled(m)
			clickZone(m, "row:0")
		}, "beta.test"},
		"it is back": {0, func(_ *Model, s *identityUISource, all []domain.ResourceRow) { s.rows = all }, "alpha.test"},
		"it is back, after a list with nothing in it": {1, func(m *Model, s *identityUISource, all []domain.ResourceRow) {
			s.rows = nil
			m.View()
			s.rows = all
		}, "beta.test"},
	} {
		t.Run(name, func(t *testing.T) {
			m, s := identityUIFixture(t)
			dismissOnboarding(m)
			m.move(tc.row)
			m.View()
			all := s.rows
			s.rows = slices.Delete(slices.Clone(all), tc.row, tc.row+1)
			for _, when := range []string{"before", "after"} {
				m.fireAction(actionByID(t, domain.ADelete))
				if m.confirm != nil || !strings.Contains(m.toast, "select it again") {
					t.Fatalf("Delete for one that is gone, %s the next frame: dialog %v, toast %q", when, m.confirm != nil, m.toast)
				}
				m.View()
			}
			tc.then(m, s, all)
			m.fireAction(actionByID(t, domain.ADelete))
			if m.confirm == nil {
				t.Fatalf("%s is selected, but there is no dialog: %q", tc.want, m.toast)
			}
			m.confirm.onOK(m)()
			if len(s.calls) != 1 || s.calls[0].Group != tc.want {
				t.Errorf("Delete with %s selected went to %v", tc.want, s.calls)
			}
		})
	}
}

func TestHighlightFollowsItsObject(t *testing.T) {
	m, src, pods := onRow(t, "pods", 4)
	expect := func(when, name string) {
		t.Helper()
		if row := highlighted(m); !strings.Contains(row, name) {
			t.Errorf("%s: the highlight is on %q, want %s", when, row, name)
		}
		if got := act(t, m, src, domain.ADelete); got != "delete "+name {
			t.Errorf("%s: Delete with %s highlighted: %s", when, name, got)
		}
	}
	src.gone("pods", pods[0])
	expect("a pod above it went away", pods[4])
	src.newPod("aaa-first")
	expect("a pod came in above it", pods[4])

	m.Update(m.handleKey(key("l"))())
	src.gone("pods", pods[1])
	m.View()
	m.Update(key("esc"))
	expect("its log was open while a pod above it went away", pods[4])

	m.jumpToResource("services")
	m.View()
	m.jumpToResource("pods")
	expect("another kind was on screen in between", pods[4])
}

func TestHighlightStaysInView(t *testing.T) {
	m, src, pods := onRow(t, "pods", 0)
	last := m.visibleRows() - 1
	for len(src.above["pods"])+len(pods) < last+3 {
		src.newPod("aaa-" + strconv.Itoa(len(src.above["pods"])))
	}
	m.View()
	m.move(last - m.rowIdx) // the last row that fits
	m.View()
	name := m.curName()
	src.newPod("aaa-first")
	if frame := stripANSI(m.View()); !strings.Contains(frame, "▌") || m.curName() != name {
		t.Errorf("a pod came in above %s, and the highlight is out of view or on %s:\n%s", name, m.curName(), frame)
	}
}

// Under :ns all a name can be there twice.
func TestSameNameInTwoNamespaces(t *testing.T) {
	m, src, pods := onRow(t, "pods", 0)
	src.newPod("aaa", "aaa-first")
	m.runSlash(":ns all")
	m.View()
	if m.rowIdx != 0 {
		t.Errorf("the table of all namespaces came up with row %d highlighted, not the first", m.rowIdx)
	}
	for m.curNamespace() != "default" {
		m.Update(key("down"))
	}
	m.View()
	src.newPod("aaa", pods[0])
	if row := highlighted(m); !strings.Contains(row, "default") {
		t.Errorf("the highlight went from default/%s to %q", pods[0], row)
	}
	m.Update(m.handleKey(key("l"))())
	m.Update(key("D"))
	if m.confirm == nil || !slices.Contains(m.confirm.message, "namespace: default") {
		t.Errorf("Delete with the log of default/%s open: %+v", pods[0], m.confirm)
	}
}

// Rows can change before the table is drawn again: a key pressed then was
// meant for what the screen still shows.
func TestKeyActsOnTheRowThatWasDrawn(t *testing.T) {
	m, src, pods := onRow(t, "pods", 2)
	src.gone("pods", pods[0])
	if got := act(t, m, src, domain.ADelete); got != "delete "+pods[2] {
		t.Errorf("a pod above %s went away: %s", pods[2], got)
	}

	// Its own row went away. The key is still for it, and only the next
	// frame gives the highlight to the pod that took its place.
	src.gone("pods", pods[2])
	if got := act(t, m, src, domain.ADelete); got != "delete "+pods[2] {
		t.Errorf("%s went away: %s", pods[2], got)
	}
	if row := highlighted(m); !strings.Contains(row, pods[3]) {
		t.Errorf("%s went away: the highlight is on %q, want %s", pods[2], row, pods[3])
	}
	if got := act(t, m, src, domain.ADelete); got != "delete "+pods[3] {
		t.Errorf("with %s highlighted: %s", pods[3], got)
	}

	// The last row has none after it to give the highlight to.
	m.Update(key("end"))
	m.View()
	last := len(pods) - 1
	src.gone("pods", pods[last])
	if row := highlighted(m); !strings.Contains(row, pods[last-1]) {
		t.Errorf("the last pod went away: the highlight is on %q, want %s", row, pods[last-1])
	}
}

// A click lands on what was drawn there, whatever the rows are by now.
func TestClickPicksTheRowThatWasDrawn(t *testing.T) {
	m, src, pods := onRow(t, "pods", 0)
	renderSettled(m)
	row := waitZone("row:3")
	if row == nil {
		t.Fatal("row 3 is not on screen")
	}
	src.gone("pods", pods[1])
	m.Update(tea.MouseMsg{X: row.StartX, Y: row.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if got := act(t, m, src, domain.ADelete); got != "delete "+pods[3] {
		t.Errorf("Delete after a click on %s: %s", pods[3], got)
	}
	if row := highlighted(m); !strings.Contains(row, pods[3]) {
		t.Errorf("a click on %s highlighted %q", pods[3], row)
	}
}

// A list that is still filling brings rows in above the first one it showed,
// and that would carry the highlight down the table with it.
func TestHighlightStaysOnTopWhileAListFills(t *testing.T) {
	for name, filled := range map[string]bool{"more to come": false, "the rest came in at once": true} {
		t.Run(name, func(t *testing.T) {
			m, src, pods := onRow(t, "pods", 0)
			src.filling = true
			m.View()
			src.newPod("aaa-first")
			src.filling = !filled
			if got := act(t, m, src, domain.ADelete); got != "delete "+pods[0] {
				t.Errorf("Delete with %s drawn on top: %s", pods[0], got)
			}
			if row := highlighted(m); !strings.Contains(row, "aaa-first") {
				t.Errorf("the highlight left the top of the list: %q", row)
			}
			src.filling = false
			highlighted(m)
			src.newPod("aaa-0")
			if row := highlighted(m); !strings.Contains(row, "aaa-first") {
				t.Errorf("the list is complete, but the highlight left its pod: %q", row)
			}
		})
	}
}

// Events come in at the top all the time, so there the highlight keeps its
// row, but a key still acts on the event that was drawn.
func TestEventsKeepTheirRow(t *testing.T) {
	m, src, objects := onRow(t, "events", 1)
	src.above["events"] = [][]string{{"Normal", "Created", "pod/new-one", "Created container", "1s"}}
	if got := act(t, m, src, domain.ADescribe); got != "describe "+objects[1] {
		t.Errorf("describe with the event of %s drawn: %s", objects[1], got)
	}
	m.backToTable()
	if row := highlighted(m); !strings.Contains(row, objects[0]) || m.rowIdx != 1 {
		t.Errorf("the highlight moved to row %d, %q", m.rowIdx, row)
	}
}

func TestScaleActsOnWhatThePromptWasOpenedFor(t *testing.T) {
	const row = 2
	for name, during := range map[string]func(m *Model, src *rowsSource, deploys []string, late tea.Cmd){
		"a deployment above it goes away": func(_ *Model, src *rowsSource, deploys []string, _ tea.Cmd) {
			src.gone("deployments", deploys[0])
		},
		"it goes away itself": func(_ *Model, src *rowsSource, deploys []string, _ tea.Cmd) {
			src.gone("deployments", deploys[row])
		},
		"the log of another opens, but not over the box": func(m *Model, _ *rowsSource, _ []string, late tea.Cmd) {
			m.Update(late())
			m.focus = focusPrompt
		},
	} {
		for _, open := range []string{"c", ":"} {
			t.Run(open+"/"+name, func(t *testing.T) {
				m, src, deploys := onRow(t, "deployments", row)
				late := m.startLogs("deployments", "default", deploys[0])
				m.Update(key(open))
				m.input.SetValue(":scale 0")
				during(m, src, deploys, late)
				m.View()
				src.asked = nil
				if _, cmd := m.Update(key("enter")); cmd != nil {
					cmd()
				}
				if got := strings.Join(src.asked, ", "); got != "scale "+deploys[row] {
					t.Errorf(":scale typed for %s: %s", deploys[row], got)
				}
			})
		}
	}
}

// With the mouse you can go elsewhere before you run the command, and it is
// about what the screen shows then.
func TestScaleActsOnWhatTheMousePicked(t *testing.T) {
	const row = 1
	for name, tc := range map[string]struct {
		pick func(m *Model, src *rowsSource, deploys []string)
		want func(deploys []string) string
	}{
		"another row, with the wheel": {
			func(m *Model, _ *rowsSource, _ []string) {
				m.input.SetValue("") // the wheel is the popup's while a command is there
				l := m.layout()
				m.Update(wheel(l.leftW+5, l.midY+2, false))
				clickZone(m, "prompt")
			},
			func(deploys []string) string { return deploys[row+2] },
		},
		"another kind": {
			func(m *Model, _ *rowsSource, _ []string) { clickKind(t, m, "statefulsets") },
			func([]string) string { return "cache-redis" },
		},
		"the table behind a log": {
			func(m *Model, _ *rowsSource, deploys []string) {
				m.Update(key("esc"))
				m.Update(m.startLogs("deployments", "default", deploys[3])())
				clickZone(m, "prompt")
				clickKind(t, m, "deployments")
			},
			func(deploys []string) string { return deploys[row] },
		},
		"the Scale action, once its own row was gone": {
			func(m *Model, src *rowsSource, deploys []string) {
				src.gone("deployments", deploys[row])
				clickZone(m, "act:"+domain.AScale)
			},
			func(deploys []string) string { return deploys[row+1] },
		},
		"only a place in the line, once its own row was gone": {
			func(m *Model, src *rowsSource, deploys []string) {
				src.gone("deployments", deploys[row])
				clickZone(m, "prompt")
			},
			func(deploys []string) string { return deploys[row] },
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, src, deploys := onRow(t, "deployments", row)
			m.Update(key(":"))
			m.input.SetValue(":scale 3")
			tc.pick(m, src, deploys)
			if m.focus != focusPrompt {
				t.Fatalf("the keyboard is not in the command box, but at %v", m.focus)
			}
			m.input.SetValue(":scale 3")
			m.View()
			src.asked = nil
			if _, cmd := m.Update(key("enter")); cmd != nil {
				cmd()
			}
			if got, want := strings.Join(src.asked, ", "), "scale "+tc.want(deploys); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// What was left in the box has no say in a command from elsewhere.
func TestScaleOutsideTheBox(t *testing.T) {
	m, src, deploys := onRow(t, "deployments", 1)
	m.Update(key(":"))
	m.Update(key("esc"))
	m.Update(key("down"))
	m.runSlash(":scale 3")()
	if got := strings.Join(src.asked, ", "); got != "scale "+deploys[2] {
		t.Errorf("with %s highlighted: %s", deploys[2], got)
	}
}

func TestAnotherKindIsAnotherSelection(t *testing.T) {
	m, src, _ := onRow(t, "pods", 0)
	_, services := src.Rows("services", "default")
	m.jumpToResource("services")
	if got := act(t, m, src, domain.ADescribe); got != "describe "+services[0][0] {
		t.Errorf("describe in Services, where %s is on top: %s", services[0][0], got)
	}
}

func TestNothingToActOn(t *testing.T) {
	m, src, _ := onRow(t, "pods", 0)
	m.runSlash(":filter no-such-pod")
	m.View()
	m.Update(key(":"))
	m.runSlash(":scale 3")
	if !strings.Contains(m.toast, "nothing selected") {
		t.Errorf(":scale with no row: toast %q", m.toast)
	}
	if got := act(t, m, src, domain.ADelete); !strings.Contains(got, "nothing selected") {
		t.Errorf("Delete with no row: %s", got)
	}
	if len(src.asked) != 0 {
		t.Errorf("asked the cluster for %v", src.asked)
	}
}

// The new cluster may well have an object of the same name.
func TestHighlightDoesNotFollowIntoAnotherCluster(t *testing.T) {
	m, _, pods := onRow(t, "pods", 0)
	next := &rowsSource{Source: mock.New(""), above: map[string][][]string{}}
	next.newPod("aaa-first")
	m.Update(ctxSwitchMsg{gen: m.connGen, src: next})
	if row := highlighted(m); !strings.Contains(row, "aaa-first") {
		t.Errorf("the highlight followed %s into another cluster: %q", pods[0], row)
	}
}
