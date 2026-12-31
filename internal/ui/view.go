package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/p10node/k10s/internal/domain"
	"github.com/p10node/k10s/internal/plugin"
	"github.com/p10node/k10s/internal/theme"
)

func (m *Model) View() string {
	scanned := m.renderScannedFrame()
	if scanned == "" {
		return ""
	}
	m.lastFrame = scanned
	if m.textSel.active && !m.modalOpen() {
		if curRect, ok := m.selRectFor(m.textSel.pane); ok && curRect == m.textSel.rect {
			return m.applySelectionHighlight(scanned)
		}
	}
	return scanned
}

func (m *Model) renderScannedFrame() string {
	if m.w < 10 || m.h < 8 {
		return ""
	}
	th := m.th()
	if m.w < 72 || m.h < 22 {
		msg := fmt.Sprintf("k10s needs a terminal ≥ 72x22 (currently %dx%d)", m.w, m.h)
		b := NewBlock(m.w, m.h, th.Bg)
		return zone.Scan(b.Overlay(BlockOf(len(msg), 1, []string{
			lipgloss.NewStyle().Background(th.Bg).Foreground(th.Warn).Render(msg),
		}, th.Bg), (m.w-len(msg))/2, m.h/2).String())
	}

	l := m.layout()

	header := m.viewHeader(l)
	var mid Block
	if m.zoomed {
		mid = m.viewMain(l.mainW, l.midH)
	} else {
		mid = HJoin(
			m.viewList(l.leftW, l.midH),
			m.viewMain(l.mainW, l.midH),
			m.viewActions(l.rightW, l.midH),
		)
	}
	root := VJoin(header, mid, m.viewPrompt(l), m.viewStatus())

	if sug := m.suggestions(); len(sug) > 0 && !m.modalOpen() {
		root = m.overlaySuggestions(root, l, sug)
	}
	if m.themeOpen {
		root = m.overlayThemePicker(root)
	}
	if m.setOpen {
		root = m.overlaySettings(root)
	}
	if m.palOpen {
		root = m.overlayPalette(root)
	}
	if m.confirm != nil {
		root = m.overlayConfirm(root)
	}
	return zone.Scan(root.String())
}

// ---- header (borderless): identity + cluster totals -----------------------

func gauge(th theme.Theme, pct, width int) string {
	col := th.Ok
	switch {
	case pct >= 85:
		col = th.Err
	case pct >= 60:
		col = th.Warn
	}
	filled := pct * width / 100
	if filled > width {
		filled = width
	}
	on := lipgloss.NewStyle().Background(th.Bg).Foreground(col).Render(strings.Repeat("▰", filled))
	off := lipgloss.NewStyle().Background(th.Bg).Foreground(th.Border).Render(strings.Repeat("▱", width-filled))
	num := lipgloss.NewStyle().Background(th.Bg).Foreground(col).Render(fmt.Sprintf("%3d%%", pct))
	return on + off + " " + num
}

func (m *Model) viewHeader(l layout) Block {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}
	inner := m.w - 2

	nodes := m.src.Nodes()
	ci := m.src.ClusterInfo()

	ready := 0
	cpuSum, memSum := 0, 0
	var usedMilli, allocMilli, usedBytes, allocBytes int64
	for _, n := range nodes {
		if n.Status == "Ready" {
			ready++
		}
		cpuSum += n.CPU
		memSum += n.Mem
		usedMilli += n.CPUMilli
		allocMilli += n.CPUAllocMilli
		usedBytes += n.MemBytes
		allocBytes += n.MemAllocBytes
	}
	nn := maxi(1, len(nodes))
	cpuPct, memPct := cpuSum/nn, memSum/nn
	// Totals come from each node's own allocatable, so mixed-size clusters
	// add up to what `kubectl top node` shows rather than a per-node guess.
	usedCores, totalCores := float64(usedMilli)/1000, float64(allocMilli)/1000
	usedGiB, totalGiB := float64(usedBytes)/(1<<30), float64(allocBytes)/(1<<30)

	brand := s(th.Accent).Bold(true).Render(" ⎈ k10s")
	sep := s(th.Border).Render("  │  ")
	nodeCol := th.Ok
	if ready < nn {
		nodeCol = th.Warn
	}
	// "0/0 ready" would be a claim about a cluster we have not counted.
	// With no nodes in hand — still connecting, or nothing to connect to —
	// the header says nothing instead.
	nodeTxt := fmt.Sprintf("%d/%d ready", ready, len(nodes))
	if len(nodes) == 0 {
		nodeTxt, nodeCol = "—", th.Subtle
	}
	ctxTxt := ci.Context
	if ctxTxt == "" {
		ctxTxt = "no context"
	}
	ctxCol := th.Accent2
	// The demo says so on every frame, not once in a toast that scrolls
	// away. Everything else in this header — the version, the node count,
	// the gauges below — is sample data while this is showing.
	demoTag := ""
	if m.demoMode() {
		ctxCol = th.Warn
		demoTag = s(th.Warn).Bold(true).Render(" DEMO") +
			s(th.Subtle).Render(" sample data · :ctx to leave")
	}
	// Read-only mode is on screen for the same reason: the Actions pane is
	// shorter because of it, which must never pass for missing permissions.
	roTag := ""
	if m.readOnly {
		roTag = s(th.Warn).Bold(true).Render(" READ-ONLY")
	}
	line0 := brand + sep + s(ctxCol).Render(ctxTxt) + demoTag + roTag +
		sep + s(th.Subtle).Render("ver ") + s(th.Fg).Render(ci.Version) +
		sep + s(th.Subtle).Render("nodes ") + s(nodeCol).Render(nodeTxt)

	// Right-hand buttons: namespace, then theme. Both are clickable and
	// both say what they currently are, so the header doubles as status.
	nsPlain := "ns " + m.namespace + " ▾"
	nsBtn := m.mark("nsbtn", s(th.Subtle).Render("ns ")+s(th.Accent2).Render(m.namespace)+s(th.Subtle).Render(" ▾"))

	themePlain := "theme " + m.th().Name + " ⟳"
	themeTag := m.mark("theme", s(th.Subtle).Render("theme ")+s(th.Accent).Render(m.th().Name)+s(th.Subtle).Render(" ⟳"))

	right := nsBtn + s(th.Border).Render("  │  ") + themeTag
	rightPlain := nsPlain + "  │  " + themePlain

	gapw := inner - lipgloss.Width(line0) - lipgloss.Width(rightPlain)
	if gapw < 1 {
		gapw = 1
	}
	line0 += s(th.Bg).Render(spaces(gapw)) + right

	// Both gauges carry a direction arrow after the percentage. Only real
	// readings are tracked: with no nodes the totals are placeholders, and
	// the first reading after a reconnect must not register as a jump.
	if len(nodes) > 0 {
		m.cpuTrend.observe(cpuPct, m.anim)
		m.memTrend.observe(memPct, m.anim)
	}
	totals := s(th.Subtle).Bold(true).Render(" CPU  ") + gauge(th, cpuPct, 16) +
		s(th.Bg).Render(" ") + trendGlyph(th, th.Bg, m.cpuTrend.arrow(m.anim)) +
		s(th.Subtle).Render(fmt.Sprintf("  %.1f/%.0f cores", usedCores, totalCores)) +
		s(th.Bg).Render("    ") +
		s(th.Subtle).Bold(true).Render("MEM  ") + gauge(th, memPct, 16) +
		s(th.Bg).Render(" ") + trendGlyph(th, th.Bg, m.memTrend.arrow(m.anim)) +
		s(th.Subtle).Render(fmt.Sprintf("  %.1f/%.1f GiB", usedGiB, totalGiB))
	// nn is clamped to 1 so the averages above cannot divide by zero, which
	// with no nodes at all would print "0.0/16 cores" — a capacity figure for
	// a cluster that isn't there. Say nothing instead.
	if len(nodes) == 0 {
		totals = s(th.Subtle).Bold(true).Render(" CPU  ") + s(th.Subtle).Render("—") +
			s(th.Bg).Render("    ") +
			s(th.Subtle).Bold(true).Render("MEM  ") + s(th.Subtle).Render("—")
	}
	// s(th.Bg).Render("    ") +
	// s(th.Subtle).Render("per-node view → Resources ▸ Nodes")

	lines := []string{
		line0,
		"",
		totals,
		s(th.Border).Render(spaces(1) + strings.Repeat("╌", maxi(1, inner))),
	}
	return BlockOf(m.w, l.headerH, lines, th.Bg)
}

