// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// These are the v1.37 firmware's live pattern workspace and UI edit fields.
// Musical changes use MIDI, panel handlers, or the verified live M/S table. Selecting
// a field bypasses cursor navigation, while Enter still applies the edit.
const (
	patternWorkspace   = 0x407700
	patternHeader      = 0x406D20
	panelScreen        = 0x4084B4
	panelCursor        = 0x4084B6
	sequencerClock     = 0x408DF2
	sequencerPlaying   = 0x408D05
	sequencerBarTicks  = 0x408E1C
	sequencerBeatTicks = 0x408E24
)

type performanceTrack struct {
	Muted  bool `json:"muted"`
	Solo   bool `json:"solo"`
	Volume int  `json:"volume"`
	Pan    int  `json:"pan"`
}

type performancePattern struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
}

type performanceState struct {
	PatternMode   bool                      `json:"patternMode"`
	Playing       bool                      `json:"playing"`
	Style         int                       `json:"style"`
	UserStyle     bool                      `json:"userStyle"`
	Name          string                    `json:"name"`
	Section       int                       `json:"section"`
	Queued        bool                      `json:"queued"`
	Root          int                       `json:"root"`
	ChordType     int                       `json:"chordType"`
	Tempo         float64                   `json:"tempo"`
	Bar           int                       `json:"bar"`
	Beat          int                       `json:"beat"`
	BeatsPerBar   int                       `json:"beatsPerBar"`
	Tracks        []performanceTrack        `json:"tracks"`
	Patterns      []performancePattern      `json:"patterns,omitempty"`
	Error         string                    `json:"error,omitempty"`
	SectionLaunch *performanceLaunchState   `json:"sectionLaunch,omitempty"`
	ChordLaunch   *performanceLaunchState   `json:"chordLaunch,omitempty"`
	Sequence      *performanceSequenceState `json:"sequence,omitempty"`
}

func (s *Server) performanceState(catalog bool) performanceState {
	b := s.m.Bus
	style := int(b.Read8(patternWorkspace + 10))
	st := performanceState{
		PatternMode: b.Read8(0x403CCE) == 1,
		Playing:     b.Read8(sequencerPlaying) != 0,
		Style:       style%128 + 1,
		UserStyle:   style < 128,
		Section:     int(b.Read8(patternWorkspace + 11)),
		Queued:      b.Read8(patternWorkspace+5) != 0,
		Root:        int(b.Read8(0x404C00)),
		ChordType:   int(b.Read8(0x404C01)),
		Tempo:       float64(b.Read16(patternHeader)) / 10,
	}
	var name strings.Builder
	for i := 0; i < 8; i++ {
		name.WriteByte(b.Read8(patternHeader + 6 + uint32(i)))
	}
	st.Name = strings.TrimSpace(name.String())
	if s.err != nil {
		st.Error = s.err.Error()
	}
	barTicks := int(b.Read16(sequencerBarTicks))
	beatTicks := int(b.Read16(sequencerBeatTicks))
	st.SectionLaunch = launchState(s.sectionLaunch, b.Read32(sequencerClock), uint16(beatTicks))
	st.ChordLaunch = launchState(s.chordLaunch, b.Read32(sequencerClock), uint16(beatTicks))
	st.Sequence = s.sequenceState()
	if barTicks > 0 && beatTicks > 0 {
		st.Bar = int(b.Read16(sequencerMeasure)) + 1
		st.Beat = int(b.Read16(0x408E12))/beatTicks + 1
		st.BeatsPerBar = barTicks / beatTicks
	}
	for i := 0; i < 8; i++ {
		flags := b.Read8(patternWorkspace + 48 + uint32(i))
		st.Tracks = append(st.Tracks, performanceTrack{
			Muted: flags&0x40 != 0, Solo: flags&0x20 != 0,
			Volume: int(b.Read8(0x4057C3 + uint32(i))),
			Pan:    int(b.Read8(0x40580B + uint32(i))),
		})
	}
	if catalog {
		for i := 0; i < presetStyles; i++ {
			name.Reset()
			for j := 0; j < 8; j++ {
				name.WriteByte(b.Read8(presetHeaderBase + uint32(i*presetHeaderSize+6+j)))
			}
			st.Patterns = append(st.Patterns, performancePattern{i + 1, strings.TrimSpace(name.String())})
		}
	}
	return st
}

