package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	romPresets      = "QY100 style ROM"
	qy70Presets     = "QY70 factory styles · 128 styles in original QY70 order"
	showcasePresets = "ShowCase excerpts"
)

// The PH image supplies the last 128 KiB of main flash. STY is a separate chip.
// A complete main flash dump can already contain PH. The update MIDI omits it.
func loadFactoryStyles(flashPath string, flash, styles []byte) (string, error) {
	dir := filepath.Dir(flashPath)
	read := func(name string, size int) ([]byte, error) {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if len(data) != size {
			return nil, fmt.Errorf("%s has %d bytes, expected %d", path, len(data), size)
		}
		return data, nil
	}
	headers := flash[presetHeaderBase:]
	ph, err := read("QY75PH.BIN", len(headers))
	if err != nil {
		return "", err
	}
	sty, err := read("QY75STY.BIN", len(styles))
	if err != nil {
		return "", err
	}
	table := headers[:presetStyles*presetHeaderSize]
	embedded := bytes.Count(table, []byte{0xff}) != len(table)
	if ph != nil || sty != nil {
		if sty == nil {
			return "", fmt.Errorf("QY75PH.BIN also requires QY75STY.BIN")
		}
		if ph == nil && !embedded {
			return "", fmt.Errorf("QY75STY.BIN requires QY75PH.BIN with this firmware update")
		}
		if ph != nil {
			copy(headers, ph)
		}
		copy(styles, sty)
		return romPresets, nil
	}
	if !embedded {
		// Local banks store the two address windows together.
		for _, bank := range []struct{ filename, source string }{
			{"qy70-presets.bin", qy70Presets},
			{"showcase-excerpts.bin", showcasePresets},
		} {
			data, err := read(bank.filename, len(headers)+len(styles))
			if err != nil {
				return "", err
			}
			if data == nil {
				continue
			}
			copy(headers, data[:len(headers)])
			copy(styles, data[len(headers):])
			return bank.source, nil
		}
	}
	return "", nil
}
