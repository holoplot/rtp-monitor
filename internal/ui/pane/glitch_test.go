package pane

import (
	"math"
	"math/rand"
	"slices"
	"testing"
	"time"

	"github.com/holoplot/rtp-monitor/internal/stream"
	"github.com/pion/rtp/v2"
)

const glitchTestChannels = 4

func glitchDesc() stream.StreamDescription {
	return stream.StreamDescription{SampleRate: 48000, ChannelCount: glitchTestChannels, ContentType: stream.ContentTypePCM24}
}

// l24Packet encodes frames (one []float64 per frame) as an L24 RTP packet.
func l24Packet(seq uint16, ts uint32, frames [][]float64) *rtp.Packet {
	payload := make([]byte, 0, len(frames)*len(frames[0])*3)
	for _, f := range frames {
		for _, v := range f {
			s := int32(math.Round(max(-1, min(v, 1-1.0/(1<<23))) * (1 << 23)))
			payload = append(payload, byte(s>>16), byte(s>>8), byte(s))
		}
	}
	return &rtp.Packet{Header: rtp.Header{SequenceNumber: seq, Timestamp: ts}, Payload: payload}
}

// program is music-like test material: a few drifting partials with a
// slowly changing envelope and some low-passed noise, different per channel.
func program(n, channels int, seed int64) [][]float64 {
	rng := rand.New(rand.NewSource(seed))
	out := make([][]float64, n)
	type partial struct{ f, a, ph float64 }
	parts := make([][]partial, channels)
	for ch := range parts {
		for range 6 {
			parts[ch] = append(parts[ch], partial{80 + rng.Float64()*4000, 0.02 + rng.Float64()*0.08, rng.Float64() * 6})
		}
	}
	lp := make([]float64, channels)
	for i := range out {
		t := float64(i) / 48000
		out[i] = make([]float64, channels)
		env := 0.6 + 0.4*math.Sin(2*math.Pi*0.7*t)
		for ch := range channels {
			v := 0.0
			for _, p := range parts[ch] {
				v += p.a * math.Sin(2*math.Pi*p.f*t*(1+0.002*math.Sin(2*math.Pi*0.3*t))+p.ph)
			}
			lp[ch] += 0.05 * ((rng.Float64()-0.5)*0.2 - lp[ch])
			out[i][ch] = env*v + lp[ch]
		}
	}
	return out
}

// feed sends samples to d in 48-frame packets starting at seq 1000.
func feed(d *glitchDetector, samples [][]float64) {
	for i := 0; i+48 <= len(samples); i += 48 {
		d.onPacket(l24Packet(uint16(1000+i/48), uint32(i), samples[i:i+48]))
	}
}

func detect(samples [][]float64) []glitchEvent {
	log := newGlitchLog()
	d := newGlitchDetector(glitchDesc(), 0, log, clickSensitivities[defaultClickSensitivity])
	clock := time.Unix(0, 0)
	d.now = func() time.Time { clock = clock.Add(time.Second); return clock } // never coalesce
	feed(d, samples)
	events, _, _, _ := log.snapshot()
	return events
}

func TestGlitchCleanProgramIsQuiet(t *testing.T) {
	for seed := range int64(3) {
		if ev := detect(program(48000*3, glitchTestChannels, seed)); len(ev) > 0 {
			t.Errorf("seed %d: %d false events, first %+v", seed, len(ev), ev[0])
		}
	}
}

func TestGlitchClickOnAllChannels(t *testing.T) {
	s := program(48000*2, glitchTestChannels, 7)
	at := 48000 + 123
	for ch := range glitchTestChannels {
		s[at][ch] += 0.05 // a -26 dBFS step for one sample
	}
	ev := detect(s)
	if len(ev) != 1 || ev[0].kind != glitchClick || len(ev[0].channels) != glitchTestChannels {
		t.Fatalf("events %+v", ev)
	}
	if e := ev[0]; e.frame != int64(at) || e.seq != uint16(1000+at/48) || e.offset != at%48 {
		t.Errorf("located at frame %d seq %d offset %d", e.frame, e.seq, e.offset)
	}
}

