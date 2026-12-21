// Package asar extracts icon.png from Electron app.asar archives.
package asar

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
)

type headerDoc struct {
	Files map[string]fileEntry `json:"files"`
}

type fileEntry struct {
	Offset json.RawMessage `json:"offset"`
	Size   int64           `json:"size"`
}

// ExtractIcon reads icon.png from asarFile and writes it to outputFile.
func ExtractIcon(asarFile, outputFile string) error {
	f, err := os.Open(asarFile)
	if err != nil {
		return fmt.Errorf("open asar %s: %w", asarFile, err)
	}
	defer func() { _ = f.Close() }()

	var hdr [4]uint32
	if err := binary.Read(f, binary.LittleEndian, &hdr); err != nil {
		return fmt.Errorf("read asar header: %w", err)
	}
	v2, v4 := hdr[1], hdr[3]
	if v4 == 0 || v4 > 64*1024*1024 {
		return fmt.Errorf("invalid asar header json size %d", v4)
	}

	jsonBuf := make([]byte, v4)
	if _, err := io.ReadFull(f, jsonBuf); err != nil {
		return fmt.Errorf("read asar header json: %w", err)
	}

	var doc headerDoc
	if err := json.Unmarshal(jsonBuf, &doc); err != nil {
		return fmt.Errorf("parse asar header json: %w", err)
	}
	entry, ok := doc.Files["icon.png"]
	if !ok || len(entry.Offset) == 0 || entry.Size <= 0 {
		return fmt.Errorf("icon.png not found in %s", asarFile)
	}
	offset, err := parseOffset(entry.Offset)
	if err != nil {
		return fmt.Errorf("parse icon.png offset: %w", err)
	}

	if _, err := f.Seek(8+int64(v2)+offset, io.SeekStart); err != nil {
		return fmt.Errorf("seek icon.png: %w", err)
	}
	data := make([]byte, entry.Size)
	if _, err := io.ReadFull(f, data); err != nil {
		return fmt.Errorf("read icon.png: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(outputFile), 0o755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}
	if err := os.WriteFile(outputFile, data, 0o644); err != nil {
		return fmt.Errorf("write icon %s: %w", outputFile, err)
	}
	return nil
}

func parseOffset(raw json.RawMessage) (int64, error) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strconv.ParseInt(s, 10, 64)
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, err
	}
	return n, nil
}
