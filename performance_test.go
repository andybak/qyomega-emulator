// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestPerformanceWorkflow(t *testing.T) {
	s := NewServer(bootSnapshotMachine(t))
	go s.Run()
	defer s.Stop()
	command := func(c performanceCommand) performanceState {
		t.Helper()
		data, _ := json.Marshal(c)
		req := httptest.NewRequest("POST", "/performance", bytes.NewReader(data))
		out := httptest.NewRecorder()
		s.handlePerformance(out, req)
		if out.Code != 200 {
			t.Fatalf("%+v returned %d: %s", c, out.Code, out.Body.String())
		}
		var state performanceState
		if err := json.Unmarshal(out.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	st := command(performanceCommand{Action: "enter"})
	if !st.PatternMode {
		t.Fatal("pattern mode was not entered")
	}
	st = command(performanceCommand{Action: "pattern", Value: 4})
	if st.UserStyle || st.Style != 4 {
		t.Fatalf("pattern selection: %+v", st)
	}
	st = command(performanceCommand{Action: "section", Value: 1})
	if st.Section != 1 {
		t.Fatalf("section: %+v", st)
	}
	st = command(performanceCommand{Action: "chord", Root: 0, ChordType: 8})
	if st.Root != 0 || st.ChordType != 8 {
		t.Fatalf("chord: %+v", st)
	}
	st = command(performanceCommand{Action: "chord", Root: 11, ChordType: 26})
	if st.Root != 11 || st.ChordType != 26 {
		t.Fatalf("extended chord: %+v", st)
	}
	st = command(performanceCommand{Action: "mute", Track: 3, Value: 1})
	if !st.Tracks[3].Muted {
		t.Fatalf("bass was not muted: %+v", st)
	}
	st = command(performanceCommand{Action: "mute", Track: 3, Value: 1})
	if !st.Tracks[3].Muted {
		t.Fatal("retry reversed the mute")
	}
	st = command(performanceCommand{Action: "solo", Track: 1, Value: 1})
	if !st.Tracks[1].Solo {
		t.Fatal("second drum track was not soloed")
	}
	st = command(performanceCommand{Action: "solo", Track: 2, Value: 1})
	if !st.Tracks[1].Solo || !st.Tracks[2].Solo {
		t.Fatal("adding solo replaced the existing solo")
	}
	st = command(performanceCommand{Action: "volume", Track: 3, Value: 77})
	if st.Tracks[3].Volume != 77 {
		t.Fatalf("bass level is %d", st.Tracks[3].Volume)
	}
	st = command(performanceCommand{Action: "pan", Track: 3, Value: 80})
	if st.Tracks[3].Pan != 80 {
		t.Fatalf("bass pan is %d", st.Tracks[3].Pan)
	}
	for _, bpm := range []int{25, 30, 60, 80, 90, 99, 100, 120, 300, 120} {
		st = command(performanceCommand{Action: "tempo", Value: bpm})
		if st.Tempo != float64(bpm) {
			t.Fatalf("tempo requested %d, got %f", bpm, st.Tempo)
		}
	}
	st = command(performanceCommand{Action: "play"})
	if !st.Playing {
		t.Fatal("playback did not start")
	}
	if st.Bar < 1 || st.Beat < 1 || st.BeatsPerBar < 1 {
		t.Fatalf("missing firmware position: %+v", st)
	}
	st = command(performanceCommand{Action: "section", Value: 3})
	if st.Section != 3 {
		t.Fatal("fill was not requested")
	}
	command(performanceCommand{Action: "stop"})
	st = command(performanceCommand{Action: "scene", Value: 240})
	for i, track := range st.Tracks {
		if track.Muted != (i >= 4) {
			t.Fatalf("scene track %d: %+v", i, track)
		}
	}
}

func TestPerformanceRejectsInvalidCommands(t *testing.T) {
	s := NewServer(newTestMachine(t))
	for _, body := range []string{`{"action":"pattern","value":129}`, `{"action":"section","value":7}`, `{"action":"mute","track":8,"value":1}`, `{"action":"chord","root":12}`, `{"action":"volume","value":128}`, `{"action":"tempo","value":0}`, `{"action":"poke"}`, `{"action":"section","value":1,"grid":"bar","length":"two"}`, `{"action":"section","value":1,"grid":"bar","oneBar":true,"length":"three"}`, `{"action":"section","value":1,"grid":"whole"}`, `{"action":"section","value":1,"grid":"bar","length":"whole"}`, `{"action":"sequence","value":1}`, `{"action":"play","sequence":{"chords":[[],[],[],[]],"sections":[-1,-1,-1,-1]}}`, `{"action":"sequence","value":2,"sequence":{"chords":[[],[],[],[]],"sections":[-1,-1,-1,-1]}}`, `{"action":"sequence","value":1,"sequence":{"chords":[[],[],[]],"sections":[-1,-1,-1]}}`} {
		out := httptest.NewRecorder()
		s.handlePerformance(out, httptest.NewRequest("POST", "/performance", bytes.NewBufferString(body)))
		if out.Code != 400 {
			t.Fatalf("%s returned %d", body, out.Code)
		}
	}
	out := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/performance", bytes.NewBufferString(`{"action":"enter"}`))
	req.Header.Set("Origin", "https://other.test")
	s.handlePerformance(out, req)
	if out.Code != 403 {
		t.Fatalf("cross origin command returned %d", out.Code)
	}
}

// Compare the fast multi-track path with the firmware's ordinary M/S key handler.
func TestPerformanceMutesMatchPanel(t *testing.T) {
	native := bootSnapshotMachine(t)
	direct := bootSnapshotMachine(t)
	tap := func(m *Machine, name string) {
		t.Helper()
		m.Keys.Press(name, true)
		if err := m.Run(750000); err != nil {
			t.Fatal(err)
		}
		m.Keys.Press(name, false)
		if err := m.Run(750000); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []*Machine{native, direct} {
		tap(m, "PATTERN")
		tap(m, "PATTERN")
		for i := 0; i < 3; i++ {
			tap(m, "RIGHT")
		}
	}
	tap(native, "DEC/NO")
	s := NewServer(direct)
	if err := s.applyPerformance(context.Background(), performanceCommand{Action: "mute", Track: 3, Value: 1}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 26; i++ {
		a := uint32(0x407720 + i)
		if native.Bus.Read8(a) != direct.Bus.Read8(a) {
			t.Fatalf("M/S state at %06x: native %02x, performance %02x", a, native.Bus.Read8(a), direct.Bus.Read8(a))
		}
	}
	if native.Bus.Read8(0x408D07) != direct.Bus.Read8(0x408D07) {
		t.Fatal("solo state differs from panel")
	}
}

func TestPerformanceCommandsExcludeOtherPanelMutations(t *testing.T) {
	s := NewServer(newTestMachine(t))
	s.performanceBusy.Store(true)
	for _, request := range []struct{ method, path string }{
		{"POST", "/key?name=PLAY&down=1"},
		{"POST", "/reset"},
		{"GET", "/export.syx?kind=style&n=1"},
		{"POST", "/sysex"},
	} {
		out := httptest.NewRecorder()
		body := bytes.NewReader([]byte{0xF0, 0x43, 0x20, 0x5F, 0x13, 0, 0, 0xF7})
		s.Handler().ServeHTTP(out, httptest.NewRequest(request.method, request.path, body))
		if out.Code != 409 {
			t.Fatalf("%s returned %d", request.path, out.Code)
		}
	}
	if s.sysexBusy.Load() {
		t.Fatal("rejected transfer retained its busy flag")
	}
}
