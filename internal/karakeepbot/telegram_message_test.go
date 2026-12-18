package karakeepbot

import (
	"slices"
	"testing"

	"github.com/go-telegram/bot/models"
)

func TestHashtags(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		caption  string
		expected []string
	}{
		{
			name:     "no hashtags",
			text:     "just some text",
			expected: nil,
		},
		{
			name:     "hashtags in text",
			text:     "check this out #golang #programming",
			expected: []string{"golang", "programming"},
		},
		{
			name:     "hashtags in photo caption",
			caption:  "sunset at the beach #travel #photography",
			expected: []string{"travel", "photography"},
		},
		{
			name:     "duplicate hashtags are deduplicated",
			text:     "#golang stuff #golang",
			caption:  "#golang",
			expected: []string{"golang"},
		},
		{
			name:     "unicode hashtags",
			caption:  "#путешествия and #日本語",
			expected: []string{"путешествия", "日本語"},
		},
		{
			name:     "hashtag with underscore and digits",
			text:     "#web_dev #tag123",
			expected: []string{"web_dev", "tag123"},
		},
		{
			name:     "hash without tag name is ignored",
			text:     "# not a tag, nor is #",
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := TelegramMessage{Text: tt.text, Caption: tt.caption}
			got := msg.Hashtags()
			if !slices.Equal(got, tt.expected) {
				t.Errorf("Hashtags() = %v, expected %v", got, tt.expected)
			}
		})
	}
}

func TestDocumentDetection(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		mimeType string
		isPDF    bool
		isMD     bool
	}{
		{name: "PDF by MIME", filename: "file.bin", mimeType: "application/pdf", isPDF: true},
		{name: "PDF by extension", filename: "paper.PDF", mimeType: "application/octet-stream", isPDF: true},
		{name: "Markdown by extension and generic MIME", filename: "notes.md", mimeType: "application/octet-stream", isMD: true},
		{name: "Markdown by .markdown extension", filename: "notes.MARKDOWN", mimeType: "text/plain", isMD: true},
		{name: "Markdown by MIME", filename: "notes.txt", mimeType: "text/markdown", isMD: true},
		{name: "Markdown x-mime", filename: "notes", mimeType: "text/x-markdown", isMD: true},
		{name: "PDF MIME wins over markdown extension", filename: "notes.md", mimeType: "application/pdf", isPDF: true},
		{name: "Unsupported DOCX", filename: "doc.docx", mimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
		{name: "Plain text not treated as markdown", filename: "notes.txt", mimeType: "text/plain"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := TelegramMessage{Document: &models.Document{FileName: tt.filename, MimeType: tt.mimeType}}
			if got := msg.isPDFDocument(); got != tt.isPDF {
				t.Errorf("isPDFDocument() = %v, want %v", got, tt.isPDF)
			}
			if got := msg.isMarkdownDocument(); got != tt.isMD {
				t.Errorf("isMarkdownDocument() = %v, want %v", got, tt.isMD)
			}
		})
	}

	t.Run("no document", func(t *testing.T) {
		msg := TelegramMessage{}
		if msg.isPDFDocument() || msg.isMarkdownDocument() {
			t.Errorf("expected no document classification for message without Document")
		}
	})
}