// ---- left: resource list + search box --------------------------------------

func (m *Model) viewList(w, h int) Block {
	th := m.th()
	if w == 0 {
		return Block{W: 0, H: h, Lines: make([]string, h)}
	}
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}
	inner := w - 2
	focused := m.focus == focusList
	f := m.filtered()
	ks := m.kinds()

	groups := m.groupOrder()
	groupIdx := func(name string) int {
		for gi, g := range groups {
			if g == name {
				return gi
			}
		}
		return 0
	}

	// One skeleton, shared with the scrolling code (listEntries), so what is
	// drawn and what the scroll offset counts are the same lines.
	entries := m.listEntries()
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		switch {
		case e.kind < 0 && e.group == "":
			lines = append(lines, "")
		case e.group != "":
			lines = append(lines, m.mark(fmt.Sprintf("grp:%d", groupIdx(e.group)),
				padBG(m.groupHeader(e.group, e.folded, inner), inner, th.Bg)))
		default:
			lines = append(lines, m.kindRow(ks[e.kind], e.kind, inner))
		}
	}
	if len(f) == 0 {
		lines = append(lines, s(th.Subtle).Render(" no match"))
	}

	// No search box here: the list is type-to-filter, so a permanent box was
	// two wasted rows. The active filter shows in the panel title instead.
	//
	// The window comes from the pane's own scroll offset: the wheel moves it
	// freely, and the selection only drags it along far enough to stay
	// visible (syncListScroll). Re-centring on the selection every frame
	// would fight the wheel for control of the pane.
	avail := h - 2
	total := len(lines)
	top := m.listTop(total)
	if total > avail {
		lines = lines[top:clamp(top+avail, top, total)]
	} else {
		top = 0
	}
	for len(lines) < avail {
		lines = append(lines, "")
	}

	title := "Resources"
	if m.search != "" {
		title += " · " + m.search
	}
	tag, tagPlain := "", ""
	// A pane that scrolls has to say so, or the wheel is a feature nobody
	// finds. The arrows show which way there is more.
	more := ""
	if top > 0 {
		more += "↑"
	}
	if top+avail < total {
		more += "↓"
	}
	if focused || m.search != "" {
		tagPlain = fmt.Sprintf("%d/%d", len(f), len(ks))
	}
	if more != "" {
		if tagPlain != "" {
			tagPlain += " "
		}
		tagPlain += more
	}
	if tagPlain != "" {
		tag = s(th.Subtle).Render(tagPlain)
	}

	return Panel(th, PanelOpts{Title: title, Tag: tag, TagPlain: tagPlain, Focused: focused, W: w, H: h}, lines)
}

