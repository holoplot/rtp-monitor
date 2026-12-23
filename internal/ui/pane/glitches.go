package pane

import (
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/holoplot/rtp-monitor/internal/stream"
	"github.com/holoplot/rtp-monitor/internal/theme"
	"github.com/pion/rtp/v2"
)

// Glitches watches every channel of every source for dropouts, clicks,
// replayed packets and clipping, and logs them next to the transport
// faults (lost, late, duplicate packets, timestamp jumps) of the same
// moment.
type Glitches struct {
	base
	log         *glitchLog
	detectors   []*glitchDetector
	receiver    *stream.RTPReceiver
	err         error
	sensitivity int // index into clickSensitivities
}

var _ Pane = (*Glitches)(nil)

func NewGlitches(s *stream.Stream) *Glitches {
	g := &Glitches{base: newBase(KindGlitches, s), log: newGlitchLog(), sensitivity: defaultClickSensitivity}
	g.follow = true
	g.start()
	return g
}

func (g *Glitches) start() {
	g.stop()
	desc := g.stream.Description
	dets := make([]*glitchDetector, len(desc.Sources))
	for i := range dets {
		dets[i] = newGlitchDetector(desc, i, g.log, clickSensitivities[g.sensitivity])
	}
	g.detectors = dets
	g.receiver, g.err = g.stream.NewRTPReceiver(func(i int, _ net.Addr, p *rtp.Packet) {
		if i < len(dets) {
			dets[i].onPacket(p)
		}
	})
}

func (g *Glitches) stop() {
	if g.receiver != nil {
		g.receiver.Close()
		g.receiver = nil
	}
}

func (g *Glitches) SetStream(s *stream.Stream) {
	if g.bind(s) != stream.DescriptionUnchanged {
		g.start()
	}
}

func (g *Glitches) Close() { g.stop() }

func (g *Glitches) Update(msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "enter":
			if g.err != nil {
				g.start()
			}
			return nil
		case "r":
			g.log.reset()
			return nil
		case "+", "=":
			g.setSensitivity(g.sensitivity - 1) // a lower threshold is more sensitive
			return nil
		case "-":
			g.setSensitivity(g.sensitivity + 1)
			return nil
		}
	}
	g.handleScroll(msg)
	return nil
}

func (g *Glitches) setSensitivity(i int) {
	g.sensitivity = max(0, min(i, len(clickSensitivities)-1))
	for _, d := range g.detectors {
		d.setSensitivity(clickSensitivities[g.sensitivity])
	}
}

// View keeps the header with the counters in place and scrolls the log
// below it.
func (g *Glitches) View(w, h int) string {
	head, log := g.lines()
	if len(head) >= h {
		return g.renderLines(head, w, h)
	}
	out := make([]string, len(head))
	for i, l := range head {
		out[i] = fitLine(l, w)
	}
	return strings.Join(out, "\n") + "\n" + g.renderLines(log, w, h-len(head))
}

func (g *Glitches) CopyText() string {
	head, log := g.lines()
	return ansiFree(append(head, log...))
}

// lines returns the header and the log.
func (g *Glitches) lines() (head, log []string) {
	desc := g.stream.Description
	threshold := clickSensitivities[g.sensitivity]
	out := []string{fmt.Sprintf("%d channels · %d source(s) · click threshold %s× (%s dB) · +/- sensitivity · r reset",
		desc.ChannelCount, len(desc.Sources), trimZeros(threshold), trimZeros(math.Round(20*math.Log10(threshold)*10)/10))}
	if g.err != nil {
		return out, []string{"", fmt.Sprintf("Error creating stream receiver: %v", g.err), "Press enter to retry"}
	}
	if !desc.CanDecode() {
		return out, []string{"", fmt.Sprintf("Unsupported encoding %q with %d channels", desc.ContentType, desc.ChannelCount)}
	}

	events, counts, lost, since := g.log.snapshot()
	var parts []string
	for k := range numGlitchKinds {
		label := fmt.Sprintf("%s %d", strings.ToLower(k.String()), counts[k])
		if k == glitchLoss && lost > 0 {
			label += fmt.Sprintf(" (%d packets)", lost)
		}
		if counts[k] > 0 {
			label = lipgloss.NewStyle().Foreground(theme.UI.Warning).Render(label)
		}
		parts = append(parts, label)
	}
	out = append(out,
		"Since "+since.Format("15:04:05")+": "+strings.Join(parts, " · "),
		g.dcLine(),
		"",
	)
	if len(events) == 0 {
		return out, []string{"No glitches."}
	}
	for _, e := range events {
		log = append(log, g.formatEvent(e, int(desc.ChannelCount), len(desc.Sources)))
	}
	return out, log
}

