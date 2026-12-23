package pane

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func sine(n int, freq, amp, sampleRate float64) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = amp * math.Sin(2*math.Pi*freq*float64(i)/sampleRate)
	}
	return out
}

func TestSpectrumDBFullScaleSine(t *testing.T) {
	// 1500 Hz is exactly bin 256 of an 8192-point FFT at 48 kHz.
	db := spectrumDB(sine(8192, 1500, 1, 48000), hannWindow(8192))
	if math.Abs(db[256]) > 0.01 {
		t.Errorf("full-scale sine reads %.3f dB, want 0", db[256])
	}
	if db[1000] > -100 {
		t.Errorf("leakage far from the tone: %.1f dB", db[1000])
	}
}

func TestLogBands(t *testing.T) {
	db := make([]float64, 4097)
	for i := range db {
		db[i] = -100
	}
	db[256] = -6 // 1500 Hz
	bands := logBands(db, 48000, 20, 100)
	pos := bandPosition(1500, 20, 24000, 100)
	if bands[pos] != -6 {
		t.Errorf("band %d = %v, want -6", pos, bands[pos])
	}
	if bands[0] != -100 || bands[99] != -100 {
		t.Errorf("edge bands = %v, %v", bands[0], bands[99])
	}
}

func TestFreqAxis(t *testing.T) {
	axis := freqAxis(80, 20, 24000)
	if len([]rune(axis)) != 80 {
		t.Fatalf("axis is %d cells", len([]rune(axis)))
	}
	for _, l := range []string{"20", "100", "1k", "10k"} {
		if !strings.Contains(axis, l) {
			t.Errorf("axis %q lacks %s", axis, l)
		}
	}
}

func TestSpectrumShowsTone(t *testing.T) {
	p := NewSpectrum(testStream())
	p.err = nil // the test stream is detached; feed the tap directly
	if !strings.Contains(ansi.Strip(p.View(80, 20)), "Waiting for audio") {
		t.Fatal("no waiting notice without samples")
	}

	p.tap.push(sine(spectrumSize, 1000, 0.5, 48000)...)
	lines := strings.Split(ansi.Strip(p.View(85, 20)), "\n")
	if !strings.HasPrefix(lines[0], "Ch 1/2 · 239.1.1.1:5004 · 48 kHz") {
		t.Errorf("header %q", lines[0])
	}
	col := dbGutter + bandPosition(1000, 20, 24000, 80)
	top := ""
	for _, l := range lines[1:19] {
		if r := []rune(l); col < len(r) && r[col] != ' ' {
			top = l
			break
		}
	}
	if top == "" {
		t.Fatal("no bar at 1 kHz")
	}
	// -6 dB on a 120 dB scale of 18 rows: the bar reaches the second row.
	if lines[2] != top && lines[1] != top {
		t.Errorf("1 kHz bar too low:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[19], "1k") {
		t.Errorf("axis %q", lines[19])
	}

	p.Update(key("right"))
	if _, ch := p.tap.selection(); ch != 1 || p.tap.latest(1) != nil {
		t.Fatalf("channel %d after →, samples kept", ch)
	}
	p.Update(key("l"))
	if _, ch := p.tap.selection(); ch != 0 {
		t.Fatalf("channel %d does not wrap", ch)
	}
}

func TestSpectrumPeakHoldFalls(t *testing.T) {
	p := &Spectrum{}
	now := time.Now()
	p.updatePeaks([]float64{-10}, now)
	p.updatePeaks([]float64{-100}, now.Add(500*time.Millisecond))
	if p.peaks[0] != -10 {
		t.Fatalf("peak not held: %v", p.peaks[0])
	}
	p.updatePeaks([]float64{-100}, now.Add(1500*time.Millisecond))
	if p.peaks[0] >= -10 || p.peaks[0] < -100 {
		t.Fatalf("peak did not fall: %v", p.peaks[0])
	}
}