// kindRow renders one kind in the Resources pane: its name, the badge count
// when the backend knows it, and the selection highlight.
func (m *Model) kindRow(r domain.Kind, idx, inner int) string {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}

	// A lazily-watching backend only knows counts for kinds already opened;
	// show nothing rather than a misleading 0.
	count := ""
	if n := m.src.RowCount(r.Key, m.namespace); n != domain.CountUnknown {
		count = strconv.Itoa(n)
	}
	label := trunc(r.Name, inner-4-len(count))
	gap := inner - 3 - lipgloss.Width(label) - len(count)
	if gap < 1 {
		gap = 1
	}

	var row string
	if idx == m.resIdx {
		sel := lipgloss.NewStyle().Background(th.SelBg)
		row = sel.Foreground(th.Accent).Render(" ▸ ") +
			sel.Foreground(th.SelFg).Bold(true).Render(label) +
			sel.Render(spaces(gap)) +
			sel.Foreground(th.Accent2).Render(count)
	} else {
		row = s(th.Bg).Render("   ") + s(th.Fg).Render(label) +
			s(th.Bg).Render(spaces(gap)) + s(th.Subtle).Render(count)
	}
	return m.mark(fmt.Sprintf("res:%d", idx), padBG(row, inner, colorOf(idx == m.resIdx, th.SelBg, th.Bg)))
}

// groupHeader renders one Resources-pane group line: a chevron saying which
// way it folds, and — when it is folded — how many kinds are hidden inside,
// plus the selection marker if the kind you are looking at is one of them.
// Without that marker a folded group would silently swallow "where am I".
func (m *Model) groupHeader(group string, folded bool, inner int) string {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}

	holdsCursor := false
	for _, i := range m.groupKinds(group) {
		if i == m.resIdx {
			holdsCursor = true
			break
		}
	}

	chevron, label := "▾", th.Subtle
	if folded {
		chevron = "▸"
		if holdsCursor {
			label = th.Accent2
		}
	}
	chevCol := th.Border
	if folded && holdsCursor {
		chevCol = th.Accent
	}

	row := s(chevCol).Render(" "+chevron+" ") + s(label).Bold(true).Render(strings.ToUpper(group))
	if !folded {
		return row
	}
	tag := strconv.Itoa(len(m.groupKinds(group)))
	gap := inner - lipgloss.Width(row) - len(tag) - 1
	if gap < 1 {
		gap = 1
	}
	// Subtle, not Border: this is a count you are meant to read, and the
	// border colour is for the lines around the panel.
	return row + s(th.Bg).Render(spaces(gap)) + s(th.Subtle).Render(tag)
}

func colorOf(cond bool, a, b lipgloss.Color) lipgloss.Color {
	if cond {
		return a
	}
	return b
}

// ---- center: table / text -------------------------------------------------

// fitCols sizes the visible columns for avail cells. Columns are dropped from
// the right (never the first one) before the name column gets crushed.
func fitCols(cols []string, rows [][]string, avail, gap int) ([]int, []int) {
	keep := make([]int, len(cols))
	for i := range keep {
		keep[i] = i
	}
	for {
		w, ok := tryFit(cols, rows, keep, avail, gap)
		if ok || len(keep) <= 2 {
			return w, keep
		}
		keep = keep[:len(keep)-1]
	}
}

func tryFit(cols []string, rows [][]string, keep []int, avail, gap int) ([]int, bool) {
	n := len(keep)
	nat := make([]int, n)
	min := make([]int, n)
	for k, ci := range keep {
		nat[k] = len(cols[ci])
		for _, r := range rows {
			if ci < len(r) && len(r[ci]) > nat[k] {
				nat[k] = len(r[ci])
			}
		}
		m := 7
		if ci == 0 {
			m = 18
		}
		if cols[ci] == "NAMESPACE" {
			m = 9 // short values (kube-system, cert-manager…); leave room for NAME
		}
		if m > nat[k] {
			m = nat[k]
		}
		min[k] = m
	}
	total := gap * (n - 1)
	for _, x := range nat {
		total += x
	}
	for total > avail {
		bi, bv := -1, 0
		for i := range nat {
			if nat[i] > min[i] && nat[i] > bv {
				bi, bv = i, nat[i]
			}
		}
		if bi < 0 {
			return nat, false
		}
		nat[bi]--
		total--
	}
	return nat, true
}

var statusColors = map[string]string{
	"Running": "ok", "Ready": "ok", "Active": "ok", "Bound": "ok", "True": "ok", "Normal": "ok",
	"Completed": "subtle", "False": "subtle", "<none>": "subtle", "-": "subtle",
	"Pending": "warn", "Terminating": "warn", "ContainerCreating": "warn", "Warning": "warn", "NotReady": "err",
	"CrashLoopBackOff": "err", "Error": "err", "ImagePullBackOff": "err", "Failed": "err", "Evicted": "err",
}

func cellColor(th theme.Theme, v string, def lipgloss.Color) lipgloss.Color {
	if strings.Contains(v, "SchedulingDisabled") {
		return th.Warn
	}
	switch statusColors[v] {
	case "ok":
		return th.Ok
	case "warn":
		return th.Warn
	case "err":
		return th.Err
	case "subtle":
		return th.Subtle
	}
	if strings.Contains(v, "/") && len(v) <= 7 {
		parts := strings.SplitN(v, "/", 2)
		if len(parts) == 2 && parts[0] != parts[1] {
			return th.Warn
		}
	}
	return def
}

