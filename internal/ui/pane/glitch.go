package pane

import (
	"hash/fnv"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/holoplot/rtp-monitor/internal/stream"
	"github.com/pion/rtp/v2"
)

// glitchKind is the type of a detected glitch. Transport kinds come first.
type glitchKind int

const (
	glitchLoss      glitchKind = iota // packets missing from the sequence
	glitchReorder                     // a packet older than the last one
	glitchDuplicate                   // the same sequence number twice
	glitchTimestamp                   // timestamp not continuing from the last packet
	glitchRepeat                      // payload identical to a recent packet
	glitchDropout                     // a short run of exact zeros inside audio
	glitchClick                       // an isolated spike the signal cannot explain
	glitchClip                        // samples at full scale
	numGlitchKinds
)

func (k glitchKind) String() string {
	return [...]string{"LOSS", "REORDER", "DUPLICATE", "TS JUMP", "REPEAT", "DROPOUT", "CLICK", "CLIP"}[k]
}

func (k glitchKind) transport() bool { return k <= glitchTimestamp }

const (
	maxGlitchEvents = 1000
	coalesceWindow  = 250 * time.Millisecond // repeats of a kind within this merge
	lpcOrder        = 16                     // samples the click predictor looks back
	lpcBlock        = 1024                   // samples between predictor updates
	clickSettle     = lpcOrder + 4           // samples a click disturbs the prediction
	clickPost       = 240                    // samples after that must be calm again
	clickCalm       = 2.5                    // how calm: residual at most this × the level before
	clickMinLevel   = 1e-4                   // residuals below -80 dBFS are never clicks
	activityLevel   = 1e-4                   // -80 dBFS: the channel carries audio
	activityWindow  = 240                    // samples of audio needed before a dropout
	clipLevel       = 0.9999
	clipRun         = 3
	dcThreshold     = 1e-3 // -60 dBFS
	repeatHistory   = 16   // packets compared for repeated payloads
	repeatMinPeak   = 3e-5 // -90 dBFS: quieter packets may repeat legitimately
	repeatQuiet     = 64   // packets without any repetition before a replay
)

// clickSensitivities are the thresholds +/- step through: a residual this
// many times the local level is a click candidate. Real program material
// has quiet onsets up to about 10× (20 dB), so the default is 14×.
var clickSensitivities = []float64{6, 8, 10, 14, 20, 30}

const defaultClickSensitivity = 3

// glitchEvent is one log entry. Audio events at the same sample on several
// channels merge into one; repeats of a kind within coalesceWindow merge too.
type glitchEvent struct {
	at       time.Time
	kind     glitchKind
	source   int
	channels []int // sorted, 0-based; nil for transport events
	seq      uint16
	ts       uint32
	offset   int     // frame within the packet
	frame    int64   // frames analysed on the source before this event
	value    float64 // lost packets, frames, dB, ms or packets back, by kind
	count    int     // occurrences merged into this entry
}

// glitchLog collects events from the detectors of all sources.
type glitchLog struct {
	mu     sync.Mutex
	events []glitchEvent
	counts [numGlitchKinds]int
	lost   int // packets
	since  time.Time
}

func newGlitchLog() *glitchLog { return &glitchLog{since: time.Now()} }

func (l *glitchLog) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events, l.counts, l.lost, l.since = nil, [numGlitchKinds]int{}, 0, time.Now()
}

func (l *glitchLog) add(e glitchEvent) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if e.kind == glitchLoss {
		l.lost += int(e.value)
	}
	for i := len(l.events) - 1; i >= max(len(l.events)-16, 0); i-- {
		p := &l.events[i]
		if p.kind != e.kind || p.source != e.source {
			continue
		}
		switch e.kind {
		case glitchClick, glitchDropout:
			// The same moment on another channel.
			if d := e.frame - p.frame; d >= -2 && d <= 2 {
				for _, ch := range e.channels {
					if !slices.Contains(p.channels, ch) {
						p.channels = append(p.channels, ch)
					}
				}
				slices.Sort(p.channels)
				p.value = max(p.value, e.value)
				return
			}
		default:
			if e.at.Sub(p.at) < coalesceWindow && e.at.Sub(p.at) >= 0 {
				p.count++
				l.counts[e.kind]++
				if e.kind == glitchLoss {
					p.value += e.value
				} else {
					p.value = max(p.value, e.value)
				}
				for _, ch := range e.channels {
					if !slices.Contains(p.channels, ch) {
						p.channels = append(p.channels, ch)
					}
				}
				slices.Sort(p.channels)
				return
			}
		}
	}

	e.count = 1
	l.counts[e.kind]++
	l.events = append(l.events, e)
	if n := len(l.events) - maxGlitchEvents; n > 0 {
		l.events = append(l.events[:0:0], l.events[n:]...)
	}
}

