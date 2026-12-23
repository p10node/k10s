package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/p10node/k10s/internal/domain"
	"github.com/p10node/k10s/internal/mock"
)

// Three pods of the demo, in the order that they are listed in.
const (
	web1 = "web-frontend-6b8c7d9f5-c8trq"
	web2 = "web-frontend-6b8c7d9f5-nb4kd"
	web3 = "web-frontend-6b8c7d9f5-zp7gx"
)

// pickSource is the demo backend with rows of the test's own for some kinds,
// and with custom resources that say what they are.
type pickSource struct {
	*mock.Source
	rows      map[string][][]string
	crs       []domain.ResourceRow
	crReads   int    // how often the custom resources were asked for
	unopened  string // the kind that is not loaded
	described string // the custom resource that was described last
}

func (s *pickSource) Synced(kind string) bool { return kind != s.unopened }

// Rows has the custom resources without their API, and in another order than
// CustomResourceRows. So does the real backend.
func (s *pickSource) Rows(kind, ns string) ([]string, [][]string) {
	cols, rows := s.Source.Rows(kind, ns)
	if own, ok := s.rows[kind]; ok {
		rows = own
	}
	if kind == "customresources" {
		rows = nil
		for _, r := range slices.Backward(s.crs) {
			rows = append(rows, []string{r.Cells[0], r.Cells[1], r.Cells[3]})
		}
	}
	return cols, slices.Clone(rows)
}

func (s *pickSource) CustomResourceRows(string) ([]string, []domain.ResourceRow) {
	s.crReads++
	return []string{"NAME", "KIND", "API", "AGE"}, s.crs
}

func (s *pickSource) DescribeResource(ref domain.ResourceRef) (string, error) {
	s.described = ref.Kind + "/" + ref.Name
	return "", nil
}

func pickModel(t *testing.T, kind string) (*Model, *pickSource) {
	t.Helper()
	src := &pickSource{Source: mock.New(""), rows: map[string][][]string{}}
	m := newTestModel(t, src)
	dismissOnboarding(m)
	m.gotoKind(kind, "")
	m.View()
	return m, src
}

// highlightHit opens the palette, types query and moves down to the hit that
// reads hit. The frame that shows it is drawn.
func highlightHit(t *testing.T, m *Model, query, hit string) {
	t.Helper()
	m.Update(key("ctrl+p"))
	m.Update(key(query))
	m.View()
	i := slices.IndexFunc(m.paletteHits(), func(h paletteHit) bool { return h.label+" "+h.sub == hit })
	if i < 0 {
		t.Fatalf("%q has no hit %q", query, hit)
	}
	for range i {
		m.Update(key("down"))
		m.View()
	}
}

// markedRow draws the part of the table that fits the window, and returns the
// highlighted row.
func markedRow(m *Model) string {
	return markedLine(m.tableBody(160, m.visibleRows()+2), "▌")
}

// markedHit draws a frame and returns the palette's highlighted hit.
func markedHit(m *Model) string {
	return markedLine(strings.Split(m.View(), "\n"), "▸ ·")
}

func markedLine(lines []string, mark string) string {
	for _, line := range lines {
		if line = stripANSI(line); strings.Contains(line, mark) {
			return line
		}
	}
	return "no line"
}

// The Namespaces table has "all" on top, which the palette does not search.
func TestPaletteLandsOnTheNamespace(t *testing.T) {
	for _, from := range []string{"pods", "namespaces"} {
		m, _ := pickModel(t, from)
		highlightHit(t, m, "staging", "staging Namespaces · default")
		m.Update(key("enter"))
		if got := markedRow(m); !strings.Contains(got, "staging") {
			t.Errorf("from %s: the highlight is on %q, want staging", from, got)
		}
		m.Update(key("enter"))
		if m.namespace != "staging" {
			t.Errorf("from %s: enter switched to %q, want staging", from, m.namespace)
		}
	}
}

