package asar

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractIcon(t *testing.T) {
	icon := []byte("\x89PNG\r\n\x1a\nFAKEPNG")
	headerJSON := []byte(fmt.Sprintf(`{"files":{"icon.png":{"offset":"0","size":%d}}}`, len(icon)))
	v4 := uint32(len(headerJSON))
	v3 := v4 + 4
	v2 := v3 + 4
	v1 := uint32(4)

	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, [4]uint32{v1, v2, v3, v4})
	buf.Write(headerJSON)
	buf.Write(icon)

	tmp := t.TempDir()
	asarPath := filepath.Join(tmp, "app.asar")
	outPath := filepath.Join(tmp, "out", "icon.png")
	if err := os.WriteFile(asarPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ExtractIcon(asarPath, outPath); err != nil {
		t.Fatalf("ExtractIcon failed: %v", err)
	}
	got, err := os.ReadFile(outPath)
	if err != nil || !bytes.Equal(got, icon) {
		t.Fatalf("got %q (err=%v), want %q", got, err, icon)
	}
}
