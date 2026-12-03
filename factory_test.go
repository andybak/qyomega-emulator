package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// This exercises the numbered style and phrase address windows without a Yamaha ROM.
func TestFactoryROMMapping(t *testing.T) {
	dir := t.TempDir()
	flash := bytes.Repeat([]byte{0xff}, imageSize)
	ph := make([]byte, imageSize-presetHeaderBase)
	sty := make([]byte, 0x100000)
	copy(ph[2*presetHeaderSize+6:], "Preset03")
	sty[0x5000] = 0x92
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "sequencer_flash.bin")
	write("sequencer_flash.bin", flash)
	write("showcase-excerpts.bin", append(bytes.Clone(ph), sty...))
	b, err := NewUnitBus(path)
	if err != nil || b.presetSource != showcasePresets {
		t.Fatalf("excerpt loading failed: %v", err)
	}
	base := uint32(presetHeaderBase + 2*presetHeaderSize + 6)
	if b.Read8(base) != 'P' || b.Read8(0x205000) != 0x92 {
		t.Fatal("factory preset 003 or its phrase ROM was mapped at the wrong address")
	}
	b.Write8(base, 0)
	b.Write8(0x205000, 0)
	if b.Read8(base) != 'P' || b.Read8(0x205000) != 0x92 {
		t.Fatal("the factory bank must be read-only")
	}
	if b.Read8(batteryRAMBase) != 0 {
		t.Fatal("the bank populated user memory")
	}
	write("qy70-presets.bin", append(bytes.Clone(ph), sty...))
	b, err = NewUnitBus(path)
	if err != nil || b.presetSource != qy70Presets || b.Read8(base) != 'P' {
		t.Fatalf("QY70 factory bank did not take precedence over excerpts: %v", err)
	}
	write("QY75STY.BIN", sty)
	if _, err = NewUnitBus(path); err == nil {
		t.Fatal("accepted a phrase ROM with missing headers")
	}
	ph[2*presetHeaderSize+6] = 'R'
	write("QY75PH.BIN", ph)
	b, err = NewUnitBus(path)
	if err != nil || b.presetSource != romPresets || b.Read8(base) != 'R' {
		t.Fatalf("original ROM did not take precedence: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, flash) {
		t.Fatal("loading the ROM modified the on-disk flash")
	}
	write("QY75PH.BIN", ph[:100])
	if _, err = NewUnitBus(path); err == nil {
		t.Fatal("accepted a truncated header ROM")
	}
	if err := os.Remove(filepath.Join(dir, "QY75PH.BIN")); err != nil {
		t.Fatal(err)
	}
	copy(flash[presetHeaderBase:], ph)
	write("sequencer_flash.bin", flash)
	b, err = NewUnitBus(path)
	if err != nil || b.presetSource != romPresets || b.Read8(base) != 'R' {
		t.Fatalf("full flash plus phrase ROM failed: %v", err)
	}
}
