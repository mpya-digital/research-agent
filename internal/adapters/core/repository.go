// Package core is an adapter for the CORE (core.ac.uk) v3 API of open access research papers.
package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/mpya-digital/research-agent/internal/services"
)

const DefaultBaseURL = "https://api.core.ac.uk/v3"

type Repository interface {
	Search(ctx context.Context, query string, limit, offset int) (*services.SearchResult, error)
}

type searchResponse struct {
	TotalHits int    `json:"totalHits"`
	Results   []work `json:"results"`
}

type work struct {
	ID            int64    `json:"id"`
	Title         string   `json:"title"`
	Abstract      string   `json:"abstract"`
	Authors       []author `json:"authors"`
	DOI           string   `json:"doi"`
	ArxivID       string   `json:"arxivId"`
	DocumentType  string   `json:"documentType"`
	Publisher     string   `json:"publisher"`
	YearPublished int      `json:"yearPublished"`
	PublishedDate string   `json:"publishedDate"`
	CitationCount int      `json:"citationCount"`
	DownloadURL   string   `json:"downloadUrl"`
	FullText      string   `json:"fullText"`
}

type author struct {
	Name string `json:"name"`
}

type repository struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

func NewRepository(baseURL, apiKey string, client *http.Client) Repository {
	return &repository{baseURL: baseURL, apiKey: apiKey, client: client}
}

func (r *repository) Search(ctx context.Context, query string, limit, offset int) (*services.SearchResult, error) {
	params := url.Values{"q": {query}, "limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	// Trailing slash matters: without it CORE answers with a 301 redirect.
	var res searchResponse
	if err := r.get(ctx, "/search/works/?"+params.Encode(), &res); err != nil {
		return nil, err
	}

	docs := make([]services.Document, len(res.Results))
	for i, w := range res.Results {
		docs[i] = w.toDocument()
	}
	return &services.SearchResult{Documents: docs, TotalHits: res.TotalHits}, nil
}

func (w work) toDocument() services.Document {
	authors := make([]string, len(w.Authors))
	for i, a := range w.Authors {
		authors[i] = a.Name
	}

	metadata := map[string]any{"citationCount": w.CitationCount}
	for k, v := range map[string]string{
		"doi": w.DOI, "arxivId": w.ArxivID, "documentType": w.DocumentType, "publisher": w.Publisher,
	} {
		if v != "" {
			metadata[k] = v
		}
	}

	return services.Document{
		Source:      "core",
		ExternalID:  strconv.FormatInt(w.ID, 10),
		Title:       w.Title,
		Summary:     w.Abstract,
		Content:     w.FullText,
		URL:         w.DownloadURL,
		Authors:     authors,
		PublishedAt: w.publishedAt(),
		Metadata:    metadata,
	}
}

// publishedAt falls back to January 1st of yearPublished when CORE has no full date.
func (w work) publishedAt() *time.Time {
	if t, err := time.Parse(time.RFC3339, w.PublishedDate); err == nil {
		return &t
	}
	if w.YearPublished > 0 {
		t := time.Date(w.YearPublished, time.January, 1, 0, 0, 0, 0, time.UTC)
		return &t
	}
	return nil
}

func (r *repository) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.apiKey)

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("core: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("core: unexpected status %d: %s", resp.StatusCode, body)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("core: decode response: %w", err)
	}
	return nil
}
