package ollama

import "testing"

// split feeds chunks through a thinkSplitter and returns all answer and reasoning text.
func split(chunks ...string) (answer, reasoning string) {
	var s thinkSplitter
	for _, c := range chunks {
		a, r := s.push(c)
		answer += a
		reasoning += r
	}
	a, r := s.flush()
	return answer + a, reasoning + r
}

func TestThinkSplitter(t *testing.T) {
	tests := []struct {
		name          string
		chunks        []string
		answer, think string
	}{
		{"no think block", []string{"Hello ", "world"}, "Hello world", ""},
		{"whole block in one chunk", []string{"<think>hmm</think>\n\nAnswer"}, "Answer", "hmm"},
		{"tags split across chunks", []string{"<th", "ink>let me ", "think</th", "ink>", "\n", "Answer"}, "Answer", "let me think"},
		{"leading whitespace before tag", []string{"\n  <think>x</think> A"}, "A", "x"},
		{"answer that starts like the tag", []string{"<t", "able>"}, "<table>", ""},
		{"later think tags stay in the answer", []string{"A <think>b</think>"}, "A <think>b</think>", ""},
		{"block never closed", []string{"<think>still thinking"}, "", "still thinking"},
		{"close tag lookalike inside block", []string{"<think>a </th", "b </think>c"}, "c", "a </thb "},
		{"only whitespace", []string{"  "}, "  ", ""},
		{"empty", nil, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			answer, think := split(tt.chunks...)
			if answer != tt.answer || think != tt.think {
				t.Errorf("got answer %q, think %q; want %q, %q", answer, think, tt.answer, tt.think)
			}
		})
	}
}
