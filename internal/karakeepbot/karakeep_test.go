package karakeepbot

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Madh93/go-karakeep"
)

func TestKarakeepCreateAssetUsesContentLength(t *testing.T) {
	pdfContent := []byte("%PDF-1.7\nfake pdf body\n")
	dir := t.TempDir()
	filePath := filepath.Join(dir, "paper.pdf")
	if err := os.WriteFile(filePath, pdfContent, 0600); err != nil {
		t.Fatal(err)
	}

	var (
		gotMethod      string
		gotContentLen  int64
		gotContentType string
		gotFileName    string
		gotFileType    string
		gotFileBody    []byte
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotContentLen = r.ContentLength
		gotContentType = r.Header.Get("Content-Type")

		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("ParseMultipartForm() error: %v", err)
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile() error: %v", err)
			http.Error(w, "missing file", http.StatusBadRequest)
			return
		}
		defer file.Close()
		gotFileName = header.Filename
		gotFileType = header.Header.Get("Content-Type")
		gotFileBody, _ = io.ReadAll(file)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"assetId":"asset-123","contentType":"application/pdf","fileName":"paper.pdf","size":21}`))
	}))
	defer server.Close()

	client, err := karakeep.NewClientWithResponses(server.URL)
	if err != nil {
		t.Fatalf("NewClientWithResponses() error: %v", err)
	}
	k := Karakeep{ClientWithResponses: client}

	asset, err := k.CreateAsset(context.Background(), filePath, "application/pdf")
	if err != nil {
		t.Fatalf("CreateAsset() error: %v", err)
	}

	if asset.AssetId != "asset-123" {
		t.Errorf("asset.AssetId = %q, want %q", asset.AssetId, "asset-123")
	}
	if gotMethod != http.MethodPost {
		t.Errorf("request method = %q, want POST", gotMethod)
	}
	if gotContentLen <= 0 {
		t.Errorf("Content-Length = %d, want > 0 (multipart body must be buffered, not chunked)", gotContentLen)
	}
	if gotFileName != "paper.pdf" {
		t.Errorf("filename = %q, want %q", gotFileName, "paper.pdf")
	}
	if gotFileType != "application/pdf" {
		t.Errorf("part content-type = %q, want %q", gotFileType, "application/pdf")
	}
	if string(gotFileBody) != string(pdfContent) {
		t.Errorf("uploaded body = %q, want %q", gotFileBody, pdfContent)
	}
	if gotContentType == "" {
		t.Errorf("request Content-Type header is empty")
	}
}
