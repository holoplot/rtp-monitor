package pane

import (
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/holoplot/rtp-monitor/internal/stream"
	"github.com/pion/rtp/v2"
)

// audioTap keeps the latest samples of one channel of one source. Packets
// arrive on receiver goroutines; everything else runs on the UI goroutine.
type audioTap struct {
	desc stream.StreamDescription

	mu              sync.Mutex
	source, channel int
	buf             []float64 // ring of the latest samples
	pos, filled     int
	lastPacket      time.Time
}

func newAudioTap(desc stream.StreamDescription, size int) *audioTap {
	return &audioTap{desc: desc, buf: make([]float64, size)}
}

func (t *audioTap) onPacket(i int, p *rtp.Packet) {
	t.mu.Lock()
	src, ch := t.source, t.channel
	t.mu.Unlock()
	if i != src {
		return
	}
	frames, err := t.desc.ExtractSamples(p)
	if err != nil {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	if t.source != src || t.channel != ch {
		return // selection changed meanwhile
	}
	for _, f := range frames {
		if ch >= len(f) {
			return
		}
		t.buf[t.pos] = float64(f[ch]) / math.MaxInt32
		t.pos = (t.pos + 1) % len(t.buf)
		t.filled = min(t.filled+1, len(t.buf))
	}
	t.lastPacket = time.Now()
}

// push adds samples directly, for tests.
func (t *audioTap) push(samples ...float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range samples {
		t.buf[t.pos] = s
		t.pos = (t.pos + 1) % len(t.buf)
		t.filled = min(t.filled+1, len(t.buf))
	}
	t.lastPacket = time.Now()
}

// latest returns the last n samples, oldest first, or nil if fewer than n
// arrived or none arrived within staleAfter.
func (t *audioTap) latest(n int) []float64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n > len(t.buf) || t.filled < n || time.Since(t.lastPacket) > staleAfter {
		return nil
	}
	out := make([]float64, n)
	start := (t.pos - n + len(t.buf)) % len(t.buf)
	for i := range out {
		out[i] = t.buf[(start+i)%len(t.buf)]
	}
	return out
}

// selection returns the analysed source and channel.
func (t *audioTap) selection() (source, channel int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.source, t.channel
}

// sel changes the analysed source and channel and drops the samples kept.
func (t *audioTap) sel(source, channel int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.source, t.channel = source, channel
	t.pos, t.filled = 0, 0
}

// trimZeros formats v without trailing zeros: 2, 2.5.
func trimZeros(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
