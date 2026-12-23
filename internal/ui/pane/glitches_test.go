package pane

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestGlitchesPane(t *testing.T) {
	p := NewGlitches(testStream()) // detached: the receiver fails
	if !strings.Contains(p.CopyText(), "Error creating stream receiver") {
		t.Fatalf("no error shown:\n%s", p.CopyText())
	}
	p.err = nil
	if !strings.Contains(p.CopyText(), "No glitches.") || !strings.Contains(p.CopyText(), "DC offset: none") {
		t.Fatalf("empty pane:\n%s", p.CopyText())
	}

	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	p.log.add(glitchEvent{at: at, kind: glitchLoss, seq: 100, value: 3})
	p.log.add(glitchEvent{at: at.Add(time.Second), kind: glitchClick, channels: []int{0, 1}, seq: 200, offset: 17, frame: 5000, value: 31.6})
	p.log.add(glitchEvent{at: at.Add(2 * time.Second), kind: glitchDropout, channels: []int{1}, seq: 300, offset: 3, frame: 9000, value: 2})
	p.log.add(glitchEvent{at: at.Add(3 * time.Second), kind: glitchRepeat, seq: 400, value: 1})

	text := p.CopyText()
	for _, want := range []string{
		"loss 1 (3 packets)", "click 1", "dropout 1", "repeat 1",
		"12:00:00.000  LOSS", "3 packets lost                     seq   100\n",
		"12:00:01.000  CLICK     ch 1-2 (all)",
		"32 dB over local level",
		"seq   200 +17",
		"12:00:02.000  DROPOUT   ch 2", "2 ms of zeros",
		"payload of 1 packet earlier        seq   400",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "seq   400 +") || strings.Contains(text, "seq   100 +") {
		t.Error("packet events show a sample offset")
	}
	if strings.Contains(text, "src 1") {
		t.Error("source shown for a single-source stream")
	}

	p.Update(key("-"))
	p.Update(key("-"))
	p.Update(key("-"))
	if !strings.Contains(ansi.Strip(p.View(160, 20)), "threshold 30× (29.5 dB)") {
		t.Errorf("header %q", strings.SplitN(p.CopyText(), "\n", 2)[0])
	}
	p.Update(key("+"))
	if p.detectors[0].sensitivity != 20 {
		t.Errorf("detector sensitivity %v", p.detectors[0].sensitivity)
	}

	p.Update(key("r"))
	if !strings.Contains(p.CopyText(), "No glitches.") {
		t.Error("r did not reset")
	}
}

func TestGlitchesHeaderStaysInView(t *testing.T) {
	p := NewGlitches(testStream())
	p.err = nil
	at := time.Now()
	for i := range 50 {
		p.log.add(glitchEvent{at: at.Add(time.Duration(i) * time.Second), kind: glitchClick, channels: []int{0}, frame: int64(i * 1000), seq: uint16(i)})
	}
	lines := strings.Split(ansi.Strip(p.View(140, 12)), "\n")
	if len(lines) != 12 || !strings.HasPrefix(lines[0], "2 channels") || !strings.HasPrefix(lines[1], "Since ") {
		t.Fatalf("header scrolled away:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[11], "seq    49") {
		t.Errorf("log does not follow the newest event: %q", lines[11])
	}
}

func TestChannelList(t *testing.T) {
	for _, c := range []struct {
		in   []int
		want string
	}{{[]int{0}, "1"}, {[]int{0, 1, 2, 4}, "1-3, 5"}, {[]int{1, 3, 5, 6}, "2, 4, 6-7"}} {
		if got := channelList(c.in); got != c.want {
			t.Errorf("channelList(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}
