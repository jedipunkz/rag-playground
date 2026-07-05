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
	if len(doc.Chunks[1].Embedding) != EmbeddingDimensions {
		t.Fatalf("got dimensions %d, want %d", len(doc.Chunks[1].Embedding), EmbeddingDimensions)
	}
}

func TestBuildDocumentUsesFileNameWhenTitleIsMissing(t *testing.T) {
	doc := BuildDocument("notes/my-note.md", []byte("body"))
	if doc.Title != "my note" {
		t.Fatalf("got title %q", doc.Title)
	}
}
