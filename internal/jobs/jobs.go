// Package jobs holds the River job arguments that are passed between nodes.
package jobs

// EmbedQuestionArgs asks for one approved question to be embedded (RA-58, RA-60).
type EmbedQuestionArgs struct {
	QuestionID string `json:"questionId"`
}

func (EmbedQuestionArgs) Kind() string { return "embed_question" }
