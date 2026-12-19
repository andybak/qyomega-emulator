// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.
package main

// Mute and solo come in two layers. Each pattern brings its own: the
// firmware's loader sets them, and for the preset styles that means none. The
// workspace adds an overlay on top: the mutes and solos set with its track
// buttons and scenes. When a pattern command asks to keep mutes, the overlay
// persists across the switch: after the load the live bits are the pattern's
// own combined with the overlay. Without it the switch behaves as on the unit. Mutes
// set on the emulated panel belong to the pattern and go with it, as on the
// unit. Levels and pans are each style's own mix and follow the new style.
const (
	trackMute   = 0x40 // bit 6 of patternWorkspace+48+track
	trackSolo   = 0x20 // bit 5
	trackMSBits = trackMute | trackSolo
)

type msOverlay struct {
	Epoch int // an emulator reset clears the live bits, and with them the overlay
	Flags [8]byte
}

// A pattern command waiting for the firmware to load the new style, and what
// it carries across the load.
type patternCarry struct {
	Style     byte // the style playing when the pattern command arrived
	Epoch     int
	Seen      bool // the firmware has queued the new style
	KeepMutes bool
	KeepTempo bool
	Tempo     uint16 // tenths of a BPM, as in the pattern header
}

// The v1.37 routine that applies the pattern header's tempo to the sequencer,
// as the panel's tempo field does after an edit.
const applyPatternTempo = 0x0CB258

// Caller holds s.mu.
func (s *Server) overlay() *[8]byte {
	if s.msOverlay.Epoch != s.epoch {
		s.msOverlay = msOverlay{Epoch: s.epoch}
	}
	return &s.msOverlay.Flags
}

// Caller holds s.mu. After a workspace mute, solo or scene command, the live
// bits of the tracks it set are the overlay's.
func (s *Server) setOverlay(tracks ...int) {
	o := s.overlay()
	for _, i := range tracks {
		o[i] = s.m.Bus.Read8(patternWorkspace+48+uint32(i)) & trackMSBits
	}
}

// Caller holds s.mu. Combine the overlay with the bits the pattern loaded.
// A track muted by either layer is muted. Muting with the workspace clears the
// track's solo, so the overlay never holds both.
func (s *Server) applyOverlay() {
	b := s.m.Bus
	for i, f := range s.overlay() {
		address := uint32(patternWorkspace + 48 + i)
		flags := b.Read8(address)
		if f&trackMute != 0 {
			flags &^= trackSolo
		}
		b.Write8(address, flags|f)
	}
	s.refreshPerformanceMutes()
}

// Caller holds s.mu. The firmware writes the new style number, raises the
// queued flag, runs the loader and clears the flag, also when stopped. The
// carry waits to see that flag rise and fall, so it never lands inside a load.
// The loader replaces the mutes and the tempo with the new style's. During
// playback the kept ones go back at a sequencer service boundary: the loader
// runs at the bar line and the new pattern's first notes follow the next
// boundary, so they already play with them. Until the loader runs, the kept
// tempo follows the live one, so a tempo change made while the switch is
// queued is kept. Called at every instruction while pending.
func (s *Server) carryPatternTracks(atService bool) error {
	c := s.patternCarry
	b := s.m.Bus
	if s.epoch != c.Epoch || b.Read8(0x403CCE) != 1 {
		s.patternCarry = nil
		return nil
	}
	changed := b.Read8(patternWorkspace+10) != c.Style
	queued := b.Read8(patternWorkspace+5) != 0
	playing := b.Read8(sequencerPlaying) != 0
	if changed && queued {
		c.Seen = true
	}
	if !c.Seen || queued {
		if playing && atService { // the loader runs between service boundaries
			c.Tempo = b.Read16(patternHeader)
		}
		return nil
	}
	if playing && !atService {
		return nil
	}
	s.patternCarry = nil
	if c.KeepMutes {
		s.applyOverlay()
	}
	if c.KeepTempo && b.Read16(patternHeader) != c.Tempo {
		b.Write16(patternHeader, c.Tempo)
		if err := s.callPerformanceFirmware(applyPatternTempo); err != nil {
			return err
		}
		b.Write8(0x4084B8, b.Read8(0x4084B8)|0x10) // redraw the tempo on the panel
	}
	return nil
}
