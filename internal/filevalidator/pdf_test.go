package filevalidator

import (
	"os"
	"testing"
)

func TestPDFValidator(t *testing.T) {
	tests := []struct {
		name                string
		fileContent         []byte
		expectError         bool
		expectedContentType string
	}{
		{
			name:                "Valid PDF file",
			fileContent:         []byte("%PDF-1.7\n1 0 obj\n"),
			expectError:         false,
			expectedContentType: "application/pdf",
		},
		{
			name:                "Invalid file (text)",
			fileContent:         []byte("this is not a pdf"),
			expectError:         true,
			expectedContentType: "",
		},
		{
			name:                "Empty file",
			fileContent:         []byte{},
			expectError:         true,
			expectedContentType: "",
		},
		{
			name:                "Truncated header",
			fileContent:         []byte("%PDF"),
			expectError:         true,
			expectedContentType: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpFile, err := os.CreateTemp("", "test-pdf-*.tmp")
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

			contentType, err := PDFValidator(fileToValidate)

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