func TestPaletteLandsPastARowFilter(t *testing.T) {
	for _, tc := range []struct{ pod, filter string }{
		{"api-gateway-7d9f4c8b6d-hv8qz", ""}, // the filter hides this one
		{"cache-redis-1", "redis"},
	} {
		m, _ := pickModel(t, "pods")
		m.runSlash(":filter redis")
		highlightHit(t, m, tc.pod, tc.pod+" Pods · default")
		m.Update(key("enter"))
		if got := markedRow(m); !strings.Contains(got, tc.pod) {
			t.Errorf("the highlight is on %q, want %s", got, tc.pod)
		}
		if m.rowSearch != tc.filter {
			t.Errorf("%s: the row filter is %q, want %q", tc.pod, m.rowSearch, tc.filter)
		}
		if said := strings.Contains(m.toast, "row filter cleared"); said != (tc.filter == "") {
			t.Errorf("%s: the status line says %q", tc.pod, m.toast)
		}
		m.Update(key("D"))
		if m.confirm == nil || !slices.Contains(m.confirm.message, "po/"+tc.pod) {
			t.Errorf("D does not ask to delete %s: %+v", tc.pod, m.confirm)
		}
	}
}

func TestPaletteLandsInTheRightNamespace(t *testing.T) {
	m, src := pickModel(t, "deployments")
	src.rows["deployments"] = [][]string{
		{"prod", "web", "3/3", "3", "3", "web:1", "9d"},
		{"staging", "api", "1/1", "1", "1", "api:2", "5d"},
		{"staging", "web", "1/1", "1", "1", "web:2", "5d"},
	}
	m.applyNamespace(domain.AllNamespaces)
	m.runSlash(":filter web")
	highlightHit(t, m, "web", "web Deployments · staging")
	m.Update(key("enter"))
	if got := m.curNamespace() + "/" + m.curName(); got != "staging/web" {
		t.Errorf("landed on %s, want staging/web", got)
	}
}

// Two custom resources can share a name.
func TestPaletteLandsOnTheCustomResource(t *testing.T) {
	m, src := pickModel(t, "pods")
	src.crs = []domain.ResourceRow{
		{Cells: []string{"web", "Certificate", "cert-manager.io/v1", "9d"}, Ref: domain.ResourceRef{Group: "cert-manager.io", Kind: "Certificate", Name: "web", UID: "1"}},
		{Cells: []string{"web", "Backup", "velero.io/v1", "3d"}, Ref: domain.ResourceRef{Group: "velero.io", Kind: "Backup", Name: "web", UID: "2"}},
	}
	for _, kind := range []string{"Certificate", "Backup"} {
		highlightHit(t, m, kind, "web Custom Resources · default")
		m.Update(key("enter"))
		m.View()
		if _, cmd := m.Update(key("d")); cmd != nil {
			cmd()
		}
		if want := kind + "/web"; src.described != want {
			t.Errorf("d described %q, want %s", src.described, want)
		}
	}
}

// The palette reads custom resources as the table shows them, so it finds them
// by their API too, as a row filter does.
func TestPaletteFindsCustomResourcesByAPI(t *testing.T) {
	m, src := pickModel(t, "pods")
	src.crs = []domain.ResourceRow{{Cells: []string{"web", "Certificate", "cert-manager.io/v1", "9d"}}}
	highlightHit(t, m, "cert-manager.io/v1", "web Custom Resources · default")
}

// Events are about an object, and one object can have many.
func TestPaletteLandsOnTheEvent(t *testing.T) {
	m, src := pickModel(t, "events")
	src.rows["events"] = [][]string{
		{"Normal", "Pulled", "pod/web-1", "Image already present", "9s"},
		{"Warning", "Unhealthy", "pod/web-1", "Readiness probe failed", "12s"},
		{"Warning", "BackOff", "pod/web-1", "Back-off restarting", "31s"},
	}
	m.runSlash(":filter warning")
	highlightHit(t, m, "back-off", "pod/web-1 Events · default")
	src.rows["events"][2] = []string{"Warning", "BackOff", "pod/web-1", "Back-off restarting", "32s"}
	m.Update(key("enter"))
	if got := markedRow(m); !strings.Contains(got, "BackOff") {
		t.Errorf("the highlight is on %q, want the BackOff event", got)
	}
}

