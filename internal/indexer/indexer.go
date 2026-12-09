// Package indexer keeps Hindsight banks in step with the vault: a full
// reconcile at start and every few minutes, plus a debounced file watcher.
package indexer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/TonyHeadband/obsight-mcp/internal/config"
	"github.com/TonyHeadband/obsight-mcp/internal/hindsight"
	"github.com/TonyHeadband/obsight-mcp/internal/note"
	"github.com/TonyHeadband/obsight-mcp/internal/vault"
)

const (
	batchSize       = 20
	defaultDebounce = 2 * time.Second
	defaultResync   = 10 * time.Minute
	maxPending      = 200
)

type Indexer struct {
	v         *vault.Vault
	b         hindsight.Backend
	banks     map[note.Kind]string
	defaults  map[string]note.Kind
	statePath string
	log       *slog.Logger

	// mu serialises every state mutation and backend action, so Reconcile and
	// watch-triggered syncs never interleave.
	mu      sync.Mutex
	state   *State
	ensured bool

	// Overridable in tests.
	debounce time.Duration
	resync   time.Duration
	ready    chan struct{} // closed once the watcher is running
}

// New refuses a state file inside the vault, where it would be indexed and
// synced to other devices.
func New(v *vault.Vault, b hindsight.Backend, cfg *config.Config, statePath string, log *slog.Logger) (*Indexer, error) {
	if cfg.Hindsight == nil {
		return nil, errors.New("indexer needs Hindsight settings; set OBSIGHT_HINDSIGHT_URL")
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if inside, err := insideDir(v.Root, statePath); err != nil {
		return nil, fmt.Errorf("state file %s: %w", statePath, err)
	} else if inside {
		return nil, fmt.Errorf("state file %s is inside the vault; point it outside the vault folder", statePath)
	}
	st, err := LoadState(statePath)
	if err != nil {
		return nil, err
	}
	return &Indexer{
		v: v, b: b, state: st, statePath: statePath, log: log,
		banks: map[note.Kind]string{
			note.KindKnowledge: cfg.Hindsight.KnowledgeBank,
			note.KindMemory:    cfg.Hindsight.MemoryBank,
		},
		defaults: cfg.FolderDefaults,
		debounce: defaultDebounce,
		resync:   defaultResync,
	}, nil
}

// insideDir resolves symlinks in the nearest existing ancestor of p, since the
// state file's directory may not exist yet.
func insideDir(dir, p string) (bool, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return false, err
	}
	rest := ""
	cur := abs
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			abs = filepath.Join(r, rest)
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
	rel, err := filepath.Rel(dir, abs)
	if err != nil {
		return false, nil
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)), nil
}

// change is the work needed to bring one path in step with its state entry.
// doc is nil for a pure delete.
type change struct {
	rel string
	old *Entry
	new Entry
	doc *hindsight.Doc
}

// plan compares the file with its state entry; ok is false when nothing needs doing.
func (ix *Indexer) plan(rel string) (c change, ok bool, err error) {
	c.rel = rel
	if old, has := ix.state.Docs[rel]; has {
		c.old = &old
	}
	n, hash, err := ix.v.Read(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, vault.ErrIgnored),
		errors.Is(err, vault.ErrNotMarkdown), errors.Is(err, vault.ErrOutside):
		return c, c.old != nil, nil
	case err != nil:
		return c, false, err
	}
	kind := Classify(rel, n, ix.defaults)
	if kind == note.KindNone {
		return c, c.old != nil, nil
	}
	if c.old != nil && c.old.Hash == hash && c.old.Kind == kind {
		return c, false, nil
	}
	c.new = Entry{Hash: hash, Kind: kind}
	c.doc = &hindsight.Doc{ID: rel, Text: docText(n), Tags: DocTags(rel, n)}
	return c, true, nil
}

func docText(n note.Note) string {
	if n.FrontMatterOK {
		return string(n.Body)
	}
	return string(n.Raw)
}

// DocTags are the tags Hindsight docs carry; text search filters on the same set.
func DocTags(rel string, n note.Note) []string {
	author := n.Author()
	if author == "" {
		author = note.HumanAuthor
	}
	return append([]string{"author:" + author, "folder:" + topFolder(rel)}, n.Tags()...)
}

func (ix *Indexer) ensureBanks(ctx context.Context) error {
	if ix.ensured {
		return nil
	}
	if err := ix.b.EnsureKnowledgeBank(ctx, ix.banks[note.KindKnowledge]); err != nil {
		return err
	}
	if err := ix.b.EnsureMemoryBank(ctx, ix.banks[note.KindMemory]); err != nil {
		return err
	}
	ix.ensured = true
	return nil
}