func (m *Model) viewMain(w, h int) Block {
	th := m.th()
	focused := m.focus == focusMain || m.focus == focusMainSearch || m.focus == focusLogSearch
	inner := w - 2

	zoomPlain := "[ zoom ]"
	zoomLbl := "zoom"
	if m.zoomed {
		zoomPlain, zoomLbl = "[ restore ]", "restore"
	}
	tagStyle := lipgloss.NewStyle().Background(th.Bg).Foreground(th.Accent2)
	brk := lipgloss.NewStyle().Background(th.Bg).Foreground(th.Border)
	zoomTag := m.mark("zoom", brk.Render("[ ")+tagStyle.Render(zoomLbl)+brk.Render(" ]"))

	// The first connection takes over the panel: k10s is on screen from the
	// first frame, so this is where "we are still reaching the cluster"
	// gets said — never a blank terminal before the program starts.
	if m.connecting {
		body := make([]string, 0, h-2)
		body = append(body, "")
		body = append(body, m.connectingLines(inner)...)
		return Panel(th, PanelOpts{
			Title: "Connecting", Tag: zoomTag, TagPlain: zoomPlain,
			Focused: focused, W: w, H: h,
		}, body)
	}

	// An action in flight takes over the panel: pressing a key must visibly
	// do something, even for actions whose only result is a toast.
	if m.busy {
		body := make([]string, 0, h-2)
		body = append(body, "")
		body = append(body, m.busyLines(inner)...)
		return Panel(th, PanelOpts{
			Title: m.busyLabel, Tag: zoomTag, TagPlain: zoomPlain,
			Focused: focused, W: w, H: h,
		}, body)
	}

	if m.mode == modeShell {
		detach := m.mark("close", brk.Render("[ ")+
			lipgloss.NewStyle().Background(th.Bg).Foreground(th.Err).Render("detach")+brk.Render(" ]"))
		return Panel(th, PanelOpts{
			Title: "shell · " + m.shellName,
			Tag:   detach + brk.Render(" ") + zoomTag, TagPlain: "[ detach ] " + zoomPlain,
			Focused: focused, W: w, H: h,
		}, m.shellBody(inner, h-2))
	}

	if m.mode == modeContexts {
		return Panel(th, PanelOpts{
			Title: "Kube context · enter reconnects",
			Tag:   zoomTag, TagPlain: zoomPlain, Focused: focused, W: w, H: h,
		}, m.contextBody(inner, h-2))
	}

	if m.mode == modeText || m.mode == modeLogs {
		closeTag := m.mark("close", brk.Render("[ ")+lipgloss.NewStyle().Background(th.Bg).Foreground(th.Err).Render("close")+brk.Render(" ]"))
		body := m.textBody(inner, h-2)
		if m.mode == modeLogs {
			body = m.logBody(inner, h-2)
		}
		return Panel(th, PanelOpts{
			Title: m.textTitle, Tag: closeTag + brk.Render(" ") + zoomTag,
			TagPlain: "[ close ] " + zoomPlain, Focused: focused, W: w, H: h,
		}, body)
	}

	// No cluster: the panel says so and lists the way in. This comes after
	// the modes above on purpose — :ctx and /setup are exactly what you
	// reach for from here, so they must still be able to take the panel.
	if m.offline {
		return Panel(th, PanelOpts{
			Title: "No cluster", Tag: zoomTag, TagPlain: zoomPlain,
			BorderCol: th.Warn, Focused: focused, W: w, H: h,
		}, m.noClusterLines(inner))
	}

	nsLabel := m.namespace
	if nsLabel == domain.AllNamespaces {
		nsLabel = "all namespaces"
	}

	// The search box only takes space while it's actually in use. Reserving
	// two rows permanently cost two rows of data on every screen for a box
	// that is empty most of the time.
	searching := m.focus == focusMainSearch || m.rowSearch != ""

	bodyH := h - 2
	if searching {
		bodyH -= 2
	}
	if bodyH < 1 {
		bodyH = 1
	}
	body := m.tableBody(inner, bodyH)
	for len(body) < bodyH {
		body = append(body, "")
	}
	if searching {
		body = append(body, lipgloss.NewStyle().Background(th.Bg).Foreground(th.Border).Render(strings.Repeat("╌", inner)))
		body = append(body, m.tableSearchBox(inner))
	}

	// A cluster-scoped kind ignores the namespace entirely, so naming one in
	// its title only suggests a filter that isn't there — "ClusterRoles ·
	// default" reads as though switching namespace would change the rows.
	title := m.res().Name
	if m.res().Namespaced {
		title += " · " + nsLabel
	}
	if m.rowSearch != "" {
		title += " · find: " + m.rowSearch
	}

	// Advertise the find key next to zoom, since there is no visible search
	// box to hint at it any more.
	tag, tagPlain := zoomTag, zoomPlain
	if !searching {
		findHint := m.mark("tablesearch", brk.Render("[ ")+tagStyle.Render("f")+
			lipgloss.NewStyle().Background(th.Bg).Foreground(th.Subtle).Render(" to search")+brk.Render(" ]"))
		tag = findHint + brk.Render(" ") + zoomTag
		tagPlain = "[ f to search ] " + zoomPlain
	}

	return Panel(th, PanelOpts{
		Title: title,
		Tag:   tag, TagPlain: tagPlain, Focused: focused, W: w, H: h,
	}, body)
}

// tableSearchBox renders the main panel's own row-search box, mirroring the
// Resources pane's search box but scoped to the table currently on screen.
func (m *Model) tableSearchBox(inner int) string {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}
	focused := m.focus == focusMainSearch
	qCol, curCol := th.Subtle, th.Border
	if focused {
		qCol, curCol = th.Fg, th.Accent
	}
	total := m.tableTotal()
	cnt := ""
	if focused || m.rowSearch != "" {
		_, rows := m.tableData()
		cnt = fmt.Sprintf("%d/%d", len(rows), total)
	}
	row := s(th.Accent).Render(" / ") + s(qCol).Render(trunc(m.rowSearch, inner-6-len(cnt)))
	if focused {
		row += s(curCol).Render("█")
	} else if m.rowSearch == "" {
		row += s(th.Subtle).Render(trunc("press f to search rows…", inner-5))
	}
	if cnt != "" {
		gap := inner - lipgloss.Width(row) - len(cnt) - 1
		if gap < 1 {
			gap = 1
		}
		row += s(th.Bg).Render(spaces(gap)) + s(th.Subtle).Render(cnt)
	}
	return m.mark("tablesearch", padBG(row, inner, th.Bg))
}

