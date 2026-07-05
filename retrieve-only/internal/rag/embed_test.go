package rag

import "testing"

func TestEmbedIsDeterministicAndNormalized(t *testing.T) {
	first := Embed("RAG search with pgvector")
	second := Embed("RAG search with pgvector")

	if len(first) != EmbeddingDimensions {
		t.Fatalf("got dimensions %d, want %d", len(first), EmbeddingDimensions)
	}
	if len(second) != EmbeddingDimensions {
		t.Fatalf("got dimensions %d, want %d", len(second), EmbeddingDimensions)
	}

	var sum float32
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("embedding is not deterministic at index %d", i)
		}
		sum += first[i] * first[i]
	}
	if sum < 0.99 || sum > 1.01 {
		t.Fatalf("embedding is not normalized: %f", sum)
	}
}

func TestVectorLiteral(t *testing.T) {
	got := VectorLiteral([]float32{1, -0.5, 0})
	want := "[1.000000,-0.500000,0.000000]"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
