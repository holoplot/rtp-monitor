package pane

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/holoplot/rtp-monitor/internal/stream"
	"github.com/holoplot/rtp-monitor/internal/theme"
	"github.com/lucasb-eyer/go-colorful"
)

const (
	spectrogramSize    = 4096 // FFT size: 11.7 Hz bins, 85 ms at 48 kHz
	spectrogramBands   = 256  // log bands kept per column
	spectrogramHistory = 1024 // columns kept
	freqGutter         = 5    // "20k  " left of the plot
)

// spectrogramSpeeds are the render ticks per column that +/- step through.
var spectrogramSpeeds = []int{1, 2, 4, 10, 20}

// heatColors maps 0..1 (spectrumFloor..0 dB) to a colour.
var heatColors = func() []color.Color {
	stops := []struct {
		pos float64
		hex string
	}{{0, "#1A1B26"}, {0.35, "#3D59A1"}, {0.6, "#BB9AF7"}, {0.8, "#FF9E64"}, {0.92, "#E0AF68"}, {1, "#FFFFFF"}}
	lut := make([]color.Color, 64)
	for i := range lut {
		pos := float64(i) / float64(len(lut)-1)
		j := 1
		for j < len(stops)-1 && stops[j].pos < pos {
			j++
		}
		a, _ := colorful.Hex(stops[j-1].hex)
		b, _ := colorful.Hex(stops[j].hex)
		t := (pos - stops[j-1].pos) / (stops[j].pos - stops[j-1].pos)
		lut[i] = lipgloss.Color(a.BlendLab(b, clamp01(t)).Clamped().Hex())
	}
	return lut
}()

func heatColor(db float64) color.Color {
	if math.IsInf(db, -1) || math.IsNaN(db) {
		return heatColors[0]
	}
	return heatColors[int(clamp01((db-spectrumFloor)/-spectrumFloor)*float64(len(heatColors)-1))]
}

type spectrogramColumn struct {
	at    time.Time
	bands []float64 // nil: no audio
}

// Spectrogram shows a scrolling waterfall of one channel's spectrum: time
// runs left to right, frequency bottom to top on a log scale.
type Spectrogram struct {
	analyzer
	win     *window
	columns []spectrogramColumn
	speed   int // index into spectrogramSpeeds
	ticks   int
}

var _ Pane = (*Spectrogram)(nil)

func NewSpectrogram(s *stream.Stream) *Spectrogram {
	return &Spectrogram{
		analyzer: newAnalyzer(KindSpectrogram, s, spectrogramSize),
		win:      hannWindow(spectrogramSize),
		speed:    1,
	}
}

func (p *Spectrogram) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case TickMsg:
		p.ticks++
		if p.ticks >= spectrogramSpeeds[p.speed] {
			p.ticks = 0
			p.addColumn(time.Time(msg))
		}
		return nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "+", "=":
			p.speed = max(p.speed-1, 0)
			return nil
		case "-":
			p.speed = min(p.speed+1, len(spectrogramSpeeds)-1)
			return nil
		}
	}
	if p.handleKey(msg) {
		p.columns = nil
	}
	return nil
}

// addColumn analyses the latest samples into a new column at time at.
func (p *Spectrogram) addColumn(at time.Time) {
	col := spectrogramColumn{at: at}
	if samples := p.tap.latest(spectrogramSize); samples != nil {
		col.bands = logBands(spectrumDB(samples, p.win), float64(p.tap.desc.SampleRate), spectrumFmin, spectrogramBands)
	}
	p.columns = append(p.columns, col)
	if len(p.columns) > spectrogramHistory {
		p.columns = append(p.columns[:0], p.columns[len(p.columns)-spectrogramHistory:]...)
	}
}

func (p *Spectrogram) View(w, h int) string { return p.renderLines(p.lines(w, h), w, h) }