func (m *Model) textBody(inner, rows int) []string {
	th := m.th()
	out := make([]string, 0, rows)
	end := clamp(m.textTop+rows, 0, len(m.textLines))
	for i := m.textTop; i < end; i++ {
		ln := m.textLines[i]
		col := th.Fg
		switch {
		case strings.Contains(ln, "ERROR"), strings.Contains(ln, "Warning"):
			col = th.Err
		case strings.Contains(ln, "WARN"):
			col = th.Warn
		}
		if strings.HasPrefix(ln, "  ") && strings.Contains(ln, ":") {
			col = th.Subtle
		}
		out = append(out, lipgloss.NewStyle().Background(th.Bg).Foreground(col).Render(" "+trunc(ln, inner-1)))
	}
	if len(m.textLines) > rows {
		pctScrolled := (m.textTop + rows) * 100 / len(m.textLines)
		bar := lipgloss.NewStyle().Background(th.Bg).Foreground(th.Subtle).
			Render(fmt.Sprintf(" %d/%d  %d%%  ↑↓ scroll · esc close", end, len(m.textLines), pctScrolled))
		if len(out) == rows {
			out[rows-1] = bar
		}
	}
	return out
}

func (m *Model) tableBody(inner, rows int) []string {
	th := m.th()
	nameCol := "NAME"
	if m.res().Key == "events" {
		nameCol = "OBJECT"
	}
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}
	const gap = 2
	cols, allRows := m.tableData()

	// Left gutter: selection marker + a dim 1-based row number, so rows can
	// be referred to ("the 12th one") and position is obvious while
	// scrolling. Sized to the widest number actually present.
	numW := len(strconv.Itoa(maxi(1, len(allRows))))
	numW = clamp(numW, 2, 5)
	gutter := numW + 3 // "▌" + space + digits + space

	// Usage columns get a trailing " ▲"/" ▼" (see trend.go). The arrow is
	// laid out as part of the cell, so the column is sized with two extra
	// cells and never jitters as arrows come and go.
	nameIdx, nsIdx, hasMetric := -1, -1, false
	metric := make([]bool, len(cols))
	for ci, c := range cols {
		switch {
		case c == nameCol:
			nameIdx = ci
		case c == "NAMESPACE":
			nsIdx = ci
		case metricColumn(c):
			metric[ci], hasMetric = true, true
		}
	}
	sized := allRows
	if hasMetric {
		sized = make([][]string, len(allRows))
		for i, row := range allRows {
			r := append([]string(nil), row...)
			for ci := range r {
				if ci < len(metric) && metric[ci] {
					r[ci] += "  "
				}
			}
			sized[i] = r
		}
	}
	widths, keep := fitCols(cols, sized, inner-gutter, gap)
	arrowFor := func(row []string, ci int) int {
		if nameIdx < 0 || nameIdx >= len(row) || ci >= len(row) || !metric[ci] {
			return 0
		}
		v, ok := metricValue(row[ci])
		if !ok {
			return 0
		}
		ns := ""
		if nsIdx >= 0 && nsIdx < len(row) {
			ns = row[nsIdx]
		} else {
			ns = m.namespace
		}
		t := m.rowTrend(m.res().Key, ns, row[nameIdx], cols[ci])
		t.observe(v, m.anim)
		return t.arrow(m.anim)
	}

	var hdr strings.Builder
	hdr.WriteString(s(th.Bg).Render(spaces(gutter)))
	for k, ci := range keep {
		hdr.WriteString(s(th.Subtle).Bold(true).Render(fmt.Sprintf("%-*s", widths[k], trunc(cols[ci], widths[k]))))
		if k < len(keep)-1 {
			hdr.WriteString(s(th.Bg).Render(spaces(gap)))
		}
	}
	out := []string{hdr.String(), s(th.Border).Render(strings.Repeat("╌", inner))}

	visible := rows - 2
	if visible < 1 {
		visible = 1
	}
	m.rowScroll = clamp(m.rowScroll, 0, maxi(0, len(allRows)-visible))
	end := clamp(m.rowScroll+visible, 0, len(allRows))

	for i := m.rowScroll; i < end; i++ {
		row := allRows[i]
		sel := i == m.rowIdx
		bg := th.Bg
		base := th.Fg
		if sel {
			bg, base = th.SelBg, th.SelFg
		}
		st := func(c lipgloss.Color) lipgloss.Style {
			return lipgloss.NewStyle().Background(bg).Foreground(c)
		}
		var b strings.Builder
		// Gutter: marker, then the dim row number.
		if sel {
			b.WriteString(st(th.Accent).Render("▌"))
		} else {
			b.WriteString(st(bg).Render(" "))
		}
		numCol := th.Border
		if sel {
			numCol = th.Accent2
		}
		b.WriteString(st(bg).Render(" "))
		b.WriteString(st(numCol).Render(fmt.Sprintf("%*d", numW, i+rowNumBase(m.res().Key))))
		b.WriteString(st(bg).Render(" "))

		for k, ci := range keep {
			v := ""
			if ci < len(row) {
				v = row[ci]
			}
			col := cellColor(th, v, base)
			if ci < len(cols) && cols[ci] == "NAMESPACE" {
				col = th.Accent2
			}
			cell := fmt.Sprintf("%-*s", widths[k], trunc(v, widths[k]))
			switch {
			case ci < len(cols) && cols[ci] == nameCol && sel:
				b.WriteString(st(col).Bold(true).Render(cell))
			case ci < len(metric) && metric[ci] && widths[k] > 2:
				// Value, then the arrow in the two reserved cells.
				cell = fmt.Sprintf("%-*s", widths[k]-2, trunc(v, widths[k]-2))
				b.WriteString(st(col).Render(cell))
				b.WriteString(st(bg).Render(" "))
				b.WriteString(trendGlyph(th, bg, arrowFor(row, ci)))
			default:
				b.WriteString(st(col).Render(cell))
			}
			if k < len(keep)-1 {
				b.WriteString(st(bg).Render(spaces(gap)))
			}
		}
		out = append(out, m.mark(fmt.Sprintf("row:%d", i), padBG(b.String(), inner, bg)))
	}
	if len(allRows) == 0 {
		loadErr := m.kindLoadError()
		switch {
		case loadErr != nil:
			out = append(out, m.loadErrorLines(inner, loadErr)...)
		case m.kindLoading():
			// Distinguish "still fetching" from "genuinely empty" — showing
			// "no resources found" during the first list is a lie.
			out = append(out, "")
			out = append(out, m.loadingLines(inner)...)
		case m.rowSearch != "":
			out = append(out, s(th.Subtle).Render(fmt.Sprintf("   no rows match %q", m.rowSearch)))
		default:
			out = append(out, s(th.Subtle).Render("   no resources found"))
		}
	}
	return out
}

