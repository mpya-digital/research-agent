package services

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// fakeSource serves totalHits documents (or scripted pages) and logs calls into a shared log.
type fakeSource struct {
	totalHits int
	pages     [][]Document // when set, returned in order regardless of limit
	failAt    int          // offset at which Search fails; -1 to never fail
	err       error
	calls     [][2]int
	log       *[]string
}

func (s *fakeSource) Search(_ context.Context, _ string, limit, offset int) (*SearchResult, error) {
	s.calls = append(s.calls, [2]int{limit, offset})
	*s.log = append(*s.log, fmt.Sprintf("search %d", offset))
	if offset == s.failAt {
		return nil, s.err
	}
	if s.pages != nil {
		p := s.pages[len(s.calls)-1]
		return &SearchResult{Documents: p, TotalHits: s.totalHits}, nil
	}
	n := max(0, min(limit, s.totalHits-offset))
	return &SearchResult{Documents: make([]Document, n), TotalHits: s.totalHits}, nil
}

type fakeStore struct {
	err   error
	sizes []int
	log   *[]string
}

func (s *fakeStore) StoreDocuments(_ context.Context, docs []Document) error {
	s.sizes = append(s.sizes, len(docs))
	*s.log = append(*s.log, fmt.Sprintf("store %d", len(docs)))
	return s.err
}

func TestFetchAndStore(t *testing.T) {
	errSearch, errStore := errors.New("search boom"), errors.New("store boom")
	tests := []struct {
		name       string
		src        fakeSource
		storeErr   error
		maxResults int
		wantN      int
		wantCalls  [][2]int
		wantLog    []string
		wantErr    error
		wantMsg    string
	}{
		{
			name: "pages until maxResults", src: fakeSource{totalHits: 10000, failAt: -1}, maxResults: 250, wantN: 250,
			wantCalls: [][2]int{{100, 0}, {100, 100}, {50, 200}},
			wantLog:   []string{"search 0", "store 100", "search 100", "store 100", "search 200", "store 50"},
		},
		{
			name: "stops on empty page", maxResults: 500, wantN: 100,
			src:       fakeSource{totalHits: 10000, failAt: -1, pages: [][]Document{make([]Document, 100), nil}},
			wantCalls: [][2]int{{100, 0}, {100, 100}},
			wantLog:   []string{"search 0", "store 100", "search 100"},
		},
		{
			name: "stops at TotalHits", src: fakeSource{totalHits: 130, failAt: -1}, maxResults: 500, wantN: 130,
			wantCalls: [][2]int{{100, 0}, {100, 100}},
			wantLog:   []string{"search 0", "store 100", "search 100", "store 30"},
		},
		{
			name: "zero maxResults", src: fakeSource{totalHits: 10, failAt: -1}, maxResults: 0, wantN: 0,
		},
		{
			name: "search error", src: fakeSource{totalHits: 10000, failAt: 100, err: errSearch}, maxResults: 300, wantN: 100,
			wantCalls: [][2]int{{100, 0}, {100, 100}},
			wantLog:   []string{"search 0", "store 100", "search 100"},
			wantErr:   errSearch, wantMsg: "offset 100",
		},
		{
			name: "store error", src: fakeSource{totalHits: 10000, failAt: -1}, storeErr: errStore, maxResults: 300, wantN: 0,
			wantCalls: [][2]int{{100, 0}},
			wantLog:   []string{"search 0", "store 100"},
			wantErr:   errStore, wantMsg: "offset 0",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var log []string
			src := tt.src
			src.log = &log
			store := &fakeStore{err: tt.storeErr, log: &log}

			n, err := NewFetcher(store).FetchAndStore(context.Background(), &src, "q", tt.maxResults)

			if n != tt.wantN {
				t.Errorf("stored = %d, want %d", n, tt.wantN)
			}
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil) != (err == nil) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil && !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("err = %q, want it to mention %q", err, tt.wantMsg)
			}
			if !reflect.DeepEqual(src.calls, tt.wantCalls) {
				t.Errorf("Search calls = %v, want %v", src.calls, tt.wantCalls)
			}
			if !reflect.DeepEqual(log, tt.wantLog) {
				t.Errorf("call order = %v, want %v", log, tt.wantLog)
			}
		})
	}
}
