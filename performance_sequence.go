package main

import (
	"context"
	"fmt"
)

// A loop of bars, each of which may change the chord, the section or both. A
// blank bar keeps whatever was playing. The server feeds each bar's changes
// into the ordinary launch slots shortly before its bar line, so they land
// exactly as a button launched for that bar would.
type sequenceSpec struct {
	Chords   [][]int `json:"chords"`   // per bar: empty, or [root, chord type]
	Sections []int   `json:"sections"` // per bar: -1, or a section 0-5
}

func (q *sequenceSpec) validate() error {
	n := len(q.Chords)
	if (n != 4 && n != 8 && n != 12 && n != 16) || len(q.Sections) != n {
		return fmt.Errorf("a sequence has 4, 8, 12 or 16 bars")
	}
	for i := 0; i < n; i++ {
		c := q.Chords[i]
		if len(c) != 0 && (len(c) != 2 || c[0] < 0 || c[0] >= 12 || c[1] < 0 || c[1] > 26) {
			return fmt.Errorf("invalid chord in bar %d", i+1)
		}
		if q.Sections[i] < -1 || q.Sections[i] > 5 {
			return fmt.Errorf("invalid section in bar %d", i+1)
		}
	}
	return nil
}

// The chord in effect at a bar: its own, or the last one before it, going
// round the loop. ok is false when the loop has no chords at all.
func (q *sequenceSpec) chordAt(bar int) (chord []int, ok bool) {
	n := len(q.Chords)
	for i := 0; i < n; i++ {
		if c := q.Chords[((bar-i)%n+n)%n]; len(c) == 2 {
			return c, true
		}
	}
	return nil, false
}

// The section in effect at a bar, the same way; -1 when the loop has none.
func (q *sequenceSpec) sectionAt(bar int) int {
	n := len(q.Sections)
	for i := 0; i < n; i++ {
		if v := q.Sections[((bar-i)%n+n)%n]; v >= 0 {
			return v
		}
	}
	return -1
}

// The sequence keeps no clock of its own. The sequencer clock starts again at
// 0 when a pattern change loads, so a grid worked out from a starting tick
// goes stale. Instead it counts the bar lines as they pass, and like a player
// queues each bar's changes during the bar before, with the same launch call a
// button uses.
type performanceSequence struct {
	Spec   sequenceSpec
	Style  byte   // the pattern at the last queued bar
	Bar    int    // bar lines counted since the start; -1 before the first bar
	Queued int    // the last bar whose changes were queued
	Pos    uint32 // the position in the bar at the last look
}

// The position in the bar. The play routine leaves the clock at -1 until its
// first tick, which is the start of a bar.
func barPosition(clock, barTicks uint32) uint32 {
	if int32(clock) < 0 {
		return 0
	}
	return clock % barTicks
}

type performanceSequenceState struct {
	Bar  int `json:"bar"` // the bar playing, from 0; -1 before the first
	Bars int `json:"bars"`
}

func (s *Server) sequenceState() *performanceSequenceState {
	q := s.sequence
	if q == nil {
		return nil
	}
	st := &performanceSequenceState{Bar: -1, Bars: len(q.Spec.Chords)}
	if q.Bar >= 0 {
		st.Bar = q.Bar % st.Bars
	}
	return st
}

