// Package filecompressor provides best-effort PDF compression using
// Ghostscript before files are uploaded to Karakeep.
package filecompressor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

const defaultGhostscriptTimeout = 2 * time.Minute

// ErrCompressionFailed is returned when Ghostscript cannot compress a PDF.
var ErrCompressionFailed = errors.New("PDF compression failed")

// Compressor compresses PDF files in place using Ghostscript.
type Compressor struct {
	enabled bool
	binary  string
	timeout time.Duration
}

// New creates a new Compressor. When enabled is false, CompressPDF is a no-op.
func New(enabled bool) *Compressor {
	return &Compressor{
		enabled: enabled,
		binary:  "gs",
		timeout: defaultGhostscriptTimeout,
	}
}

// Enabled reports whether PDF compression is enabled.
func (c *Compressor) Enabled() bool {
	return c.enabled
}

// CompressPDF attempts to compress the PDF at filePath in place. The original
// file is only replaced when Ghostscript produces a smaller, non-empty PDF.
// It returns true if the file was replaced with a smaller version.
func (c *Compressor) CompressPDF(filePath string) (bool, error) {
	if !c.enabled {
		return false, nil
	}

	info, err := os.Stat(filePath)
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrCompressionFailed, err)
	}
	if info.Size() == 0 {
		return false, fmt.Errorf("%w: empty input file", ErrCompressionFailed)
	}

	tmpFile, err := os.CreateTemp(filepath.Dir(filePath), "karakeepbot-compress-*.pdf")
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrCompressionFailed, err)
	}
	outputPath := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(outputPath)
		return false, fmt.Errorf("%w: %v", ErrCompressionFailed, err)
	}
	defer func() {
		_ = os.Remove(outputPath)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	binary := c.binary
	if binary == "" {
		binary = "gs"
	}
	args := []string{
		"-q",
		"-dNOPAUSE",
		"-dBATCH",
		"-dSAFER",
		"-sDEVICE=pdfwrite",
		"-dCompatibilityLevel=1.4",
		"-dPDFSETTINGS=/ebook",
		"-dDetectDuplicateImages=true",
		"-dCompressFonts=true",
		"-sOutputFile=" + outputPath,
		filePath,
	}

	cmd := exec.CommandContext(ctx, binary, args...)
	if output, err := cmd.CombinedOutput(); err != nil {
		return false, fmt.Errorf("%w: %v: %s", ErrCompressionFailed, err, string(output))
	}

	outputInfo, err := os.Stat(outputPath)
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrCompressionFailed, err)
	}
	if outputInfo.Size() == 0 {
		return false, fmt.Errorf("%w: Ghostscript produced an empty file", ErrCompressionFailed)
	}
	if outputInfo.Size() >= info.Size() {
		return false, nil
	}

	if err := os.Rename(outputPath, filePath); err != nil {
		return false, fmt.Errorf("%w: %v", ErrCompressionFailed, err)
	}
	return true, nil
}
