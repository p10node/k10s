package vt

import (
	"fmt"
	"strings"
	"testing"
)

func historyLineText(term Terminal, i, cols int) string {
	var b strings.Builder
	for x := 0; x < cols; x++ {
		ch := term.HistoryCell(i, x).Char
		if ch == 0 {
			ch = ' '
		}
		b.WriteRune(ch)
	}
	return strings.TrimRight(b.String(), " ")
}

func TestHistoryRecordsEvictedLines(t *testing.T) {
	term := New(WithSize(40, 5))
	for i := 1; i <= 12; i++ {
		fmt.Fprintf(term, "line %d\r\n", i)
	}
	// 5-row screen: writing 12 newlines leaves lines 9..12 + empty prompt line
	// on screen, so lines 1..8 (8 lines) have scrolled into history.
	if got := term.HistoryLen(); got != 8 {
		t.Fatalf("HistoryLen() = %d, want 8", got)
	}
	if got := historyLineText(term, 0, 40); got != "line 1" {
		t.Errorf("oldest history line = %q, want %q", got, "line 1")
	}
	if got := historyLineText(term, 7, 40); got != "line 8" {
		t.Errorf("newest history line = %q, want %q", got, "line 8")
	}
}

func TestHistoryCappedAtMaxHistory(t *testing.T) {
	term := New(WithSize(40, 5))
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(term, "row-%04d\r\n", i)
	}
	if got := term.HistoryLen(); got != MaxHistory {
		t.Fatalf("HistoryLen() = %d, want %d", got, MaxHistory)
	}
	// 3000 lines written with trailing CRLF -> 2996 scrolled off top;
	// oldest retained is 2996 - 2000 + 1 = 997, newest is 2996.
	if got := historyLineText(term, 0, 40); got != "row-0997" {
		t.Errorf("oldest retained = %q, want %q", got, "row-0997")
	}
	if got := historyLineText(term, MaxHistory-1, 40); got != "row-2996" {
		t.Errorf("newest retained = %q, want %q", got, "row-2996")
	}
	if got := term.HistoryTotal(); got != 2996 {
		t.Errorf("HistoryTotal() = %d, want 2996", got)
	}
}

func TestHistoryIgnoresAltScreenAndPartialScrollRegions(t *testing.T) {
	term := New(WithSize(40, 5))
	// Enter alt screen (DECSET 1049) and write many lines.
	fmt.Fprint(term, "\x1b[?1049h")
	for i := 1; i <= 20; i++ {
		fmt.Fprintf(term, "alt-%d\r\n", i)
	}
	if got := term.HistoryLen(); got != 0 {
		t.Fatalf("alt-screen output recorded in history: HistoryLen() = %d, want 0", got)
	}
	// Leave alt screen.
	fmt.Fprint(term, "\x1b[?1049l")

	// Set a partial scroll region (rows 2..4) and scroll inside it.
	fmt.Fprint(term, "\x1b[2;4r\x1b[4;1H")
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(term, "region-%d\r\n", i)
	}
	if got := term.HistoryLen(); got != 0 {
		t.Fatalf("partial scroll region recorded in history: HistoryLen() = %d, want 0", got)
	}
}

func TestHistoryCellHandlesWiderResizeAndBounds(t *testing.T) {
	term := New(WithSize(20, 4))
	for i := 1; i <= 10; i++ {
		fmt.Fprintf(term, "short-%d\r\n", i)
	}
	term.Resize(60, 4)

	// Column past the original 20-col width returns a blank default glyph.
	g := term.HistoryCell(0, 35)
	if g.Char != ' ' || g.FG != DefaultFG || g.BG != DefaultBG {
		t.Errorf("HistoryCell(0, 35) = %+v, want blank default glyph", g)
	}
	// Out-of-range row index also returns a blank default glyph safely.
	g2 := term.HistoryCell(999, 0)
	if g2.Char != ' ' {
		t.Errorf("HistoryCell(999, 0) = %+v, want blank glyph", g2)
	}
}