type performanceCommand struct {
	Action    string        `json:"action"`
	Value     int           `json:"value"`
	Track     int           `json:"track"`
	Root      int           `json:"root"`
	ChordType int           `json:"chordType"`
	Grid      string        `json:"grid,omitempty"`
	OneBar    bool          `json:"oneBar,omitempty"`    // a transition: play this section, then move on
	Length    string        `json:"length,omitempty"`    // how long a transition plays its first section: a grid name, or "whole" for the section's own length; a bar if empty
	KeepMutes bool          `json:"keepMutes,omitempty"` // carry the workspace's mute overlay to the new pattern
	KeepTempo bool          `json:"keepTempo,omitempty"` // carry the current tempo to the new pattern
	Sequence  *sequenceSpec `json:"sequence,omitempty"`  // for "sequence": the loop to play
}

func (c performanceCommand) validate() error {
	if c.OneBar && (c.Action != "section" || c.Grid == "") {
		return fmt.Errorf("one-bar actions require a section and launch grid")
	}
	if c.Length != "" && (!c.OneBar || (c.Length != "whole" && launchGridTicks(c.Length, 1920) == 0)) {
		return fmt.Errorf("invalid transition length")
	}
	if (c.KeepMutes || c.KeepTempo) && c.Action != "pattern" {
		return fmt.Errorf("only a pattern change can keep mutes or tempo")
	}
	if c.Grid != "" && ((c.Action != "section" && c.Action != "chord") || launchGridTicks(c.Grid, 1920) == 0) {
		return fmt.Errorf("invalid launch grid")
	}
	if (c.Sequence != nil) != (c.Action == "sequence") {
		return fmt.Errorf("a sequence goes with the sequence action")
	}
	valid := false
	switch c.Action {
	case "sequence":
		if err := c.Sequence.validate(); err != nil {
			return err
		}
		valid = c.Value == 0 || c.Value == 1
	case "enter", "play", "stop", "cancelSection", "cancelChord", "stopSequence":
		valid = true
	case "pattern":
		valid = c.Value >= 1 && c.Value <= 128
	case "section":
		valid = c.Value >= 0 && c.Value <= 5
	case "chord":
		valid = c.Root >= 0 && c.Root < 12 && c.ChordType >= 0 && c.ChordType <= 26
	case "tempo":
		valid = c.Value >= 25 && c.Value <= 300
	case "mute", "solo":
		valid = c.Track >= 0 && c.Track < 8 && (c.Value == 0 || c.Value == 1)
	case "volume", "pan":
		valid = c.Track >= 0 && c.Track < 8 && c.Value >= 0 && c.Value <= 127
	case "scene":
		valid = c.Value >= 0 && c.Value <= 255
	}
	if !valid {
		return fmt.Errorf("invalid performance command or value")
	}
	return nil
}

