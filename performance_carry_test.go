// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.
package main

import (
	"context"
	"testing"
)

func TestPatternSwitchKeepsMuteOverlay(t *testing.T) {
	s := NewServer(bootSnapshotMachine(t))
	go s.Run()
	defer s.Stop()
	ctx := context.Background()
	do := func(c performanceCommand) {
		t.Helper()
		if err := s.applyPerformance(ctx, c); err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
	}
	state := func() performanceState {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.performanceState(false)
	}
	expect := func(when string, muted, solo int) {
		t.Helper()
		st := state()
		for i, track := range st.Tracks {
			if track.Muted != (muted&(1<<i) != 0) || track.Solo != (solo&(1<<i) != 0) {
				t.Fatalf("%s (style %d) track %d is %+v", when, st.Style, i, track)
			}
		}
	}
	do(performanceCommand{Action: "enter"})
	do(performanceCommand{Action: "pattern", Value: 4, KeepMutes: true})
	do(performanceCommand{Action: "mute", Track: 3, Value: 1})
	do(performanceCommand{Action: "solo", Track: 1, Value: 1})
	do(performanceCommand{Action: "volume", Track: 5, Value: 33})
	do(performanceCommand{Action: "pan", Track: 6, Value: 20})
	// A mute made on the panel belongs to the pattern, not the overlay.
	if err := s.performancePage(ctx, true); err != nil {
		t.Fatal(err)
	}
	s.performanceField(2)
	if err := s.performanceTap(ctx, "DEC/NO"); err != nil {
		t.Fatal(err)
	}
	expect("before the switch", 1<<3|1<<2, 1<<1)

	do(performanceCommand{Action: "pattern", Value: 9, KeepMutes: true})
	if st := state(); st.Style != 9 {
		t.Fatalf("pattern did not change: %+v", st)
	}
	expect("stopped switch", 1<<3, 1<<1)
	// Levels and pans are the new style's own mix.
	if st := state(); st.Tracks[5].Volume == 33 || st.Tracks[6].Pan == 20 {
		t.Fatalf("the old mix was kept: %+v", st.Tracks)
	}

	// Overlay edits while the switch waits for the bar line count too.
	do(performanceCommand{Action: "play"})
	do(performanceCommand{Action: "pattern", Value: 12, KeepMutes: true})
	do(performanceCommand{Action: "mute", Track: 3, Value: 0})
	do(performanceCommand{Action: "mute", Track: 0, Value: 1})
	loaded := false
	var sent uint64
	for i := 0; i < 40 && !loaded; i++ {
		s.mu.Lock()
		_, sent = s.m.Sub.Since(1 << 62)
		s.mu.Unlock()
		if err := s.performanceWait(ctx, 500000); err != nil {
			t.Fatal(err)
		}
		st := state()
		loaded = st.Style == 12 && !st.Queued
	}
	if !loaded {
		t.Fatal("queued pattern never loaded")
	}
	expect("playing switch", 1<<0, 1<<1)
	// The muted drums must stay silent from the new pattern's first beat.
	if err := s.performanceWait(ctx, 2000000); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	out, _ := s.m.Sub.Since(sent)
	s.mu.Unlock()
	for i := 0; i+2 < len(out); i++ {
		if out[i] == 0x90 && out[i+2] != 0 {
			t.Fatalf("muted track played after the switch: % x", out[i:i+3])
		}
	}

	// A scene replaces the overlay's mutes and keeps its solos on unmuted tracks.
	do(performanceCommand{Action: "scene", Value: 1<<6 | 1<<1})
	do(performanceCommand{Action: "section", Value: 2})
	expect("section change", 1<<6|1<<1, 0)
	do(performanceCommand{Action: "pattern", Value: 4, KeepMutes: true})
	for i := 0; i < 40 && state().Queued; i++ {
		if err := s.performanceWait(ctx, 500000); err != nil {
			t.Fatal(err)
		}
	}
	expect("switch after a scene", 1<<6|1<<1, 0)
	do(performanceCommand{Action: "stop"})

	// Without the option a switch behaves as on the unit.
	do(performanceCommand{Action: "pattern", Value: 9})
	expect("switch without keeping mutes", 0, 0)
}
