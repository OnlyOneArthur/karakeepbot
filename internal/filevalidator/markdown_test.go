package filevalidator

import (
	"os"
	"testing"
)

func TestMarkdownValidator(t *testing.T) {
	tests := []struct {
		name                string
		fileContent         []byte
		expectError         bool
		expectedContentType string
	}{
		{
			name:                "Valid markdown file",
			fileContent:         []byte("# Title\n\nSome **markdown** content.\n"),
			expectError:         false,
			expectedContentType: "text/markdown",
		},
		{
			name:                "Valid UTF-8 markdown",
			fileContent:         []byte("# Judul\n\nKonten dengan émojis 🚀\n"),
			expectError:         false,
			expectedContentType: "text/markdown",
		},
		{
			name:                "Empty file",
			fileContent:         []byte{},
			expectError:         true,
			expectedContentType: "",
		},
		{
			name:                "Binary file with NUL byte",
			fileContent:         []byte("hello\x00world"),
			expectError:         true,
			expectedContentType: "",
		},
		{
			name:                "Invalid UTF-8",
			fileContent:         []byte{0xff, 0xfe, 0xfd},
			expectError:         true,
			expectedContentType: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpFile, err := os.CreateTemp("", "test-markdown-*.tmp")
			if err != nil {
				t.Fatalf("Failed to create temp file: %v", err)
			}
			defer func() {
				_ = os.Remove(tmpFile.Name())
			}()

			if _, err := tmpFile.Write(tt.fileContent); err != nil {
				t.Fatalf("Failed to write to temp file: %v", err)
			}
			if err := tmpFile.Close(); err != nil {
				t.Fatalf("Failed to close temp file: %v", err)
			}

			fileToValidate, err := os.Open(tmpFile.Name())
			if err != nil {
				t.Fatalf("Failed to open temp file for validation: %v", err)
			}
			defer func() {
				_ = fileToValidate.Close()
			}()

			contentType, err := MarkdownValidator(fileToValidate)

			if tt.expectError {
				if err == nil {
					t.Errorf("Expected an error, but got nil")
				}
			} else if err != nil {
				t.Errorf("Expected no error, but got: %v", err)
			}

			if contentType != tt.expectedContentType {
				t.Errorf("Expected content type '%s', but got '%s'", tt.expectedContentType, contentType)
			}
		})
	}
}
