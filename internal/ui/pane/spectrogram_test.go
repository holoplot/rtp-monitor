package pane

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestSpectrogramDrawsToneAtItsRow(t *testing.T) {
	p := NewSpectrogram(testStream())
	p.err = nil
	start := time.Now()
	p.Update(TickMsg(start))
	p.Update(TickMsg(start.Add(50 * time.Millisecond))) // speed 1: every 2nd tick
	if len(p.columns) != 1 || p.columns[0].bands != nil {
		t.Fatalf("columns = %d, want one without audio", len(p.columns))
	}

	p.tap.push(sine(spectrogramSize, 1000, 0.5, 48000)...)
	for i := 2; i < 6; i++ {
		p.Update(TickMsg(start.Add(time.Duration(i) * 50 * time.Millisecond)))
	}
	if len(p.columns) != 3 {
		t.Fatalf("columns = %d, want 3", len(p.columns))
	}

	const w, h = 65, 22
	lines := strings.Split(p.View(w, h), "\n")
	if len(lines) != h {
		t.Fatalf("%d lines", len(lines))
	}
	loudest := slices.Max(p.columns[2].bands)
	hot := heatColor(loudest)
	idx := bandPosition(1000, 20, 24000, spectrogramBands)
	sub := (h - 2) * 2
	row := -1
	for j := range sub {
		lo := (sub - 1 - j) * spectrogramBands / sub
		hi := (sub - j) * spectrogramBands / sub
		if idx >= lo && idx < hi {
			row = j / 2
		}
	}
	line := lines[1+row]
	if !strings.Contains(line, sgr(38, hot)) && !strings.Contains(line, sgr(48, hot)) {
		t.Errorf("row %d lacks the tone's colour", row)
	}
	for r, l := range lines[1 : h-1] {
		if r != row && (strings.Contains(l, sgr(38, hot)) || strings.Contains(l, sgr(48, hot))) {
			t.Errorf("tone colour also in row %d", r)
		}
	}

	plain := strings.Split(ansi.Strip(p.View(w, h)), "\n")
	if !strings.HasSuffix(strings.TrimRight(plain[h-1], " "), "now") {
		t.Errorf("time axis %q", plain[h-1])
	}
	if !strings.Contains(plain[0], "0.1 s/column") {
		t.Errorf("header %q", plain[0])
	}
	if !strings.Contains(strings.Join(plain, "\n"), "1k") {
		t.Error("no 1k label")
	}
	if !strings.HasPrefix(p.CopyText(), "Hz,dBFS\n") {
		t.Error("copy text")
	}
}

func TestSpectrogramSpeedAndReset(t *testing.T) {
	p := NewSpectrogram(testStream())
	p.err = nil
	p.Update(key("-"))
	p.Update(key("-"))
	if spectrogramSpeeds[p.speed] != 10 {
		t.Fatalf("speed %d", spectrogramSpeeds[p.speed])
	}
	p.Update(key("+"))
	if spectrogramSpeeds[p.speed] != 4 {
		t.Fatalf("speed %d", spectrogramSpeeds[p.speed])
	}

	p.addColumn(time.Now())
	p.Update(key("right"))
	if p.columns != nil {
		t.Fatal("channel change kept the history")
	}
}

func TestTimeAxis(t *testing.T) {
	now := time.Now()
	var cols []spectrogramColumn
	for i := range 40 {
		cols = append(cols, spectrogramColumn{at: now.Add(time.Duration(i) * 100 * time.Millisecond)})
	}
	axis := timeAxis(cols, 10, 50)
	if len([]rune(axis)) != 50 || !strings.Contains(axis, "-1.6s") || !strings.HasSuffix(axis, "now") {
		t.Errorf("axis %q", axis)
	}
}
