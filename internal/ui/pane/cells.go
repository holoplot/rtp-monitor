package pane

import (
	"fmt"
	"image/color"
	"strings"
)

// cellWriter builds a line of coloured cells with raw SGR sequences,
// emitting a colour only where it changes. It is much faster than styling
// every cell, which matters for panes that redraw thousands of cells.
type cellWriter struct {
	b      strings.Builder
	fg, bg color.Color
}

func (c *cellWriter) put(r rune, fg, bg color.Color) {
	if fg != c.fg {
		c.b.WriteString(sgr(38, fg))
		c.fg = fg
	}
	if bg != c.bg {
		c.b.WriteString(sgr(48, bg))
		c.bg = bg
	}
	c.b.WriteRune(r)
}

// String ends the line, resetting the colours.
func (c *cellWriter) String() string {
	if c.fg != nil || c.bg != nil {
		c.b.WriteString("\x1b[m")
		c.fg, c.bg = nil, nil
	}
	return c.b.String()
}

// sgr returns the sequence that sets the foreground (38) or background (48)
// colour; nil restores the default.
func sgr(kind int, c color.Color) string {
	if c == nil {
		return fmt.Sprintf("\x1b[%dm", kind+1)
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("\x1b[%d;2;%d;%d;%dm", kind, r>>8, g>>8, b>>8)
}

// freqLabels are the frequencies labelled on log axes.
var freqLabels = []float64{20, 50, 100, 200, 500, 1000, 2000, 5000, 10000, 20000}

// freqAxis renders frequency labels for a log axis n cells wide from fmin to
// fmax, skipping labels that would collide.
func freqAxis(n int, fmin, fmax float64) string {
	line := []rune(strings.Repeat(" ", n))
	next := 0
	for _, f := range freqLabels {
		if f < fmin || f > fmax {
			continue
		}
		label := []rune(formatHz(f))
		pos := min(bandPosition(f, fmin, fmax, n), n-len(label))
		if pos < next || pos < 0 {
			continue
		}
		copy(line[pos:], label)
		next = pos + len(label) + 1
	}
	return string(line)
}
