// Package search combines Hindsight knowledge and memory search with a
// plain-text fallback over the vault.
package search

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/TonyHeadband/obsight-mcp/internal/hindsight"
	"github.com/TonyHeadband/obsight-mcp/internal/indexer"
	"github.com/TonyHeadband/obsight-mcp/internal/note"
	"github.com/TonyHeadband/obsight-mcp/internal/vault"
)

const (
	defaultLimit = 10
	maxTokens    = 2048
	snippetRunes = 300
	inKnowledge  = "knowledge"
	inMemory     = "memory"
	inBoth       = "both"
	kindText     = "text"
)

type Query struct {
	Text string
	// In is "knowledge", "memory" or "both" (default).
	In     string
	Tags   []string
	Author string
	// Limit applies per kind; default 10.
	Limit int
}

type Searcher struct {
	v              *vault.Vault
	b              hindsight.Backend
	knowledgeBank  string
	memoryBank     string
	folderDefaults map[string]note.Kind
}

// New returns a Searcher. A nil backend means text search only.
func New(v *vault.Vault, b hindsight.Backend, knowledgeBank, memoryBank string, folderDefaults map[string]note.Kind) *Searcher {
	return &Searcher{v: v, b: b, knowledgeBank: knowledgeBank, memoryBank: memoryBank, folderDefaults: folderDefaults}
}

type result struct {
	hits []hindsight.Hit
	err  error
}

// Search returns knowledge hits first, then memory hits, each in backend order.
func (s *Searcher) Search(ctx context.Context, q Query) ([]hindsight.Hit, error) {
	q.Text = strings.TrimSpace(q.Text)
	if q.Text == "" {
		return nil, errors.New("query is empty")
	}
	if q.In == "" {
		q.In = inBoth
	}
	if q.In != inKnowledge && q.In != inMemory && q.In != inBoth {
		return nil, fmt.Errorf("unknown search target %q; use knowledge, memory or both", q.In)
	}
	if q.Limit <= 0 {
		q.Limit = defaultLimit
	}
	wantKnowledge := q.In != inMemory
	wantMemory := q.In != inKnowledge
	if wantMemory && s.b == nil && q.In == inMemory {
		return nil, errors.New("memory search needs Hindsight")
	}

	tags := append([]string(nil), q.Tags...)
	if q.Author != "" {
		tags = append(tags, "author:"+q.Author)
	}

	if s.b == nil {
		return s.text(q, tags)
	}

	var know, mem result
	var wg sync.WaitGroup
	if wantKnowledge {
		wg.Add(1)
		go func() {
			defer wg.Done()
			know.hits, know.err = s.b.SearchKnowledge(ctx, s.knowledgeBank, q.Text, tags, maxTokens)
		}()
	}
	if wantMemory {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mem.hits, mem.err = s.b.Recall(ctx, s.memoryBank, q.Text, tags, maxTokens)
		}()
	}
	wg.Wait()

	var out []hindsight.Hit
	if wantKnowledge {
		if know.err != nil {
			slog.Warn("knowledge search failed, falling back to text search", "err", know.err)
			hits, err := s.text(q, tags)
			if err != nil {
				if wantMemory && mem.err != nil {
					return nil, fmt.Errorf("search failed in every source; check the Hindsight connection: %w", know.err)
				}
				return nil, err
			}
			out = append(out, hits...)
		} else {
			out = append(out, capHits(know.hits, q.Limit)...)
		}
	}
	if wantMemory {
		if mem.err != nil {
			if q.In == inMemory {
				return nil, fmt.Errorf("memory search failed; try again later: %w", mem.err)
			}
			slog.Warn("memory search failed", "err", mem.err)
		} else {
			out = append(out, capHits(dedupe(mem.hits), q.Limit)...)
		}
	}
	return out, nil
}

func capHits(h []hindsight.Hit, n int) []hindsight.Hit {
	if len(h) > n {
		return h[:n]
	}
	return h
}

// dedupe drops repeated texts: Hindsight returns a fact and an observation
// with identical text for the same memory.
func dedupe(hits []hindsight.Hit) []hindsight.Hit {
	seen := make(map[string]bool, len(hits))
	var out []hindsight.Hit
	for _, h := range hits {
		if seen[h.Text] {
			continue
		}
		seen[h.Text] = true
		out = append(out, h)
	}
	return out
}

type scored struct {
	hit   hindsight.Hit
	score int
}

// text matches notes containing every query word in title or body, ranked by
// total occurrences. Notes Hindsight would never hold (kind none) are skipped.
func (s *Searcher) text(q Query, tags []string) ([]hindsight.Hit, error) {
	words := strings.Fields(strings.ToLower(q.Text))
	var found []scored
	err := s.v.Walk(func(rel string) error {
		n, _, err := s.v.Read(rel)
		if err != nil {
			return nil
		}
		if indexer.Classify(rel, n, s.folderDefaults) == note.KindNone {
			return nil
		}
		noteTags := indexer.DocTags(rel, n)
		if !hasAll(noteTags, tags) {
			return nil
		}
		body := string(n.Raw)
		if n.FrontMatterOK {
			body = string(n.Body)
		}
		hay := strings.ToLower(strings.TrimSuffix(path.Base(rel), ".md") + "\n" + body)
		score := 0
		for _, w := range words {
			c := strings.Count(hay, w)
			if c == 0 {
				return nil
			}
			score += c
		}
		found = append(found, scored{
			hit:   hindsight.Hit{Kind: kindText, Path: rel, Text: snippet(body, words), Tags: noteTags},
			score: score,
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("text search failed; check that the vault folder is readable: %w", err)
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	out := make([]hindsight.Hit, 0, min(len(found), q.Limit))
	for _, f := range found {
		if len(out) == q.Limit {
			break
		}
		out = append(out, f.hit)
	}
	return out, nil
}

func hasAll(have, want []string) bool {
	for _, w := range want {
		found := false
		for _, h := range have {
			if h == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// snippet returns the first line containing any query word, trimmed to
// snippetRunes characters around the match; the note's start if only the
// title matched.
func snippet(body string, words []string) string {
	lines := strings.Split(body, "\n")
	pick := ""
	for _, l := range lines {
		lower := strings.ToLower(l)
		for _, w := range words {
			if strings.Contains(lower, w) {
				pick = strings.TrimRight(l, "\r")
				break
			}
		}
		if pick != "" {
			break
		}
	}
	if pick == "" {
		for _, l := range lines {
			if t := strings.TrimSpace(l); t != "" {
				pick = t
				break
			}
		}
	}
	r := []rune(pick)
	if len(r) <= snippetRunes {
		return pick
	}
	at := 0
	lowered := strings.ToLower(pick)
	for _, w := range words {
		// ToLower maps rune to rune but can change byte lengths, so the byte
		// offset is only valid in the lowered string; count runes there.
		if i := strings.Index(lowered, w); i >= 0 {
			at = utf8.RuneCountInString(lowered[:i])
			break
		}
	}
	start := max(0, min(at-snippetRunes/2, len(r)-snippetRunes))
	return string(r[start : start+snippetRunes])
}