func TestGlitchClickOnOneChannel(t *testing.T) {
	s := program(48000*2, glitchTestChannels, 8)
	s[60000][2] -= 0.05
	ev := detect(s)
	if len(ev) != 1 || ev[0].kind != glitchClick || len(ev[0].channels) != 1 || ev[0].channels[0] != 2 {
		t.Fatalf("events %+v", ev)
	}
}

func TestGlitchSmallClickInQuietPassage(t *testing.T) {
	// The detector judges a spike against the local level, so in a passage
	// 40 dB quieter a click 40 dB smaller stands out just as well.
	s := program(48000*2, glitchTestChannels, 8)
	for i := range s {
		for ch := range s[i] {
			s[i][ch] *= 0.01
		}
	}
	s[60000][2] -= 0.0005
	ev := detect(s)
	if len(ev) != 1 || ev[0].kind != glitchClick || ev[0].channels[0] != 2 {
		t.Fatalf("events %+v", ev)
	}
}

func TestGlitchTransientIsNoClick(t *testing.T) {
	s := program(48000*2, glitchTestChannels, 9)
	rng := rand.New(rand.NewSource(1))
	for i := 50000; i < 50000+4800; i++ { // a 100 ms noise burst, like a snare
		decay := math.Exp(-float64(i-50000) / 1500)
		for ch := range glitchTestChannels {
			s[i][ch] += (rng.Float64() - 0.5) * 0.8 * decay
		}
	}
	if ev := detect(s); len(ev) > 0 {
		t.Errorf("transient taken for %d events, first %+v", len(ev), ev[0])
	}
}

func TestGlitchDropout(t *testing.T) {
	s := program(48000*2, glitchTestChannels, 10)
	for i := 60000; i < 60000+96; i++ { // 2 ms
		for ch := range glitchTestChannels {
			s[i][ch] = 0
		}
	}
	var drop *glitchEvent
	for _, e := range detect(s) {
		if e.kind == glitchDropout {
			drop = &e
		}
	}
	if drop == nil || len(drop.channels) != glitchTestChannels || drop.frame != 60000 || math.Abs(drop.value-2) > 1e-9 {
		t.Fatalf("dropout %+v", drop)
	}
}

func TestGlitchSilenceIsNoDropout(t *testing.T) {
	s := make([][]float64, 48000)
	for i := range s {
		s[i] = make([]float64, glitchTestChannels)
		if i > 20000 && i < 20010 {
			s[i][0] = 1e-6 // a stray LSB inside silence
		}
	}
	if ev := detect(s); len(ev) > 0 {
		t.Errorf("events in silence: %+v", ev)
	}
}

// sendPackets sends the 48-frame packets of s with the given indices.
func sendPackets(d *glitchDetector, s [][]float64, idx ...int) {
	for i, p := range idx {
		d.onPacket(l24Packet(uint16(i), uint32(i*48), s[p*48:p*48+48]))
	}
}

func TestGlitchRepeatedPackets(t *testing.T) {
	s := program(48*200, glitchTestChannels, 11)
	seq := func(from, to int) []int { // packets from..to-1
		var out []int
		for i := from; i < to; i++ {
			out = append(out, i)
		}
		return out
	}
	cat := func(parts ...[]int) []int { return slices.Concat(parts...) }
	for _, c := range []struct {
		name string
		idx  []int
		dist float64
	}{
		{"one packet replayed", cat(seq(0, 100), []int{97}, seq(100, 110)), 3},
		{"last packet again", cat(seq(0, 100), []int{99}, seq(100, 110)), 1},
		{"a block of three", cat(seq(0, 100), seq(97, 100), seq(100, 110)), 3},
	} {
		log := newGlitchLog()
		sendPackets(newGlitchDetector(glitchDesc(), 0, log, 10), s, c.idx...)
		ev, counts, _, _ := log.snapshot()
		if counts[glitchRepeat] != 1 || ev[0].value != c.dist {
			t.Errorf("%s: events %+v", c.name, ev)
		}
	}
}