// snapshot returns copies of the events and counters.
func (l *glitchLog) snapshot() ([]glitchEvent, [numGlitchKinds]int, int, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events), l.counts, l.lost, l.since
}

// packetPos locates a sample in the stream.
type packetPos struct {
	seq    uint16
	ts     uint32
	offset int
	frame  int64
}

type clickCandidate struct {
	pos     packetPos
	score   float64 // residual over local level, dB
	base    float64 // local level when it occurred
	coef    [lpcOrder]float64
	postSum float64
	postN   int
}

// recentSize is the number of past samples each channel keeps for the
// backward prediction; it must exceed lpcOrder+1.
const recentSize = 64

// channelState is the per-channel state of a glitchDetector.
type channelState struct {
	hist          [lpcOrder]float64   // hist[0] is the newest sample
	recent        [recentSize]float64 // recent[frame%recentSize]
	block         []float64
	coef          [lpcOrder]float64
	scale         float64 // running mean of |residual|
	ready         bool    // coef and scale are usable
	suppressUntil int64   // no click candidates before this frame
	pending       []clickCandidate

	zeroRun      int
	zeroStart    packetPos
	activeBefore bool
	lastActive   int64

	clipRun int

	dcSum float64
	dcN   int
	dc    float64
}

// glitchDetector analyses the packets of one source. Its methods may be
// called from several receiver goroutines.
type glitchDetector struct {
	mu          sync.Mutex
	desc        stream.StreamDescription
	source      int
	log         *glitchLog
	sensitivity float64
	now         func() time.Time

	started    bool
	lastSeq    uint16
	lastTS     uint32
	lastFrames int
	frame      int64
	hashes     []uint64
	channels   []*channelState

	// A run of packets matching the packets runDist earlier.
	runDist, runLen int
	runStart        packetPos
	runQualifies    bool  // no packet repeated anything for a while before it
	packets         int64 // packets compared
	lastMatch       int64 // the last packet that matched any earlier one
}

func newGlitchDetector(desc stream.StreamDescription, source int, log *glitchLog, sensitivity float64) *glitchDetector {
	d := &glitchDetector{desc: desc, source: source, log: log, sensitivity: sensitivity, now: time.Now, lastMatch: -repeatQuiet - 1}
	d.channels = make([]*channelState, desc.ChannelCount)
	for i := range d.channels {
		d.channels[i] = &channelState{block: make([]float64, 0, lpcBlock), lastActive: math.MinInt64 / 2}
	}
	return d
}

func (d *glitchDetector) setSensitivity(s float64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sensitivity = s
}

// dcLevels returns the mean of each channel over the last second.
func (d *glitchDetector) dcLevels() []float64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]float64, len(d.channels))
	for i, c := range d.channels {
		out[i] = c.dc
	}
	return out
}

func (d *glitchDetector) emit(kind glitchKind, pos packetPos, channels []int, value float64) {
	d.log.add(glitchEvent{
		at: d.now(), kind: kind, source: d.source, channels: channels,
		seq: pos.seq, ts: pos.ts, offset: pos.offset, frame: pos.frame, value: value,
	})
}

func (d *glitchDetector) onPacket(p *rtp.Packet) {
	d.mu.Lock()
	defer d.mu.Unlock()

	frames, err := d.desc.ExtractSamples(p)
	if err != nil {
		return
	}
	pos := packetPos{seq: p.SequenceNumber, ts: p.Timestamp, frame: d.frame}

	if d.started {
		switch delta := p.SequenceNumber - d.lastSeq; {
		case delta == 0:
			d.emit(glitchDuplicate, pos, nil, 1)
			return
		case delta >= 0x8000:
			d.emit(glitchReorder, pos, nil, float64(0x10000-int(delta)))
			return
		case delta > 1:
			d.emit(glitchLoss, pos, nil, float64(delta-1))
			d.breakContinuity()
		default:
			if want := d.lastTS + uint32(d.lastFrames); p.Timestamp != want {
				d.emit(glitchTimestamp, pos, nil, float64(int32(p.Timestamp-want)))
				d.breakContinuity()
			}
		}
	}
	d.started, d.lastSeq, d.lastTS, d.lastFrames = true, p.SequenceNumber, p.Timestamp, len(frames)

	d.checkRepeat(p.Payload, frames, pos)

	for i, f := range frames {
		pos.offset, pos.frame = i, d.frame
		for ch, s := range f {
			if ch < len(d.channels) {
				d.sample(ch, float64(s)/math.MaxInt32, pos)
			}
		}
		d.frame++
	}
}