func (s *Server) queuePerformanceSequence(ctx context.Context, command performanceCommand) error {
	s.mu.Lock()
	mode := s.m.Bus.Read8(0x403CCE)
	s.mu.Unlock()
	if mode != 1 {
		if err := s.performancePage(ctx, false); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startPerformanceSequenceLocked(command)
}

// Caller holds s.mu. Value 1 starts the sequence from its first bar: at the
// next bar line when playing, or at once, starting playback, when stopped.
// Value 0 changes a running sequence without moving its place.
func (s *Server) startPerformanceSequenceLocked(command performanceCommand) error {
	b := s.m.Bus
	spec := *command.Sequence
	if command.Value == 0 {
		if s.sequence != nil {
			s.sequence.Spec = spec
		}
		return nil
	}
	barTicks := uint32(b.Read16(sequencerBarTicks))
	if b.Read8(sequencerPlaying) != 0 {
		if barTicks == 0 {
			return fmt.Errorf("the pattern clock is not ready")
		}
		// The first bar starts at the next bar line.
		s.sequence = &performanceSequence{Spec: spec, Style: b.Read8(patternWorkspace + 10), Bar: -1, Queued: -1, Pos: barPosition(b.Read32(sequencerClock), barTicks)}
		return nil
	}
	// Set up the first bar, then play from it.
	if section := spec.Sections[0]; section >= 0 {
		if err := s.applyPerformanceLaunch(performanceCommand{Action: "section", Value: section}); err != nil {
			return err
		}
	}
	chord := spec.Chords[0]
	if len(chord) != 2 && spec.Sections[0] >= 0 {
		chord, _ = spec.chordAt(0)
	}
	if len(chord) == 2 {
		if err := s.applyPerformanceLaunch(performanceCommand{Action: "chord", Root: chord[0], ChordType: chord[1]}); err != nil {
			return err
		}
	}
	s.sectionLaunch, s.chordLaunch = nil, nil
	if err := s.callPerformanceFirmware(0x0C8E22); err != nil {
		return err
	}
	s.syncPanelPlayState()
	s.sequence = &performanceSequence{Spec: spec, Style: b.Read8(patternWorkspace + 10), Bar: 0, Queued: 0}
	return nil
}

// Caller holds s.mu. Count the bar lines, and from halfway through a bar
// queue the next bar's changes. Nothing already playing is sent again: a
// section reloads in full and a chord strikes its held notes again, both
// audible. A bar's section means "be in this section", so one already playing
// carries on where it is, and a chord already playing is not struck again. A
// section change restates the chord in effect, because the section loader
// brings in the section's own chord. A pattern change brings in the new
// pattern's own section and chord, so the bar after it restates the loop's.
func (s *Server) scheduleSequence() {
	q := s.sequence
	b := s.m.Bus
	barTicks := uint32(b.Read16(sequencerBarTicks))
	if b.Read8(0x403CCE) != 1 || b.Read8(sequencerPlaying) == 0 || barTicks == 0 {
		s.sequence = nil
		return
	}
	pos := barPosition(b.Read32(sequencerClock), barTicks)
	// A bar line takes the position from late in one bar to early in the
	// next. A pattern change sets the clock back to 0 a few ticks after its
	// bar line, which is no new bar.
	if pos < q.Pos && q.Pos >= barTicks/2 {
		q.Bar++
	}
	q.Pos = pos
	next := q.Bar + 1
	if q.Queued >= next || pos < barTicks/2 {
		return
	}
	q.Queued = next
	n := len(q.Spec.Chords)
	bar := next % n
	section, chord := q.Spec.Sections[bar], q.Spec.Chords[bar]
	if style := b.Read8(patternWorkspace + 10); style != q.Style {
		q.Style = style
		section = q.Spec.sectionAt(bar)
		chord, _ = q.Spec.chordAt(bar)
	}
	if section >= 0 && s.sectionLaunch == nil && int(b.Read8(patternWorkspace+11)) == section {
		section = -1 // already playing
	}
	if len(chord) != 2 && section >= 0 {
		chord, _ = q.Spec.chordAt(bar)
	}
	if len(chord) == 2 && section < 0 && s.chordLaunch == nil && int(b.Read8(0x404C00)) == chord[0] && int(b.Read8(0x404C01)) == chord[1] {
		chord = nil // already playing
	}
	if section >= 0 {
		s.queuePerformanceLaunchLocked(performanceCommand{Action: "section", Value: section, Grid: "bar"})
	}
	if len(chord) == 2 {
		s.queuePerformanceLaunchLocked(performanceCommand{Action: "chord", Root: chord[0], ChordType: chord[1], Grid: "bar"})
	}
}
