package pane

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/holoplot/rtp-monitor/internal/stream"
	"github.com/holoplot/rtp-monitor/internal/theme"
)

const (
	scopeSize       = 32768 // samples kept: three times the longest timebase at 96 kHz
	scopePreTrigger = 0.1   // share of the screen left of the trigger point
	scopeHysteresis = 0.02  // share of the window's peak the signal must dip below zero
	scopeDivisions  = 10
)

var (
	scopeSpans = []time.Duration{ // screen widths that +/- step through
		500 * time.Microsecond, time.Millisecond, 2 * time.Millisecond, 5 * time.Millisecond,
		10 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond,
	}
	scopeGains = []float64{1, 2, 5, 10, 20, 50, 100, 1000}
)

// Scope is an oscilloscope for one channel, triggered on rising zero
// crossings, drawn with braille dots.
type Scope struct {
	analyzer
	span, gain int // indices into scopeSpans and scopeGains
	frozen     bool
	trace      []float64 // the samples on screen, from the latest render
	start      float64   // fractional index of the first sample on screen in trace
	traceLen   float64   // samples across the screen
	triggered  bool
}

var _ Pane = (*Scope)(nil)

func NewScope(s *stream.Stream) *Scope {
	return &Scope{analyzer: newAnalyzer(KindScope, s, scopeSize), span: 2}
}

func (p *Scope) Update(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "+", "=":
			p.span = max(p.span-1, 0)
			return nil
		case "-":
			p.span = min(p.span+1, len(scopeSpans)-1)
			return nil
		case "up", "k":
			p.gain = min(p.gain+1, len(scopeGains)-1)
			return nil
		case "down", "j":
			p.gain = max(p.gain-1, 0)
			return nil
		case "space":
			p.frozen = !p.frozen
			return nil
		}
	}
	if p.handleKey(msg) {
		p.frozen, p.trace = false, nil
	}
	return nil
}

func (p *Scope) View(w, h int) string { return p.renderLines(p.lines(w, h), w, h) }

// CopyText copies the samples on screen as "ms,value" lines.
func (p *Scope) CopyText() string {
	if p.trace == nil {
		return ""
	}
	sr := float64(p.tap.desc.SampleRate)
	var b strings.Builder
	b.WriteString("ms,value\n")
	first := int(math.Ceil(p.start))
	for i := first; float64(i) <= p.start+p.traceLen && i < len(p.trace); i++ {
		fmt.Fprintf(&b, "%.4f,%.8f\n", (float64(i)-p.start)/sr*1000-p.traceLen/sr*1000*scopePreTrigger, p.trace[i])
	}
	return b.String()
}

func (p *Scope) spanSamples() float64 {
	return scopeSpans[p.span].Seconds() * float64(p.tap.desc.SampleRate)
}

func (p *Scope) lines(w, h int) []string {
	prob := p.problem()
	if prob == nil && !p.frozen {
		p.capture()
	}

	gain := scopeGains[p.gain]
	header := fmt.Sprintf("%s · %s/div · ±%s FS (%s dBFS)", p.header(),
		formatSpan(scopeSpans[p.span]/scopeDivisions), trimZeros(1/gain), trimZeros(math.Round(-20*math.Log10(gain)*10)/10+0))
	switch {
	case p.frozen:
		header += " · FROZEN"
	case p.trace != nil && !p.triggered:
		header += " · no trigger"
	}
	header += " · " + p.keysHelp() + " · +/- time · ↑↓ gain · space freeze"

	if prob != nil {
		return append([]string{header, ""}, prob...)
	}
	if w < 10 || h < 3 {
		return []string{header}
	}
	if p.trace == nil {
		return []string{header, "", "Waiting for audio…"}
	}
	return append([]string{header}, p.plot(w, h-1, gain)...)
}

// capture takes the latest samples and finds the trigger point: the latest
// rising zero crossing with a full screen after it.
func (p *Scope) capture() {
	span := p.spanSamples()
	n := min(int(3*span)+2, scopeSize)
	samples := p.tap.latest(n)
	if samples == nil {
		// Fewer samples than asked for: use what there is once the tap
		// filled at least one screen.
		samples = p.tap.latest(int(span) + 2)
	}
	if samples == nil {
		p.trace = nil
		return
	}

	peak := 0.0
	for _, v := range samples {
		peak = max(peak, math.Abs(v))
	}
	hyst := peak * scopeHysteresis

	pre, post := span*scopePreTrigger, span*(1-scopePreTrigger)
	p.trace, p.traceLen, p.triggered = samples, span, false
	p.start = float64(len(samples)-1) - span // free run: the latest screen

	armed := false
	last := -1.0
	for i := 1; i < len(samples); i++ {
		if samples[i-1] < -hyst {
			armed = true
		}
		if armed && samples[i-1] < 0 && samples[i] >= 0 && peak > 0 {
			cross := float64(i-1) + samples[i-1]/(samples[i-1]-samples[i])
			if cross-pre >= 0 && cross+post <= float64(len(samples)-1) {
				last = cross
			}
			armed = false
		}
	}
	if last >= 0 {
		p.start, p.triggered = last-pre, true
	}
}