// breakContinuity follows a gap in the stream: the samples on either side
// do not belong together, so the predictor must not judge the first ones.
func (d *glitchDetector) breakContinuity() {
	for _, c := range d.channels {
		c.hist = [lpcOrder]float64{}
		c.pending = c.pending[:0]
		c.suppressUntil = d.frame + lpcOrder
		c.zeroRun, c.clipRun = 0, 0
	}
	d.runDist, d.runLen = 0, 0
}

// checkRepeat reports packets that replay earlier ones: a run of packets
// identical to those dist packets before, which ends within dist packets
// and follows repeatQuiet packets that repeated nothing. Periodic signals,
// such as a generated 1 kHz tone, also repeat exactly, but they keep doing
// so. Packets near silence may repeat legitimately and end a run.
func (d *glitchDetector) checkRepeat(payload []byte, frames []stream.SampleFrame, pos packetPos) {
	peak := 0.0
	for _, f := range frames {
		for _, s := range f {
			peak = max(peak, math.Abs(float64(s)/math.MaxInt32))
		}
	}
	h := fnv.New64a()
	h.Write(payload)
	sum := h.Sum64()
	matches := func(dist int) bool {
		return dist <= len(d.hashes) && d.hashes[len(d.hashes)-dist] == sum
	}

	first := 0 // the nearest earlier packet this one equals
	if peak >= repeatMinPeak {
		for dist := 1; dist <= len(d.hashes); dist++ {
			if matches(dist) {
				first = dist
				break
			}
		}
	}

	if d.runDist > 0 && first > 0 && matches(d.runDist) {
		d.runLen++
	} else {
		if d.runDist > 0 && d.runLen <= d.runDist && d.runQualifies {
			d.emit(glitchRepeat, d.runStart, nil, float64(d.runDist))
		}
		d.runDist, d.runLen = 0, 0
		if first > 0 {
			d.runDist, d.runLen, d.runStart = first, 1, pos
			d.runQualifies = d.packets-d.lastMatch > repeatQuiet
		}
	}
	if first > 0 {
		d.lastMatch = d.packets
	}
	d.packets++

	d.hashes = append(d.hashes, sum)
	if len(d.hashes) > repeatHistory {
		d.hashes = d.hashes[1:]
	}
}

// sample analyses one sample of channel ch.
func (d *glitchDetector) sample(ch int, x float64, pos packetPos) {
	c := d.channels[ch]
	f := pos.frame

	// Dropouts: a run of exact zeros between 1 and 200 ms right after audio.
	if x == 0 {
		if c.zeroRun == 0 {
			c.zeroStart, c.activeBefore = pos, f-c.lastActive <= activityWindow
		}
		c.zeroRun++
	} else {
		sr := float64(d.desc.SampleRate)
		if ms := float64(c.zeroRun) / sr * 1000; c.activeBefore && ms >= 1 && ms <= 200 {
			d.emit(glitchDropout, c.zeroStart, []int{ch}, ms)
		}
		c.zeroRun = 0
		if math.Abs(x) > activityLevel {
			c.lastActive = f
		}
	}

	// Clipping: clipRun samples in a row at full scale, reported once per run.
	if math.Abs(x) >= clipLevel {
		c.clipRun++
		if c.clipRun == clipRun {
			d.emit(glitchClip, pos, []int{ch}, clipRun)
		}
	} else {
		c.clipRun = 0
	}

	// DC offset over one second.
	c.dcSum += x
	c.dcN++
	if c.dcN >= int(d.desc.SampleRate) {
		c.dc, c.dcSum, c.dcN = c.dcSum/float64(c.dcN), 0, 0
	}

	d.clickSample(c, ch, x, pos)

	copy(c.hist[1:], c.hist[:lpcOrder-1])
	c.hist[0] = x
	c.block = append(c.block, x)
	if len(c.block) == lpcBlock {
		c.coef = lpc(c.block)
		if !c.ready {
			c.scale, c.ready = meanResidual(c.block, c.coef), true
		}
		c.block = c.block[:0]
	}
}

