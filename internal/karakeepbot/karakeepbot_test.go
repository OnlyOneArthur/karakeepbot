package karakeepbot

import (
	"strings"
	"testing"
)

func TestTextLength(t *testing.T) {
	tests := []struct {
		name string
		text string
		want int
	}{
		{name: "empty", text: "", want: 0},
		{name: "ascii", text: "hello", want: 5},
		{name: "bmp unicode", text: "café", want: 4},
		{name: "cjk", text: "日本語", want: 3},
		{name: "non-bmp emoji counts as two UTF-16 units", text: "🚀", want: 2},
		{name: "mixed", text: "a🚀é", want: 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := textLength(tt.text); got != tt.want {
				t.Errorf("textLength(%q) = %d, want %d", tt.text, got, tt.want)
			}
		})
	}
}

func TestDocumentSavedText(t *testing.T) {
	got := documentSavedText("notes.md", "#go #karakeep")
	if !strings.Contains(got, "notes.md") || !strings.Contains(got, "#go #karakeep") {
		t.Errorf("documentSavedText() = %q, want filename and hashtags", got)
	}

	got = documentSavedText("", "")
	if got == "" {
		t.Errorf("documentSavedText() returned empty string")
	}
}

func TestBuildMarkdownNote(t *testing.T) {
	got := buildMarkdownNote("notes.md", "my caption", "📎 From Telegram")
	for _, want := range []string{"notes.md", "my caption", "📎 From Telegram"} {
		if !strings.Contains(got, want) {
			t.Errorf("buildMarkdownNote() = %q, want it to contain %q", got, want)
		}
	}

	if got := buildMarkdownNote("", "", ""); got != "" {
		t.Errorf("buildMarkdownNote() = %q, want empty", got)
	}
}
