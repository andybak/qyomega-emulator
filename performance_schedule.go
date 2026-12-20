// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.
package main

import (
	"context"
	"fmt"
)

type performanceLaunch struct {
	Command  performanceCommand
	Due      uint32
	Style    byte
	BarTicks uint32
	FollowUp bool
	Source   int
}

type performanceLaunchState struct {
	Value     int     `json:"value"`
	Root      int     `json:"root"`
	ChordType int     `json:"chordType"`
	Grid      string  `json:"grid"`
	Beats     float64 `json:"beats"`
	OneBar    bool    `json:"oneBar,omitempty"`
	FollowUp  bool    `json:"followUp,omitempty"`
	Source    int     `json:"source"`
}

func launchGridTicks(grid string, barTicks uint32) uint32 {
	switch grid {
	case "quarter":
		return barTicks / 4
	case "half":
		return barTicks / 2
	case "bar":
		return barTicks
	case "two":
		return barTicks * 2
	case "four":
		return barTicks * 4
	}
	return 0
}

// A launch target uses the continuous sequencer tick counter. Section-local
// measure numbers restart at every section and cannot define a multi-bar grid.
func nextLaunchTick(now, grid uint32) uint32 {
	return now + (grid - now%grid)
}

func launchState(job *performanceLaunch, now uint32, beatTicks uint16) *performanceLaunchState {
	if job == nil {
		return nil
	}
	beats := 0.0
	if beatTicks > 0 {
		beats = max(0, float64(int32(job.Due-now))/float64(beatTicks))
	}
	return &performanceLaunchState{Value: job.Command.Value, Root: job.Command.Root, ChordType: job.Command.ChordType, Grid: job.Command.Grid, Beats: beats, OneBar: job.Command.OneBar || job.FollowUp, FollowUp: job.FollowUp, Source: job.Source}
}

func (s *Server) queuePerformanceLaunch(ctx context.Context, command performanceCommand) error {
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
	return s.queuePerformanceLaunchLocked(command)
}

func (s *Server) queuePerformanceLaunchLocked(command performanceCommand) error {
	if s.m.Bus.Read8(sequencerPlaying) == 0 {
		if err := s.applyPerformanceLaunch(command); err != nil {
			return err
		}
		if command.OneBar {
			// Use the native PLAY routine, then measure the bar from its clock.
			if err := s.callPerformanceFirmware(0x0C8E22); err != nil {
				return err
			}
			s.syncPanelPlayState()
			s.scheduleSectionFollowUp(command, s.m.Bus.Read32(sequencerClock))
		} else if command.Action == "section" {
			s.sectionLaunch = nil
		}
		return nil
	}
	barTicks := uint32(s.m.Bus.Read16(sequencerBarTicks))
	grid := launchGridTicks(command.Grid, barTicks)
	if grid == 0 {
		return fmt.Errorf("the pattern clock is not ready")
	}
	job := &performanceLaunch{Command: command, Due: nextLaunchTick(s.m.Bus.Read32(sequencerClock), grid), Style: s.m.Bus.Read8(patternWorkspace + 10), BarTicks: barTicks, Source: command.Value}
	if command.Action == "section" {
		s.sectionLaunch = job
	} else {
		s.chordLaunch = job
	}
	return nil
}

// The second step follows the transition's length (a bar unless it says
// otherwise; "whole" plays the section once through) after the accepted launch, independent of the launch grid. It
// shares the section slot so a new section choice replaces it.
func (s *Server) scheduleSectionFollowUp(transition performanceCommand, started uint32) {
	b := s.m.Bus
	source := transition.Value
	target := [...]int{1, 2, 1, 2, 1, -1}[source]
	command := performanceCommand{Action: "section", Value: target}
	if target == -1 {
		command.Action = "stop"
	}
	barTicks := uint32(b.Read16(sequencerBarTicks))
	length := barTicks
	switch transition.Length {
	case "":
	case "whole":
		// The section loader has already stored the new section's last bar
		// number, so the length is known as soon as the transition is applied.
		length = (uint32(b.Read8(sectionLastBar)) + 1) * barTicks
	default:
		length = launchGridTicks(transition.Length, barTicks)
	}
	s.sectionLaunch = &performanceLaunch{Command: command, Due: started + length, Style: b.Read8(patternWorkspace + 10), BarTicks: barTicks, FollowUp: true, Source: source}
}

// Call a fixed v1.37 musical entry point at a sequencer service
// boundary. Preserve the interrupted instruction's CPU context and leave timer
// progress and pending interrupts intact. No arbitrary address is exposed by HTTP.
func (s *Server) callPerformanceFirmware(address uint32) error {
	c := s.m.CPU
	registers, pc, ccr, exr, mac, halted, inhibit := c.R, c.PC, c.CCR, c.EXR, c.MAC, c.Halted, c.irqInhibit
	defer func() {
		c.R, c.PC, c.CCR, c.EXR, c.MAC, c.Halted, c.irqInhibit = registers, pc, ccr, exr, mac, halted, inhibit
	}()
	c.CCR |= fI
	c.Halted = false
	c.Push32(pc)
	c.PC = address
	for i := 0; i < 100000; i++ {
		if err := c.Step(); err != nil {
			return err
		}
		if c.PC == pc && c.R[7] == registers[7] {
			return nil
		}
	}
	return fmt.Errorf("firmware performance call did not return")
}

