package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const workJSON = `{"id":143427938,"title":"3D CATBraTS: Channel Attention Transformer for Brain Tumour Semantic Segmentation","authors":[{"name":"Bonmati Coll, E."}],"doi":"10.1109/cbms58004.2023.00267","arxivId":null,"yearPublished":2023,"publishedDate":"2023-01-01T00:00:00+00:00","downloadUrl":"https://core.ac.uk/download/567595624.pdf","links":[{"type":"download","url":"https://core.ac.uk/download/567595624.pdf"}],"citationCount":0,"documentType":"conference paper","publisher":"IEEE"}`

// serve starts a fake CORE API that records the last request and replies with status/body.
func serve(t *testing.T, status int, body string) (Repository, *http.Request) {
	t.Helper()
	var got http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = *r.Clone(context.Background())
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewRepository(srv.URL, "test-key", srv.Client()), &got
}

func TestSearchWorks(t *testing.T) {
	repo, req := serve(t, http.StatusOK, `{"totalHits":42,"limit":5,"offset":10,"results":[`+workJSON+`]}`)

	res, err := repo.SearchWorks(context.Background(), "brain tumour & mri", 5, 10)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodGet || req.URL.Path != "/search/works/" {
		t.Errorf("request = %s %s, want GET /search/works/", req.Method, req.URL.Path)
	}
	q := req.URL.Query()
	if q.Get("q") != "brain tumour & mri" || q.Get("limit") != "5" || q.Get("offset") != "10" {
		t.Errorf("query = %v", q)
	}
	if h := req.Header.Get("Authorization"); h != "Bearer test-key" {
		t.Errorf("Authorization = %q", h)
	}
	if res.TotalHits != 42 || res.Limit != 5 || res.Offset != 10 || len(res.Results) != 1 {
		t.Fatalf("result = %+v", res)
	}
	w := res.Results[0]
	if w.ID != 143427938 || w.DOI != "10.1109/cbms58004.2023.00267" || w.ArxivID != "" ||
		w.YearPublished != 2023 || w.Publisher != "IEEE" || w.DocumentType != "conference paper" ||
		w.DownloadURL != "https://core.ac.uk/download/567595624.pdf" ||
		len(w.Authors) != 1 || w.Authors[0].Name != "Bonmati Coll, E." ||
		len(w.Links) != 1 || w.Links[0].Type != "download" {
		t.Errorf("work = %+v", w)
	}
}

func TestSearchWorksEmpty(t *testing.T) {
	repo, _ := serve(t, http.StatusOK, `{"totalHits":0,"limit":10,"offset":0,"results":[]}`)
	res, err := repo.SearchWorks(context.Background(), "", 10, 0)
	if err != nil || res.TotalHits != 0 || len(res.Results) != 0 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		contains string
	}{
		{"rate limited", 429, `{"message":"Too many requests"}`, "429"},
		{"server error", 500, `oops`, "500"},
		{"malformed json", 200, `{"totalHits":`, "decode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, _ := serve(t, tt.status, tt.body)
			_, err := repo.SearchWorks(context.Background(), "x", 1, 0)
			if err == nil || !strings.Contains(err.Error(), tt.contains) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.contains)
			}
		})
	}
}

func TestNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if _, err := NewRepository(srv.URL, "k", http.DefaultClient).SearchWorks(context.Background(), "x", 1, 0); err == nil {
		t.Fatal("expected error")
	}
}
