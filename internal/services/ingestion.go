// Package services holds the application's business logic.
package services

import (
	"context"
	"fmt"
	"time"
)

// pageSize is the most documents asked of a source at once; CORE rejects 1000 but takes 100.
const pageSize = 100

// Document is anything a source returns: a paper, an article, a web page.
// Fields every source can fill are typed; the rest go in Metadata.
type Document struct {
	Source      string // e.g. "core"
	ExternalID  string // id in that source
	Title       string
	Summary     string // abstract, description or lead
	Content     string // full text
	URL         string
	Authors     []string
	PublishedAt *time.Time     // nil when unknown
	Metadata    map[string]any // source-specific, e.g. CORE's doi and documentType
}

type SearchResult struct {
	Documents []Document
	TotalHits int // across all pages; Ingest stops once it has stored this many
}

type Source interface {
	Search(ctx context.Context, query string, limit, offset int) (*SearchResult, error)
}

type DocumentStore interface {
	StoreDocuments(ctx context.Context, docs []Document) error
}

type IngestionService struct {
	store DocumentStore
}

func NewIngestionService(store DocumentStore) *IngestionService {
	return &IngestionService{store: store}
}

// Ingest searches src page by page and stores each page before fetching the next,
// so only one page is held in memory. It returns how many documents it stored.
func (s *IngestionService) Ingest(ctx context.Context, src Source, query string, maxResults int) (int, error) {
	stored := 0
	for stored < maxResults {
		res, err := src.Search(ctx, query, min(pageSize, maxResults-stored), stored)
		if err != nil {
			return stored, fmt.Errorf("search at offset %d: %w", stored, err)
		}
		if len(res.Documents) == 0 {
			break
		}
		if err := s.store.StoreDocuments(ctx, res.Documents); err != nil {
			return stored, fmt.Errorf("store at offset %d: %w", stored, err)
		}
		stored += len(res.Documents)
		if stored >= res.TotalHits {
			break
		}
	}
	return stored, nil
}
