// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.
package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func performancePlayingMachine(t *testing.T) *Machine {
	t.Helper()
	m := bootSnapshotMachine(t)
	tap := func(name string) {
		m.Keys.Press(name, true)
		if err := m.Run(750000); err != nil {
			t.Fatal(err)
		}
		m.Keys.Press(name, false)
		if err := m.Run(750000); err != nil {
			t.Fatal(err)
		}
	}
	tap("PATTERN")
	m.MIDIIn([]byte{0xF0, 0x43, 0x7E, 0, 9, 0x7F, 0xF7})
	if err := m.Run(750000); err != nil {
		t.Fatal(err)
	}
	tap("PLAY")
	return m
}

func TestPerformanceLaunchGrids(t *testing.T) {
	for _, grid := range []string{"quarter", "half", "bar", "two", "four"} {
		t.Run(grid, func(t *testing.T) {
			m := performancePlayingMachine(t)
			s := NewServer(m)
			oldRoot := m.Bus.Read8(0x404C00)
			oldSection := m.Bus.Read8(patternWorkspace + 11)
			if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "section", Value: 2, Grid: grid}); err != nil {
				t.Fatal(err)
			}
			if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "chord", Root: 5, ChordType: 6, Grid: grid}); err != nil {
				t.Fatal(err)
			}
			due := s.sectionLaunch.Due
			wrongHarmony := false
			m.Bus.OnWrite = func(address uint32, size int, value uint32) {
				if address == subPortBase && byte(value)>>4 == 9 && m.Bus.Read8(patternWorkspace+11) == 2 && m.Bus.Read8(0x404C00) != 5 {
					wrongHarmony = true
				}
			}
			if due != s.chordLaunch.Due {
				t.Fatal("matching grids should have the same launch tick")
			}
			for i := 0; i < 5000 && (s.sectionLaunch != nil || s.chordLaunch != nil); i++ {
				before := m.Bus.Read32(0x408DF2)
				if int32(before+launchLookahead-due) < 0 && (m.Bus.Read8(0x404C00) != oldRoot || m.Bus.Read8(patternWorkspace+11) != oldSection) {
					t.Fatal("launch applied early")
				}
				if err := s.runPerformanceSlice(); err != nil {
					t.Fatal(err)
				}
			}
			if s.sectionLaunch != nil || s.chordLaunch != nil {
				t.Fatal("launch did not run")
			}
			if wrongHarmony {
				t.Fatal("the new section emitted notes before the queued chord was applied")
			}
			actual := m.Bus.Read32(0x408DF2)
			if int32(actual+launchLookahead-due) < 0 || int32(actual-due) > 12 {
				t.Fatalf("launch at %d, wanted %d", actual, due)
			}
			if m.Bus.Read8(patternWorkspace+11) != 2 || m.Bus.Read8(0x404C00) != 5 || m.Bus.Read8(0x404C01) != 6 {
				t.Fatalf("section/chord state %d %d %d", m.Bus.Read8(patternWorkspace+11), m.Bus.Read8(0x404C00), m.Bus.Read8(0x404C01))
			}
			if err := m.Run(2000000); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPerformanceLaunchReplacementAndCancel(t *testing.T) {
	s := NewServer(performancePlayingMachine(t))
	for _, section := range []int{2, 3, 4} {
		if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "section", Value: section, Grid: "bar"}); err != nil {
			t.Fatal(err)
		}
	}
	if s.sectionLaunch.Command.Value != 4 {
		t.Fatal("the latest section request should replace the earlier request")
	}
	if err := s.applyPerformance(context.Background(), performanceCommand{Action: "cancelSection"}); err != nil {
		t.Fatal(err)
	}
	if s.sectionLaunch != nil {
		t.Fatal("section request was not cancelled")
	}
}

func TestPerformanceLaunchClockAndMeter(t *testing.T) {
	if launchGridTicks("quarter", 1440) != 360 {
		t.Fatal("quarter bar in 3/4 should be 360 ticks")
	}
	if nextLaunchTick(480, 480) != 960 {
		t.Fatal("a request on the boundary should use the following boundary")
	}
	if int32(nextLaunchTick(0xFFFFFFF0, 480)-0xFFFFFFF0) <= 0 {
		t.Fatal("launch distance must remain positive across clock wrap")
	}
}

