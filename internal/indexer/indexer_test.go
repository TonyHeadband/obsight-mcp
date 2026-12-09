package indexer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/TonyHeadband/obsight-mcp/internal/config"
	"github.com/TonyHeadband/obsight-mcp/internal/hindsight"
	"github.com/TonyHeadband/obsight-mcp/internal/note"
	"github.com/TonyHeadband/obsight-mcp/internal/vault"
)

type call struct {
	Op, Bank string
	Docs     []hindsight.Doc
	ID       string
}

type fake struct {
	mu    sync.Mutex
	calls []call
	err   error
}

func (f *fake) rec(c call) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
	return f.err
}
func (f *fake) setErr(err error) { f.mu.Lock(); f.err = err; f.mu.Unlock() }
func (f *fake) snapshot() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}
func (f *fake) reset() { f.mu.Lock(); f.calls = nil; f.mu.Unlock() }
func (f *fake) ops(op string) []call {
	var out []call
	for _, c := range f.snapshot() {
		if c.Op == op {
			out = append(out, c)
		}
	}
	return out
}

func (f *fake) EnsureKnowledgeBank(context.Context, string) error { return nil }
func (f *fake) EnsureMemoryBank(context.Context, string) error    { return nil }
func (f *fake) Ingest(_ context.Context, b string, d []hindsight.Doc) error {
	return f.rec(call{Op: "ingest", Bank: b, Docs: d})
}
func (f *fake) Retain(_ context.Context, b string, d []hindsight.Doc) error {
	return f.rec(call{Op: "retain", Bank: b, Docs: d})
}
func (f *fake) DeleteKnowledge(_ context.Context, b, id string) error {
	return f.rec(call{Op: "delk", Bank: b, ID: id})
}
func (f *fake) DeleteMemory(_ context.Context, b, id string) error {
	return f.rec(call{Op: "delm", Bank: b, ID: id})
}
func (f *fake) SearchKnowledge(context.Context, string, string, []string, int) ([]hindsight.Hit, error) {
	return nil, nil
}
func (f *fake) Recall(context.Context, string, string, []string, int) ([]hindsight.Hit, error) {
	return nil, nil
}

type env struct {
	dir, statePath string
	fb             *fake
	ix             *Indexer
}

