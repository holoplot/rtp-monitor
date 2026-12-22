package ui

import (
	"strings"
	"testing"

	"github.com/holoplot/rtp-monitor/internal/layout"
	"github.com/holoplot/rtp-monitor/internal/theme"
)

func TestModeSwitching(t *testing.T) {
	h := newHarness(t, 120, 41)
	h.press("m", "esc")
	for _, step := range []struct {
		key  string
		want Mode
	}{
		{"ctrl+w", ModePane}, {"esc", ModeNormal},
		{"ctrl+w", ModePane}, {"ctrl+w", ModeNormal},
		{"ctrl+w", ModePane}, {"r", ModeResize}, {"m", ModeResize}, {"ctrl+w", ModeNormal},
		{"ctrl+w", ModePane}, {"m", ModeMove}, {"r", ModeMove}, {"enter", ModeNormal},
	} {
		h.press(step.key)
		if h.app.mode != step.want {
			t.Fatalf("after %s: mode %s, want %s", step.key, h.app.mode.Label(), step.want.Label())
		}
	}
	for _, k := range []string{"ctrl+p", "ctrl+n", "ctrl+h", "ctrl+q"} {
		h.press(k) // zellij's default mode keys must not do anything here
		if h.app.mode != ModeNormal {
			t.Fatalf("%s changed the mode to %s", k, h.app.mode.Label())
		}
	}
	h.press("ctrl+w")
	if !strings.Contains(h.screen(), "PANE") {
		t.Fatal("status bar does not show the mode")
	}
}

func TestPaneMode(t *testing.T) {
	h := newHarness(t, 120, 41)
	h.press("m", "m", "esc") // {0,0,60,40} | {60,0,60,40}

	h.press("ctrl+w", "l")
	if h.app.tree.Focus() != 2 {
		t.Fatalf("focus = %d, want 2", h.app.tree.Focus())
	}

	h.press("f")
	if !h.app.tree.Zoomed() || len(h.rects()) != 1 || !strings.Contains(h.screen(), "ZOOM") {
		t.Fatal("f did not zoom")
	}
	h.press("f", "h")
	if h.app.tree.Focus() != 1 {
		t.Fatalf("focus = %d, want 1", h.app.tree.Focus())
	}

	h.press("x")
	if !h.panes[0].closed || len(h.rects()) != 1 || h.rects()[2] != (layout.Rect{W: 120, H: 40}) {
		t.Fatalf("close failed: closed=%v rects=%v", h.panes[0].closed, h.rects())
	}
	if len(h.app.panes) != 1 || h.app.picker {
		t.Fatalf("%d panes registered, picker %v", len(h.app.panes), h.app.picker)
	}

	h.press("x") // the last pane
	if !h.panes[1].closed || len(h.app.panes) != 0 || !h.app.picker || h.app.mode != ModeNormal {
		t.Fatalf("closing the last pane: panes %d, picker %v, mode %s", len(h.app.panes), h.app.picker, h.app.mode.Label())
	}
}

func TestFlipInPaneMode(t *testing.T) {
	h := newHarness(t, 120, 41)
	h.press("m", "m", "esc", "ctrl+w", "t")
	if got := h.rects()[1]; got != (layout.Rect{W: 120, H: 20}) {
		t.Fatalf("pane 1 after flip = %v", got)
	}
}

func TestResizeAndMoveModes(t *testing.T) {
	h := newHarness(t, 120, 41)
	h.press("m", "m", "esc") // {0,0,60,40} | {60,0,60,40}

	h.press("ctrl+w", "r", "l")
	if w := h.rects()[1].W; w != 62 {
		t.Fatalf("grow: width %d, want 62", w)
	}
	h.press("L")
	if w := h.rects()[1].W; w != 60 {
		t.Fatalf("shrink: width %d, want 60", w)
	}
	h.press("h")
	if !strings.Contains(h.screen(), "no split to resize") {
		t.Fatal("impossible resize not reported")
	}

	h.press("esc", "ctrl+w", "m", "l")
	if x := h.rects()[1].X; x != 0 {
		t.Fatalf("selecting a target moved pane 1 to x=%d", x)
	}
	if h.app.moveTarget == nil || *h.app.moveTarget != 2 {
		t.Fatalf("target = %v, want 2", h.app.moveTarget)
	}
	if h.app.borderColor(1) != theme.UI.PaneBorderMoving || h.app.borderColor(2) != theme.UI.PaneBorderFlash {
		t.Fatal("moving pane or target not highlighted")
	}
	h.press("enter")
	if x := h.rects()[1].X; x != 60 || h.app.mode != ModeMove || h.app.moveTarget != nil {
		t.Fatalf("commit: pane 1 at x=%d, mode %s, target %v", h.rects()[1].X, h.app.mode.Label(), h.app.moveTarget)
	}
	if h.app.tree.Focus() != 1 {
		t.Fatalf("focus = %d, want 1", h.app.tree.Focus())
	}

	h.press("tab", "tab") // target 2, then back to the moving pane: no target
	if h.app.moveTarget != nil {
		t.Fatalf("tab onto the moving pane left target %d", *h.app.moveTarget)
	}
	h.press("tab", "esc")
	if x := h.rects()[1].X; x != 60 || h.app.mode != ModeNormal || h.app.moveTarget != nil {
		t.Fatal("esc did not cancel the move")
	}
}

func TestMoveTargetWalksFromTarget(t *testing.T) {
	h := newHarness(t, 180, 41)
	h.press("m", "m", "m", "esc", "ctrl+w", "g", "esc") // a | b | c
	ids := h.app.tree.Panes()
	h.app.tree.SetFocus(ids[0])

	h.press("ctrl+w", "m", "l", "l", "enter")
	if got := h.app.tree.Panes(); got[0] != ids[2] || got[1] != ids[1] || got[2] != ids[0] {
		t.Fatalf("panes after move = %v, want ends of %v swapped", got, ids)
	}
}

func TestMovePaneBesideTarget(t *testing.T) {
	h := newHarness(t, 180, 41)
	h.press("m", "m", "m", "esc", "ctrl+w", "g", "esc") // a | b | c
	ids := h.app.tree.Panes()
	h.app.tree.SetFocus(ids[2])

	h.press("ctrl+w", "m", "J")
	if !strings.Contains(h.screen(), "select a target") {
		t.Fatal("moving without a target not reported")
	}

	h.press("h", "h", "shift+down") // put c below a
	r := h.rects()
	a, b, c := r[ids[0]], r[ids[1]], r[ids[2]]
	if a.X != c.X || c.Y != a.Y+a.H || b.H != 40 || h.app.tree.Focus() != ids[2] || h.app.moveTarget != nil {
		t.Fatalf("rects %v, focus %d", r, h.app.tree.Focus())
	}
	if h.app.mode != ModeMove {
		t.Fatalf("mode = %s", h.app.mode.Label())
	}
}
