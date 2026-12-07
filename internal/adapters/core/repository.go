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
)

const DefaultBaseURL = "https://api.core.ac.uk/v3"

type Repository interface {
	SearchWorks(ctx context.Context, query string, limit, offset int) (*SearchResult, error)
}

type SearchResult struct {
	TotalHits int    `json:"totalHits"`
	Limit     int    `json:"limit"`
	Offset    int    `json:"offset"`
	Results   []Work `json:"results"`
}

type Work struct {
	ID            int64    `json:"id"`
	Title         string   `json:"title"`
	Abstract      string   `json:"abstract"`
	Authors       []Author `json:"authors"`
	DOI           string   `json:"doi"`
	ArxivID       string   `json:"arxivId"`
	DocumentType  string   `json:"documentType"`
	Publisher     string   `json:"publisher"`
	YearPublished int      `json:"yearPublished"`
	PublishedDate string   `json:"publishedDate"`
	CitationCount int      `json:"citationCount"`
	DownloadURL   string   `json:"downloadUrl"`
	FullText      string   `json:"fullText"`
	Links         []Link   `json:"links"`
}

type Author struct {
	Name string `json:"name"`
}

type Link struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type repository struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

func NewRepository(baseURL, apiKey string, client *http.Client) Repository {
	return &repository{baseURL: baseURL, apiKey: apiKey, client: client}
}

func (r *repository) SearchWorks(ctx context.Context, query string, limit, offset int) (*SearchResult, error) {
	params := url.Values{"q": {query}, "limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	// Trailing slash matters: without it CORE answers with a 301 redirect.
	var res SearchResult
	if err := r.get(ctx, "/search/works/?"+params.Encode(), &res); err != nil {
		return nil, err
	}
	return &res, nil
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