func TestPalettePickIsRemembered(t *testing.T) {
	m, _ := pickModel(t, "pods")
	highlightHit(t, m, "staging", "staging Namespaces · default")
	m.Update(key("enter"))
	m.jumpToResource("pods")
	m.jumpToResource("namespaces")
	if got := markedRow(m); !strings.Contains(got, "staging") {
		t.Errorf("back on Namespaces, the highlight is on %q, want staging", got)
	}
}

// A frame can be up to two seconds old when you press enter or click.
func TestPaletteOpensTheHitOnScreen(t *testing.T) {
	for _, with := range []string{"enter", "a click"} {
		m, src := pickModel(t, "pods")
		highlightHit(t, m, "6b8c7d9f5-", web2+" Pods · default")
		if !renderSettled(m) {
			t.Fatal("the frame's zones never settled")
		}
		z := waitZone(fmt.Sprintf("pal:%d", m.palIdx))
		if z == nil {
			t.Fatal("the highlighted hit is not on screen")
		}
		_ = src.Delete("pods", "default", web1)
		if with == "enter" {
			m.Update(key("enter"))
		} else {
			m.handleMouse(clickAt(z.StartX, z.StartY))
		}
		if got := markedRow(m); !strings.Contains(got, web2) {
			t.Errorf("%s landed on %q, want %s", with, got, web2)
		}
	}
}

func TestPaletteMovesFromTheHitOnScreen(t *testing.T) {
	for _, with := range []string{"down", "the wheel"} {
		m, src := pickModel(t, "pods")
		src.rows["events"] = nil
		highlightHit(t, m, "6b8c7d9f5-", web2+" Pods · default")
		_ = src.Delete("pods", "default", web1)
		if with == "down" {
			m.Update(key("down"))
		} else {
			m.handleMouse(wheel(0, 0, false))
		}
		if got := markedHit(m); !strings.Contains(got, web3) {
			t.Errorf("%s moved the highlight to %q, want the next hit, %s", with, got, web3)
		}
	}
}

func TestPaletteHighlightStaysOnItsHit(t *testing.T) {
	m, src := pickModel(t, "pods")
	src.rows["events"] = nil
	highlightHit(t, m, "6b8c7d9f5-", web2+" Pods · default")

	_ = src.Delete("pods", "default", web1)
	m.Update(tickMsg{})
	if got := markedHit(m); !strings.Contains(got, web2) {
		t.Errorf("the hit above is gone: the highlight is on %q, want %s", got, web2)
	}
	_ = src.Delete("pods", "default", web2)
	m.Update(tickMsg{})
	if got := markedHit(m); !strings.Contains(got, web3) {
		t.Errorf("the hit itself is gone: the highlight is on %q, want %s", got, web3)
	}
}

func TestPaletteHighlightOnTheLastHit(t *testing.T) {
	m, src := pickModel(t, "pods")
	src.rows["events"] = nil
	highlightHit(t, m, "6b8c7d9f5-", web3+" Pods · default")
	_ = src.Delete("pods", "default", web3)
	m.Update(tickMsg{})
	if got := markedHit(m); !strings.Contains(got, web2) {
		t.Errorf("the last hit is gone: the highlight is on %q, want the one before it, %s", got, web2)
	}
	m.Update(key("up"))
	if got := markedHit(m); !strings.Contains(got, web1) {
		t.Errorf("up moved the highlight to %q, want the first hit, %s", got, web1)
	}
}

// The highlight follows a hit by what it reads, and two events can read the
// same: it must not go back to the first of them.
func TestPaletteMovesPastHitsThatReadTheSame(t *testing.T) {
	m, src := pickModel(t, "events")
	pulled := []string{"Normal", "Pulled", "pod/web-1", "Image already present", "9s"}
	src.rows["events"] = [][]string{pulled, pulled, {"Normal", "Started", "pod/web-1", "Started container", "8s"}}
	highlightHit(t, m, "pod/web-1", "pod/web-1 Events · default")
	for range 2 {
		m.Update(key("down"))
		m.View()
	}
	if m.palIdx != 2 {
		t.Errorf("down twice from the first hit: the highlight is on hit %d, want 2", m.palIdx)
	}
}

