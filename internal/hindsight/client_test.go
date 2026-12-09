package hindsight

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

type rec struct {
	Method, URI, Auth, Body string
}

type fake struct {
	mu   sync.Mutex
	reqs []rec
}

func (f *fake) last() rec {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reqs[len(f.reqs)-1]
}

func newFake(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) (*Client, *fake) {
	t.Helper()
	f := &fake{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, rec{r.Method, r.RequestURI, r.Header.Get("Authorization"), string(b)})
		f.mu.Unlock()
		if h != nil {
			h(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "secret-key", nil), f
}

func jsonEq(t *testing.T, got string, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("bad json %q: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("body mismatch\n got: %s\nwant: %s", got, want)
	}
}

func TestAuthHeader(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"results":[]}`)) })
	ctx := context.Background()
	c.EnsureKnowledgeBank(ctx, "kb")
	c.EnsureMemoryBank(ctx, "mb")
	c.Ingest(ctx, "kb", []Doc{{ID: "a.md"}})
	c.DeleteKnowledge(ctx, "kb", "a.md")
	c.Retain(ctx, "mb", []Doc{{ID: "a.md"}})
	c.DeleteMemory(ctx, "mb", "a.md")
	c.SearchKnowledge(ctx, "kb", "q", nil, 100)
	c.Recall(ctx, "mb", "q", nil, 100)
	if len(f.reqs) < 8 {
		t.Fatalf("expected >=8 requests, got %d", len(f.reqs))
	}
	for _, r := range f.reqs {
		if r.Auth != "Bearer secret-key" {
			t.Errorf("%s %s auth = %q", r.Method, r.URI, r.Auth)
		}
	}
}

func TestDocIDEscaped(t *testing.T) {
	c, f := newFake(t, nil)
	if err := c.DeleteKnowledge(context.Background(), "kb", "Inbox/sub dir/idea.md"); err != nil {
		t.Fatal(err)
	}
	r := f.last()
	want := "/v1/default/knowledge-banks/kb/documents/Inbox%2Fsub%20dir%2Fidea.md"
	if r.Method != "DELETE" || r.URI != want {
		t.Fatalf("got %s %s, want DELETE %s", r.Method, r.URI, want)
	}
	if err := c.DeleteMemory(context.Background(), "mb", "Inbox/sub dir/idea.md"); err != nil {
		t.Fatal(err)
	}
	if got := f.last().URI; got != "/v1/default/banks/mb/documents/Inbox%2Fsub%20dir%2Fidea.md" {
		t.Fatalf("memory uri = %s", got)
	}
}

func TestDelete404IsSuccess(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		w.Write([]byte(`{"detail":"not found"}`))
	})
	if err := c.DeleteKnowledge(context.Background(), "kb", "a.md"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteMemory(context.Background(), "mb", "a.md"); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureKnowledgeBank(t *testing.T) {
	missing := true
	c, f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && missing {
			w.WriteHeader(404)
			return
		}
		if r.Method == "POST" {
			w.WriteHeader(201)
		}
	})
	ctx := context.Background()
	if err := c.EnsureKnowledgeBank(ctx, "kb"); err != nil {
		t.Fatal(err)
	}
	if len(f.reqs) != 2 || f.reqs[0].Method != "GET" || f.reqs[0].URI != "/v1/default/knowledge-banks/kb" {
		t.Fatalf("reqs = %+v", f.reqs)
	}
	if f.reqs[1].Method != "POST" || f.reqs[1].URI != "/v1/default/knowledge-banks" {
		t.Fatalf("create = %+v", f.reqs[1])
	}
	jsonEq(t, f.reqs[1].Body, `{"bank_id":"kb"}`)

	missing = false
	f.reqs = nil
	if err := c.EnsureKnowledgeBank(ctx, "kb"); err != nil || len(f.reqs) != 1 {
		t.Fatalf("existing: err=%v reqs=%d", err, len(f.reqs))
	}
}

func TestEnsureKnowledgeBankOtherErrorNotCreated(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"detail":"'kb' is a memory bank; use the banks endpoints"}`))
	})
	err := c.EnsureKnowledgeBank(context.Background(), "kb")
	if err == nil || !strings.Contains(err.Error(), "is a memory bank") {
		t.Fatalf("err = %v", err)
	}
	if len(f.reqs) != 1 {
		t.Fatalf("must not POST after non-404: %+v", f.reqs)
	}
}

func TestEnsureMemoryBank(t *testing.T) {
	c, f := newFake(t, nil)
	if err := c.EnsureMemoryBank(context.Background(), "my bank"); err != nil {
		t.Fatal(err)
	}
	r := f.last()
	if r.Method != "PUT" || r.URI != "/v1/default/banks/my%20bank" {
		t.Fatalf("got %s %s", r.Method, r.URI)
	}
	jsonEq(t, r.Body, `{}`)
}

