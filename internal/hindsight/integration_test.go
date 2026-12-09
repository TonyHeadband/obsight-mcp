//go:build integration

// Live check against a real Hindsight. Run with:
//
//	OBSIGHT_IT_HINDSIGHT_URL=https://host OBSIGHT_IT_HINDSIGHT_API_KEY=... go test -tags integration -v ./internal/hindsight/
package hindsight

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"
)

const (
	itDocID    = "Inbox/sub dir/idea.md"
	itQuery    = "where does the heron nest"
	itText     = "# Heron\n\nA grey heron is nesting in the tall alder by the old mill, on the north bank of the river.\n"
	pollEvery  = 2 * time.Second
	appearWait = 120 * time.Second
	goneWait   = 60 * time.Second
)

func randomBank(t *testing.T, kind string) string {
	t.Helper()
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return "obsight-it-" + kind + "-" + hex.EncodeToString(b)
}

func deleteBank(t *testing.T, base, key, p string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, base+p, nil)
	if err != nil {
		t.Errorf("cleanup %s: %v", p, err)
		return
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		t.Errorf("cleanup DELETE %s failed (bank may need manual removal)", p)
		return
	}
	resp.Body.Close()
	if resp.StatusCode > 299 && resp.StatusCode != http.StatusNotFound {
		t.Errorf("cleanup DELETE %s: HTTP %d (bank may need manual removal)", p, resp.StatusCode)
	}
}

// poll calls fn every pollEvery until it returns true or the budget runs out.
func poll(t *testing.T, what string, budget time.Duration, fn func() (bool, error)) time.Duration {
	t.Helper()
	start := time.Now()
	for {
		ok, err := fn()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if ok {
			return time.Since(start)
		}
		if time.Since(start) >= budget {
			t.Fatalf("%s: not satisfied after %s", what, budget)
		}
		time.Sleep(pollEvery)
	}
}

func hasDoc(hits []Hit) bool {
	for _, h := range hits {
		if h.Path == itDocID {
			return true
		}
	}
	return false
}

func TestLiveHindsight(t *testing.T) {
	base := os.Getenv("OBSIGHT_IT_HINDSIGHT_URL")
	key := os.Getenv("OBSIGHT_IT_HINDSIGHT_API_KEY")
	if base == "" || key == "" {
		t.Skip("set OBSIGHT_IT_HINDSIGHT_URL and OBSIGHT_IT_HINDSIGHT_API_KEY to run the live Hindsight test")
	}
	c := New(base, key, nil)
	ctx := context.Background()

	kb, mb := randomBank(t, "k"), randomBank(t, "m")
	t.Cleanup(func() {
		deleteBank(t, c.base, key, "/v1/default/knowledge-banks/"+url.PathEscape(kb))
		deleteBank(t, c.base, key, "/v1/default/banks/"+url.PathEscape(mb))
	})
	t.Logf("banks: knowledge=%s memory=%s", kb, mb)

	if err := c.EnsureKnowledgeBank(ctx, kb); err != nil {
		t.Fatalf("EnsureKnowledgeBank: %v", err)
	}
	if err := c.EnsureMemoryBank(ctx, mb); err != nil {
		t.Fatalf("EnsureMemoryBank: %v", err)
	}
	doc := []Doc{{ID: itDocID, Text: itText, Tags: []string{"it"}}}

	if err := c.Ingest(ctx, kb, doc); err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	d := poll(t, "knowledge search", appearWait, func() (bool, error) {
		hits, err := c.SearchKnowledge(ctx, kb, itQuery, nil, 2000)
		return hasDoc(hits), err
	})
	t.Logf("knowledge doc searchable after %s", d)

	if err := c.Retain(ctx, mb, doc); err != nil {
		t.Fatalf("Retain: %v", err)
	}
	d = poll(t, "memory recall", appearWait, func() (bool, error) {
		hits, err := c.Recall(ctx, mb, itQuery, nil, 2000)
		return hasDoc(hits), err
	})
	t.Logf("memory doc recallable after %s", d)

	if err := c.DeleteKnowledge(ctx, kb, itDocID); err != nil {
		t.Fatalf("DeleteKnowledge: %v", err)
	}
	if err := c.DeleteMemory(ctx, mb, itDocID); err != nil {
		t.Fatalf("DeleteMemory: %v", err)
	}
	d = poll(t, "knowledge doc gone", goneWait, func() (bool, error) {
		hits, err := c.SearchKnowledge(ctx, kb, itQuery, nil, 2000)
		return !hasDoc(hits), err
	})
	t.Logf("knowledge doc gone after %s", d)
	d = poll(t, "memory doc gone", goneWait, func() (bool, error) {
		hits, err := c.Recall(ctx, mb, itQuery, nil, 2000)
		return !hasDoc(hits), err
	})
	t.Logf("memory doc gone after %s", d)
}
