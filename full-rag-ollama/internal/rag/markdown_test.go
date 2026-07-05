package rag

import "testing"

func TestBuildDocumentFromMarkdown(t *testing.T) {
	raw := []byte(`# Test Title

Intro text.

## Details

- pgvector stores embeddings.
- curl calls the search API.
`)

	doc := BuildDocument("docs/example.md", raw)
	if doc.Title != "Test Title" {
		t.Fatalf("got title %q", doc.Title)
	}
	if doc.SourcePath != "docs/example.md" {
		t.Fatalf("got source path %q", doc.SourcePath)
	}
	if doc.ContentHash == "" {
		t.Fatal("content hash is empty")
	}
	if len(doc.Chunks) != 2 {
		t.Fatalf("got chunks %d, want 2", len(doc.Chunks))
	}
	if doc.Chunks[1].Heading != "Details" {
		t.Fatalf("got heading %q", doc.Chunks[1].Heading)
	}
	if doc.Chunks[1].TokenCount == 0 {
		t.Fatal("token count is zero")
	}
	if len(doc.Chunks[1].Embedding) != 0 {
		t.Fatalf("embedding should be added by the loader, got dimensions %d", len(doc.Chunks[1].Embedding))
	}
}

func TestBuildDocumentUsesFileNameWhenTitleIsMissing(t *testing.T) {
	doc := BuildDocument("notes/my-note.md", []byte("body"))
	if doc.Title != "my note" {
		t.Fatalf("got title %q", doc.Title)
	}
}
