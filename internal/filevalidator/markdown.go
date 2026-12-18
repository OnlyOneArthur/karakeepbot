package filevalidator

import (
	"bytes"
	"errors"
	"io"
	"os"
	"unicode/utf8"
)

// MarkdownValidator checks if a file is a non-empty UTF-8 text file that can be
// stored as a Karakeep text bookmark.
func MarkdownValidator(file *os.File) (string, error) {
	// Ensure we read the file from the beginning.
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	data, err := io.ReadAll(file)
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", errors.New("empty markdown file")
	}
	if !utf8.Valid(data) {
		return "", errors.New("markdown file is not valid UTF-8")
	}
	if bytes.IndexByte(data, 0) != -1 {
		return "", errors.New("markdown file contains binary data")
	}

	return "text/markdown", nil
}