// ---- right: quick actions -------------------------------------------------

func (m *Model) viewActions(w, h int) Block {
	th := m.th()
	if w == 0 {
		return Block{W: 0, H: h, Lines: make([]string, h)}
	}
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}
	inner := w - 2
	if m.mode == modeContexts {
		lines := []string{
			s(th.Subtle).Render(" context picker"),
			s(th.Border).Render(strings.Repeat("╌", inner)),
			s(th.Subtle).Render(" actions paused"),
			s(th.Accent).Render(" [enter] reconnect"),
		}
		return Panel(th, PanelOpts{Title: "Actions", Focused: false, W: w, H: h}, lines)
	}
	r := m.res()

	// With no cluster there is no object under the cursor, so every action
	// in this pane would be a button that only produces an error. The pane
	// says what is missing instead.
	if m.offline {
		return Panel(th, PanelOpts{Title: "Actions", Focused: false, W: w, H: h}, []string{
			s(th.Subtle).Render(" " + trunc("no cluster", inner-1)),
			s(th.Border).Render(strings.Repeat("╌", inner)),
			s(th.Subtle).Render(" " + trunc("nothing to act on", inner-1)),
			"",
			s(th.Accent2).Render(" r") + s(th.Subtle).Render(trunc("  retry", inner-3)),
			s(th.Accent2).Render(" /setup") + s(th.Subtle).Render(trunc("  guide", inner-8)),
		})
	}

	lines := []string{
		s(th.Subtle).Render(" " + trunc(r.Short+"/"+m.curName(), inner-1)),
		s(th.Border).Render(strings.Repeat("╌", inner)),
	}
	// While logs are open, their own keys come first: nothing else on
	// screen says that scrolling up pauses the stream.
	if m.mode == modeLogs {
		for _, c := range m.logControls() {
			row := s(th.Border).Render(" [") + s(th.Accent2).Render(c.key) + s(th.Border).Render("] ") +
				s(th.Fg).Render(trunc(c.label, inner-lipgloss.Width(c.key)-5))
			lines = append(lines, m.mark("log:"+c.id, padBG(row, inner, th.Bg)))
		}
		lines = append(lines, s(th.Border).Render(strings.Repeat("╌", inner)))
	}
	// Only actions that actually apply to the selected kind are listed —
	// a pane of greyed-out rows is noise, and the list is short enough that
	// its contents change legibly as you move between kinds.
	shown := make([]Action, 0, len(Actions))
	for _, a := range Actions {
		if m.offers(r, a.ID) {
			shown = append(shown, a)
		}
	}

	sepDone := false
	for _, a := range shown {
		if a.Risky && !sepDone {
			lines = append(lines, s(th.Border).Render(strings.Repeat("╌", inner)))
			sepDone = true
		}

		// Three visual states so the pane responds to the pointer: normal,
		// hovered (pointer is over it), and flashed (just clicked — lit
		// briefly so the click is acknowledged even when the action only
		// produces a toast).
		flashed := m.flashAct == a.ID
		hovered := m.hoverAct == a.ID && !flashed

		bg := th.Bg
		keyCol, labCol := th.Accent, th.Fg
		if a.Risky {
			keyCol, labCol = th.Err, th.Err
		}
		switch {
		case flashed:
			bg = th.Accent
			keyCol, labCol = th.Bg, th.Bg
			if a.Risky {
				bg = th.Err
			}
		case hovered:
			bg = th.SelBg
			labCol = th.SelFg
			if a.Risky {
				labCol = th.Err
			}
		}
		st := func(c lipgloss.Color) lipgloss.Style {
			return lipgloss.NewStyle().Background(bg).Foreground(c)
		}

		label := a.Label
		if a.ID == domain.ACordon && strings.Contains(rowStatus(m), "SchedulingDisabled") {
			label = "Uncordon"
		}
		marker := " "
		if hovered || flashed {
			marker = "▌"
		}
		row := st(keyCol).Render(marker) + st(th.Border).Render("[") + st(keyCol).Render(a.Key) + st(th.Border).Render("] ") +
			st(labCol).Bold(flashed).Render(trunc(label, inner-6))
		lines = append(lines, m.mark("act:"+a.ID, padBG(row, inner, bg)))
	}
	plugins := m.availablePlugins()
	if len(plugins) > 0 {
		lines = append(lines, s(th.Border).Render(strings.Repeat("╌", inner)))
	}
	for _, item := range plugins {
		shortcut := plugin.NormalizeShortcut(item.ShortCut)
		keyCol, labelCol := th.Accent2, th.Fg
		if item.Dangerous {
			keyCol, labelCol = th.Err, th.Err
		}
		row := s(th.Border).Render(" [") + s(keyCol).Render(shortcut) + s(th.Border).Render("] ") +
			s(labelCol).Render(trunc(pluginLabel(item), inner-len(shortcut)-5))
		lines = append(lines, m.mark("plugin:"+item.Name, padBG(row, inner, th.Bg)))
	}
	return Panel(th, PanelOpts{Title: "Actions", Focused: false, W: w, H: h}, lines)
}

