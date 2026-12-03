package layout

import (
	"math"
	"slices"
)

// Tile rebuilds the tree as an even grid of rows, keeping the panes in tree
// order (left to right, top to bottom). Of all row/column counts that fit,
// it picks the one with the fewest empty cells and, among those, the cells
// closest to square (a cell is about twice as tall as wide). A shorter last
// row stretches its panes to the full width. Focus is kept; zoom is left.
func (t *Tree) Tile() error {
	ids := t.Panes()
	if len(ids) < 2 {
		return nil
	}

	type grid struct {
		cols int
		cost float64
	}
	n := len(ids)
	var grids []grid
	for cols := 1; cols <= n; cols++ {
		rows := (n + cols - 1) / cols
		if (n+rows-1)/rows != cols {
			continue // same rows with fewer columns already covers it
		}
		w := float64(t.area.W) / float64(cols)
		h := 2 * float64(t.area.H) / float64(rows)
		aspect := 0.0
		if w > 0 && h > 0 {
			aspect = math.Abs(math.Log(w / h))
		}
		grids = append(grids, grid{cols, float64(cols*rows-n) + aspect})
	}
	slices.SortStableFunc(grids, func(a, b grid) int {
		switch {
		case a.cost < b.cost:
			return -1
		case a.cost > b.cost:
			return 1
		}
		return 0
	})

	saved := t.root
	for _, g := range grids {
		var rows []*node
		for chunk := range slices.Chunk(ids, g.cols) {
			var cells []*node
			for _, id := range chunk {
				cells = append(cells, &node{pane: id})
			}
			rows = append(rows, evenChain(cells, SplitHorizontal))
		}
		t.root = evenChain(rows, SplitVertical)
		t.root.parent = nil
		t.relayout()
		if t.fits() {
			t.zoomed = false
			return nil
		}
	}

	t.root = saved
	t.relayout()
	return ErrNoRoom
}

// evenChain joins nodes into a chain of splits of orientation s that gives
// each node the same share.
func evenChain(nodes []*node, s Split) *node {
	if len(nodes) == 1 {
		return nodes[0]
	}
	rest := evenChain(nodes[1:], s)
	p := &node{split: s, ratio: 1 / float64(len(nodes)), first: nodes[0], second: rest}
	nodes[0].parent, rest.parent = p, p
	return p
}
