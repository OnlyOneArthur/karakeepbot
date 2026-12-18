package filevalidator

import (
	"bytes"
	"errors"
	"io"
	"os"
)

// PDFValidator checks if a file is a valid PDF by verifying its magic header.
func PDFValidator(file *os.File) (string, error) {
	// Ensure we read the file from the beginning.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	header := make([]byte, 5)
	n, err := io.ReadFull(file, header)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return "", err
	}
	if n < len(header) || !bytes.Equal(header, []byte("%PDF-")) {
		return "", errors.New("unsupported PDF format")
	}

	return "application/pdf", nil
}
