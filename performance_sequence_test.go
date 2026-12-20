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
		if err := s.queuePerformanceSequence(context.Background(), performanceCommand{Action: "sequence", Value: 1, Sequence: &spec}); err != nil {
			t.Fatal(err)
		}
		if b.Read8(sequencerPlaying) == 0 || s.sequence == nil {
			t.Fatalf("stopped %v: the sequence did not play", stopped)
		}
		start, bar := s.sequence.Start, s.sequence.BarTicks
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