// ---- bottom: prompt + status ---------------------------------------------

// inputView is the text input's View with its trailing run of plain spaces
// painted in PlaceholderStyle. bubbles (since v0.21.1) pads a placeholder
// with spaces that carry no style, so they would show the terminal's own
// background rather than the input's, as they did up to v0.21.0.
func (m *Model) inputView() string {
	v := m.input.View()
	t := strings.TrimRight(v, " ")
	if pad := len(v) - len(t); pad > 0 {
		t += m.input.PlaceholderStyle.Inline(true).Render(strings.Repeat(" ", pad))
	}
	return t
}

func (m *Model) viewPrompt(l layout) Block {
	th := m.th()
	focused := m.focus == focusPrompt
	inner := m.w - 2

	var caret, modeTag, modePlain, title, placeholder string
	sBg := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}
	if m.pmode == promptAI && !aiDisabled {
		caret = sBg(th.Accent2).Bold(true).Render(" ✦ ")
		modePlain = "[ AI · " + m.cfg.model + " ]"
		modeTag = m.mark("aimode", sBg(th.Border).Render("[ ")+sBg(th.Accent2).Render("AI · "+m.cfg.model)+sBg(th.Border).Render(" ]"))
		title = "Prompt"
		if focused {
			title = "Prompt · plain text → AI · /commands still work · esc close"
		}
		placeholder = "ask about your cluster…   ·   /settings to change provider/model"
	} else {
		caret = sBg(th.Accent).Bold(true).Render(" ❯ ")
		modePlain = "[ CMD ]"
		modeTag = m.mark("aimode", sBg(th.Border).Render("[ ")+sBg(th.Accent).Render("CMD")+sBg(th.Border).Render(" ]"))
		title = "Command"
		if focused {
			title = "Command · enter run · esc close"
		}
		placeholder = "kubectl get pods -A · :po · :ns · /help"
	}

	m.input.Placeholder = placeholder
	m.input.Width = inner - 5
	m.input.TextStyle = lipgloss.NewStyle().Background(th.Bg).Foreground(th.Fg)
	m.input.PlaceholderStyle = lipgloss.NewStyle().Background(th.Bg).Foreground(th.Subtle)
	m.input.Cursor.Style = lipgloss.NewStyle().Background(th.Accent).Foreground(th.Bg)

	zoomLbl, zoomPlainTag := "grow", "[ grow ]"
	if m.promptZoom {
		zoomLbl, zoomPlainTag = "shrink", "[ shrink ]"
	}
	zoomTag := m.mark("promptzoom",
		sBg(th.Border).Render("[ ")+sBg(th.Accent2).Render(zoomLbl)+sBg(th.Border).Render(" ]"))

	var body []string
	if m.promptZoom {
		// A tall box is only worth the space if it actually shows the whole
		// command, so the value wraps across the rows rather than scrolling
		// sideways in a one-line field.
		body = m.zoomedPromptBody(caret, inner, l.promptH-2)
	} else {
		body = []string{m.mark("prompt", padBG(caret+m.inputView(), inner, th.Bg))}
	}

	return Panel(th, PanelOpts{
		Title: title, Tag: zoomTag + sBg(th.Border).Render(" ") + modeTag,
		TagPlain: zoomPlainTag + " " + modePlain,
		Focused:  focused, W: m.w, H: l.promptH,
	}, body)
}

func (m *Model) viewStatus() Block {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}
	dot, dotCol := " ● ", th.Accent2
	if m.mouseOff {
		// Make copy-mode unmistakable: clicking is dead while it's on.
		dot, dotCol = " ✂ ", th.Warn
	}
	left := s(dotCol).Render(dot) + s(th.Fg).Render(trunc(m.toast, m.w/2))
	hints := "tab panes · enter open · ctrl+p search · f find · z zoom · ctrl+s copy · q quit"
	right := s(th.Subtle).Render(trunc(hints, m.w/2-2)) + s(th.Bg).Render(" ")
	rightPlain := trunc(hints, m.w/2-2)

	// A waiting release earns one clickable badge and nothing more: the
	// toast that announced it scrolls away, and there is no other place that
	// keeps saying so.
	if badge := m.updateBadge(); badge != "" {
		right = zone.Mark("updbtn", s(th.Accent2).Bold(true).Render(" "+badge+" ")) +
			s(th.Border).Render("│ ") + right
		rightPlain = " " + badge + " │ " + rightPlain
	}

	gapw := m.w - lipgloss.Width(dot) - lipgloss.Width(trunc(m.toast, m.w/2)) - lipgloss.Width(rightPlain) - 1
	if gapw < 1 {
		gapw = 1
	}
	return BlockOf(m.w, 1, []string{left + s(th.Bg).Render(spaces(gapw)) + right}, th.Bg)
}

// ---- overlays --------------------------------------------------------------

