// Package hindsight is a small HTTP client for the Hindsight knowledge-bank
// and memory-bank APIs.
package hindsight

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

const defaultTimeout = 30 * time.Second

// Doc is one note sent to Hindsight. ID is the vault-relative path.
type Doc struct {
	ID, Text string
	Tags     []string
}

// Hit is one search result. Kind is "knowledge" or "memory" for Hindsight
// results, or "text" for the search package's plain-text fallback.
type Hit struct {
	Kind       string
	Path, Text string
	Tags       []string
}

// Backend is the Hindsight surface used by the indexer and search.
type Backend interface {
	EnsureKnowledgeBank(ctx context.Context, bank string) error
	EnsureMemoryBank(ctx context.Context, bank string) error
	Ingest(ctx context.Context, bank string, docs []Doc) error
	DeleteKnowledge(ctx context.Context, bank, docID string) error
	Retain(ctx context.Context, bank string, docs []Doc) error
	DeleteMemory(ctx context.Context, bank, docID string) error
	SearchKnowledge(ctx context.Context, bank, query string, tags []string, maxTokens int) ([]Hit, error)
	Recall(ctx context.Context, bank, query string, tags []string, maxTokens int) ([]Hit, error)
}

type Client struct {
	base   string
	apiKey string
	hc     *http.Client
}

// New returns a client for the server at baseURL. A nil hc gets a 30 s timeout.
func New(baseURL, apiKey string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: defaultTimeout}
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), apiKey: apiKey, hc: hc}
}

func esc(s string) string { return url.PathEscape(s) }

// do sends one request. p must already be path-escaped; the URL is parsed from
// a string so url.Parse keeps the escaped form in RawPath. It returns the
// status and body; non-2xx statuses are returned as errors, with the status
// still set so callers can special-case 404.
func (c *Client) do(ctx context.Context, method, p string, in any) (int, []byte, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+p, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("hindsight %s %s: %s", method, p, c.scrub(err.Error()))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("hindsight %s %s: reading response: %w", method, p, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, data, fmt.Errorf("hindsight %s %s: HTTP %d: %s",
			method, p, resp.StatusCode, c.scrub(detail(data)))
	}
	return resp.StatusCode, data, nil
}

// scrub keeps the API key out of anything that may be shown to a client.
func (c *Client) scrub(s string) string {
	if c.apiKey == "" {
		return s
	}
	return strings.ReplaceAll(s, c.apiKey, "***")
}

// detail extracts the FastAPI-style {"detail": ...} message; structured
// details (validation errors) are rendered as compact JSON.
func detail(data []byte) string {
	var e struct {
		Detail json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(data, &e) == nil && len(e.Detail) > 0 {
		var s string
		if json.Unmarshal(e.Detail, &s) == nil {
			return s
		}
		var buf bytes.Buffer
		if json.Compact(&buf, e.Detail) == nil {
			return buf.String()
		}
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 500 {
		s = s[:500] + "..."
	}
	if s == "" {
		return "(empty response)"
	}
	return s
}

func (c *Client) EnsureKnowledgeBank(ctx context.Context, bank string) error {
	status, _, err := c.do(ctx, http.MethodGet, "/v1/default/knowledge-banks/"+esc(bank), nil)
	if err == nil {
		return nil
	}
	if status != http.StatusNotFound {
		return err
	}
	_, _, err = c.do(ctx, http.MethodPost, "/v1/default/knowledge-banks", map[string]string{"bank_id": bank})
	return err
}

func (c *Client) EnsureMemoryBank(ctx context.Context, bank string) error {
	_, _, err := c.do(ctx, http.MethodPut, "/v1/default/banks/"+esc(bank), struct{}{})
	return err
}

type ingestItem struct {
	DocumentID string   `json:"document_id"`
	Text       string   `json:"text"`
	Filename   string   `json:"filename"`
	Tags       []string `json:"tags"`
}

func (c *Client) Ingest(ctx context.Context, bank string, docs []Doc) error {
	items := make([]ingestItem, len(docs))
	for i, d := range docs {
		// The server defaults filename to "<document_id>.md", which would double the extension.
		items[i] = ingestItem{d.ID, d.Text, path.Base(d.ID), nonNil(d.Tags)}
	}
	_, _, err := c.do(ctx, http.MethodPost, "/v1/default/knowledge-banks/"+esc(bank)+"/ingest",
		map[string]any{"items": items, "async": false})
	return err
}

func (c *Client) DeleteKnowledge(ctx context.Context, bank, docID string) error {
	return c.delete(ctx, "/v1/default/knowledge-banks/"+esc(bank)+"/documents/"+esc(docID))
}

type retainItem struct {
	Content    string   `json:"content"`
	DocumentID string   `json:"document_id"`
	Tags       []string `json:"tags"`
	UpdateMode string   `json:"update_mode"`
}

func (c *Client) Retain(ctx context.Context, bank string, docs []Doc) error {
	items := make([]retainItem, len(docs))
	for i, d := range docs {
		items[i] = retainItem{d.Text, d.ID, nonNil(d.Tags), "replace"}
	}
	_, _, err := c.do(ctx, http.MethodPost, "/v1/default/banks/"+esc(bank)+"/memories",
		map[string]any{"items": items, "async": true})
	return err
}

func (c *Client) DeleteMemory(ctx context.Context, bank, docID string) error {
	return c.delete(ctx, "/v1/default/banks/"+esc(bank)+"/documents/"+esc(docID))
}

func (c *Client) delete(ctx context.Context, p string) error {
	status, _, err := c.do(ctx, http.MethodDelete, p, nil)
	if err != nil && status != http.StatusNotFound {
		return err
	}
	return nil
}

type searchRequest struct {
	Query     string   `json:"query"`
	Tags      []string `json:"tags,omitempty"`
	TagsMatch string   `json:"tags_match,omitempty"`
	MaxTokens int      `json:"max_tokens"`
}

func (c *Client) SearchKnowledge(ctx context.Context, bank, query string, tags []string, maxTokens int) ([]Hit, error) {
	return c.query(ctx, "/v1/default/knowledge-banks/"+esc(bank)+"/search", "knowledge", query, tags, maxTokens)
}

func (c *Client) Recall(ctx context.Context, bank, query string, tags []string, maxTokens int) ([]Hit, error) {
	return c.query(ctx, "/v1/default/banks/"+esc(bank)+"/memories/recall", "memory", query, tags, maxTokens)
}

func (c *Client) query(ctx context.Context, p, kind, query string, tags []string, maxTokens int) ([]Hit, error) {
	req := searchRequest{Query: query, Tags: tags, MaxTokens: maxTokens}
	if len(tags) > 0 {
		req.TagsMatch = "all_strict"
	}
	_, data, err := c.do(ctx, http.MethodPost, p, req)
	if err != nil {
		return nil, err
	}
	var out struct {
		Results []struct {
			DocumentID string   `json:"document_id"`
			Text       string   `json:"text"`
			Tags       []string `json:"tags"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("hindsight %s: unreadable response: %w", p, err)
	}
	hits := make([]Hit, len(out.Results))
	for i, r := range out.Results {
		hits[i] = Hit{Kind: kind, Path: r.DocumentID, Text: r.Text, Tags: r.Tags}
	}
	return hits, nil
}

func nonNil(t []string) []string {
	if t == nil {
		return []string{}
	}
	return t
}
