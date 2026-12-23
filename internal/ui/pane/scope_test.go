package pane

import (
	"fmt"
	"math"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func scopeWithTone(t *testing.T, freq, amp float64, n int) *Scope {
	t.Helper()
	p := NewScope(testStream())
	p.err = nil
	// Start mid-cycle so the trigger has to find the crossing.
	s := make([]float64, n)
	for i := range s {
		s[i] = amp * math.Sin(2*math.Pi*freq*float64(i)/48000+1)
	}
	p.tap.push(s...)
	return p
}

func TestScopeTriggersOnRisingZeroCrossing(t *testing.T) {
	p := scopeWithTone(t, 1000, 0.5, scopeSize)
	p.View(80, 20)
	if !p.triggered {
		t.Fatal("did not trigger")
	}
	pre := p.traceLen * scopePreTrigger
	trig := p.start + pre
	if v := p.sampleAt(trig); math.Abs(v) > 1e-3 {
		t.Errorf("trigger at value %v, want 0", v)
	}
	if p.sampleAt(trig+2) <= p.sampleAt(trig-2) {
		t.Error("trigger is not on a rising edge")
	}
	if trig+p.traceLen*(1-scopePreTrigger) > float64(len(p.trace)-1)+1e-9 {
		t.Error("no full screen after the trigger")
	}
}

func TestScopeDrawsSine(t *testing.T) {
	p := scopeWithTone(t, 1000, 1, scopeSize) // 2 ms span: two periods
	lines := strings.Split(ansi.Strip(p.View(80, 21)), "\n")
	if !strings.Contains(lines[0], "200µs/div") || !strings.Contains(lines[0], "±1 FS (0 dBFS)") {
		t.Errorf("header %q", lines[0])
	}
	// A full-scale sine touches the top and bottom rows; the middle row
	// holds the zero line.
	for _, r := range []int{1, 20} {
		if strings.TrimSpace(lines[r]) == "" {
			t.Errorf("row %d empty", r)
		}
	}
	// At the trigger point (10% from the left) the trace crosses zero.
	if mid := []rune(lines[11]); mid[8] == ' ' && mid[7] == ' ' && mid[9] == ' ' {
		t.Errorf("no trace at the trigger point: %q", lines[11])
	}
}

func TestScopeKeys(t *testing.T) {
	p := scopeWithTone(t, 1000, 0.05, scopeSize)
	p.Update(key("up"))
	p.Update(key("up"))
	p.Update(key("-"))
	header := ansi.Strip(p.View(120, 10))
	if !strings.Contains(header, "500µs/div") || !strings.Contains(header, "±0.2 FS (-14 dBFS)") {
		t.Errorf("header %q", strings.SplitN(header, "\n", 2)[0])
	}

	p.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if !p.frozen {
		t.Fatal("space did not freeze")
	}
	before := p.start
	p.tap.push(make([]float64, 1000)...)
	p.View(120, 10)
	if p.start != before || !strings.Contains(ansi.Strip(p.View(120, 10)), "FROZEN") {
		t.Error("frozen trace changed")
	}
	p.Update(key("right"))
	if p.frozen {
		t.Error("channel change kept the freeze")
	}
}

func TestScopeFreeRunsWithoutCrossings(t *testing.T) {
	p := NewScope(testStream())
	p.err = nil
	s := make([]float64, scopeSize)
	for i := range s {
		s[i] = 0.25 // DC: never crosses zero
	}
	p.tap.push(s...)
	text := ansi.Strip(p.View(80, 10))
	if p.triggered || !strings.Contains(text, "no trigger") {
		t.Errorf("DC triggered:\n%s", text)
	}
}

func TestBrailleBit(t *testing.T) {
	var all rune
	for dy := range 4 {
		for dx := range 2 {
			all |= brailleBit(dx, dy)
		}
	}
	if all != 0xFF {
		t.Errorf("bits %x", all)
	}
}

func TestScopeCopyText(t *testing.T) {
	p := scopeWithTone(t, 1000, 0.5, scopeSize)
	p.View(80, 10)
	lines := strings.Split(strings.TrimSpace(p.CopyText()), "\n")
	if lines[0] != "ms,value" || len(lines) < 90 || len(lines) > 100 {
		t.Fatalf("%d lines, first %q", len(lines), lines[0])
	}
	var ms float64
	if _, err := fmt.Sscanf(lines[1], "%f,", &ms); err != nil || ms < -0.2 || ms > -0.17 {
		t.Errorf("first sample %q, want about -0.2 ms", lines[1])
	}
}