func (ix *Indexer) deleteFrom(ctx context.Context, kind note.Kind, id string) error {
	if kind == note.KindMemory {
		return ix.b.DeleteMemory(ctx, ix.banks[kind], id)
	}
	return ix.b.DeleteKnowledge(ctx, ix.banks[kind], id)
}

func (ix *Indexer) send(ctx context.Context, kind note.Kind, docs []hindsight.Doc) error {
	if len(docs) == 0 {
		return nil
	}
	if kind == note.KindMemory {
		return ix.b.Retain(ctx, ix.banks[kind], docs)
	}
	return ix.b.Ingest(ctx, ix.banks[kind], docs)
}

// removeOld deletes the entry's doc from its bank, or from the old bank when
// the kind moved, and drops the entry. Callers hold mu.
func (ix *Indexer) removeOld(ctx context.Context, c change) error {
	if c.old == nil {
		return nil
	}
	if err := ix.deleteFrom(ctx, c.old.Kind, c.rel); err != nil {
		return err
	}
	delete(ix.state.Docs, c.rel)
	return ix.state.Save(ix.statePath)
}

func (ix *Indexer) syncPath(ctx context.Context, rel string) error {
	return ix.syncPaths(ctx, []string{rel})
}

// Reconcile makes one full pass. Backend failures are logged and joined into
// the returned error; failed paths stay pending for the next pass.
func (ix *Indexer) Reconcile(ctx context.Context) error {
	seen := map[string]bool{}
	if err := ix.v.Walk(func(rel string) error { seen[rel] = true; return nil }); err != nil {
		return fmt.Errorf("walk vault: %w", err)
	}
	ix.mu.Lock()
	for rel := range ix.state.Docs {
		seen[rel] = true
	}
	ix.mu.Unlock()
	paths := make([]string, 0, len(seen))
	for rel := range seen {
		paths = append(paths, rel)
	}
	return ix.syncPaths(ctx, paths)
}

// syncPaths is the one place that plans paths and talks to the backend, shared
// by Reconcile and the watcher: deletes go out one by one, upserts in batches
// of at most batchSize per bank. A failed action is logged, leaves its state
// entries unchanged and is joined into the returned error.
func (ix *Indexer) syncPaths(ctx context.Context, paths []string) error {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if err := ix.ensureBanks(ctx); err != nil {
		ix.log.Error("hindsight banks unavailable; will retry", "err", err)
		return err
	}
	sort.Strings(paths)
	paths = slices.Compact(paths)

	var errs []error
	fail := func(what string, err error) {
		ix.log.Error("index failed; will retry next pass", "what", what, "err", err)
		errs = append(errs, fmt.Errorf("%s: %w", what, err))
	}
	upserts := map[note.Kind][]change{}
	for _, rel := range paths {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c, ok, err := ix.plan(rel)
		if err != nil {
			fail(rel, err)
			continue
		}
		if !ok {
			continue
		}
		if c.old != nil && (c.doc == nil || c.old.Kind != c.new.Kind) {
			if err := ix.removeOld(ctx, c); err != nil {
				fail(rel, err)
				continue
			}
		}
		if c.doc != nil {
			upserts[c.new.Kind] = append(upserts[c.new.Kind], c)
		}
	}

	for _, kind := range []note.Kind{note.KindKnowledge, note.KindMemory} {
		cs := upserts[kind]
		for len(cs) > 0 {
			n := min(batchSize, len(cs))
			batch := cs[:n]
			cs = cs[n:]
			docs := make([]hindsight.Doc, len(batch))
			for i, c := range batch {
				docs[i] = *c.doc
			}
			if err := ix.send(ctx, kind, docs); err != nil {
				fail(fmt.Sprintf("%s batch of %d notes starting at %s", kind, len(batch), batch[0].rel), err)
				continue
			}
			for _, c := range batch {
				ix.state.Docs[c.rel] = c.new
			}
			if err := ix.state.Save(ix.statePath); err != nil {
				fail("save index state", err)
			}
		}
	}
	return errors.Join(errs...)
}

