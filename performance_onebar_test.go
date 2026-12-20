// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.
package main

import (
	"context"
	"fmt"
	"testing"
)

func TestPerformanceOneBarActions(t *testing.T) {
	// An empty length is the original one bar.
	for _, c := range []struct{ grid, length string }{{"quarter", ""}, {"four", ""}, {"bar", ""}, {"quarter", "half"}, {"bar", "two"}, {"bar", "whole"}} {
		for source, target := range []int{1, 2, 1, 2, 1, -1} {
			t.Run(fmt.Sprintf("%s/%s/%d", c.grid, c.length, source), func(t *testing.T) {
				s := NewServer(performancePlayingMachine(t))
				b := s.m.Bus
				if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "section", Value: source, Grid: c.grid, OneBar: true, Length: c.length}); err != nil {
					t.Fatal(err)
				}
				start := s.sectionLaunch.Due
				bar := s.sectionLaunch.BarTicks
				if c.length == "whole" {
					bar *= uint32([]int{4, 4, 4, 1, 1, 5}[source]) // UK Tekno's own section lengths
				} else if c.length != "" {
					bar = launchGridTicks(c.length, bar) // the transition's length, in ticks
				}
				for i := 0; i < 6000 && s.sectionLaunch != nil; i++ {
					job := s.sectionLaunch
					now := b.Read32(sequencerClock)
					if job.FollowUp {
						if job.Due != start+bar || job.Command.Value != target {
							t.Fatalf("wrong follow-up: %+v", job)
						}
						if int32(now+launchLookahead-job.Due) < 0 && (b.Read8(sequencerPlaying) == 0 || int(b.Read8(patternWorkspace+11)) != source) {
							t.Fatalf("one-bar action ended early at %d (start %d, due %d), section %d playing %d", now, start, job.Due, b.Read8(patternWorkspace+11), b.Read8(sequencerPlaying))
						}
					}
					if err := s.runPerformanceSlice(); err != nil {
						t.Fatal(err)
					}
				}
				if s.sectionLaunch != nil {
					t.Fatal("follow-up did not run")
				}
				now := b.Read32(sequencerClock)
				// Launches may come up to launchLookahead ticks early, never late
				// enough to skip the next section's downbeat.
				if int32(now+launchLookahead-(start+bar)) < 0 || int32(now-(start+bar)) > 24 {
					t.Fatalf("follow-up at %d, wanted %d", now, start+bar)
				}
				if target == -1 {
					if b.Read8(sequencerPlaying) != 0 {
						t.Fatal("ending did not stop")
					}
				} else if int(b.Read8(patternWorkspace+11)) != target || b.Read8(sequencerPlaying) == 0 {
					t.Fatalf("wanted section %d playing, got %d/%d", target, b.Read8(patternWorkspace+11), b.Read8(sequencerPlaying))
				}
				if err := s.m.Run(1000000); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestPerformanceOneBarStartsWhenStopped(t *testing.T) {
	s := NewServer(performancePlayingMachine(t))
	s.m.Keys.Press("STOP", true)
	s.m.Run(750000)
	s.m.Keys.Press("STOP", false)
	s.m.Run(750000)
	if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "section", Value: 3, Grid: "four", OneBar: true}); err != nil {
		t.Fatal(err)
	}
	if s.m.Bus.Read8(sequencerPlaying) == 0 || s.sectionLaunch == nil || !s.sectionLaunch.FollowUp || s.sectionLaunch.Command.Value != 2 {
		t.Fatal("stopped one-bar action did not start and schedule Main B")
	}
	for i := 0; i < 1500 && s.sectionLaunch != nil; i++ {
		if err := s.runPerformanceSlice(); err != nil {
			t.Fatal(err)
		}
	}
	if s.sectionLaunch != nil || s.m.Bus.Read8(patternWorkspace+11) != 2 || s.m.Bus.Read8(sequencerPlaying) == 0 {
		t.Fatal("one-bar action started from stop did not reach Main B")
	}
	if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "section", Value: 4, Grid: "quarter", OneBar: true}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000 && !s.sectionLaunch.FollowUp; i++ {
		if err := s.runPerformanceSlice(); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.applyPerformance(context.Background(), performanceCommand{Action: "cancelSection"}); err != nil {
		t.Fatal(err)
	}
	if s.sectionLaunch != nil {
		t.Fatal("cancel left the follow-up armed")
	}
}

func TestPerformanceOneBarCanBeReplaced(t *testing.T) {
	s := NewServer(performancePlayingMachine(t))
	if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "section", Value: 5, Grid: "quarter", OneBar: true}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000 && !s.sectionLaunch.FollowUp; i++ {
		if err := s.runPerformanceSlice(); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "section", Value: 2, Grid: "quarter"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2000; i++ {
		if err := s.runPerformanceSlice(); err != nil {
			t.Fatal(err)
		}
	}
	if s.sectionLaunch != nil || s.m.Bus.Read8(sequencerPlaying) == 0 || s.m.Bus.Read8(patternWorkspace+11) != 2 {
		t.Fatal("the replaced ending's follow-up still stopped playback")
	}
}

// Transitions start and stop playback through the firmware's routines. The
// panel's PLAY and STOP keys, which the workspace's buttons press, must keep
// working afterwards on the pattern and mixer screens.
func TestPerformanceTransportAfterTransitions(t *testing.T) {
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
	playing := func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.m.Bus.Read8(sequencerPlaying) != 0 }
	launch := func(c performanceCommand) {
		t.Helper()
		s.mu.Lock()
		err := s.queuePerformanceLaunchLocked(c)
		s.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
	}
	do(performanceCommand{Action: "enter"})
	do(performanceCommand{Action: "pattern", Value: 4})
	for _, mixer := range []bool{false, true} {
		if err := s.performancePage(ctx, mixer); err != nil {
			t.Fatal(err)
		}
		launch(performanceCommand{Action: "section", Value: 0, Grid: "bar", OneBar: true, Length: "four"})
		if !playing() {
			t.Fatal("a transition from stop did not start playback")
		}
		if err := s.performanceTap(ctx, "STOP"); err != nil { // the key alone, without the fallback
			t.Fatal(err)
		}
		if playing() {
			t.Fatalf("mixer %v: STOP was ignored after a transition started playback", mixer)
		}
		do(performanceCommand{Action: "play"})
		if !playing() {
			t.Fatalf("mixer %v: Play did not start", mixer)
		}
		launch(performanceCommand{Action: "section", Value: 5, Grid: "quarter", OneBar: true, Length: "quarter"})
		for i := 0; i < 40 && playing(); i++ {
			if err := s.performanceWait(ctx, 500000); err != nil {
				t.Fatal(err)
			}
		}
		if playing() {
			t.Fatal("End → Stop did not stop")
		}
		do(performanceCommand{Action: "play"})
		if !playing() {
			t.Fatalf("mixer %v: PLAY was ignored after End → Stop", mixer)
		}
		do(performanceCommand{Action: "stop"})
		if playing() {
			t.Fatalf("mixer %v: Stop did not stop", mixer)
		}
	}
}
