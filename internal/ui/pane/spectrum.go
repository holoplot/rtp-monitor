package pane

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/holoplot/rtp-monitor/internal/stream"
	"github.com/holoplot/rtp-monitor/internal/theme"
)

const (
	spectrumSize  = 8192 // FFT size: 5.9 Hz bins at 48 kHz
	spectrumFloor = -120.0
	spectrumFmin  = 20.0
	peakHold      = time.Second
	peakFall      = 30.0 // dB per second after the hold
	dbGutter      = 5    // "-120 " left of the plot
)

var eighths = []rune(" ▁▂▃▄▅▆▇█")

// Spectrum shows the frequency spectrum of one channel as bars on a log
// frequency axis, with peak hold.
type Spectrum struct {
	analyzer
	win       *window
	peaks     []float64
	peakTimes []time.Time
	lastView  time.Time
	text      []string // last rendered lines, for CopyText
}

var _ Pane = (*Spectrum)(nil)

func NewSpectrum(s *stream.Stream) *Spectrum {
	return &Spectrum{analyzer: newAnalyzer(KindSpectrum, s, spectrumSize), win: hannWindow(spectrumSize)}
}

func (p *Spectrum) Update(msg tea.Msg) tea.Cmd {
	if p.handleKey(msg) {
		p.peaks = nil
	}
	return nil
}

func (p *Spectrum) CopyText() string { return ansiFree(append([]string(nil), p.text...)) }

func (p *Spectrum) View(w, h int) string {
	lines := p.lines(w, h, time.Now())
	p.text = lines
	return p.renderLines(lines, w, h)
}

func (p *Spectrum) lines(w, h int, now time.Time) []string {
	header := p.header() + " · " + p.keysHelp()
	if prob := p.problem(); prob != nil {
		return append([]string{header, ""}, prob...)
	}
	plotW, plotH := w-dbGutter, h-2
	if plotW < 10 || plotH < 2 {
		return []string{header}
	}

	samples := p.tap.latest(spectrumSize)
	if samples == nil {
		p.peaks = nil
		return []string{header, "", "Waiting for audio…"}
	}
	sr := float64(p.tap.desc.SampleRate)
	bands := logBands(spectrumDB(samples, p.win), sr, spectrumFmin, plotW)
	p.updatePeaks(bands, now)

	out := []string{header}
	labels := dbLabels(plotH, spectrumFloor)
	for r := range plotH {
		level := plotH - 1 - r // 0 is the bottom row
		barColor := gradient(float64(level) / float64(max(plotH-1, 1)))
		var c cellWriter
		for col, v := range bands {
			fill := int(levelEighths(v, plotH)) - level*8
			peak := int(levelEighths(p.peaks[col], plotH)) / 8
			switch {
			case fill >= 8:
				c.put('█', barColor, nil)
			case fill > 0:
				c.put(eighths[fill], barColor, nil)
			case peak == level && p.peaks[col] > spectrumFloor:
				c.put('▔', meterMarker, nil)
			default:
				c.put(' ', nil, nil)
			}
		}
		out = append(out, fmt.Sprintf("%4s ", labels[r])+c.String())
	}
	axis := lipgloss.NewStyle().Foreground(theme.UI.Muted)
	return append(out, axis.Render(strings.Repeat(" ", dbGutter)+freqAxis(plotW, spectrumFmin, sr/2)))
}

// updatePeaks raises the peak markers to the current bands and lets them
// fall after peakHold.
func (p *Spectrum) updatePeaks(bands []float64, now time.Time) {
	if len(p.peaks) != len(bands) {
		p.peaks = make([]float64, len(bands))
		p.peakTimes = make([]time.Time, len(bands))
		for i := range p.peaks {
			p.peaks[i] = math.Inf(-1)
		}
	}
	dt := now.Sub(p.lastView).Seconds()
	p.lastView = now
	for i, v := range bands {
		switch {
		case v >= p.peaks[i]:
			p.peaks[i], p.peakTimes[i] = v, now
		case now.Sub(p.peakTimes[i]) > peakHold:
			p.peaks[i] = max(p.peaks[i]-peakFall*min(dt, 1), v)
		}
	}
}

// levelEighths maps a level in dB to eighths of a cell on a plot of h rows
// spanning spectrumFloor..0 dB.
func levelEighths(db float64, h int) float64 {
	return clamp01((db-spectrumFloor)/-spectrumFloor) * float64(h*8)
}

// dbLabels returns a label for each of h rows spanning floor..0 dB, every
// 20 dB where there is room.
func dbLabels(h int, floor float64) []string {
	labels := make([]string, h)
	last := -2
	for db := 0.0; db >= floor; db -= 20 {
		r := min(int(db/floor*float64(h)), h-1)
		if r-last < 2 {
			continue
		}
		labels[r], last = trimZeros(db), r
	}
	return labels
}
