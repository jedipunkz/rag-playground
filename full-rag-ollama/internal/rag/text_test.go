package rag

import "testing"

func TestVectorLiteral(t *testing.T) {
	got := VectorLiteral([]float32{1, -0.5, 0})
	want := "[1.000000,-0.500000,0.000000]"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestEmbeddingText(t *testing.T) {
	got := EmbeddingText("Incident", "Mitigation", "rollback service-a")
	want := "Title: Incident\nHeading: Mitigation\nrollback service-a"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