func TestPaletteStartsOverWithEachLetter(t *testing.T) {
	m, _ := pickModel(t, "pods")
	highlightHit(t, m, "redis", "cache-redis-1 Pods · default")
	m.Update(key("-"))
	if got := markedHit(m); !strings.Contains(got, "cache-redis-0") {
		t.Errorf("after another letter the highlight is on %q, want the first hit", got)
	}
	m.Update(key("1"))
	m.Update(key("enter")) // before a frame shows what this letter left
	if got := markedRow(m); !strings.Contains(got, "cache-redis-1") {
		t.Errorf("enter right after a letter landed on %q, want cache-redis-1", got)
	}
}

func TestPaletteScrollsToThePick(t *testing.T) {
	m, _ := pickModel(t, "pods")
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 20})
	if _, rows := m.tableData(); m.visibleRows() >= len(rows) {
		t.Fatal("the window is so high that it shows every pod")
	}
	highlightHit(t, m, web3, web3+" Pods · default")
	m.Update(key("enter"))
	if got := markedRow(m); !strings.Contains(got, web3) {
		t.Errorf("the highlighted row on screen is %q, want the last pod, %s", got, web3)
	}
}

func TestPaletteSaysWhenThePickIsGone(t *testing.T) {
	const pod = "api-gateway-7d9f4c8b6d-hv8qz"
	m, src := pickModel(t, "pods")
	m.runSlash(":filter redis")
	m.Update(key("down"))
	before := markedRow(m)
	highlightHit(t, m, pod, pod+" Pods · default")
	_ = src.Delete("pods", "default", pod)
	m.Update(key("enter"))
	if want := "✗ po/" + pod + " is gone"; m.toast != want {
		t.Errorf("the status line says %q, want %q", m.toast, want)
	}
	if got := markedRow(m); got != before {
		t.Errorf("the highlight is on %q, want it left on %q", got, before)
	}
}

// A selected custom resource that is gone stays selected, and its actions are
// refused, until you select another. Picking one that is gone too is not that.
func TestPalettePickThatIsGoneSelectsNothing(t *testing.T) {
	m, src := pickModel(t, "customresources")
	cr := func(name string) domain.ResourceRow {
		return domain.ResourceRow{
			Cells: []string{name, "Certificate", "cert-manager.io/v1", "9d"},
			Ref:   domain.ResourceRef{Group: "cert-manager.io", Kind: "Certificate", Name: name, UID: name},
		}
	}
	src.crs = []domain.ResourceRow{cr("api"), cr("web-1"), cr("web-2")}
	m.runSlash(":filter web")
	m.View()
	src.crs = []domain.ResourceRow{cr("api"), cr("web-2")}
	highlightHit(t, m, "api", "api Custom Resources · default")
	src.crs = []domain.ResourceRow{cr("web-2")}
	m.Update(key("enter"))
	if want := "✗ cr/api is gone"; m.toast != want {
		t.Errorf("the status line says %q, want %q", m.toast, want)
	}
	if _, cmd := m.Update(key("d")); cmd != nil {
		cmd()
	}
	if src.described != "" {
		t.Errorf("web-1 was selected and is gone, but d described %s", src.described)
	}
}

// The first look at custom resources starts a sweep of every CRD.
func TestPaletteLeavesUnopenedCustomResourcesAlone(t *testing.T) {
	m, src := pickModel(t, "pods")
	src.unopened = "customresources"
	src.crReads = 0
	highlightHit(t, m, "redis", "cache-redis-0 Pods · default")
	if src.crReads != 0 {
		t.Errorf("the palette read custom resources %d times before they were opened", src.crReads)
	}
}
