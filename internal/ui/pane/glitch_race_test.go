package pane

import (
	"sync"
	"testing"
)

// Receivers deliver packets from one goroutine per interface; the pane reads
// the log and sets the sensitivity from the UI goroutine.
func TestGlitchDetectorConcurrentUse(t *testing.T) {
	log := newGlitchLog()
	d := newGlitchDetector(glitchDesc(), 0, log, 10)
	s := program(48*200, glitchTestChannels, 5)
	var wg sync.WaitGroup
	for w := range 2 {
		wg.Go(func() {
			for i := range 100 {
				p := w*100 + i
				d.onPacket(l24Packet(uint16(p), uint32(p*48), s[p*48:p*48+48]))
			}
		})
	}
	wg.Go(func() {
		for range 100 {
			log.snapshot()
			d.dcLevels()
			d.setSensitivity(14)
		}
	})
	wg.Wait()
}