// Caller holds s.mu. The pattern and mixer screens each have a stopped and a
// playing form (bit 0 set while playing), and the PLAY and STOP keys only act
// on the matching one. The firmware's play and stop routines leave the screen
// alone, so after calling them show the form that matches the sequencer.
func (s *Server) syncPanelPlayState() {
	b := s.m.Bus
	screen := b.Read16(panelScreen)
	if screen&^1 != 0x12 && screen&^1 != 0x56 {
		return
	}
	if b.Read8(sequencerPlaying) != 0 {
		screen |= 1
	} else {
		screen &^= 1
	}
	b.Write16(panelScreen, screen)
	b.Write8(0x4084B8, b.Read8(0x4084B8)|0x14)
}

// Caller holds s.mu. These are the original section-transition and chord-commit
// routines. They load phrases, recalculate chord note mappings and retune held
// notes through the same paths used by the original panel.
func (s *Server) applyPerformanceLaunch(command performanceCommand) error {
	b := s.m.Bus
	switch command.Action {
	case "section":
		b.Write8(patternWorkspace+11, byte(command.Value))
		b.Write8(0x408F07, 1)
		b.Write8(patternWorkspace+5, 1)
		if err := s.callPerformanceFirmware(0x0CF798); err != nil {
			return err
		}
	case "chord":
		b.Write8(patternWorkspace+1, byte(command.Root))
		b.Write8(patternWorkspace+2, byte(command.ChordType))
		if err := s.callPerformanceFirmware(0x0CACF6); err != nil {
			return err
		}
	case "stop":
		if err := s.callPerformanceFirmware(0x0C908C); err != nil {
			return err
		}
		s.syncPanelPlayState()
		s.sectionLaunch, s.chordLaunch = nil, nil
	}
	b.Write8(0x4084B8, b.Read8(0x4084B8)|0x14)
	return nil
}

// The playing section's bar, counted from 0; it drives the bar shown.
const sequencerMeasure = 0x408E0C

// The loaded section's last bar number (a 4-bar section holds 3).
const sectionLastBar = patternWorkspace + 0x13

// Service boundaries normally come every tick or two.
const launchLookahead = 3

// This runs inside the existing machine goroutine. Browser timers and network
// delays do not participate in launching an accepted command.
func (s *Server) runPerformanceSlice() error {
	b := s.m.Bus
	if s.patternCarry != nil {
		if err := s.carryPatternTracks(false); err != nil {
			return err
		}
	}
	if s.sequence != nil {
		s.scheduleSequence()
	}
	if s.sectionLaunch != nil || s.chordLaunch != nil {
		if b.Read8(0x403CCE) != 1 || b.Read8(sequencerPlaying) == 0 || s.sysexBusy.Load() {
			s.sectionLaunch, s.chordLaunch = nil, nil
		}
	}
	if s.sectionLaunch == nil && s.chordLaunch == nil && s.patternCarry == nil {
		return s.m.Run(runSlice)
	}
	for i := 0; i < runSlice; i++ {
		pc := s.m.CPU.PC &^ 1
		service := pc == 0x0CDE58 || pc == 0x0CDF78
		if s.patternCarry != nil {
			if err := s.carryPatternTracks(service); err != nil {
				return err
			}
		}
		if service && (s.sectionLaunch != nil || s.chordLaunch != nil) {
			if b.Read8(sequencerPlaying) == 0 || b.Read8(0x403CCE) != 1 {
				s.sectionLaunch, s.chordLaunch = nil, nil
				return s.m.Run(runSlice - i)
			}
			// Launch at the last service boundary before the due tick. The
			// firmware keeps a newly loaded section aligned with the bar, so a
			// tick or two early costs nothing, while a section reaching its own
			// loop point on the same bar line holds the next boundary back by
			// tens of ticks, which would skip the new section's downbeat.
			now := b.Read32(sequencerClock) + launchLookahead
			section, chord := s.sectionLaunch, s.chordLaunch
			if section != nil && section.Command.Action == "section" && chord != nil && int32(now-section.Due) >= 0 && int32(now-chord.Due) >= 0 && section.Style == chord.Style && b.Read8(patternWorkspace+10) == section.Style && uint32(b.Read16(sequencerBarTicks)) == section.BarTicks && section.BarTicks == chord.BarTicks {
				// The section loader reads its initial harmony before emitting any
				// notes. Stage a simultaneous chord there to avoid a brief attack
				// with the section's previous chord.
				b.Write8(patternHeader+117+uint32(section.Command.Value), byte(chord.Command.Root))
				b.Write8(patternHeader+123+uint32(section.Command.Value), byte(chord.Command.ChordType))
			}
			// Apply a section before a chord accepted for the same boundary.
			// A section loads its own initial harmony before the requested chord.
			for _, slot := range []**performanceLaunch{&s.sectionLaunch, &s.chordLaunch} {
				job := *slot
				if job == nil {
					continue
				}
				if b.Read8(patternWorkspace+10) != job.Style || uint32(b.Read16(sequencerBarTicks)) != job.BarTicks {
					*slot = nil
					continue
				}
				if int32(now-job.Due) >= 0 {
					*slot = nil
					early := b.Read32(sequencerClock) < job.Due
					if err := s.applyPerformanceLaunch(job.Command); err != nil {
						return err
					}
					if early && job.Command.Action == "section" {
						// The loader starts the section at measure 0, and the
						// bar line just ahead would count that as its first
						// bar. Start one before it, so the bar line brings it to
						// 0. The phrases keep their own place and sound the same.
						b.Write16(sequencerMeasure, 0xFFFF)
					}
					if job.Command.OneBar {
						s.scheduleSectionFollowUp(job.Command, job.Due)
					}
				}
			}
		}
		if err := s.m.CPU.Step(); err != nil {
			return err
		}
	}
	return nil
}