func TestPerformanceLaunchWhileStopped(t *testing.T) {
	m := performancePlayingMachine(t)
	m.Keys.Press("STOP", true)
	m.Run(750000)
	m.Keys.Press("STOP", false)
	m.Run(750000)
	s := NewServer(m)
	regs, pc, ccr, sp := m.CPU.R, m.CPU.PC, m.CPU.CCR, m.CPU.R[7]
	if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "section", Value: 2, Grid: "four"}); err != nil {
		t.Fatal(err)
	}
	if s.sectionLaunch != nil || m.Bus.Read8(patternWorkspace+11) != 2 {
		t.Fatal("stopped selection should apply immediately")
	}
	if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "chord", Root: 2, ChordType: 8, Grid: "four"}); err != nil {
		t.Fatal(err)
	}
	if s.chordLaunch != nil || m.Bus.Read8(0x404C00) != 2 || m.Bus.Read8(0x404C01) != 8 {
		t.Fatal("stopped chord should apply immediately")
	}
	if m.CPU.R != regs || m.CPU.PC != pc || m.CPU.CCR != ccr || m.CPU.R[7] != sp {
		t.Fatal("firmware call changed the interrupted CPU context")
	}
	if err := m.Run(1000000); err != nil {
		t.Fatal(err)
	}
}

func TestPerformanceLaunchContinuesDuringMixerEdit(t *testing.T) {
	s := NewServer(performancePlayingMachine(t))
	go s.Run()
	defer s.Stop()
	if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "chord", Root: 5, ChordType: 6, Grid: "half"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := s.applyPerformance(ctx, performanceCommand{Action: "volume", Track: 3, Value: 65}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "the queued chord", func() bool { return s.chordLaunch == nil })
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m.Bus.Read8(0x404C00) != 5 || s.m.Bus.Read8(0x404C01) != 6 {
		t.Fatal("mixer edit interfered with the queued chord")
	}
	if s.m.Bus.Read8(0x4057C6) != 65 {
		t.Fatal("queued chord interfered with the mixer edit")
	}
	if s.err != nil {
		t.Fatal(s.err)
	}
}

func TestPerformanceLaunchAcceptedDuringPanelEdit(t *testing.T) {
	s := NewServer(performancePlayingMachine(t))
	s.performanceBusy.Store(true)
	out := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/performance", strings.NewReader(`{"action":"chord","root":5,"chordType":6,"grid":"quarter"}`))
	s.handlePerformance(out, req)
	if out.Code != 200 {
		t.Fatalf("launch request waited for panel editor: %d %s", out.Code, out.Body.String())
	}
	if s.chordLaunch == nil {
		t.Fatal("launch was not queued")
	}
	if !s.performanceBusy.Load() {
		t.Fatal("launch request released another operation's reservation")
	}
}

func TestPerformanceLaunchCancelledByStopAndPatternChange(t *testing.T) {
	for _, change := range []string{"stop", "pattern"} {
		t.Run(change, func(t *testing.T) {
			m := performancePlayingMachine(t)
			s := NewServer(m)
			if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "chord", Root: 5, ChordType: 6, Grid: "four"}); err != nil {
				t.Fatal(err)
			}
			if change == "stop" {
				m.Bus.Write8(sequencerPlaying, 0)
			} else {
				m.Bus.Write8(patternWorkspace+10, m.Bus.Read8(patternWorkspace+10)+1)
			}
			for i := 0; i < 100 && s.chordLaunch != nil; i++ {
				if err := s.runPerformanceSlice(); err != nil {
					t.Fatal(err)
				}
			}
			if s.chordLaunch != nil {
				t.Fatal("stale launch survived transport or pattern change")
			}
		})
	}
}

// A launch lands a few ticks before the bar line. The new section must still
// count that bar line as its first bar, not its second.
func TestPerformanceLaunchStartsAtFirstBar(t *testing.T) {
	for _, section := range []int{2, 3} { // Main B (4 bars), Fill AB (1 bar)
		s := NewServer(performancePlayingMachine(t))
		b := s.m.Bus
		if err := s.queuePerformanceLaunch(context.Background(), performanceCommand{Action: "section", Value: section, Grid: "bar"}); err != nil {
			t.Fatal(err)
		}
		due, bar := s.sectionLaunch.Due, s.sectionLaunch.BarTicks
		for _, check := range []struct {
			at      uint32
			measure uint16
		}{{due + bar/2, 0}, {due + bar + bar/2, 1}} {
			for i := 0; i < 20000 && b.Read32(sequencerClock) < check.at; i++ {
				if err := s.runPerformanceSlice(); err != nil {
					t.Fatal(err)
				}
			}
			want := check.measure
			if section == 3 {
				want = 0 // a one-bar fill repeats its only bar
			}
			if int(b.Read8(patternWorkspace+11)) != section || b.Read16(sequencerMeasure) != want {
				t.Fatalf("section %d at tick %d after the launch: section %d measure %d, want measure %d", section, b.Read32(sequencerClock)-due, b.Read8(patternWorkspace+11), b.Read16(sequencerMeasure), want)
			}
		}
	}
}
