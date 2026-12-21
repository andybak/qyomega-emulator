package main

import (
	"context"
	"testing"
)

func TestPerformanceSequence(t *testing.T) {
	// Bar 3 changes section with a blank chord: the loop's chord must stay, not
	// the section's own.
	spec := sequenceSpec{
		Chords:   [][]int{{0, 1}, {}, {}, {9, 6}},
		Sections: []int{1, -1, 2, -1},
	}
	want := []struct{ section, root, chordType int }{{1, 0, 1}, {1, 0, 1}, {2, 0, 1}, {2, 9, 6}, {1, 0, 1}, {1, 0, 1}, {2, 0, 1}}
	for _, stopped := range []bool{false, true} {
		s := NewServer(performancePlayingMachine(t))
		b := s.m.Bus
		if stopped {
			s.m.Keys.Press("STOP", true)
			s.m.Run(750000)
			s.m.Keys.Press("STOP", false)
			s.m.Run(750000)
		} else {
			// Start somewhere other than Main A with another chord playing.
			s.mu.Lock()
			s.queuePerformanceLaunchLocked(performanceCommand{Action: "chord", Root: 5, ChordType: 8, Grid: "quarter"})
			s.mu.Unlock()
			for i := 0; i < 200; i++ {
				s.runPerformanceSlice()
			}
		}
		// The first bar starts at the next bar line, or at once from stop,
		// where the play routine starts the clock at 0.
		bar := uint32(b.Read16(sequencerBarTicks))
		start := nextLaunchTick(b.Read32(sequencerClock), bar)
		if stopped {
			start = 0
		}
		if err := s.queuePerformanceSequence(context.Background(), performanceCommand{Action: "sequence", Value: 1, Sequence: &spec}); err != nil {
			t.Fatal(err)
		}
		if b.Read8(sequencerPlaying) == 0 || s.sequence == nil {
			t.Fatalf("stopped %v: the sequence did not play", stopped)
		}
		for i, w := range want {
			for j := 0; j < 40000 && int32(b.Read32(sequencerClock)-(start+uint32(i)*bar+bar/2)) < 0; j++ {
				if err := s.runPerformanceSlice(); err != nil {
					t.Fatal(err)
				}
			}
			got := []int{int(b.Read8(patternWorkspace + 11)), int(b.Read8(0x404C00)), int(b.Read8(0x404C01))}
			if got[0] != w.section || got[1] != w.root || got[2] != w.chordType {
				t.Fatalf("stopped %v, bar %d: section %d chord %d/%d, want %+v", stopped, i+1, got[0], got[1], got[2], w)
			}
			if st := s.sequenceState(); st == nil || st.Bar != i%4 || st.Bars != 4 {
				t.Fatalf("stopped %v, bar %d: sequence state %+v", stopped, i+1, st)
			}
		}
		s.mu.Lock()
		s.sequence = nil
		s.mu.Unlock()
	}
}