// dcLine names the channels whose mean over the last second exceeds
// dcThreshold.
func (g *Glitches) dcLine() string {
	var parts []string
	for i, d := range g.detectors {
		for ch, dc := range d.dcLevels() {
			if math.Abs(dc) > dcThreshold {
				name := "ch " + strconv.Itoa(ch+1)
				if len(g.detectors) > 1 {
					name = fmt.Sprintf("source %d ch %d", i+1, ch+1)
				}
				parts = append(parts, fmt.Sprintf("%s %.1f dBFS", name, 20*math.Log10(math.Abs(dc))))
			}
		}
	}
	if len(parts) == 0 {
		return "DC offset: none"
	}
	return lipgloss.NewStyle().Foreground(theme.UI.Warning).Render("DC offset: " + strings.Join(parts, ", "))
}

func (g *Glitches) formatEvent(e glitchEvent, channels, sources int) string {
	var what string
	switch e.kind {
	case glitchLoss:
		what = plural(int(e.value), "packet") + " lost"
	case glitchReorder:
		what = plural(int(e.value), "packet") + " late"
	case glitchDuplicate:
		what = "packet received twice"
	case glitchTimestamp:
		what = fmt.Sprintf("timestamp %+d frames", int(e.value))
	case glitchRepeat:
		what = "payload of " + plural(int(e.value), "packet") + " earlier"
	case glitchDropout:
		what = fmt.Sprintf("%s ms of zeros", trimZeros(math.Round(e.value*10)/10))
	case glitchClick:
		what = fmt.Sprintf("%.0f dB over local level", e.value)
	case glitchClip:
		what = "samples at full scale"
	}
	if e.count > 1 {
		what += fmt.Sprintf(" (×%d)", e.count)
	}

	where := ""
	if sources > 1 {
		where = fmt.Sprintf("src %d  ", e.source+1)
	}
	chans := ""
	if e.channels != nil {
		chans = "ch " + channelList(e.channels)
		if len(e.channels) == channels && channels > 1 {
			chans += " (all)"
		}
	}
	line := fmt.Sprintf("%s  %s%-9s %-22s %-34s seq %5d", e.at.Format("15:04:05.000"), where, e.kind, chans, what, e.seq)
	if e.channels != nil { // sample events: where in the packet
		line += fmt.Sprintf(" +%d", e.offset)
	}

	// Faults on every channel at once, and transport faults, point at the
	// stream rather than the material.
	if e.kind.transport() || e.kind == glitchRepeat || len(e.channels) == channels && channels > 1 {
		return lipgloss.NewStyle().Foreground(theme.UI.Warning).Render(line)
	}
	return line
}

// channelList writes 0-based channels 1-based with ranges: "1-3, 5".
func channelList(chs []int) string {
	var parts []string
	for i := 0; i < len(chs); {
		j := i
		for j+1 < len(chs) && chs[j+1] == chs[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, fmt.Sprintf("%d-%d", chs[i]+1, chs[j]+1))
		} else {
			parts = append(parts, strconv.Itoa(chs[i]+1))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