// plot draws the trace into w×h cells of braille dots over a dotted grid.
func (p *Scope) plot(w, h int, gain float64) []string {
	dw, dh := w*2, h*4
	dots := make([][]bool, dh)
	grid := make([][]bool, dh)
	for y := range dots {
		dots[y] = make([]bool, dw)
		grid[y] = make([]bool, dw)
	}

	// Grid: a dotted zero line and division lines.
	for x := 0; x < dw; x += 2 {
		grid[dh/2][x] = true
	}
	for d := 1; d < scopeDivisions; d++ {
		x := d * (dw - 1) / scopeDivisions
		for y := 0; y < dh; y += 2 {
			grid[y][x] = true
		}
	}

	toY := func(v float64) int {
		y := int(math.Round((1 - clampSigned(v*gain)) / 2 * float64(dh-1)))
		return max(0, min(y, dh-1))
	}

	prevY := -1
	for x := range dw {
		a := p.start + float64(x)/float64(dw)*p.traceLen
		b := p.start + float64(x+1)/float64(dw)*p.traceLen
		lo, hi := p.valueRange(a, b)
		y0, y1 := toY(hi), toY(lo)
		if prevY >= 0 { // join to the previous column
			y0, y1 = min(y0, prevY), max(y1, prevY)
		}
		for y := y0; y <= y1; y++ {
			dots[y][x] = true
		}
		prevY = toY(p.sampleAt(b))
	}

	traceColor, gridColor := theme.UI.Active, theme.UI.Muted
	out := make([]string, h)
	for r := range h {
		var c cellWriter
		for col := range w {
			var bitsTrace, bitsGrid rune
			for dy := range 4 {
				for dx := range 2 {
					y, x := r*4+dy, col*2+dx
					if dots[y][x] {
						bitsTrace |= brailleBit(dx, dy)
					} else if grid[y][x] {
						bitsGrid |= brailleBit(dx, dy)
					}
				}
			}
			switch {
			case bitsTrace != 0:
				c.put(0x2800+(bitsTrace|bitsGrid), traceColor, nil)
			case bitsGrid != 0:
				c.put(0x2800+bitsGrid, gridColor, nil)
			default:
				c.put(' ', nil, nil)
			}
		}
		out[r] = c.String()
	}
	return out
}

// sampleAt interpolates the trace at fractional index f.
func (p *Scope) sampleAt(f float64) float64 {
	i := int(math.Floor(f))
	if i < 0 {
		return p.trace[0]
	}
	if i >= len(p.trace)-1 {
		return p.trace[len(p.trace)-1]
	}
	t := f - float64(i)
	return p.trace[i]*(1-t) + p.trace[i+1]*t
}

// valueRange returns the lowest and highest value of the trace between
// fractional indices a and b, endpoints interpolated.
func (p *Scope) valueRange(a, b float64) (lo, hi float64) {
	va, vb := p.sampleAt(a), p.sampleAt(b)
	lo, hi = min(va, vb), max(va, vb)
	for i := int(math.Ceil(a)); float64(i) < b && i < len(p.trace); i++ {
		if i >= 0 {
			lo, hi = min(lo, p.trace[i]), max(hi, p.trace[i])
		}
	}
	return lo, hi
}

// brailleBit is the bit of the dot at column dx (0-1) and row dy (0-3) in a
// braille cell.
func brailleBit(dx, dy int) rune {
	if dy == 3 {
		return rune(0x40 << dx)
	}
	return rune(1 << (dx*3 + dy))
}

func clampSigned(v float64) float64 { return max(-1, min(v, 1)) }

// formatSpan writes short durations compactly: 50µs, 0.2ms, 10ms.
func formatSpan(d time.Duration) string {
	if d < time.Millisecond {
		return trimZeros(float64(d)/float64(time.Microsecond)) + "µs"
	}
	return trimZeros(float64(d)/float64(time.Millisecond)) + "ms"
}
