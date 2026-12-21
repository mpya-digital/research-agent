package postgres

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mpya-digital/research-agent/internal/services"
)

// ErrQuestionNotFound is returned when a question ID does not exist in Postgres.
var ErrQuestionNotFound = errors.New("question not found")

// maxParagraphsPerDoc caps how many paragraphs a single long paper can contribute
// so one lengthy article cannot crowd out other relevant sources.
const maxParagraphsPerDoc = 3

// ResearcherStore implements QuestionReader and EvidenceRetriever against Postgres.
type ResearcherStore struct {
	pool *pgxpool.Pool
}

var (
	_ services.QuestionReader    = (*ResearcherStore)(nil)
	_ services.EvidenceRetriever = (*ResearcherStore)(nil)
)

func NewResearcherStore(pool *pgxpool.Pool) *ResearcherStore {
	return &ResearcherStore{pool: pool}
}

func (s *ResearcherStore) GetQuestion(ctx context.Context, questionID string) (*services.ResearchQuestion, error) {
	var q services.ResearchQuestion
	err := s.pool.QueryRow(ctx, `
		select id::text, set_id::text, text
		from questions
		where id::text = $1`,
		questionID,
	).Scan(&q.ID, &q.SetID, &q.Text)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", ErrQuestionNotFound, questionID)
	}
	if err != nil {
		return nil, err
	}
	return &q, nil
}

type matchedDocument struct {
	source     string
	externalID string
	title      string
	summary    string
	content    string
	url        string
	rank       float64
}

// RetrieveEvidence ranks stored documents against q.Text with weighted Postgres
// full-text search (title > summary > content) and extracts the best matching
// paragraphs (or summary when full text is absent) up to limit passages.
func (s *ResearcherStore) RetrieveEvidence(ctx context.Context, q services.ResearchQuestion, limit int) ([]services.EvidencePassage, error) {
	webQuery := buildOrWebQuery(q.Text)
	if limit <= 0 || webQuery == "" {
		return nil, nil
	}

	rows, err := s.pool.Query(ctx, `
		with tsq as (
			select websearch_to_tsquery('english', $1) as query
		)
		select d.source,
		       d.external_id,
		       d.title,
		       d.summary,
		       d.content,
		       d.url,
		       ts_rank_cd(
		           setweight(to_tsvector('english', d.title), 'A') ||
		           setweight(to_tsvector('english', d.summary), 'B') ||
		           setweight(to_tsvector('english', d.content), 'C'),
		           tsq.query
		       )::float8 as score
		from documents d, tsq
		where numnode(tsq.query) > 0
		  and (
		      setweight(to_tsvector('english', d.title), 'A') ||
		      setweight(to_tsvector('english', d.summary), 'B') ||
		      setweight(to_tsvector('english', d.content), 'C')
		  ) @@ tsq.query
		order by score desc, d.source asc, d.external_id asc
		limit $2`,
		webQuery, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var docs []matchedDocument
	for rows.Next() {
		var d matchedDocument
		if err := rows.Scan(&d.source, &d.externalID, &d.title, &d.summary, &d.content, &d.url, &d.rank); err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	terms := tokenizeTerms(q.Text)
	var passages []services.EvidencePassage
	for _, d := range docs {
		for _, p := range extractPassages(d, terms, maxParagraphsPerDoc) {
			passages = append(passages, p)
			if len(passages) >= limit {
				return passages, nil
			}
		}
	}
	return passages, nil
}

// buildOrWebQuery joins whitespace-separated tokens with " OR " for
// websearch_to_tsquery so comparison questions match papers covering any aspect
// of the question while ranking multi-term matches highest.
func buildOrWebQuery(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	var tokens []string
	for _, f := range fields {
		// Strip double quotes so unbalanced user quotes don't group unrelated OR tokens into a phrase.
		clean := strings.TrimSpace(strings.ReplaceAll(f, `"`, ""))
		if clean == "" || strings.EqualFold(clean, "or") || clean == "-" {
			continue
		}
		tokens = append(tokens, clean)
	}
	return strings.Join(tokens, " OR ")
}

// extractPassages splits multi-paragraph content into ranked paragraph passages,
// falling back to summary when full-text content is empty.
func extractPassages(d matchedDocument, queryTerms []string, maxPassages int) []services.EvidencePassage {
	body := strings.TrimSpace(d.content)
	if body == "" {
		body = strings.TrimSpace(d.summary)
	}
	if body == "" {
		body = d.title
	}

	rawParagraphs := strings.Split(body, "\n\n")
	var paragraphs []string
	for _, p := range rawParagraphs {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			paragraphs = append(paragraphs, trimmed)
		}
	}
	if len(paragraphs) <= 1 {
		return []services.EvidencePassage{{
			Source:     d.source,
			ExternalID: d.externalID,
			Title:      d.title,
			URL:        d.url,
			Content:    body,
			Score:      d.rank,
		}}
	}

	type scored struct {
		idx     int
		hits    int
		content string
	}
	candidates := make([]scored, len(paragraphs))
	for i, p := range paragraphs {
		candidates[i] = scored{idx: i, hits: countTermHits(p, queryTerms), content: p}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].hits > candidates[j].hits
	})

	n := min(maxPassages, len(candidates))
	top := candidates[:n]
	// Restore original reading order among the selected paragraphs.
	sort.Slice(top, func(i, j int) bool {
		return top[i].idx < top[j].idx
	})

	out := make([]services.EvidencePassage, len(top))
	for i, c := range top {
		out[i] = services.EvidencePassage{
			Source:     d.source,
			ExternalID: d.externalID,
			Title:      d.title,
			URL:        d.url,
			Content:    c.content,
			Score:      d.rank,
		}
	}
	return out
}

func tokenizeTerms(text string) []string {
	seen := make(map[string]struct{})
	var terms []string
	for _, tok := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len(tok) < 3 {
			continue
		}
		if _, ok := seen[tok]; !ok {
			seen[tok] = struct{}{}
			terms = append(terms, tok)
		}
	}
	return terms
}

func countTermHits(paragraph string, queryTerms []string) int {
	lower := strings.ToLower(paragraph)
	hits := 0
	for _, term := range queryTerms {
		if strings.Contains(lower, term) {
			hits++
		}
	}
	return hits
}
