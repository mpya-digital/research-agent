package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const workJSON = `{"id":143427938,"title":"3D CATBraTS: Channel Attention Transformer for Brain Tumour Semantic Segmentation","authors":[{"name":"Bonmati Coll, E."}],"doi":"10.1109/cbms58004.2023.00267","arxivId":null,"yearPublished":2023,"publishedDate":"2023-01-01T00:00:00+00:00","downloadUrl":"https://core.ac.uk/download/567595624.pdf","links":[{"type":"download","url":"https://core.ac.uk/download/567595624.pdf"}],"citationCount":3,"abstract":"Brain tumour diagnosis","fullText":"full text","documentType":"conference paper","publisher":"IEEE"}`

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

func TestSearch(t *testing.T) {
	repo, req := serve(t, http.StatusOK, `{"totalHits":42,"limit":5,"offset":10,"results":[`+workJSON+`]}`)

	res, err := repo.Search(context.Background(), "brain tumour & mri", 5, 10)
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
	if res.TotalHits != 42 || len(res.Documents) != 1 {
		t.Fatalf("result = %+v", res)
	}
	d := res.Documents[0]
	if d.Source != "core" || d.ExternalID != "143427938" ||
		d.Title != "3D CATBraTS: Channel Attention Transformer for Brain Tumour Semantic Segmentation" ||
		d.Summary != "Brain tumour diagnosis" || d.Content != "full text" ||
		d.URL != "https://core.ac.uk/download/567595624.pdf" ||
		len(d.Authors) != 1 || d.Authors[0] != "Bonmati Coll, E." ||
		d.PublishedAt == nil || !d.PublishedAt.Equal(time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("document = %+v", d)
	}
	wantMeta := map[string]any{
		"doi": "10.1109/cbms58004.2023.00267", "documentType": "conference paper", "publisher": "IEEE", "citationCount": 3,
	}
	if !reflect.DeepEqual(d.Metadata, wantMeta) {
		t.Errorf("metadata = %v, want %v (null arxivId left out)", d.Metadata, wantMeta)
	}
}

func TestSearchPublishedAt(t *testing.T) {
	tests := []struct {
		name string
		json string
		want *time.Time
	}{
		{"full date", `{"publishedDate":"2023-06-05T09:21:13+01:00","yearPublished":2023}`, ptr(time.Date(2023, 6, 5, 8, 21, 13, 0, time.UTC))},
		{"year only", `{"publishedDate":"","yearPublished":2019}`, ptr(time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC))},
		{"unknown", `{"publishedDate":null,"yearPublished":null}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, _ := serve(t, http.StatusOK, `{"totalHits":1,"results":[`+tt.json+`]}`)
			res, err := repo.Search(context.Background(), "x", 1, 0)
			if err != nil {
				t.Fatal(err)
			}
			got := res.Documents[0].PublishedAt
			if (got == nil) != (tt.want == nil) || got != nil && !got.Equal(*tt.want) {
				t.Errorf("PublishedAt = %v, want %v", got, tt.want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestSearchEmpty(t *testing.T) {
	repo, _ := serve(t, http.StatusOK, `{"totalHits":0,"limit":10,"offset":0,"results":[]}`)
	res, err := repo.Search(context.Background(), "", 10, 0)
	if err != nil || res.TotalHits != 0 || len(res.Documents) != 0 {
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
			_, err := repo.Search(context.Background(), "x", 1, 0)
			if err == nil || !strings.Contains(err.Error(), tt.contains) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.contains)
			}
		})
	}
}

func TestNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if _, err := NewRepository(srv.URL, "k", http.DefaultClient).Search(context.Background(), "x", 1, 0); err == nil {
		t.Fatal("expected error")
	}
}
