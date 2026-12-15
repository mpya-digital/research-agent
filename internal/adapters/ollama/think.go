package ollama

import "strings"

const (
	thinkOpen  = "<think>"
	thinkClose = "</think>"
)

// thinkSplitter moves a leading <think>…</think> block out of a streamed answer.
// Some models and servers put their reasoning in the answer this way instead
// of in a separate field. Tags may be split across chunks.
type thinkSplitter struct {
	state  int
	buffer string
}

const (
	startOfAnswer = iota // haven't yet seen whether the answer starts with <think>
	inThink              // inside the block; text is reasoning
	afterThink           // block closed; dropping whitespace before the answer
	inAnswer             // everything from here is answer
)

// push takes the next piece of the answer text and returns what is answer and what is reasoning.
func (s *thinkSplitter) push(text string) (answer, reasoning string) {
	s.buffer += text
	var a, r strings.Builder
	for {
		switch s.state {
		case startOfAnswer:
			trimmed := strings.TrimLeft(s.buffer, " \t\r\n")
			switch {
			case strings.HasPrefix(trimmed, thinkOpen):
				s.buffer = trimmed[len(thinkOpen):]
				s.state = inThink
				continue
			case strings.HasPrefix(thinkOpen, trimmed):
				return a.String(), r.String() // could still become <think>; wait for more
			default:
				s.state = inAnswer
				continue
			}
		case inThink:
			if i := strings.Index(s.buffer, thinkClose); i >= 0 {
				r.WriteString(s.buffer[:i])
				s.buffer = s.buffer[i+len(thinkClose):]
				s.state = afterThink
				continue
			}
			// Keep a tail that could be the start of </think>.
			keep := partialSuffix(s.buffer, thinkClose)
			r.WriteString(s.buffer[:len(s.buffer)-keep])
			s.buffer = s.buffer[len(s.buffer)-keep:]
			return a.String(), r.String()
		case afterThink:
			s.buffer = strings.TrimLeft(s.buffer, " \t\r\n")
			if s.buffer == "" {
				return a.String(), r.String()
			}
			s.state = inAnswer
			continue
		default: // inAnswer
			a.WriteString(s.buffer)
			s.buffer = ""
			return a.String(), r.String()
		}
	}
}

// flush returns whatever is still held back when the stream ends.
func (s *thinkSplitter) flush() (answer, reasoning string) {
	rest := s.buffer
	s.buffer = ""
	switch s.state {
	case inThink: // the block was never closed: all of it was reasoning
		return "", rest
	case afterThink:
		return "", ""
	default:
		return rest, ""
	}
}

// partialSuffix is the length of the longest end of s that is a start of tag.
func partialSuffix(s, tag string) int {
	for n := min(len(s), len(tag)-1); n > 0; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}
	return 0
}