func TestIngestBody(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"document_ids":["Inbox/sub dir/idea.md"],"operation_ids":[],"unchanged_document_ids":[]}`))
	})
	err := c.Ingest(context.Background(), "kb", []Doc{{ID: "Inbox/sub dir/idea.md", Text: "hello", Tags: []string{"author:test"}}})
	if err != nil {
		t.Fatal(err)
	}
	r := f.last()
	if r.Method != "POST" || r.URI != "/v1/default/knowledge-banks/kb/ingest" {
		t.Fatalf("got %s %s", r.Method, r.URI)
	}
	jsonEq(t, r.Body, `{"items":[{"document_id":"Inbox/sub dir/idea.md","text":"hello","filename":"idea.md","tags":["author:test"]}],"async":false}`)
}

func TestRetainBody(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":true,"bank_id":"mb","items_count":1,"async":true}`))
	})
	err := c.Retain(context.Background(), "mb", []Doc{{ID: "Inbox/x.md", Text: "body", Tags: []string{"author:test"}}})
	if err != nil {
		t.Fatal(err)
	}
	r := f.last()
	if r.Method != "POST" || r.URI != "/v1/default/banks/mb/memories" {
		t.Fatalf("got %s %s", r.Method, r.URI)
	}
	jsonEq(t, r.Body, `{"items":[{"content":"body","document_id":"Inbox/x.md","tags":["author:test"],"update_mode":"replace"}],"async":true}`)
}

func TestSearchAndRecallMapHits(t *testing.T) {
	c, f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/search") {
			w.Write([]byte(`{"results":[{"index":0,"media_type":"text","text":"k text","document_id":"Inbox/x.md","filename":"x.md","tags":["author:test"]}],"trace":null}`))
			return
		}
		w.Write([]byte(`{"results":[{"id":"1","text":"m text","type":"world","document_id":"Inbox/y.md","tags":["author:test"]}]}`))
	})
	ctx := context.Background()

	hits, err := c.SearchKnowledge(ctx, "kb", "idea", []string{"author:test"}, 500)
	if err != nil {
		t.Fatal(err)
	}
	want := []Hit{{Kind: "knowledge", Path: "Inbox/x.md", Text: "k text", Tags: []string{"author:test"}}}
	if !reflect.DeepEqual(hits, want) {
		t.Fatalf("knowledge hits = %+v", hits)
	}
	r := f.last()
	if r.URI != "/v1/default/knowledge-banks/kb/search" {
		t.Fatalf("uri = %s", r.URI)
	}
	jsonEq(t, r.Body, `{"query":"idea","tags":["author:test"],"tags_match":"all_strict","max_tokens":500}`)

	hits, err = c.Recall(ctx, "mb", "idea", nil, 300)
	if err != nil {
		t.Fatal(err)
	}
	want = []Hit{{Kind: "memory", Path: "Inbox/y.md", Text: "m text", Tags: []string{"author:test"}}}
	if !reflect.DeepEqual(hits, want) {
		t.Fatalf("memory hits = %+v", hits)
	}
	r = f.last()
	if r.URI != "/v1/default/banks/mb/memories/recall" {
		t.Fatalf("uri = %s", r.URI)
	}
	jsonEq(t, r.Body, `{"query":"idea","max_tokens":300}`)
}

func TestErrorIncludesStatusAndDetail(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"detail":"Invalid API key"}`))
	})
	err := c.Ingest(context.Background(), "kb", []Doc{{ID: "a.md"}})
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "Invalid API key") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("error leaks key: %v", err)
	}
}

func TestErrorDetailScrubsKeyAndRendersStructured(t *testing.T) {
	c, _ := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			w.WriteHeader(403)
			w.Write([]byte(`{"detail":"bad token secret-key"}`))
			return
		}
		w.WriteHeader(422)
		w.Write([]byte(`{"detail":[{"loc":["body","items"],"msg":"field required"}]}`))
	})
	err := c.EnsureMemoryBank(context.Background(), "mb")
	if err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("err = %v", err)
	}
	err = c.Ingest(context.Background(), "kb", []Doc{{ID: "a.md"}})
	if err == nil || !strings.Contains(err.Error(), "422") || !strings.Contains(err.Error(), `"msg":"field required"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestDefaultTimeout(t *testing.T) {
	if c := New("http://x", "k", nil); c.hc.Timeout.Seconds() != 30 {
		t.Fatalf("timeout = %v", c.hc.Timeout)
	}
}

var _ Backend = (*Client)(nil)
