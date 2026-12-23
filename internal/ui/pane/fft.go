package pane

import (
	"math"
	"math/bits"
	"math/cmplx"
)

// fft computes the discrete Fourier transform of x in place. len(x) must be
// a power of two.
func fft(x []complex128) {
	n := len(x)
	shift := 64 - bits.Len(uint(n)) + 1
	for i := range n {
		if j := int(bits.Reverse64(uint64(i)) >> shift); j > i {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		step := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := range size / 2 {
				a, b := x[start+k], x[start+k+size/2]*w
				x[start+k], x[start+k+size/2] = a+b, a-b
				w *= step
			}
		}
	}
}

// window is a precomputed FFT window with its sums for level scaling.
type window struct {
	w        []float64
	sum      float64 // coherent gain × n
	sumSq    float64
	halfMain int // bins on each side of a tone that hold its main lobe
}

func newWindow(n int, coeffs []float64, halfMain int) *window {
	w := &window{w: make([]float64, n), halfMain: halfMain}
	for i := range n {
		v := 0.0
		for k, c := range coeffs {
			v += c * math.Cos(2*math.Pi*float64(k*i)/float64(n))
		}
		w.w[i] = v
		w.sum += v
		w.sumSq += v * v
	}
	return w
}

// hannWindow is good for displays. blackmanHarrisWindow is the 7-term
// Blackman-Harris window, whose sidelobes stay below -180 dB, so that
// leakage does not limit distortion and noise measurements of 24-bit audio.
func hannWindow(n int) *window { return newWindow(n, []float64{0.5, -0.5}, 2) }
func blackmanHarrisWindow(n int) *window {
	return newWindow(n, []float64{
		0.27105140069342, -0.43329793923448, 0.21812299954311, -0.06592544638803,
		0.01081174209837, -0.00077658482522, 0.00001388721735,
	}, 8)
}

// spectrum returns the one-sided complex spectrum (len(samples)/2+1 bins) of
// samples after applying win.
func spectrum(samples []float64, win *window) []complex128 {
	x := make([]complex128, len(samples))
	for i, s := range samples {
		x[i] = complex(s*win.w[i], 0)
	}
	fft(x)
	return x[:len(x)/2+1]
}

// spectrumDB returns each bin's level in dBFS, scaled so that a full-scale
// sine in the middle of a bin reads 0 dB.
func spectrumDB(samples []float64, win *window) []float64 {
	x := spectrum(samples, win)
	out := make([]float64, len(x))
	for i, v := range x {
		out[i] = 20 * math.Log10(2*cmplx.Abs(v)/win.sum)
	}
	return out
}

// logBands resamples bin levels (dB, as from spectrumDB for an fft of size
// 2*(len(db)-1)) to n bands spaced logarithmically from fmin to the Nyquist
// frequency. A band takes its loudest bin; a band narrower than a bin takes
// the bin its centre falls in.
func logBands(db []float64, sampleRate float64, fmin float64, n int) []float64 {
	out := make([]float64, n)
	fmax := sampleRate / 2
	binHz := fmax / float64(len(db)-1)
	for i := range out {
		f0 := fmin * math.Pow(fmax/fmin, float64(i)/float64(n))
		f1 := fmin * math.Pow(fmax/fmin, float64(i+1)/float64(n))
		lo, hi := int(math.Ceil(f0/binHz)), int(math.Floor(f1/binHz))
		if hi < lo {
			lo = int(math.Round(math.Sqrt(f0*f1) / binHz))
			hi = lo
		}
		lo, hi = max(lo, 0), min(hi, len(db)-1)
		v := math.Inf(-1)
		for k := lo; k <= hi; k++ {
			v = max(v, db[k])
		}
		out[i] = v
	}
	return out
}

// bandPosition returns where frequency f falls on a log axis from fmin to
// fmax that is n cells long.
func bandPosition(f, fmin, fmax float64, n int) int {
	return int(math.Log(f/fmin) / math.Log(fmax/fmin) * float64(n))
}

// formatHz writes a frequency compactly: 50, 500, 1k, 2.5k, 20k.
func formatHz(f float64) string {
	switch {
	case f >= 1000 && math.Mod(f, 1000) == 0:
		return fmtFloat(f/1000) + "k"
	case f >= 1000:
		return fmtFloat(math.Round(f/100)/10) + "k"
	default:
		return fmtFloat(math.Round(f))
	}
}

func fmtFloat(v float64) string {
	return trimZeros(math.Round(v*10) / 10)
}
