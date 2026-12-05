// Copyright (C) 2026 Doffu.
// SPDX-License-Identifier: GPL-3.0-only. See LICENSE and NOTICE.md.

package main

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"
)

// GET /export.syx?kind=song|style&n=N asks the emulated unit for one user song (1 to 20) or one
// user style (1 to 64) the way the Data Filer does, and returns what it dumps as a .syx file.
//
// The request is a Bulk Dump Request, F0 43 2n 5F <11|12> <n-1> 00 F7, sent between bulk mode ON
// and OFF (the unit ignores dump requests otherwise). Asking for track 0 returns the whole item:
// the tracks that hold data first, then the pattern's five header blocks, which is the order the
// unit wants them back in. The file holds only those data blocks, like the toolkit's own dumps;
// the bulk mode framing belongs to whoever sends them (the page and the toolkit both add it).
// Nothing here talks to a real MIDI port.

const (
	exportSongs  = 20
	exportStyles = 64
)

func bulkSwitch(on bool) []byte {
	v := byte(0)
	if on {
		v = 1
	}
	return []byte{0xF0, 0x43, 0x10, 0x5F, 0x10, 0x00, 0x00, v, 0xF7}
}

// exportRequest builds the dump request for a kind ("song" or "style") and a 1 based number.
func exportRequest(kind string, n int) ([]byte, string, error) {
	var hi byte
	var limit int
	switch kind {
	case "song":
		hi, limit = 0x11, exportSongs
	case "style":
		hi, limit = 0x12, exportStyles
	default:
		return nil, "", fmt.Errorf("kind must be song or style")
	}
	if n < 1 || n > limit {
		return nil, "", fmt.Errorf("%s number must be 1 to %d", kind, limit)
	}
	name := fmt.Sprintf("%s%02d", kind, n)
	if kind == "style" {
		name = fmt.Sprintf("U%02d", n)
	}
	return []byte{0xF0, 0x43, 0x20, 0x5F, hi, byte(n - 1), 0x00, 0xF7}, name, nil
}

// exportMessages keeps the bulk data blocks (device byte 0x0n) from what the unit said.
func exportMessages(stream []byte) [][]byte {
	var out [][]byte
	for _, m := range SplitSysEx(stream) {
		if len(m) > 8 && m[1] == 0x43 && m[2]>>4 == 0 && m[3] == 0x5F {
			out = append(out, m)
		}
	}
	return out
}

func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	req, name, err := exportRequest(r.URL.Query().Get("kind"), n)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !s.sysexBusy.CompareAndSwap(false, true) {
		http.Error(w, "another SysEx transfer is in progress", http.StatusConflict)
		return
	}
	defer s.sysexBusy.Store(false)
	if s.performanceBusy.Load() {
		http.Error(w, "a performance command is being applied", http.StatusConflict)
		return
	}

	s.mu.Lock()
	s.m.MIDIOut() // forget what the unit sent before this request
	s.mu.Unlock()
	collect := func(msg []byte) []byte {
		var stream []byte
		for _, b := range s.exchange(msg) {
			if b != 0xFE {
				stream = append(stream, b)
			}
		}
		return stream
	}
	collect(bulkSwitch(true))
	blocks := exportMessages(collect(req))
	collect(bulkSwitch(false)) // always, or the unit stays in bulk mode with its panel locked

	if len(blocks) == 0 {
		http.Error(w, name+": nothing came back. The slot is empty, or the unit is playing or in an edit screen.", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.syx"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(bytes.Join(blocks, nil))
}
