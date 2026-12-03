package layout

import "testing"

func TestTileSixPanesWide(t *testing.T) {
	tr := New(1)
	tr.SetArea(Rect{0, 0, 200, 50})
	for id := PaneID(2); id <= 6; id++ {
		if err := tr.AutoPlace(id); err != nil {
			t.Fatal(err)
		}
	}
	tr.SetFocus(4)
	if err := tr.Tile(); err != nil {
		t.Fatal(err)
	}

	rects := tr.Rects()
	xs, ys := map[int]bool{}, map[int]bool{}
	for _, r := range rects {
		xs[r.X], ys[r.Y] = true, true
	}
	if len(xs) != 3 || len(ys) != 2 {
		t.Fatalf("want 3x2 grid, got %d columns, %d rows: %v", len(xs), len(ys), rects)
	}
	if r := rects[1]; r.X != 0 || r.Y != 0 {
		t.Errorf("pane 1 not top left: %v", r)
	}
	if tr.Focus() != 4 {
		t.Errorf("focus lost: %d", tr.Focus())
	}
}

func TestTileShortLastRowStretches(t *testing.T) {
	tr := New(1)
	tr.SetArea(Rect{0, 0, 120, 60})
	for id := PaneID(2); id <= 3; id++ {
		_ = tr.AutoPlace(id)
	}
	if err := tr.Tile(); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, r := range tr.Rects() {
		total += r.W * r.H
	}
	if total != 120*60 {
		t.Errorf("grid does not cover the area: %d", total)
	}
}

func TestTileNoRoomKeepsLayout(t *testing.T) {
	tr := New(1)
	tr.SetArea(Rect{0, 0, 40, 10})
	_ = tr.Split(1, 2, SplitHorizontal)
	before := tr.Rects()
	_ = tr.Tile()
	after := tr.Rects()
	for id, r := range before {
		if after[id] != r {
			t.Errorf("pane %d moved: %v -> %v", id, r, after[id])
		}
	}
}