func setup(t *testing.T, defaults map[string]note.Kind) *env {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		Hindsight:      &config.HindsightConfig{KnowledgeBank: "kb", MemoryBank: "mb"},
		FolderDefaults: defaults,
	}
	if err := os.MkdirAll(filepath.Join(dir, "vault"), 0o755); err != nil {
		t.Fatal(err)
	}
	v, err := vault.New(filepath.Join(dir, "vault"), nil, "Inbox")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{dir: v.Root, statePath: filepath.Join(dir, "state", "state.json"), fb: &fake{}}
	e.ix, err = New(v, e.fb, cfg, e.statePath, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) write(t *testing.T, rel, content string) {
	t.Helper()
	p := filepath.Join(e.dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e *env) remove(t *testing.T, rel string) {
	t.Helper()
	if err := os.Remove(filepath.Join(e.dir, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}

func (e *env) reconcile(t *testing.T) {
	t.Helper()
	if err := e.ix.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileIngestsNew(t *testing.T) {
	e := setup(t, nil)
	e.write(t, "Notes/a.md", "---\nauthor: claude\ntags: [x, y]\n---\nbody text\n")
	e.write(t, "root.md", "plain")
	e.reconcile(t)

	got := e.fb.ops("ingest")
	if len(got) != 1 || got[0].Bank != "kb" || len(got[0].Docs) != 2 {
		t.Fatalf("want one batched ingest of 2 docs, got %+v", e.fb.snapshot())
	}
	byID := map[string]hindsight.Doc{}
	for _, d := range got[0].Docs {
		byID[d.ID] = d
	}
	if d := byID["Notes/a.md"]; d.Text != "body text\n" || !slices.Equal(d.Tags, []string{"author:claude", "folder:Notes", "x", "y"}) {
		t.Errorf("a.md doc = %+v", d)
	}
	if d := byID["root.md"]; d.Text != "plain" || !slices.Equal(d.Tags, []string{"author:human", "folder:/"}) {
		t.Errorf("root.md doc = %+v", d)
	}
	s, _ := LoadState(e.statePath)
	if len(s.Docs) != 2 {
		t.Errorf("state = %v", s.Docs)
	}
}

func TestReconcileSkipsUnchanged(t *testing.T) {
	e := setup(t, nil)
	e.write(t, "a.md", "one")
	e.reconcile(t)
	e.fb.reset()
	e.reconcile(t)
	if c := e.fb.snapshot(); len(c) != 0 {
		t.Fatalf("second pass made calls: %+v", c)
	}
}

func TestReconcileDeletesRemoved(t *testing.T) {
	e := setup(t, nil)
	e.write(t, "a.md", "one")
	e.reconcile(t)
	e.fb.reset()
	e.remove(t, "a.md")
	e.reconcile(t)
	if d := e.fb.ops("delk"); len(d) != 1 || d[0].ID != "a.md" || d[0].Bank != "kb" {
		t.Fatalf("calls = %+v", e.fb.snapshot())
	}
	if s, _ := LoadState(e.statePath); len(s.Docs) != 0 {
		t.Errorf("state not dropped: %v", s.Docs)
	}
}

func TestKindChangeMovesBanks(t *testing.T) {
	e := setup(t, nil)
	e.write(t, "a.md", "one")
	e.reconcile(t)
	e.fb.reset()
	e.write(t, "a.md", "---\nhindsight: memory\n---\none")
	e.reconcile(t)
	if len(e.fb.ops("delk")) != 1 || len(e.fb.ops("retain")) != 1 || len(e.fb.snapshot()) != 2 {
		t.Fatalf("calls = %+v", e.fb.snapshot())
	}
	if r := e.fb.ops("retain")[0]; r.Bank != "mb" || r.Docs[0].Text != "one" {
		t.Errorf("retain = %+v", r)
	}
	if s, _ := LoadState(e.statePath); s.Docs["a.md"].Kind != note.KindMemory {
		t.Errorf("state = %v", s.Docs)
	}
}

func TestNoneRemovesEverywhere(t *testing.T) {
	e := setup(t, nil)
	e.write(t, "a.md", "---\nhindsight: memory\n---\none")
	e.reconcile(t)
	e.fb.reset()
	e.write(t, "a.md", "---\nhindsight: none\n---\none")
	e.reconcile(t)
	if d := e.fb.ops("delm"); len(d) != 1 || d[0].Bank != "mb" || len(e.fb.snapshot()) != 1 {
		t.Fatalf("calls = %+v", e.fb.snapshot())
	}
	e.fb.reset()
	e.reconcile(t)
	if len(e.fb.snapshot()) != 0 {
		t.Errorf("none note should stay unindexed: %+v", e.fb.snapshot())
	}
}

func TestBackendDownKeepsPending(t *testing.T) {
	e := setup(t, nil)
	e.write(t, "a.md", "one")
	e.fb.setErr(errors.New("down"))
	if err := e.ix.Reconcile(context.Background()); err == nil {
		t.Fatal("want error from Reconcile")
	}
	if s, _ := LoadState(e.statePath); len(s.Docs) != 0 {
		t.Fatalf("state recorded despite failure: %v", s.Docs)
	}
	e.fb.setErr(nil)
	e.fb.reset()
	e.reconcile(t)
	if len(e.fb.ops("ingest")) != 1 {
		t.Fatalf("calls = %+v", e.fb.snapshot())
	}
}

func TestFailedDeleteKeepsEntry(t *testing.T) {
	e := setup(t, nil)
	e.write(t, "a.md", "one")
	e.reconcile(t)
	e.remove(t, "a.md")
	e.fb.setErr(errors.New("down"))
	if err := e.ix.Reconcile(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if s, _ := LoadState(e.statePath); len(s.Docs) != 1 {
		t.Fatalf("entry dropped despite failed delete: %v", s.Docs)
	}
	e.fb.setErr(nil)
	e.fb.reset()
	e.reconcile(t)
	if len(e.fb.ops("delk")) != 1 {
		t.Fatalf("calls = %+v", e.fb.snapshot())
	}
}

func TestBatchesOfTwenty(t *testing.T) {
	e := setup(t, nil)
	for i := 0; i < 45; i++ {
		e.write(t, fmt.Sprintf("n%02d.md", i), "x")
	}
	e.reconcile(t)
	var sizes []int
	for _, c := range e.fb.ops("ingest") {
		sizes = append(sizes, len(c.Docs))
	}
	if !slices.Equal(sizes, []int{20, 20, 5}) {
		t.Fatalf("batch sizes = %v", sizes)
	}
}

func TestBatchErrorRetriesOnlyThatBatch(t *testing.T) {
	e := setup(t, nil)
	for i := 0; i < 25; i++ {
		e.write(t, fmt.Sprintf("n%02d.md", i), "x")
	}
	e.fb.setErr(errors.New("down"))
	if err := e.ix.Reconcile(context.Background()); err == nil {
		t.Fatal("want error")
	}
	if n := len(e.fb.ops("ingest")); n != 2 {
		t.Fatalf("Reconcile should continue with other batches, got %d calls", n)
	}
	e.fb.setErr(nil)
	e.fb.reset()
	e.reconcile(t)
	total := 0
	for _, c := range e.fb.ops("ingest") {
		total += len(c.Docs)
	}
	if total != 25 {
		t.Fatalf("retried %d docs, want 25", total)
	}
}

func TestMalformedFrontMatterIndexedRaw(t *testing.T) {
	e := setup(t, nil)
	raw := "---\nauthor: [unclosed\n---\ntext"
	e.write(t, "bad.md", raw)
	e.reconcile(t)
	got := e.fb.ops("ingest")
	if len(got) != 1 || got[0].Docs[0].Text != raw {
		t.Fatalf("calls = %+v", e.fb.snapshot())
	}
	if !slices.Contains(got[0].Docs[0].Tags, "author:human") {
		t.Errorf("tags = %v", got[0].Docs[0].Tags)
	}
}

func TestFrontMatterOnlyChangeDetected(t *testing.T) {
	e := setup(t, nil)
	e.write(t, "a.md", "---\nauthor: bot\n---\nbody")
	e.reconcile(t)
	e.fb.reset()
	e.write(t, "a.md", "---\nauthor: bot\ntags: [new]\n---\nbody")
	e.reconcile(t)
	if len(e.fb.ops("ingest")) != 1 {
		t.Fatalf("calls = %+v", e.fb.snapshot())
	}
}

func TestIgnoredNeverIndexed(t *testing.T) {
	e := setup(t, nil)
	e.write(t, "a.sync-conflict-20240101-abc.md", "x")
	e.write(t, ".obsidian/workspace.md", "x")
	e.write(t, ".syncthing.a.md.tmp", "x")
	e.write(t, "~syncthing~a.md.tmp", "x")
	e.write(t, "image.png", "x")
	e.reconcile(t)
	if err := e.ix.syncPath(context.Background(), ".obsidian/workspace.md"); err != nil {
		t.Fatal(err)
	}
	if c := e.fb.snapshot(); len(c) != 0 {
		t.Fatalf("calls = %+v", c)
	}
}

func TestStateOutsideVault(t *testing.T) {
	dir := t.TempDir()
	v, err := vault.New(dir, nil, "Inbox")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Hindsight: &config.HindsightConfig{KnowledgeBank: "kb", MemoryBank: "mb"}}
	if _, err := New(v, &fake{}, cfg, filepath.Join(dir, "sub", "state.json"), nil); err == nil {
		t.Fatal("want error for state file inside vault")
	}
}

func startRun(t *testing.T, e *env) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	e.ix.ready = make(chan struct{})
	go func() { done <- e.ix.Run(ctx) }()
	select {
	case <-e.ix.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("watcher never became ready")
	}
	return func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Run returned %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Run did not return after cancel")
		}
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestWatchDebounce(t *testing.T) {
	e := setup(t, nil)
	e.ix.debounce = 150 * time.Millisecond
	stop := startRun(t, e)
	defer stop()

	for i := 0; i < 20; i++ {
		e.write(t, "a.md", fmt.Sprintf("v%d", i))
		time.Sleep(5 * time.Millisecond)
	}
	waitFor(t, "ingest", func() bool { return len(e.fb.ops("ingest")) >= 1 })
	time.Sleep(400 * time.Millisecond)
	got := e.fb.ops("ingest")
	if len(got) != 1 || got[0].Docs[0].Text != "v19" {
		t.Fatalf("calls = %+v", e.fb.snapshot())
	}
}

func TestWatchNewSubdirAndDelete(t *testing.T) {
	e := setup(t, nil)
	e.ix.debounce = 50 * time.Millisecond
	stop := startRun(t, e)
	defer stop()

	e.write(t, "new/deep/a.md", "hi")
	waitFor(t, "ingest from new dir", func() bool { return len(e.fb.ops("ingest")) == 1 })
	time.Sleep(100 * time.Millisecond)
	e.write(t, "new/deep/b.md", "hi")
	waitFor(t, "second ingest", func() bool { return len(e.fb.ops("ingest")) == 2 })

	if err := os.RemoveAll(filepath.Join(e.dir, "new")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "deletes", func() bool { return len(e.fb.ops("delk")) == 2 })
}

func TestWatchIgnoresIgnored(t *testing.T) {
	e := setup(t, nil)
	e.ix.debounce = 30 * time.Millisecond
	stop := startRun(t, e)
	defer stop()
	e.write(t, ".obsidian/x.md", "hi")
	e.write(t, "a.sync-conflict-1.md", "hi")
	time.Sleep(300 * time.Millisecond)
	if c := e.fb.snapshot(); len(c) != 0 {
		t.Fatalf("calls = %+v", c)
	}
}

func TestPeriodicReconcile(t *testing.T) {
	e := setup(t, nil)
	e.ix.resync = 100 * time.Millisecond
	e.ix.debounce = time.Hour
	stop := startRun(t, e)
	defer stop()
	e.write(t, "a.md", "hi")
	waitFor(t, "periodic reconcile", func() bool { return len(e.fb.ops("ingest")) == 1 })
}

func TestWatchBulkArrivalIsBatched(t *testing.T) {
	e := setup(t, nil)
	e.ix.debounce = 150 * time.Millisecond
	stop := startRun(t, e)
	defer stop()

	for i := 0; i < 45; i++ {
		e.write(t, fmt.Sprintf("bulk/n%02d.md", i), "x")
	}
	count := func() int {
		n := 0
		for _, c := range e.fb.ops("ingest") {
			n += len(c.Docs)
		}
		return n
	}
	waitFor(t, "all 45 indexed", func() bool { return count() == 45 })
	if n := len(e.fb.ops("ingest")); n > 3 {
		t.Fatalf("%d ingest calls for 45 notes, want at most 3", n)
	}
}
