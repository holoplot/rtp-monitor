package pane

import (
	"fmt"
	"net"

	tea "charm.land/bubbletea/v2"
	"github.com/holoplot/rtp-monitor/internal/stream"
	"github.com/pion/rtp/v2"
)

// analyzer is the common part of panes that analyse one channel of one
// source: the receiver, the sample tap and the channel and source keys.
type analyzer struct {
	base
	size     int // samples the tap keeps
	tap      *audioTap
	receiver *stream.RTPReceiver
	err      error
}

func newAnalyzer(kind Kind, s *stream.Stream, size int) analyzer {
	a := analyzer{base: newBase(kind, s), size: size}
	a.start()
	return a
}

// start (re)creates the tap and receiver, keeping the selection if the new
// format still has that source and channel.
func (a *analyzer) start() {
	a.stop()
	src, ch := 0, 0
	if a.tap != nil {
		src, ch = a.tap.selection()
	}
	desc := a.stream.Description
	a.tap = newAudioTap(desc, a.size)
	if src < len(desc.Sources) && ch < int(desc.ChannelCount) {
		a.tap.sel(src, ch)
	}
	tap := a.tap
	a.receiver, a.err = a.stream.NewRTPReceiver(func(i int, _ net.Addr, p *rtp.Packet) {
		tap.onPacket(i, p)
	})
}

func (a *analyzer) stop() {
	if a.receiver != nil {
		a.receiver.Close()
		a.receiver = nil
	}
}

func (a *analyzer) SetStream(s *stream.Stream) {
	if a.bind(s) != stream.DescriptionUnchanged {
		a.start()
	}
}

func (a *analyzer) Close() { a.stop() }

// handleKey applies Enter (retry), ←→/hl (channel) and [] (source). It
// reports whether msg was consumed.
func (a *analyzer) handleKey(msg tea.Msg) bool {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return false
	}
	desc := a.tap.desc
	src, ch := a.tap.selection()
	channels, sources := max(int(desc.ChannelCount), 1), max(len(desc.Sources), 1)
	switch k.String() {
	case "enter":
		if a.err == nil {
			return false
		}
		a.start()
		return true
	case "left", "h":
		ch = (ch - 1 + channels) % channels
	case "right", "l":
		ch = (ch + 1) % channels
	case "[":
		src = (src - 1 + sources) % sources
	case "]":
		src = (src + 1) % sources
	default:
		return false
	}
	a.tap.sel(src, ch)
	return true
}

// header describes what is analysed, e.g. "Ch 1/2 · 239.1.1.1:5004 · 48 kHz".
func (a *analyzer) header() string {
	desc := a.tap.desc
	src, ch := a.tap.selection()
	h := fmt.Sprintf("Ch %d/%d", ch+1, desc.ChannelCount)
	if src < len(desc.Sources) {
		s := desc.Sources[src]
		h += fmt.Sprintf(" · %s:%d", s.DestinationAddress, s.DestinationPort)
		if len(desc.Sources) > 1 {
			h += fmt.Sprintf(" (%d/%d)", src+1, len(desc.Sources))
		}
	}
	return h + fmt.Sprintf(" · %s kHz", trimZeros(float64(desc.SampleRate)/1000))
}

// keysHelp lists the selection keys that apply to this stream.
func (a *analyzer) keysHelp() string {
	h := "←→ channel"
	if len(a.tap.desc.Sources) > 1 {
		h += " · [] source"
	}
	return h
}

// problem returns lines explaining why there is nothing to analyse, or nil.
func (a *analyzer) problem() []string {
	if a.err != nil {
		return []string{fmt.Sprintf("Error creating stream receiver: %v", a.err), "Press enter to retry"}
	}
	desc := a.tap.desc
	if !desc.CanDecode() {
		return []string{fmt.Sprintf("Unsupported encoding %q with %d channels", desc.ContentType, desc.ChannelCount)}
	}
	return nil
}
