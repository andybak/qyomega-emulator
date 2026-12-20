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

type performanceSequence struct {
	Spec     sequenceSpec
	Start    uint32 // the sequencer tick of the first bar
	BarTicks uint32
	Next     int // the next bar to hand to the launch slots, counted from Start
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
	if now := s.m.Bus.Read32(sequencerClock); int32(now-q.Start) >= 0 {
		st.Bar = int((now-q.Start)/q.BarTicks) % st.Bars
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
		s.sequence = &performanceSequence{Spec: spec, Start: nextLaunchTick(b.Read32(sequencerClock), barTicks), BarTicks: barTicks}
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
	barTicks = uint32(b.Read16(sequencerBarTicks))
	if barTicks == 0 {
		s.sequence = nil
		return fmt.Errorf("the pattern clock is not ready")
	}
	s.sequence = &performanceSequence{Spec: spec, Start: b.Read32(sequencerClock), BarTicks: barTicks, Next: 1}
	return nil
}

// Caller holds s.mu. Hand the next bar's changes to the launch slots half a
// bar before its bar line. A section change also restates the chord in effect,
// because the section loader brings in the section's own chord.
func (s *Server) scheduleSequence() {
	q := s.sequence
	b := s.m.Bus
	if b.Read8(0x403CCE) != 1 || b.Read8(sequencerPlaying) == 0 || uint32(b.Read16(sequencerBarTicks)) != q.BarTicks {
		s.sequence = nil
		return
	}
	now := b.Read32(sequencerClock)
	due := q.Start + uint32(q.Next)*q.BarTicks
	if int32(now-due) > 0 {
		// Fell behind (a long pause in the machine): rejoin at the next bar.
		q.Next = int((now-q.Start)/q.BarTicks) + 1
		due = q.Start + uint32(q.Next)*q.BarTicks
	}
	if int32(now+q.BarTicks/2-due) < 0 {
		return
	}
	n := len(q.Spec.Chords)
	bar := q.Next % n
	q.Next++
	style := b.Read8(patternWorkspace + 10)
	section := q.Spec.Sections[bar]
	if section >= 0 {
		s.sectionLaunch = &performanceLaunch{Command: performanceCommand{Action: "section", Value: section, Grid: "bar"}, Due: due, Style: style, BarTicks: q.BarTicks, Source: section}
	}
	chord := q.Spec.Chords[bar]
	if len(chord) != 2 && section >= 0 {
		chord, _ = q.Spec.chordAt(bar)
	}
	if len(chord) == 2 {
		s.chordLaunch = &performanceLaunch{Command: performanceCommand{Action: "chord", Root: chord[0], ChordType: chord[1], Grid: "bar"}, Due: due, Style: style, BarTicks: q.BarTicks}
	}
}
