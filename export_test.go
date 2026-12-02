// Copyright (C) 2026 Doffu.
// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.

package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestExportRequest(t *testing.T) {
	req, name, err := exportRequest("style", 1)
	if err != nil || name != "U01" || !bytes.Equal(req, []byte{0xF0, 0x43, 0x20, 0x5F, 0x12, 0x00, 0x00, 0xF7}) {
		t.Fatalf("style 1: %x %q %v", req, name, err)
	}
	req, name, err = exportRequest("song", 20)
	if err != nil || name != "song20" || !bytes.Equal(req, []byte{0xF0, 0x43, 0x20, 0x5F, 0x11, 0x13, 0x00, 0xF7}) {
		t.Fatalf("song 20: %x %q %v", req, name, err)
	}
	for _, bad := range []struct {
		kind string
		n    int
	}{{"song", 0}, {"song", 21}, {"style", 0}, {"style", 65}, {"pattern", 1}, {"", 1}} {
		if _, _, err := exportRequest(bad.kind, bad.n); err == nil {
			t.Errorf("%s %d must be refused", bad.kind, bad.n)
		}
	}
}

func TestExportEndpointRefusals(t *testing.T) {
	s := NewServer(newTestMachine(t))
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	if r, _ := http.Post(ts.URL+"/export.syx", "text/plain", strings.NewReader("")); r.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST returned %d", r.StatusCode)
	}
	for _, q := range []string{"", "?kind=song", "?kind=song&n=21", "?kind=tape&n=1"} {
		if r, _ := http.Get(ts.URL + "/export.syx" + q); r.StatusCode != http.StatusBadRequest {
			t.Errorf("%q returned %d, want 400", q, r.StatusCode)
		}
	}
	s.sysexBusy.Store(true)
	if r, _ := http.Get(ts.URL + "/export.syx?kind=style&n=1"); r.StatusCode != http.StatusConflict {
		t.Fatalf("a second transfer returned %d, want 409", r.StatusCode)
	}
}

// A style the unit holds comes back whole: its track blocks, then the five header blocks, every
// one a bulk data message for style 1. A slot with nothing in it answers 404, and bulk mode is
// switched off again either way.
func TestExportStyleFromUnit(t *testing.T) {
	if _, err := os.Stat(snapshotFile); err != nil {
		t.Skip("no boot.snap (make one with: emu serve --fresh)")
	}
	// The style to load is not shipped. Put any one user style's dump (the data blocks of
	// style 1, a .syx file) at testdata/style1.syx to run this test.
	fixture, err := os.ReadFile("testdata/style1.syx")
	if err != nil {
		t.Skip("no testdata/style1.syx")
	}
	m := newTestMachine(t)
	if err := m.LoadSnapshot(snapshotFile); err != nil {
		t.Fatal(err)
	}
	s := NewServer(m)
	go s.Run()
	defer s.Stop()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	// an empty slot first, then put a one note style (two track blocks and the header) in slot 1
	if r, _ := http.Get(ts.URL + "/export.syx?kind=style&n=1"); r.StatusCode != http.StatusNotFound {
		t.Skipf("the boot snapshot already holds user style 1 (%d)", r.StatusCode)
	}
	load := append(append(append([]byte{}, bulkSwitch(true)...), fixture...), bulkSwitch(false)...)
	if r, err := http.Post(ts.URL+"/sysex", "application/octet-stream", bytes.NewReader(load)); err != nil || r.StatusCode != http.StatusOK {
		t.Fatalf("loading the fixture: %v %v", r, err)
	}

	r, err := http.Get(ts.URL + "/export.syx?kind=style&n=1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r.Body)
	if r.StatusCode != http.StatusOK {
		t.Fatalf("export returned %d: %s", r.StatusCode, strings.TrimSpace(string(body)))
	}
	if cd := r.Header.Get("Content-Disposition"); !strings.Contains(cd, "U01.syx") {
		t.Errorf("file name: %q", cd)
	}
	msgs := SplitSysEx(body)
	if len(msgs) < 6 {
		t.Fatalf("only %d blocks", len(msgs))
	}
	for i, x := range msgs {
		if x[1] != 0x43 || x[2] != 0x00 || x[3] != 0x5F || x[6] != 0x12 || x[7] != 0x00 {
			t.Fatalf("block %d is not bulk data for style 1: %x", i, x[:9])
		}
	}
	for _, x := range msgs[len(msgs)-5:] {
		if x[8] != 0x7F {
			t.Fatalf("the last five blocks must be the header (track 7F): %x", x[:9])
		}
	}

	r, _ = http.Get(ts.URL + "/export.syx?kind=song&n=1")
	if r.StatusCode != http.StatusNotFound && r.StatusCode != http.StatusOK {
		t.Fatalf("song 1 returned %d", r.StatusCode)
	}
	if on := s.sysexBusy.Load(); on {
		t.Fatal("transfer flag left set")
	}
}
