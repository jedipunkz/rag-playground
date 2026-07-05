package rag

import (
	"strings"
	"testing"
)

func TestBuildAnswerPrompt(t *testing.T) {
	prompt := BuildAnswerPrompt("5xx increased", []SearchResult{
		{
			SourcePath: "incidents/001.md",
			Title:      "Payment outage",
			Heading:    "Mitigation",
			Score:      0.9,
			Content:    "rollback payment-api",
		},
	})

	for _, want := range []string{"読み取り専用", "5xx increased", "incidents/001.md", "rollback payment-api"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt does not contain %q:\n%s", want, prompt)
		}
	}
}