// Run reconciles, then watches the vault until ctx is cancelled.
func (ix *Indexer) Run(ctx context.Context) error {
	if err := ix.Reconcile(ctx); err != nil && ctx.Err() == nil {
		ix.log.Warn("initial reconcile incomplete", "err", err)
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("start file watcher: %w", err)
	}
	defer w.Close()
	ix.watchTree(w, "")
	if ix.ready != nil {
		close(ix.ready)
	}

	// Paths accumulate until none has changed for a debounce interval (or the
	// set reaches maxPending), then go out together so a bulk arrival becomes a
	// few batched requests rather than one per note.
	pending := map[string]bool{}
	fire := make(chan struct{}, 1)
	var quiet *time.Timer
	defer func() {
		if quiet != nil {
			quiet.Stop()
		}
	}()
	flush := func() {
		if quiet != nil {
			quiet.Stop()
		}
		if len(pending) == 0 {
			return
		}
		paths := ix.expand(w, pending)
		pending = map[string]bool{}
		if err := ix.syncPaths(ctx, paths); err != nil && ctx.Err() == nil {
			ix.log.Warn("some changes not indexed; they will retry on the next reconcile", "err", err)
		}
	}
	schedule := func(rel string) {
		pending[rel] = true
		if len(pending) >= maxPending {
			flush()
			return
		}
		if quiet != nil {
			quiet.Stop()
		}
		quiet = time.AfterFunc(ix.debounce, func() {
			select {
			case fire <- struct{}{}:
			default:
			}
		})
	}
	tick := time.NewTicker(ix.resync)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-w.Events:
			if !ok {
				return nil
			}
			if rel, ok := ix.eventPath(w, ev); ok {
				schedule(rel)
			}
		case err, ok := <-w.Errors:
			if !ok {
				return nil
			}
			ix.log.Warn("file watcher error", "err", err)
		case <-fire:
			// A timer stopped too late can leave a stale signal behind.
			if len(pending) > 0 && quiet != nil {
				flush()
			}
		case <-tick.C:
			if err := ix.Reconcile(ctx); err != nil && ctx.Err() == nil {
				ix.log.Warn("periodic reconcile incomplete", "err", err)
			}
		}
	}
}

// eventPath maps an event to the vault-relative path to sync, skipping
// ignored paths. New directories are watched immediately so files created in
// them straight away are not missed.
func (ix *Indexer) eventPath(w *fsnotify.Watcher, ev fsnotify.Event) (string, bool) {
	relOS, err := filepath.Rel(ix.v.Root, ev.Name)
	if err != nil || relOS == "." || strings.HasPrefix(relOS, "..") {
		return "", false
	}
	rel := filepath.ToSlash(relOS)
	if ix.v.Ignored(rel) {
		return "", false
	}
	if ev.Has(fsnotify.Create) {
		if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
			ix.watchTree(w, rel)
		}
	}
	// A non-.md path may be a directory; syncTarget decides.
	return rel, true
}

// expand turns pending event paths into notes to sync. A path that is not a
// .md file may be a directory that appeared, moved or vanished: include the
// notes now under it and the indexed notes that were under it.
func (ix *Indexer) expand(w *fsnotify.Watcher, pending map[string]bool) []string {
	var paths []string
	for rel := range pending {
		if strings.HasSuffix(rel, ".md") {
			paths = append(paths, rel)
			continue
		}
		if fi, err := os.Stat(filepath.Join(ix.v.Root, filepath.FromSlash(rel))); err == nil && fi.IsDir() {
			ix.watchTree(w, rel)
			_ = ix.walkFrom(rel, func(p string) error { paths = append(paths, p); return nil })
		}
		ix.mu.Lock()
		for p := range ix.state.Docs {
			if strings.HasPrefix(p, rel+"/") {
				paths = append(paths, p)
			}
		}
		ix.mu.Unlock()
	}
	return paths
}

// walkFrom visits the non-ignored .md files under folder. Symlink and
// containment checks happen later, in plan.
func (ix *Indexer) walkFrom(folder string, fn func(rel string) error) error {
	return filepath.WalkDir(filepath.Join(ix.v.Root, filepath.FromSlash(folder)), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		relOS, err := filepath.Rel(ix.v.Root, p)
		if err != nil {
			return nil
		}
		rel := filepath.ToSlash(relOS)
		if ix.v.Ignored(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(rel, ".md") {
			return fn(rel)
		}
		return nil
	})
}

// watchTree adds a watch on folder and every non-ignored directory below it;
// fsnotify is not recursive.
func (ix *Indexer) watchTree(w *fsnotify.Watcher, folder string) {
	start := filepath.Join(ix.v.Root, filepath.FromSlash(folder))
	_ = filepath.WalkDir(start, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if rel, err := filepath.Rel(ix.v.Root, p); err == nil && rel != "." && ix.v.Ignored(filepath.ToSlash(rel)) {
			return filepath.SkipDir
		}
		if err := w.Add(p); err != nil {
			ix.log.Warn("cannot watch folder; the periodic reconcile will still pick up changes", "folder", p, "err", err)
		}
		return nil
	})
}
