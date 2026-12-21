package postgres

import (
	"testing"
)

func TestBuildOrWebQuery(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "   ", ""},
		{"single word", "batteries", "batteries"},
		{"natural question", `Compare "solid-state" or sodium-ion density?`, "Compare OR solid-state OR sodium-ion OR density?"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildOrWebQuery(tt.in); got != tt.want {
				t.Errorf("buildOrWebQuery(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestExtractPassages(t *testing.T) {
	t.Run("falls back to summary when content is empty", func(t *testing.T) {
		doc := matchedDocument{
			source: "core", externalID: "1", title: "Solid-State Review",
			summary: "Abstract covering lithium anodes.", url: "https://example.com/1", rank: 0.8,
		}
		got := extractPassages(doc, tokenizeTerms("lithium anodes"), 3)
		if len(got) != 1 || got[0].Content != "Abstract covering lithium anodes." || got[0].Score != 0.8 {
			t.Fatalf("got = %+v", got)
		}
	})

	t.Run("picks highest-scoring paragraphs in reading order", func(t *testing.T) {
		doc := matchedDocument{
			source: "core", externalID: "2", title: "Battery Handbook", url: "https://example.com/2", rank: 0.9,
			content: "Introduction and acknowledgements.\n\n" +
				"Solid-state electrolytes achieve high energy density above 400 Wh/kg.\n\n" +
				"Funding disclosures and author contributions.\n\n" +
				"Manufacturing scalability of solid-state cells remains constrained by cost.",
		}
		got := extractPassages(doc, tokenizeTerms("solid-state energy density scalability cost"), 2)
		if len(got) != 2 {
			t.Fatalf("len(got) = %d, want 2", len(got))
		}
		if got[0].Content != "Solid-state electrolytes achieve high energy density above 400 Wh/kg." {
			t.Errorf("got[0] = %q", got[0].Content)
		}
		if got[1].Content != "Manufacturing scalability of solid-state cells remains constrained by cost." {
			t.Errorf("got[1] = %q", got[1].Content)
		}
	})
}