func TestSequenceSpecValidate(t *testing.T) {
	good := sequenceSpec{Chords: make([][]int, 8), Sections: []int{-1, -1, -1, -1, -1, -1, -1, 5}}
	if err := good.validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []sequenceSpec{
		{Chords: make([][]int, 5), Sections: make([]int, 5)},
		{Chords: make([][]int, 4), Sections: make([]int, 8)},
		{Chords: [][]int{{12, 1}, {}, {}, {}}, Sections: make([]int, 4)},
		{Chords: [][]int{{0}, {}, {}, {}}, Sections: make([]int, 4)},
		{Chords: make([][]int, 4), Sections: []int{6, 0, 0, 0}},
	} {
		if bad.validate() == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

// A loop must sound exactly like pressing the buttons for only what changes.
// Sending again what is already playing (bar 1's section at every wrap, a
// repeated chord) reloads the section or strikes held notes again.
func TestPerformanceSequenceSoundsLikeButtons(t *testing.T) {
	spec := sequenceSpec{
		Chords:   [][]int{{0, 1}, {7, 1}, {7, 1}, {5, 1}},
		Sections: []int{1, -1, -1, -1},
	}
	// What a player would press for two times round: C at the start (Main A
	// is already playing), then each chord that differs from the one before.
	presses := map[int][]performanceCommand{
		0: {{Action: "chord", Root: 0, ChordType: 1, Grid: "bar"}},
		1: {{Action: "chord", Root: 7, ChordType: 1, Grid: "bar"}},
		3: {{Action: "chord", Root: 5, ChordType: 1, Grid: "bar"}},
		4: {{Action: "chord", Root: 0, ChordType: 1, Grid: "bar"}},
		5: {{Action: "chord", Root: 7, ChordType: 1, Grid: "bar"}},
		7: {{Action: "chord", Root: 5, ChordType: 1, Grid: "bar"}},
		8: {{Action: "chord", Root: 0, ChordType: 1, Grid: "bar"}}, // launched a few ticks before the window ends
	}
	play := func(sequence bool) []byte {
		s := NewServer(performancePlayingMachine(t))
		b := s.m.Bus
		for i := 0; i < 300; i++ {
			s.runPerformanceSlice()
		}
		bar := uint32(b.Read16(sequencerBarTicks))
		start := nextLaunchTick(b.Read32(sequencerClock), bar)
		if sequence {
			s.mu.Lock()
			if err := s.startPerformanceSequenceLocked(performanceCommand{Action: "sequence", Value: 1, Sequence: &spec}); err != nil {
				t.Fatal(err)
			}
			s.mu.Unlock()
		}
		var out []byte
		b.OnWrite = func(a uint32, size int, v uint32) {
			if a >= subPortBase && a < subPortBase+16 && int32(b.Read32(sequencerClock)-start) >= 0 {
				out = append(out, byte(v))
			}
		}
		next := 0
		for i := 0; i < 400000 && b.Read32(sequencerClock) < start+8*bar; i++ {
			// Press half a bar ahead, as the sequence does.
			if !sequence && next <= 8 && int32(b.Read32(sequencerClock)+bar/2-(start+uint32(next)*bar)) >= 0 {
				s.mu.Lock()
				for _, c := range presses[next] {
					if err := s.queuePerformanceLaunchLocked(c); err != nil {
						t.Fatal(err)
					}
				}
				s.mu.Unlock()
				next++
			}
			if err := s.runPerformanceSlice(); err != nil {
				t.Fatal(err)
			}
		}
		b.OnWrite = nil
		return out
	}
	buttons, loop := play(false), play(true)
	if len(buttons) == 0 || string(buttons) != string(loop) {
		first := 0
		for first < len(buttons) && first < len(loop) && buttons[first] == loop[first] {
			first++
		}
		t.Fatalf("the loop sent %d bytes, the buttons %d; they differ from byte %d", len(loop), len(buttons), first)
	}
}

// A pattern change starts the sequencer clock again at 0. The sequence must
// keep counting bars across it and keep the loop's chords on their bars.
func TestPerformanceSequenceSurvivesPatternChange(t *testing.T) {
	ctx := context.Background()
	s := NewServer(bootSnapshotMachine(t))
	go s.Run()
	defer s.Stop()
	do := func(c performanceCommand) {
		if err := s.applyPerformance(ctx, c); err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
	}
	read := func() (pos, bar uint32, seqBar, root, chordType int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		b := s.m.Bus
		bar = uint32(b.Read16(sequencerBarTicks))
		seqBar = -2
		if st := s.sequenceState(); st != nil {
			seqBar = st.Bar
		}
		return barPosition(b.Read32(sequencerClock), bar), bar, seqBar, int(b.Read8(0x404C00)), int(b.Read8(0x404C01))
	}
	chords := [][]int{{0, 1}, {7, 1}, {9, 6}, {5, 1}}
	do(performanceCommand{Action: "enter"})
	do(performanceCommand{Action: "pattern", Value: 4})
	do(performanceCommand{Action: "sequence", Value: 1, Sequence: &sequenceSpec{Chords: chords, Sections: []int{-1, -1, -1, -1}}})
	// Sample the middle of each bar; change pattern during the second.
	last, lastPos, bars := -1, uint32(0), 0
	for i := 0; i < 20000 && bars < 9; i++ {
		s.performanceWait(ctx, 20000)
		pos, barTicks, seqBar, root, chordType := read()
		if lastPos < barTicks/2 && pos >= barTicks/2 {
			bars++
			if last >= 0 && seqBar != (last+1)%4 {
				t.Fatalf("bar %d: the sequence went from bar %d to %d", bars, last+1, seqBar+1)
			}
			last = seqBar
			// The bar a pattern change lands on plays the new pattern's chord.
			if bars != 3 && (root != chords[seqBar][0] || chordType != chords[seqBar][1]) {
				t.Fatalf("bar %d (sequence bar %d): chord %d/%d, want %v", bars, seqBar+1, root, chordType, chords[seqBar])
			}
			if bars == 2 {
				do(performanceCommand{Action: "pattern", Value: 12})
			}
		}
		lastPos = pos
	}
	if bars < 9 {
		t.Fatalf("only %d bars played", bars)
	}
	do(performanceCommand{Action: "stop"})
}
