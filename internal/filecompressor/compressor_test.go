package filecompressor

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeFakeGhostscript creates an executable shell script that mimics the
// subset of Ghostscript's CLI behavior that Compressor relies on.
func writeFakeGhostscript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gs")
	script := `#!/bin/sh
out=""
for arg in "$@"; do
  case "$arg" in
    -sOutputFile=*) out="${arg#-sOutputFile=}" ;;
  esac
done
for last; do :; done
in="$last"
` + body + "\n"
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatalf("failed to write fake gs: %v", err)
	}
	return path
}

func TestCompressPDF(t *testing.T) {
	original := []byte("%PDF-1.7\n" + string(make([]byte, 200)))
	compressed := []byte("%PDF-1.4 compressed\n")

	t.Run("replaces file when output is smaller", func(t *testing.T) {
		gs := writeFakeGhostscript(t, `printf '%s' "$FAKE_OUTPUT" > "$out"`)
		t.Setenv("FAKE_OUTPUT", string(compressed))

		dir := t.TempDir()
		input := filepath.Join(dir, "input.pdf")
		if err := os.WriteFile(input, original, 0600); err != nil {
			t.Fatal(err)
		}

		c := &Compressor{enabled: true, binary: gs, timeout: 5 * time.Second}
		changed, err := c.CompressPDF(input)
		if err != nil {
			t.Fatalf("CompressPDF() unexpected error: %v", err)
		}
		if !changed {
			t.Fatalf("CompressPDF() = false, want true")
		}
		got, err := os.ReadFile(input)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(compressed) {
			t.Errorf("output file = %q, want %q", got, compressed)
		}
	})

	t.Run("keeps original when output is not smaller", func(t *testing.T) {
		gs := writeFakeGhostscript(t, `cp "$in" "$out"`)

		dir := t.TempDir()
		input := filepath.Join(dir, "input.pdf")
		if err := os.WriteFile(input, original, 0600); err != nil {
			t.Fatal(err)
		}

		c := &Compressor{enabled: true, binary: gs, timeout: 5 * time.Second}
		changed, err := c.CompressPDF(input)
		if err != nil {
			t.Fatalf("CompressPDF() unexpected error: %v", err)
		}
		if changed {
			t.Fatalf("CompressPDF() = true, want false")
		}
		got, err := os.ReadFile(input)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(original) {
			t.Errorf("original file was modified")
		}
	})

	t.Run("returns error and keeps original when Ghostscript fails", func(t *testing.T) {
		gs := writeFakeGhostscript(t, `exit 1`)

		dir := t.TempDir()
		input := filepath.Join(dir, "input.pdf")
		if err := os.WriteFile(input, original, 0600); err != nil {
			t.Fatal(err)
		}

		c := &Compressor{enabled: true, binary: gs, timeout: 5 * time.Second}
		changed, err := c.CompressPDF(input)
		if !errors.Is(err, ErrCompressionFailed) {
			t.Fatalf("CompressPDF() error = %v, want ErrCompressionFailed", err)
		}
		if changed {
			t.Fatalf("CompressPDF() = true, want false")
		}
		got, err := os.ReadFile(input)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(original) {
			t.Errorf("original file was modified")
		}
	})

	t.Run("is a no-op when disabled", func(t *testing.T) {
		dir := t.TempDir()
		input := filepath.Join(dir, "input.pdf")
		if err := os.WriteFile(input, original, 0600); err != nil {
			t.Fatal(err)
		}

		c := &Compressor{enabled: false, binary: "/nonexistent/gs", timeout: time.Second}
		changed, err := c.CompressPDF(input)
		if err != nil || changed {
			t.Fatalf("CompressPDF() = (%v, %v), want (false, nil)", changed, err)
		}
	})

	t.Run("returns error when Ghostscript binary is missing", func(t *testing.T) {
		dir := t.TempDir()
		input := filepath.Join(dir, "input.pdf")
		if err := os.WriteFile(input, original, 0600); err != nil {
			t.Fatal(err)
		}

		c := &Compressor{enabled: true, binary: filepath.Join(dir, "missing-gs"), timeout: time.Second}
		_, err := c.CompressPDF(input)
		if !errors.Is(err, ErrCompressionFailed) {
			t.Fatalf("CompressPDF() error = %v, want ErrCompressionFailed", err)
		}
	})
}