// clickSample runs the click detector. A sample the linear predictor misses
// by far more than the local level is a candidate. It is a click if
//   - predicting backwards from the samples after it misses as well, at it
//     or the sample before (a splice shows there): a change in the material
//     is only missed going forwards, and
//   - the residual is calm again once the spike has left the predictor's
//     history: transients fail this, since new material keeps it high.
func (d *glitchDetector) clickSample(c *channelState, ch int, x float64, pos packetPos) {
	pred := 0.0
	for k, a := range c.coef {
		pred += a * c.hist[k]
	}
	e := math.Abs(x - pred)
	f := pos.frame
	c.recent[f%recentSize] = x

	disturbed := false
	keep := c.pending[:0]
	for _, cand := range c.pending {
		age := f - cand.pos.frame
		switch {
		case age == lpcOrder:
			// x[n+1..n+lpcOrder] are known now.
			n := cand.pos.frame
			eb := max(backwardResidual(c, cand.coef, n), backwardResidual(c, cand.coef, n-1))
			if eb <= d.sensitivity*cand.base {
				continue // only missed going forwards: not a click
			}
			disturbed = true
			keep = append(keep, cand)
		case age <= clickSettle:
			disturbed = true
			keep = append(keep, cand)
		case age <= clickSettle+clickPost:
			cand.postSum += e
			cand.postN++
			if age < clickSettle+clickPost {
				keep = append(keep, cand)
			} else if cand.postSum/float64(cand.postN) <= clickCalm*cand.base {
				d.emit(glitchClick, cand.pos, []int{ch}, cand.score)
			}
		}
	}
	c.pending = keep

	if !c.ready || disturbed {
		return
	}
	threshold := d.sensitivity * c.scale
	if f >= c.suppressUntil && e > threshold && e > clickMinLevel {
		c.pending = append(c.pending, clickCandidate{pos: pos, base: c.scale, score: 20 * math.Log10(e/c.scale), coef: c.coef})
	}
	// The level follows the residual, each sample counting at most up to the
	// threshold, so that one spike hardly moves it but a louder passage does.
	c.scale += (min(e, threshold) - c.scale) / activityWindow
	c.scale = max(c.scale, 1e-9)
}

// backwardResidual is the error of predicting sample m from the lpcOrder
// samples after it. The backward predictor of a stationary signal has the
// forward coefficients.
func backwardResidual(c *channelState, coef [lpcOrder]float64, m int64) float64 {
	pred := 0.0
	for k, a := range coef {
		pred += a * c.recent[(m+1+int64(k))%recentSize]
	}
	return math.Abs(c.recent[m%recentSize] - pred)
}

// meanResidual is the mean prediction error of coef over block.
func meanResidual(block []float64, coef [lpcOrder]float64) float64 {
	sum := 0.0
	for n := lpcOrder; n < len(block); n++ {
		p := 0.0
		for k, a := range coef {
			p += a * block[n-1-k]
		}
		sum += math.Abs(block[n] - p)
	}
	return max(sum/float64(len(block)-lpcOrder), 1e-9)
}

// lpc returns linear prediction coefficients for block, so that a sample is
// predicted as the sum of coef[k] × the sample k+1 steps back. It uses the
// autocorrelation method with a Hann window and Levinson-Durbin recursion.
func lpc(block []float64) [lpcOrder]float64 {
	n := len(block)
	w := make([]float64, n)
	for i, x := range block {
		w[i] = x * (0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1)))
	}
	var r [lpcOrder + 1]float64
	for lag := range r {
		for i := lag; i < n; i++ {
			r[lag] += w[i] * w[i-lag]
		}
	}
	var a [lpcOrder]float64
	if r[0] == 0 {
		return a
	}
	r[0] *= 1 + 1e-9 // a little white noise keeps the recursion stable

	errPow := r[0]
	var tmp [lpcOrder]float64
	for i := range lpcOrder {
		acc := r[i+1]
		for j := range i {
			acc -= a[j] * r[i-j]
		}
		k := acc / errPow
		tmp = a
		a[i] = k
		for j := range i {
			a[j] = tmp[j] - k*tmp[i-1-j]
		}
		errPow *= 1 - k*k
		if errPow <= 0 {
			break
		}
	}
	return a
}
