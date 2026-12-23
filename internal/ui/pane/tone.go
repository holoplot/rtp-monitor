package pane

import (
	"fmt"
	"math"
	"math/cmplx"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/holoplot/rtp-monitor/internal/stream"
)

const (
	toneSize      = 8192 // FFT size
	toneHop       = 2048 // offset of the second FFT for the phase-based frequency
	toneHarmonics = 10   // highest harmonic measured
)

// toneResult is the analysis of one window of samples.
type toneResult struct {
	ok        bool    // a tone dominates: it has more power than everything else
	freq      float64 // Hz
	level     float64 // dBFS, a full-scale sine is 0
	thd, thdn float64 // ratios, not percent
	snr       float64 // dB
	harmonics []float64
}

// analyzeTone measures the strongest tone in samples (toneSize+toneHop
// long). Its frequency comes from the phase advance of the tone's bin
// between two FFTs toneHop samples apart, which is far finer than the bin
// spacing. Powers are summed over each component's main lobe.
func analyzeTone(samples []float64, sampleRate float64, win *window) toneResult {
	n := toneSize
	a := spectrum(samples[:n], win)
	b := spectrum(samples[toneHop:toneHop+n], win)
	binHz := sampleRate / float64(n)
	hm := win.halfMain

	power := make([]float64, len(a))
	scale := 2 / (float64(n) * win.sumSq)
	for k, v := range a {
		power[k] = real(v)*real(v) + imag(v)*imag(v)
		power[k] *= scale
	}

	kmin := max(hm+1, int(math.Ceil(spectrumFmin/binHz)))
	k0 := kmin
	for k := kmin; k < len(power)-1; k++ {
		if power[k] > power[k0] {
			k0 = k
		}
	}

	used := make([]bool, len(power))
	sumBand := func(k int) float64 {
		s := 0.0
		for i := max(k-hm, kmin); i <= min(k+hm, len(power)-1); i++ {
			if !used[i] {
				s += power[i]
				used[i] = true
			}
		}
		return s
	}

	var total float64
	for k := kmin; k < len(power); k++ {
		total += power[k]
	}

	expected := 2 * math.Pi * float64(k0*toneHop) / float64(n)
	dev := cmplx.Phase(b[k0]*cmplx.Conj(a[k0])) - expected
	dev = math.Remainder(dev, 2*math.Pi)
	freq := (float64(k0) + dev*float64(n)/(2*math.Pi*float64(toneHop))) * binHz

	r := toneResult{freq: freq}
	fund := sumBand(k0)
	r.level = 10 * math.Log10(2*fund)

	var harm float64
	for h := 2; h <= toneHarmonics; h++ {
		kh := int(math.Round(float64(h) * freq / binHz))
		if kh+hm >= len(power) {
			break
		}
		p := sumBand(kh)
		harm += p
		r.harmonics = append(r.harmonics, 10*math.Log10(p/fund))
	}

	noise := max(total-fund-harm, 1e-30)
	r.thd = math.Sqrt(harm / fund)
	r.thdn = math.Sqrt((total - fund) / fund)
	r.snr = 10 * math.Log10(fund/noise)
	r.ok = fund > total-fund && fund > 0
	return r
}

// Tone measures a test tone on one channel: frequency, level, THD, THD+N,
// SNR and harmonics, with the frequency and level range since a reset.
type Tone struct {
	analyzer
	win   *window
	last  toneResult
	have  bool // last holds a result
	since time.Time
	tones int // results with a tone since the reset
	fmin  float64
	fmax  float64
	lmin  float64
	lmax  float64
	clock func() time.Time
}

var _ Pane = (*Tone)(nil)

func NewTone(s *stream.Stream) *Tone {
	t := &Tone{
		analyzer: newAnalyzer(KindTone, s, toneSize+toneHop),
		win:      blackmanHarrisWindow(toneSize),
		clock:    time.Now,
	}
	t.reset()
	return t
}

func (t *Tone) reset() {
	t.since, t.tones = t.clock(), 0
}

func (t *Tone) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case TickMsg:
		t.analyze()
		return nil
	case tea.KeyPressMsg:
		if msg.String() == "r" {
			t.reset()
			return nil
		}
	}
	if t.handleKey(msg) {
		t.have = false
		t.reset()
	}
	return nil
}

func (t *Tone) analyze() {
	samples := t.tap.latest(toneSize + toneHop)
	if samples == nil {
		t.have = false
		return
	}
	t.last, t.have = analyzeTone(samples, float64(t.tap.desc.SampleRate), t.win), true
	if !t.last.ok {
		return
	}
	if t.tones == 0 {
		t.fmin, t.fmax, t.lmin, t.lmax = t.last.freq, t.last.freq, t.last.level, t.last.level
	}
	t.tones++
	t.fmin, t.fmax = min(t.fmin, t.last.freq), max(t.fmax, t.last.freq)
	t.lmin, t.lmax = min(t.lmin, t.last.level), max(t.lmax, t.last.level)
}

func (t *Tone) View(w, h int) string { return t.renderLines(t.lines(), w, h) }
func (t *Tone) CopyText() string     { return strings.Join(t.lines(), "\n") }

func (t *Tone) lines() []string {
	out := []string{t.header() + " · " + t.keysHelp() + " · r reset", ""}
	if prob := t.problem(); prob != nil {
		return append(out, prob...)
	}
	if !t.have {
		return append(out, "Waiting for audio…")
	}
	r := t.last
	if math.IsInf(r.level, -1) {
		return append(out, "Digital silence")
	}
	if !r.ok {
		return append(out, fmt.Sprintf("No steady tone (strongest component %.2f Hz at %.1f dBFS)", r.freq, r.level))
	}

	thd := fmt.Sprintf("THD        %12.4f %%      %7.1f dB", 100*r.thd, 20*math.Log10(r.thd))
	if len(r.harmonics) == 0 {
		thd = "THD                 –        no harmonics below Nyquist"
	}
	out = append(out,
		fmt.Sprintf("Frequency  %12.3f Hz     min %10.3f   max %10.3f   span %s ppm",
			r.freq, t.fmin, t.fmax, trimZeros(math.Round((t.fmax-t.fmin)/r.freq*1e7)/10)),
		fmt.Sprintf("Level      %12.2f dBFS   min %10.2f   max %10.2f", r.level, t.lmin, t.lmax),
		thd,
		fmt.Sprintf("THD+N      %12.4f %%      %7.1f dB", 100*r.thdn, 20*math.Log10(r.thdn)),
		fmt.Sprintf("SNR        %12.1f dB", r.snr),
		"",
	)

	var hs []string
	for i, v := range r.harmonics {
		hs = append(hs, fmt.Sprintf("H%d %6.1f", i+2, v))
	}
	for i := 0; i < len(hs); i += 5 {
		label := "           "
		if i == 0 {
			label = "Harmonics  "
		}
		out = append(out, label+strings.Join(hs[i:min(i+5, len(hs))], "   "))
	}
	if len(hs) > 0 {
		out = append(out, "           (dB relative to the fundamental)")
	}

	sr := float64(t.tap.desc.SampleRate)
	return append(out, "",
		fmt.Sprintf("Blackman-Harris %d-point FFT, %.1f Hz per bin · min/max since %s (%s)",
			toneSize, sr/toneSize, t.since.Format("15:04:05"), t.clock().Sub(t.since).Round(time.Second)))
}