func TestGlitchRepeatsWithinPeriodicMaterialAreIgnored(t *testing.T) {
	// A wavetable of 15 packets that slips by one sample now and then.
	table := program(48*15, glitchTestChannels, 12)
	var s [][]float64
	for len(s) < 48000 {
		s = append(s, table...)
		s = append(s, table[0])
	}
	log := newGlitchLog()
	feed(newGlitchDetector(glitchDesc(), 0, log, 10), s)
	if _, counts, _, _ := log.snapshot(); counts[glitchRepeat] > 0 {
		t.Errorf("%d repeats", counts[glitchRepeat])
	}
}

func TestGlitchPeriodicToneIsNoRepeat(t *testing.T) {
	for _, freq := range []float64{1000, 800, 500} { // periods of 1, 5 and 2 packets
		s := make([][]float64, 48000)
		for i := range s {
			v := 0.5 * math.Sin(2*math.Pi*freq*float64(i)/48000)
			s[i] = []float64{v, v, v, v}
		}
		if ev := detect(s); len(ev) > 0 {
			t.Errorf("%v Hz: %d events, first %+v", freq, len(ev), ev[0])
		}
	}
}

func TestGlitchTransport(t *testing.T) {
	log := newGlitchLog()
	d := newGlitchDetector(glitchDesc(), 1, log, 10)
	clock := time.Unix(0, 0)
	d.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	s := program(48*20, glitchTestChannels, 12)
	pkt := func(seq uint16, ts uint32, i int) { d.onPacket(l24Packet(seq, ts, s[i*48:i*48+48])) }

	pkt(1, 0, 0)
	pkt(2, 48, 1)
	pkt(5, 192, 2)  // 3 and 4 lost
	pkt(5, 192, 2)  // duplicate
	pkt(4, 144, 3)  // late
	pkt(6, 300, 4)  // timestamp jumps by 60 frames
	pkt(7, 348, 5)  // fine
	pkt(0, 9999, 6) // wraps backwards: late by 7
	pkt(8, 396, 7)  // fine again
	ev, counts, lost, _ := log.snapshot()
	want := []glitchKind{glitchLoss, glitchDuplicate, glitchReorder, glitchTimestamp, glitchReorder}
	if len(ev) != len(want) {
		t.Fatalf("events %+v", ev)
	}
	for i, k := range want {
		if ev[i].kind != k || ev[i].source != 1 {
			t.Errorf("event %d: %v, want %v", i, ev[i].kind, k)
		}
	}
	if lost != 2 || counts[glitchLoss] != 1 || ev[3].value != 60 || ev[4].value != 7 {
		t.Errorf("lost %d, ts jump %v, late %v", lost, ev[3].value, ev[4].value)
	}
}

func TestGlitchClipping(t *testing.T) {
	s := program(48000, glitchTestChannels, 13)
	for i := 30000; i < 30010; i++ {
		s[i][1] = 1
	}
	var clips int
	for _, e := range detect(s) {
		if e.kind == glitchClip {
			clips++
		}
	}
	if clips != 1 {
		t.Errorf("%d clip events, want 1", clips)
	}
}

func TestGlitchLogCoalesces(t *testing.T) {
	log := newGlitchLog()
	at := time.Unix(100, 0)
	log.add(glitchEvent{at: at, kind: glitchLoss, value: 2})
	log.add(glitchEvent{at: at.Add(100 * time.Millisecond), kind: glitchLoss, value: 1})
	log.add(glitchEvent{at: at.Add(time.Second), kind: glitchLoss, value: 1})
	ev, counts, lost, _ := log.snapshot()
	if len(ev) != 2 || ev[0].count != 2 || ev[0].value != 3 || counts[glitchLoss] != 3 || lost != 4 {
		t.Errorf("events %+v counts %v lost %d", ev, counts[glitchLoss], lost)
	}
}

func TestLPCPredictsSine(t *testing.T) {
	s := sine(lpcBlock, 440, 0.5, 48000)
	a := lpc(s)
	var maxErr float64
	for n := lpcOrder; n < len(s); n++ {
		p := 0.0
		for k := range lpcOrder {
			p += a[k] * s[n-1-k]
		}
		maxErr = max(maxErr, math.Abs(s[n]-p))
	}
	if maxErr > 1e-3 {
		t.Errorf("prediction error %v", maxErr)
	}
}