func (s *Server) handlePerformance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		s.mu.Lock()
		st := s.performanceState(r.URL.Query().Get("catalog") == "1")
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(st)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "GET or POST only", 405)
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "cross site request refused", 403)
		return
	}
	var command performanceCommand
	decoder := json.NewDecoder(io.LimitReader(r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&command); err != nil {
		http.Error(w, "invalid performance command", 400)
		return
	}
	if err := command.validate(); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	// Admission to the musical launch queue must not wait behind a slider's
	// emulated Enter key. These requests do not use the panel editor.
	if command.Grid != "" || command.Action == "cancelSection" || command.Action == "cancelChord" || command.Action == "sequence" || command.Action == "stopSequence" {
		s.mu.Lock()
		ready := s.m.Bus.Read8(0x403CCE) == 1
		var err error
		if ready && s.sysexBusy.Load() {
			err = fmt.Errorf("a file transfer is in progress")
		} else if ready {
			switch command.Action {
			case "cancelSection":
				s.sectionLaunch = nil
			case "cancelChord":
				s.chordLaunch = nil
			case "sequence":
				err = s.startPerformanceSequenceLocked(command)
			case "stopSequence":
				s.sequence = nil
			default:
				err = s.queuePerformanceLaunchLocked(command)
			}
		}
		st := s.performanceState(false)
		s.mu.Unlock()
		if ready {
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(st)
			return
		}
	}
	if !s.performanceBusy.CompareAndSwap(false, true) {
		http.Error(w, "another performance command is being applied", 409)
		return
	}
	defer s.performanceBusy.Store(false)
	if s.sysexBusy.Load() {
		http.Error(w, "a file transfer is in progress", 409)
		return
	}
	s.mu.Lock()
	keysHeld := false
	for _, row := range s.m.Keys.rows {
		keysHeld = keysHeld || row != 0
	}
	s.mu.Unlock()
	if keysHeld {
		http.Error(w, "release the panel keys before using performance controls", 409)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := s.applyPerformance(ctx, command); err != nil {
		http.Error(w, err.Error(), 409)
		return
	}
	s.mu.Lock()
	st := s.performanceState(false)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(st)
}

func (s *Server) performanceWait(ctx context.Context, cycles uint64) error {
	s.mu.Lock()
	target := s.m.CPU.Cycles + cycles
	epoch := s.epoch
	s.mu.Unlock()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.stop:
			return fmt.Errorf("emulator stopped")
		case <-ticker.C:
			s.mu.Lock()
			done := s.m.CPU.Cycles >= target
			changed := s.epoch != epoch
			err := s.err
			s.mu.Unlock()
			if changed {
				return fmt.Errorf("emulator reset during command")
			}
			if err != nil {
				return err
			}
			if done {
				return nil
			}
		}
	}
}

func (s *Server) performanceKey(ctx context.Context, name string, down bool) error {
	s.mu.Lock()
	err := s.m.Keys.Press(name, down)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return s.performanceWait(ctx, 750000)
}

func (s *Server) performanceTap(ctx context.Context, name string) error {
	defer func() { s.mu.Lock(); s.m.Keys.Press(name, false); s.mu.Unlock() }()
	if err := s.performanceKey(ctx, name, true); err != nil {
		return err
	}
	return s.performanceKey(ctx, name, false)
}

func (s *Server) performancePage(ctx context.Context, mixer bool) error {
	for i := 0; i < 5; i++ {
		s.mu.Lock()
		mode := s.m.Bus.Read8(0x403CCE)
		screen := s.m.Bus.Read16(panelScreen) &^ 1
		s.mu.Unlock()
		if mode == 1 && ((!mixer && screen == 0x12) || (mixer && screen == 0x56)) {
			return nil
		}
		if err := s.performanceTap(ctx, "PATTERN"); err != nil {
			return err
		}
	}
	return fmt.Errorf("could not enter pattern performance mode")
}

func (s *Server) performanceField(cursor uint16) {
	s.mu.Lock()
	s.m.Bus.Write16(panelCursor, cursor)
	if s.m.Bus.Read16(panelScreen)&^1 == 0x56 {
		// The mixer retains its selected part independently of the field cursor.
		track := byte(cursor & 7)
		s.m.Bus.Write8(patternWorkspace+16, track)
		s.m.Bus.Write8(0x403C52, track)
		s.m.Bus.Write8(0x403C53, track)
	}
	s.mu.Unlock()
}

// Fill the same numeric editor used by Shift + number, then let the
// firmware's Enter handler validate and apply the value to the selected field.
func (s *Server) performanceNumber(ctx context.Context, value int) error {
	// The native editor has three positions, right-aligned. Preserve all three
	// for shorter values so the tempo handler never consumes a trailing blank.
	digits := fmt.Sprintf("%03d", value)
	s.mu.Lock()
	s.m.Bus.Write8(0x4084FC, byte(len(digits)))
	for i := 0; i < 6; i++ {
		value := byte(' ')
		if i < len(digits) {
			value = digits[i]
		}
		s.m.Bus.Write8(0x4084FD+uint32(i), value)
	}
	s.m.Bus.Write8(0x403C55, 1)
	s.m.Bus.Write8(0x403C56, 1)
	s.m.Bus.Write8(0x403C57, 1)
	s.m.Bus.Write8(0x4084D3, 1)
	s.m.Bus.Write8(0x408504, 1)
	s.mu.Unlock()
	return s.performanceTap(ctx, "ENTER")
}

