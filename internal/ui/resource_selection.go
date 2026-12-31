package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p10node/k10s/internal/domain"
)

// object is what the keys act on. A row number would not do for that: rows
// come and go above it, and the number is then another object's.
type object struct {
	kind, ns, name string
	ref            domain.ResourceRef // custom resources only: their names can repeat
}

func (o object) is(other object) bool {
	return o.kind == other.kind && o.ns == other.ns && o.name == other.name && sameResource(o.ref, other.ref)
}

func sameResource(a, b domain.ResourceRef) bool {
	return a.Group == b.Group && a.Version == b.Version && a.Resource == b.Resource && a.Namespace == b.Namespace && a.Name == b.Name && a.UID == b.UID
}

// table is the rows of a kind, each of which is one object.
type table struct {
	kind, scope, query string
	cols               []string
	rows               [][]string
	refs               []domain.ResourceRef // one per row, for custom resources only
}

func (t *table) object(i int) object {
	row := t.rows[i]
	o := object{kind: t.kind, ns: rowNamespace(t.cols, row, t.scope)}
	if c := identityColumn(t.cols, t.kind); c < len(row) {
		o.name = row[c]
	}
	if t.refs != nil {
		o.ref = t.refs[i]
	}
	return o
}

// find returns the row o is on, or -1. It looks first at the row o was on
// last, since there it still is nearly every time.
func (t *table) find(o object, last int) int {
	if last >= 0 && last < len(t.rows) && t.object(last).is(o) {
		return last
	}
	for i := range t.rows {
		if t.object(i).is(o) {
			return i
		}
	}
	return -1
}

func (t *table) filter(query string) {
	all, refs, q := t.rows, t.refs, strings.ToLower(query)
	t.query, t.rows, t.refs = query, nil, nil
	for i, row := range all {
		if rowMatches(row, q) {
			t.rows = append(t.rows, row)
			if refs != nil {
				t.refs = append(t.refs, refs[i])
			}
		}
	}
}

// resourceSelection is the object the highlight is on, and its row as last
// seen.
type resourceSelection struct {
	object
	row            []string
	index          int
	scope, query   string
	valid, missing bool
	// keepsRow is for tables where rows come in at the top all the time, and
	// would carry the highlight down with its object: it keeps its row number
	// there, from one frame to the next.
	keepsRow bool
}

// pick puts the highlight on what row i of t shows.
func (m *Model) pick(t table, i int) {
	m.rowIdx = i
	m.selection = resourceSelection{index: i, scope: t.scope, query: t.query}
	if i >= 0 && i < len(t.rows) {
		m.selection.object, m.selection.row, m.selection.valid = t.object(i), t.rows[i], true
	}
}

// followSelection keeps the highlight on its object while rows come and go. An
// object that is gone itself stays selected until a frame shows the highlight
// on another one (see drawnTable): a key pressed before that is for what the
// screen still shows.
func (m *Model) followSelection(t table) {
	s := &m.selection
	if !s.valid || s.index != m.rowIdx || s.kind != t.kind || s.scope != t.scope || s.query != t.query {
		m.pick(t, m.rowIdx)
		return
	}
	if s.keepsRow {
		return
	}
	i := t.find(s.object, s.index)
	if s.missing = i < 0; s.missing {
		return
	}
	s.row = t.rows[i]
	if i != m.rowIdx {
		m.rowIdx, m.rowMem[t.kind], s.index = i, i, i
		m.syncScroll()
	}
}

// drawnTable is the table for a frame that shows it. Only here, where it can
// be seen, does the highlight go to another object by itself: to the one that
// took the place of an object that is gone, or to whatever is on its row by
// now if it keeps the row. A custom resource that is gone stays selected, and
// its actions are refused, until you select one again: a new one of the same
// name would look just like it.
func (m *Model) drawnTable() ([]string, [][]string) {
	// Asked before the rows are read: a moment later the list can be complete.
	keepsRow := m.curKind().Key == "events" || m.kindLoading()
	t := m.filteredTable()
	if m.selection.missing && m.selection.kind != "customresources" || m.selection.keepsRow {
		m.pick(t, clamp(m.rowIdx, 0, maxi(0, len(t.rows)-1)))
	}
	m.selection.keepsRow = keepsRow
	m.drawn = t
	return t.cols, t.rows
}

// viewed returns the object that the open view shows, if it shows one: the
// help and the output of a command do not.
func (m *Model) viewed() (object, bool) {
	var o object
	switch m.mode {
	case modeLogs:
		o = object{kind: m.logKind, ns: m.logNS, name: m.logName}
	case modeShell:
		o = object{kind: m.curKind().Key, ns: m.shellNS, name: m.shellName}
	case modeText:
		o = m.textObject
	}
	return o, o.name != ""
}

// target returns the object the keys act on: the one the open view shows,
// whatever the table behind it does meanwhile, or else the highlighted one.
func (m *Model) target() (object, bool) {
	if o, ok := m.viewed(); ok {
		return o, true
	}
	m.filteredTable() // brings the selection up to date
	return m.selection.object, m.selection.valid
}

// enterPrompt gives the command box the keyboard, and notes what a command
// typed there is about: before it is run, that object's row can go away, or a
// view of another one open.
func (m *Model) enterPrompt() tea.Cmd {
	if m.focus != focusPrompt {
		m.promptObject, _ = m.target()
	}
	m.focus = focusPrompt
	return m.input.Focus()
}

// promptTarget returns the object that a typed command is about: the target
// when the box was entered, or the present one if you have gone elsewhere with
// the mouse since, which leaves the keyboard in the box (see backToTable).
func (m *Model) promptTarget() (object, bool) {
	if m.focus == focusPrompt && m.promptObject.name != "" {
		return m.promptObject, true
	}
	return m.target()
}

// selectedActionSource binds CR reads/writes to the exact resource that the
// keys act on. Other source capabilities remain on the original backend; this
// adapter only lives for one operation and must never replace Model.src.
func (m *Model) selectedActionSource(kind string) (domain.Source, error) {
	if kind != "customresources" {
		return m.src, nil
	}
	typed, ok := m.src.(domain.CustomResourceSource)
	if !ok {
		return nil, fmt.Errorf("backend cannot identify this custom resource safely")
	}
	o, ok := m.target()
	if _, open := m.viewed(); !ok || !open && m.selection.missing {
		return nil, fmt.Errorf("selected resource changed; select it again")
	}
	return &resourceSource{Source: m.src, typed: typed, ref: o.ref}, nil
}

type resourceSource struct {
	domain.Source
	typed domain.CustomResourceSource
	ref   domain.ResourceRef
}

func (s *resourceSource) Describe(_, _, _ string) (string, error) {
	return s.typed.DescribeResource(s.ref)
}
func (s *resourceSource) YAML(_, _, _ string) (string, error) { return s.typed.YAMLResource(s.ref) }
func (s *resourceSource) Delete(_, _, _ string) error         { return s.typed.DeleteResource(s.ref) }
func (s *resourceSource) Apply(_, _, _, manifest string) error {
	return s.typed.ApplyResource(s.ref, manifest)
}