// CopyText copies the latest column as "Hz,dBFS" lines.
func (p *Spectrogram) CopyText() string {
	if len(p.columns) == 0 || p.columns[len(p.columns)-1].bands == nil {
		return ""
	}
	fmax := float64(p.tap.desc.SampleRate) / 2
	var b strings.Builder
	b.WriteString("Hz,dBFS\n")
	for i, v := range p.columns[len(p.columns)-1].bands {
		f := spectrumFmin * math.Pow(fmax/spectrumFmin, (float64(i)+0.5)/spectrogramBands)
		fmt.Fprintf(&b, "%.1f,%.1f\n", f, v)
	}
	return b.String()
}

func (p *Spectrogram) lines(w, h int) []string {
	header := fmt.Sprintf("%s · %s s/column · %s · +/- speed", p.header(),
		trimZeros(float64(spectrogramSpeeds[p.speed])*0.05), p.keysHelp())
	if prob := p.problem(); prob != nil {
		return append([]string{header, ""}, prob...)
	}
	plotW, plotH := w-freqGutter, h-2
	if plotW < 10 || plotH < 2 {
		return []string{header}
	}

	sr := float64(p.tap.desc.SampleRate)
	labels := freqRowLabels(plotH, spectrumFmin, sr/2)
	// Each cell row shows two sub-rows; sub-row j (0 at the top) covers
	// bands [bandLo[j], bandHi[j]).
	sub := plotH * 2
	bandLo, bandHi := make([]int, sub), make([]int, sub)
	for j := range sub {
		bandLo[j] = (sub - 1 - j) * spectrogramBands / sub
		bandHi[j] = max((sub-j)*spectrogramBands/sub, bandLo[j]+1)
	}

	cols := p.columns[max(len(p.columns)-plotW, 0):]
	blank := plotW - len(cols)
	out := []string{header}
	for r := range plotH {
		var c cellWriter
		for range blank {
			c.put(' ', nil, nil)
		}
		for _, col := range cols {
			c.put('▀', heatColor(bandMax(col.bands, bandLo[2*r], bandHi[2*r])),
				heatColor(bandMax(col.bands, bandLo[2*r+1], bandHi[2*r+1])))
		}
		out = append(out, fmt.Sprintf("%4s ", labels[r])+c.String())
	}
	axis := lipgloss.NewStyle().Foreground(theme.UI.Muted)
	return append(out, axis.Render(strings.Repeat(" ", freqGutter)+timeAxis(cols, blank, plotW)))
}

func bandMax(bands []float64, lo, hi int) float64 {
	if bands == nil {
		return math.Inf(-1)
	}
	v := math.Inf(-1)
	for _, b := range bands[lo:min(hi, len(bands))] {
		v = max(v, b)
	}
	return v
}

// freqRowLabels labels the rows of a log frequency axis h rows high, lowest
// frequency at the bottom, where there is room.
func freqRowLabels(h int, fmin, fmax float64) []string {
	labels := make([]string, h)
	last := h + 1
	for _, f := range freqLabels {
		if f < fmin || f > fmax {
			continue
		}
		r := h - 1 - min(bandPosition(f, fmin, fmax, h), h-1)
		if last-r < 2 {
			continue
		}
		labels[r], last = formatHz(f), r
	}
	return labels
}

// timeAxis labels the age of columns, e.g. "-2.5s", about every 16 cells;
// blank cells precede the columns.
func timeAxis(cols []spectrogramColumn, blank, w int) string {
	line := []rune(strings.Repeat(" ", w))
	if len(cols) == 0 {
		return string(line)
	}
	newest := cols[len(cols)-1].at
	copy(line[w-3:], []rune("now"))
	for i := len(cols) - 17; i >= 0; i -= 16 {
		label := []rune(fmt.Sprintf("-%ss", trimZeros(math.Round(newest.Sub(cols[i].at).Seconds()*10)/10)))
		if pos := blank + i; pos+len(label) <= w-4 {
			copy(line[pos:], label)
		}
	}
	return string(line)
}