func (m *Model) overlaySuggestions(root Block, l layout, sug []SlashCommand) Block {
	th := m.th()
	w := 62
	if w > m.w-6 {
		w = m.w - 6
	}
	inner := w - 2

	// Only a screenful is drawn, but every match stays reachable: the window
	// follows the highlight, and the tag says how far down the list it is.
	cur := clamp(m.sugIdx, 0, len(sug)-1)
	top := m.sugTop(len(sug))
	shown := sug[top:clamp(top+m.sugRows(), top, len(sug))]

	var body []string
	for off, c := range shown {
		i := top + off
		selected := i == cur
		bg := th.Bg
		if selected {
			bg = th.SelBg
		}
		st := func(col lipgloss.Color) lipgloss.Style {
			return lipgloss.NewStyle().Background(bg).Foreground(col)
		}
		lead := "  "
		if selected {
			lead = "▸ "
		}
		row := st(th.Accent).Render(lead) + st(th.Accent).Bold(true).Render(c.Name)
		// The spelled-out name next to the short one, so ":po" and ":pods"
		// are visibly the same command rather than two things to remember.
		// Same accent as the name it belongs to, just not bold — th.Border
		// is the colour of box lines and left it barely legible.
		if c.Full != "" && c.Full != c.Name {
			row += st(bg).Render(" ") + st(th.Accent).Render(c.Full)
		}
		if c.Args != "" {
			row += st(bg).Render(" ") + st(th.Accent2).Render(c.Args)
		}
		desc := trunc(c.Desc, inner-lipgloss.Width(row)-3)
		gap := inner - lipgloss.Width(row) - lipgloss.Width(desc) - 1
		if gap < 1 {
			gap = 1
		}
		row += st(bg).Render(spaces(gap)) + st(th.Subtle).Render(desc) + st(bg).Render(" ")
		body = append(body, zone.Mark(fmt.Sprintf("sug:%d", i), padBG(row, inner, bg)))
	}

	h := len(body) + 2
	title := "cluster commands  /"
	if v := m.input.Value(); v != "" && v[0] == ':' {
		title = "k10s commands  :"
	}
	tag, tagPlain := "", ""
	if len(shown) < len(sug) {
		tagPlain = fmt.Sprintf("%d/%d", cur+1, len(sug))
		if top > 0 {
			tagPlain = "↑ " + tagPlain
		}
		if top+len(shown) < len(sug) {
			tagPlain += " ↓"
		}
		tag = lipgloss.NewStyle().Background(th.Bg).Foreground(th.Subtle).Render(tagPlain)
	}
	box := Panel(th, PanelOpts{Title: title, Tag: tag, TagPlain: tagPlain, W: w, H: h, Focused: true}, body)
	y := l.promptY - h + 1
	if y < 0 {
		y = 0
	}
	return root.Overlay(box, 1, y)
}

func (m *Model) overlayConfirm(root Block) Block {
	th := m.th()
	c := m.confirm
	accent := th.Accent
	if c.danger {
		accent = th.Err
	}
	s := func(col lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(col)
	}

	w := 58
	if w > m.w-8 {
		w = m.w - 8
	}
	inner := w - 2

	body := []string{""}
	for _, ln := range c.message {
		body = append(body, s(th.Fg).Render("  "+trunc(ln, inner-3)))
	}
	body = append(body, "")

	// A notice has nothing to decline, so it gets one button — offering
	// "Cancel" against a statement of fact only invites the question of
	// what cancelling it would do.
	okPlain, noPlain := "  Enter · Confirm  ", "  Esc · Cancel  "
	if c.notice {
		okPlain, noPlain = "  Enter · OK  ", ""
	}
	ok := zone.Mark("cf:ok", lipgloss.NewStyle().Background(accent).Foreground(th.Bg).Bold(true).Render(okPlain))
	btnGap := 2
	row := ok
	if noPlain != "" {
		no := zone.Mark("cf:no", lipgloss.NewStyle().Background(th.Border).Foreground(th.Fg).Render(noPlain))
		row = ok + s(th.Bg).Render(spaces(btnGap)) + no
	} else {
		btnGap = 0
	}
	pre := (inner - len(okPlain) - len(noPlain) - btnGap) / 2
	if pre < 1 {
		pre = 1
	}
	body = append(body, s(th.Bg).Render(spaces(pre))+row)
	body = append(body, "")

	h := len(body) + 2
	border := th.Accent
	if c.danger {
		border = th.Err
	}
	mark := "⚠  "
	if c.notice {
		mark = "ⓘ  "
	}
	box := Panel(th, PanelOpts{
		Title: mark + c.title, Focused: true, W: w, H: h, BorderCol: border,
	}, body)

	return root.Overlay(box, (m.w-w)/2, (m.h-h)/2)
}

// rowNumBase is the number given to the first row of a table. Normally 1,
// but the Namespaces table leads with the synthetic "all" entry, which is
// numbered 0 so the real namespaces below it are 1..N — matching the count
// the sidebar shows for the kind.
func rowNumBase(kindKey string) int {
	if kindKey == "namespaces" {
		return 0
	}
	return 1
}

// zoomedPromptBody lays the command out over the tall box: the live input on
// the first row (so the caret still blinks where you type) and the rest of
// the value wrapped underneath, which is the point of growing the box.
func (m *Model) zoomedPromptBody(caret string, inner, rows int) []string {
	th := m.th()
	s := func(c lipgloss.Color) lipgloss.Style {
		return lipgloss.NewStyle().Background(th.Bg).Foreground(c)
	}

	textW := maxi(8, inner-4)
	segs := wrapLine(m.input.Value(), textW)

	out := make([]string, 0, rows)
	// Row 1 stays the real textinput so editing and the caret behave
	// normally; the wrap below is a read-only continuation.
	out = append(out, m.mark("prompt", padBG(caret+m.inputView(), inner, th.Bg)))
	if len(segs) > 1 {
		for _, seg := range segs[1:] {
			if len(out) >= rows-1 {
				break
			}
			out = append(out, padBG(s(th.Bg).Render("   ")+s(th.Fg).Render(seg), inner, th.Bg))
		}
	}
	for len(out) < rows-1 {
		out = append(out, "")
	}

	hint := " ctrl+z shrink · esc back · enter run"
	if m.pmode == promptAI && !aiDisabled {
		hint = " ctrl+z shrink · esc back · enter ask " + m.cfg.model
	}
	out = append(out, padBG(s(th.Subtle).Render(trunc(hint, inner)), inner, th.Bg))
	return out
}
