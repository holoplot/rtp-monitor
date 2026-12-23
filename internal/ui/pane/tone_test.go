package pane

import (
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// toneSignal is a 0.5 amplitude sine at freq with a 2nd harmonic at -40 dBc,
// a 3rd at -60 dBc and white noise of the given amplitude.
func toneSignal(freq, noise float64) []float64 {
	n := toneSize + toneHop
	s := sine(n, freq, 0.5, 48000)
	h2 := sine(n, 2*freq, 0.005, 48000)
	h3 := sine(n, 3*freq, 0.0005, 48000)
	rng := rand.New(rand.NewSource(1))
	for i := range s {
		s[i] += h2[i] + h3[i] + (rng.Float64()-0.5)*2*noise
	}
	return s
}

func TestAnalyzeTone(t *testing.T) {
	win := blackmanHarrisWindow(toneSize)
	for _, f := range []float64{997, 800, 1000.25, 12345.6} {
		r := analyzeTone(toneSignal(f, 1e-6), 48000, win)
		if !r.ok {
			t.Fatalf("%v Hz: no tone", f)
		}
		if math.Abs(r.freq-f) > 0.001 {
			t.Errorf("%v Hz: measured %.5f", f, r.freq)
		}
		if math.Abs(r.level+6.02) > 0.05 {
			t.Errorf("%v Hz: level %.3f, want -6.02", f, r.level)
		}
		if f < 7000 { // the harmonics fit below Nyquist
			if math.Abs(r.harmonics[0]+40) > 0.2 || math.Abs(r.harmonics[1]+60) > 0.5 {
				t.Errorf("%v Hz: harmonics %.2f", f, r.harmonics[:2])
			}
			if wantTHD := math.Hypot(0.01, 0.001); math.Abs(r.thd-wantTHD)/wantTHD > 0.02 {
				t.Errorf("%v Hz: THD %.5f, want %.5f", f, r.thd, wantTHD)
			}
		}
		if f < 7000 && (r.thdn < r.thd || r.snr < 100) {
			t.Errorf("%v Hz: THD+N %.5f, SNR %.1f", f, r.thdn, r.snr)
		}
	}
}

func TestAnalyzeToneNoiseIsNoTone(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	s := make([]float64, toneSize+toneHop)
	for i := range s {
		s[i] = rng.Float64() - 0.5
	}
	if analyzeTone(s, 48000, blackmanHarrisWindow(toneSize)).ok {
		t.Error("white noise taken for a tone")
	}
}

func TestTonePane(t *testing.T) {
	p := NewTone(testStream())
	p.err = nil
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	p.clock = func() time.Time { return now }
	p.reset()

	p.Update(TickMsg(now))
	if !strings.Contains(p.CopyText(), "Waiting for audio") {
		t.Fatal("no waiting notice")
	}

	p.tap.push(toneSignal(800, 1e-6)...)
	p.Update(TickMsg(now))
	p.tap.push(sine(toneSize+toneHop, 800.01, 0.4, 48000)...)
	now = now.Add(5 * time.Second)
	p.Update(TickMsg(now))

	text := p.CopyText()
	for _, want := range []string{
		"Frequency       800.010 Hz     min    800.000   max    800.010   span 12.5 ppm",
		"Level             -7.96 dBFS   min      -7.96   max      -6.02",
		"Harmonics  H2", "min/max since 12:00:00 (5s)", "r reset",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}

	p.Update(key("r"))
	p.Update(TickMsg(now))
	if !strings.Contains(p.CopyText(), "span 0 ppm") {
		t.Errorf("reset kept the range:\n%s", p.CopyText())
	}

	p.tap.push(sine(toneSize+toneHop, 15000, 0.5, 48000)...)
	p.Update(TickMsg(now))
	if !strings.Contains(p.CopyText(), "no harmonics below Nyquist") {
		t.Errorf("15 kHz:\n%s", p.CopyText())
	}

	p.tap.push(make([]float64, toneSize+toneHop)...)
	p.Update(TickMsg(now))
	if !strings.Contains(p.CopyText(), "Digital silence") {
		t.Errorf("silence:\n%s", p.CopyText())
	}

	rng := rand.New(rand.NewSource(3))
	noise := make([]float64, toneSize+toneHop)
	for i := range noise {
		noise[i] = rng.Float64() - 0.5
	}
	p.tap.push(noise...)
	p.Update(TickMsg(now))
	if !strings.Contains(p.CopyText(), "No steady tone") {
		t.Errorf("noise:\n%s", p.CopyText())
	}
}
