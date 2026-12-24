package munit

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"gopkg.in/yaml.v3"
)

// LoadFile loads units from a file
func LoadFile(filename string) (units []Unit, err error) {
	var f *os.File
	// Open non-blocking so even a FIFO substituted during lookup cannot
	// stall initialization. Stat the actual descriptor, following symlinks.
	if f, err = os.OpenFile(filename, os.O_RDONLY|syscall.O_NONBLOCK, 0); err != nil {
		err = fmt.Errorf("failed to open unit file %s: %w", filename, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to stat unit file %s: %w", filename, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("unit file %s is not a regular file", filename)
	}

	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	docNum := 0
	for {
		unit := &Unit{Count: 1}
		docNum++
		if err = dec.Decode(&unit); err != nil {
			if err == io.EOF {
				err = nil
			} else {
				// Provide detailed context: file path, document number, and underlying error
				err = fmt.Errorf("failed to decode unit file %s (document %d): %w", filename, docNum, err)
			}
			return
		}

		if unit == nil {
			continue
		}
		if unit.Kind == "" {
			return nil, fmt.Errorf("%s (document %d): missing kind", filename, docNum)
		}
		if unit.Count < 1 || unit.Count > maxReplicas {
			return nil, fmt.Errorf("%s (document %d): count must be between 1 and %d", filename, docNum, maxReplicas)
		}
		for _, code := range unit.SuccessCodes {
			if code < -1 || code > 255 {
				return nil, fmt.Errorf("%s (document %d): invalid success_codes entry %d", filename, docNum, code)
			}
		}
		units = append(units, *unit)
	}
}

// LoadDir reads sorted .yml entries before .yaml and reports directory errors.
func LoadDir(dir string) ([]Unit, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read unit directory %q: %w", dir, err)
	}
	var units []Unit
	for _, ext := range []string{".yml", ".yaml"} {
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ext) {
				continue
			}
			found, err := LoadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				return nil, err
			}
			units = append(units, found...)
		}
	}
	return units, nil
}

const (
	unitDirNone = "none"
)

func ParseUnitDirPattern(pattern string) (dirs []string) {
outerLoop:
	for _, dir := range strings.Split(pattern, ":") {
		dir = strings.TrimSpace(dir)

		if dir == "" {
			continue
		}

		if dir == unitDirNone {
			continue
		}

		for _, existed := range dirs {
			if existed == dir {
				continue outerLoop
			}
		}

		dirs = append(dirs, dir)
	}

	return
}