// The firmware's M/S refresh at 0xCB748 derives bit 3 from mute bit 6
// and solo bit 5. Refresh the same table atomically for multi-track scenes.
// The sequencer consumes this table directly, including during playback.
// Caller holds s.mu.
func (s *Server) refreshPerformanceMutes() {
	b := s.m.Bus
	solo := false
	for i := 0; i < 8; i++ {
		solo = solo || b.Read8(patternWorkspace+48+uint32(i))&0x20 != 0
	}
	if solo {
		b.Write8(0x408D07, 1)
	} else {
		b.Write8(0x408D07, 0)
	}
	for i := 0; i < 26; i++ {
		if i == 24 {
			continue
		} // master level, outside the native M/S refresh
		address := uint32(0x407720 + i)
		flags := b.Read8(address) &^ byte(8)
		if flags&0x40 != 0 || (solo && flags&0x20 == 0) {
			flags |= 8
		}
		b.Write8(address, flags)
	}
	b.Write8(0x4084B8, b.Read8(0x4084B8)|0x10)
}

func (s *Server) applyPerformance(ctx context.Context, c performanceCommand) error {
	if c.Action == "sequence" {
		return s.queuePerformanceSequence(ctx, c)
	}
	if c.Action == "stopSequence" {
		s.mu.Lock()
		s.sequence = nil
		s.mu.Unlock()
		return nil
	}
	if (c.Action == "section" || c.Action == "chord") && c.Grid != "" {
		return s.queuePerformanceLaunch(ctx, c)
	}
	if c.Action == "cancelSection" || c.Action == "cancelChord" {
		s.mu.Lock()
		if c.Action == "cancelSection" {
			s.sectionLaunch = nil
		} else {
			s.chordLaunch = nil
		}
		s.mu.Unlock()
		return nil
	}
	s.mu.Lock()
	if c.Action == "pattern" || c.Action == "stop" {
		s.sectionLaunch, s.chordLaunch = nil, nil
	}
	if c.Action == "section" {
		s.sectionLaunch = nil
	}
	if c.Action == "chord" {
		s.chordLaunch = nil
	}
	s.mu.Unlock()
	mixer := c.Action == "solo" || c.Action == "volume" || c.Action == "pan"
	if c.Action == "mute" || c.Action == "scene" {
		s.mu.Lock()
		mode := s.m.Bus.Read8(0x403CCE)
		s.mu.Unlock()
		if mode != 1 {
			if err := s.performancePage(ctx, false); err != nil {
				return err
			}
		}
	} else if c.Action != "section" && c.Action != "stop" {
		if err := s.performancePage(ctx, mixer); err != nil {
			return err
		}
	}
	switch c.Action {
	case "enter":
		return nil
	case "play":
		return s.performanceTap(ctx, "PLAY")
	case "stop":
		return s.performanceStop(ctx)
	case "pattern":
		s.performanceField(0)
		if c.KeepMutes || c.KeepTempo {
			s.mu.Lock()
			s.patternCarry = &patternCarry{Style: s.m.Bus.Read8(patternWorkspace + 10), Epoch: s.epoch,
				KeepMutes: c.KeepMutes, KeepTempo: c.KeepTempo, Tempo: s.m.Bus.Read16(patternHeader)}
			s.mu.Unlock()
		}
		err := s.performanceNumber(ctx, c.Value)
		s.mu.Lock()
		if c := s.patternCarry; c != nil && (err != nil || s.m.Bus.Read8(patternWorkspace+10) == c.Style) {
			s.patternCarry = nil // no change of pattern to carry anything across
		}
		s.mu.Unlock()
		return err
	case "section":
		s.mu.Lock()
		mode := s.m.Bus.Read8(0x403CCE)
		s.mu.Unlock()
		if mode != 1 {
			if err := s.performancePage(ctx, false); err != nil {
				return err
			}
		}
		s.mu.Lock()
		s.m.MIDIIn([]byte{0xF0, 0x43, 0x7E, 0, byte(8 + c.Value), 0x7F, 0xF7})
		s.mu.Unlock()
		return s.performanceWait(ctx, 200000)
	case "chord":
		s.performanceField(7)
		s.mu.Lock()
		s.m.Bus.Write8(patternWorkspace+1, byte(c.Root))
		s.m.Bus.Write8(patternWorkspace+2, byte(c.ChordType))
		s.m.Bus.Write8(0x403C55, 1)
		s.m.Bus.Write8(0x403C57, 1)
		s.m.Bus.Write8(0x4084D3, 1)
		s.m.Bus.Write8(0x408504, 3)
		s.mu.Unlock()
		return s.performanceTap(ctx, "ENTER")
	case "tempo":
		s.performanceField(5)
		return s.performanceNumber(ctx, c.Value)
	case "mute":
		s.mu.Lock()
		address := uint32(patternWorkspace + 48 + c.Track)
		flags := s.m.Bus.Read8(address) &^ byte(0x40)
		if c.Value == 1 {
			flags = (flags &^ byte(0x20)) | 0x40
		}
		s.m.Bus.Write8(address, flags)
		s.refreshPerformanceMutes()
		s.setOverlay(c.Track)
		s.mu.Unlock()
		return nil
	case "solo":
		s.mu.Lock()
		current := s.m.Bus.Read8(patternWorkspace+48+uint32(c.Track))&0x20 != 0
		s.mu.Unlock()
		if current != (c.Value == 1) {
			s.performanceField(uint16(c.Track))
			defer func() { s.mu.Lock(); s.m.Keys.Press("SHIFT", false); s.mu.Unlock() }()
			if err := s.performanceKey(ctx, "SHIFT", true); err != nil {
				return err
			}
			if err := s.performanceTap(ctx, "INC/YES"); err != nil {
				return err
			}
		}
		// Also when already set: a solo the pattern brought becomes the overlay's.
		s.mu.Lock()
		s.setOverlay(c.Track)
		s.mu.Unlock()
		return nil
	case "volume":
		s.performanceField(uint16(24 + c.Track))
		return s.performanceNumber(ctx, c.Value)
	case "pan":
		s.performanceField(uint16(16 + c.Track))
		return s.performanceNumber(ctx, c.Value)
	case "scene":
		s.mu.Lock()
		for i := 0; i < 8; i++ {
			address := uint32(patternWorkspace + 48 + i)
			flags := s.m.Bus.Read8(address) &^ byte(0x40)
			if c.Value&(1<<i) != 0 {
				flags = (flags &^ byte(0x20)) | 0x40
			}
			s.m.Bus.Write8(address, flags)
		}
		s.refreshPerformanceMutes()
		// A scene sets every track's mute and clears the solo of a track it mutes.
		o := s.overlay()
		for i := range o {
			if c.Value&(1<<i) != 0 {
				o[i] = trackMute
			} else {
				o[i] &= trackSolo
			}
		}
		s.mu.Unlock()
	}
	return nil
}

