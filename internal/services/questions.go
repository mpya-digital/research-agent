package services

// Level says how much a question matters for answering the prompt.
type Level string

const (
	LevelCore       Level = "core"       // needed for a reasonable answer
	LevelDeeper     Level = "deeper"     // digs further into a core area: detail, disagreements, gaps
	LevelPeripheral Level = "peripheral" // related, appendix-level
)

// Valid reports whether l is one of the three levels.
func (l Level) Valid() bool {
	return l == LevelCore || l == LevelDeeper || l == LevelPeripheral
}

// Origin says where an approved question came from.
type Origin string

const (
	OriginGenerated Origin = "generated"
	OriginEdited    Origin = "edited"
	OriginAdded     Origin = "added"
)

func (o Origin) Valid() bool {
	return o == OriginGenerated || o == OriginEdited || o == OriginAdded
}

// EmbeddingStatus is where a question is in being embedded.
type EmbeddingStatus string

const (
	StatusQueued     EmbeddingStatus = "queued"
	StatusProcessing EmbeddingStatus = "processing"
	StatusDone       EmbeddingStatus = "done"
	StatusFailed     EmbeddingStatus = "failed"
)

// Finished reports whether nothing more will happen to the question.
func (s EmbeddingStatus) Finished() bool {
	return s == StatusDone || s == StatusFailed
}

// GeneratedQuestion is a question as the model writes it.
type GeneratedQuestion struct {
	Text      string `json:"text"`
	Rationale string `json:"rationale"`
	Aspect    string `json:"aspect"`
	Level     Level  `json:"level"`
}

// ApprovedQuestion is a question in the set the user approved.
type ApprovedQuestion struct {
	GeneratedQuestion
	Origin   Origin `json:"origin"`
	Position int    `json:"position"`
}

// QuestionStatus is the embedding status of one approved question.
type QuestionStatus struct {
	SetID      string          `json:"-"`
	QuestionID string          `json:"questionId"`
	Status     EmbeddingStatus `json:"status"`
	Error      string          `json:"error,omitempty"`
}
