package ui

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p10node/k10s/internal/domain"
)

// The global search palette ("search everything"): one box that finds both
// resource kinds and individual objects.
//
// It only scans rows of kinds whose data is already loaded. Searching every
// kind would mean starting a cluster-wide watch for each one — exactly the
// cost the lazy-loading work removed — so kinds that haven't been opened are
// matched by name only, and the footer says so.

// paletteMax bounds how many hits are collected, so typing a single common
// letter on a large cluster can't build a huge list every keystroke.
const paletteMax = 200

type paletteHit struct {
	kindIdx int
	kind    domain.Kind
	label   string // object name, or the kind's name for a kind hit
	sub     string // context line: kind · namespace
	id      string // the object, see rowID; empty for a kind itself
}

func (m *Model) openPalette() tea.Cmd {
	m.palOpen = true
	m.palIdx, m.palHits = 0, nil
	m.input.SetValue("")
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m *Model) closePalette() {
	m.palOpen = false
	m.palIdx, m.palHits = 0, nil
	m.input.SetValue("")
	m.input.Blur()
}

// kindLoaded reports whether a kind's rows can be scanned without kicking
// off new cluster traffic.
func (m *Model) kindLoaded(key string) bool {
	_, synced := sourceSynced(m.src, key, m.namespace)
	return synced
}

// paletteHits returns what matches the current query.
func (m *Model) paletteHits() []paletteHit {
	q := strings.ToLower(strings.TrimSpace(m.input.Value()))
	if q == "" {
		return nil
	}

	var out []paletteHit
	for i, k := range m.kinds() {
		// Kind itself.
		if strings.Contains(strings.ToLower(k.Name), q) ||
			strings.Contains(strings.ToLower(k.Short), q) ||
			strings.Contains(strings.ToLower(k.Group), q) {
			out = append(out, paletteHit{kindIdx: i, kind: k, label: k.Name, sub: k.Group})
			if len(out) >= paletteMax {
				return out
			}
		}

		if !m.kindLoaded(k.Key) {
			continue
		}
		cols, rows := m.kindRows(k.Key)
		nameIdx := identityColumn(cols, k.Key)
		for _, row := range rows {
			if !strings.Contains(strings.ToLower(strings.Join(row, " ")), q) {
				continue
			}
			label := ""
			if nameIdx < len(row) {
				label = row[nameIdx]
			}
			out = append(out, paletteHit{
				kindIdx: i, kind: k, label: label,
				sub: k.Name + " · " + rowNamespace(cols, row, m.namespace),
				id:  rowID(cols, row, k.Key),
			})
			if len(out) >= paletteMax {
				return out
			}
		}
	}
	return out
}

// kindRows returns every row of a kind, with the columns that the table shows
// (see tableData). For custom resources Rows will not do: it leaves out the
// API, which can be all that tells two of them apart.
func (m *Model) kindRows(kind string) ([]string, [][]string) {
	src, ok := m.src.(domain.CustomResourceSource)
	if !ok || kind != "customresources" {
		return m.src.Rows(kind, m.namespace)
	}
	cols, typed := src.CustomResourceRows(m.namespace)
	rows := make([][]string, len(typed))
	for i, r := range typed {
		rows[i] = r.Cells
	}
	return cols, rows
}

// rowID tells the object on a row from the others of its kind: by its name,
// and by its namespace under :ns all. An object can have many events, and
// custom resources of different kinds can share a name, so for those two it is
// the whole row except the age.
func rowID(cols, row []string, kindKey string) string {
	whole := kindKey == "events" || kindKey == "customresources"
	var id []string
	for i, c := range cols {
		if i < len(row) && (c == "NAME" || c == "NAMESPACE" || whole && c != "AGE") {
			id = append(id, row[i])
		}
	}
	return strings.Join(id, "\x00")
}

// drawnHits is paletteHits for a frame that shows them. Objects come and go,
// so until the next frame the keys and the mouse go by these hits, and from
// one frame to the next the highlight stays on its hit.
func (m *Model) drawnHits() []paletteHit {
	hits := m.paletteHits()
	if m.palIdx < len(m.palHits) {
		was := m.palHits[m.palIdx]
		same := func(h paletteHit) bool { return h.kindIdx == was.kindIdx && h.id == was.id }
		// Two events can read the same, so look in the same place first.
		if m.palIdx >= len(hits) || !same(hits[m.palIdx]) {
			if i := slices.IndexFunc(hits, same); i >= 0 {
				m.palIdx = i
			}
		}
	}
	m.palIdx = clamp(m.palIdx, 0, maxi(0, len(hits)-1))
	m.palHits = hits
	return hits
}

// shownHits returns the hits on screen, or if there are none yet, those that
// the next frame will show.
func (m *Model) shownHits() []paletteHit {
	if m.palHits == nil {
		return m.drawnHits()
	}
	return m.palHits
}

// identityColumn finds the column that names the object.
func identityColumn(cols []string, kindKey string) int {
	want := "NAME"
	if kindKey == "events" {
		want = "OBJECT"
	}
	for i, c := range cols {
		if c == want {
			return i
		}
	}
	return 0
}

// rowNamespace reports which namespace a row belongs to, reading the
// NAMESPACE column when :ns all put one there.
func rowNamespace(cols []string, row []string, fallback string) string {
	for i, c := range cols {
		if c == "NAMESPACE" && i < len(row) {
			return row[i]
		}
	}
	if fallback == domain.AllNamespaces {
		return "all"
	}
	return fallback
}

func (m *Model) handlePaletteKey(msg tea.KeyMsg) tea.Cmd {
	hits := m.shownHits()

	switch msg.String() {
	case "esc":
		m.closePalette()
		return nil
	case "up":
		if len(hits) > 0 {
			m.palIdx = (m.palIdx - 1 + len(hits)) % len(hits)
		}
		return nil
	case "down", "tab":
		if len(hits) > 0 {
			m.palIdx = (m.palIdx + 1) % len(hits)
		}
		return nil
	case "enter":
		if len(hits) == 0 {
			return nil
		}
		m.gotoHit(hits[clamp(m.palIdx, 0, len(hits)-1)])
		return nil
	}

	before := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.palIdx, m.palHits = 0, nil // the result list just changed underneath the cursor
	}
	return cmd
}

// gotoHit jumps to whatever was picked and closes the palette.
func (m *Model) gotoHit(h paletteHit) {
	m.revealGroup(h.kindIdx)
	m.selectResource(h.kindIdx)
	m.focus = focusMain
	m.closePalette()
	if h.id == "" {
		m.toast = "→ " + h.kind.Name
		return
	}

	// Its row in the table is not its place among the rows of the kind: the
	// table can have a row filter on, and Namespaces starts with "all".
	what := h.kind.Short + "/" + h.label
	m.toast = "→ " + what
	i := h.rowIn(m.tableData())
	if i < 0 && h.rowIn(m.kindRows(h.kind.Key)) >= 0 {
		m.rowSearch = "" // it hides the pick
		m.toast += " · row filter cleared"
		i = h.rowIn(m.tableData())
	}
	if i < 0 {
		m.toast = "✗ " + what + " is gone"
		return
	}
	m.rowIdx = i
	m.move(0) // selects it, as an arrow key would
}

// rowIn returns the row that a hit's object is on, or -1.
func (h paletteHit) rowIn(cols []string, rows [][]string) int {
	return slices.IndexFunc(rows, func(row []string) bool { return rowID(cols, row, h.kind.Key) == h.id })
}