// Press STOP as the panel does. In pattern mode, if playback carries on (the
// panel ignores STOP on a screen that does not show playback), stop it the
// way End → Stop does: the firmware's stop routine at the next sequencer
// service boundary.
func (s *Server) performanceStop(ctx context.Context) error {
	if err := s.performanceTap(ctx, "STOP"); err != nil {
		return err
	}
	s.mu.Lock()
	b := s.m.Bus
	stuck := b.Read8(0x403CCE) == 1 && b.Read8(sequencerPlaying) != 0
	if stuck {
		s.sectionLaunch = &performanceLaunch{
			Command:  performanceCommand{Action: "stop", Value: -1},
			Due:      b.Read32(sequencerClock),
			Style:    b.Read8(patternWorkspace + 10),
			BarTicks: uint32(b.Read16(sequencerBarTicks)),
			FollowUp: true, Source: -1, // shown as a pending Stop
		}
	}
	s.mu.Unlock()
	for i := 0; stuck && i < 40; i++ {
		if err := s.performanceWait(ctx, 50000); err != nil {
			return err
		}
		s.mu.Lock()
		stuck = b.Read8(sequencerPlaying) != 0
		s.mu.Unlock()
	}
	if stuck {
		return fmt.Errorf("playback did not stop")
	}
	return nil
}
