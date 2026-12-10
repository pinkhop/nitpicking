package core_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/idgen"
	"github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/memsearch"
	"github.com/pinkhop/nitpicking/impl/golang/internal/adapters/driven/memstore"
	"github.com/pinkhop/nitpicking/impl/golang/internal/core"
	"github.com/pinkhop/nitpicking/impl/golang/pkg/nitpicking"
)

type fixedClock struct {
	now time.Time
}

func (c fixedClock) Now() time.Time {
	return c.now
}

type steppingClock struct {
	cur atomic.Int64
}

func newSteppingClock(start time.Time) *steppingClock {
	sc := &steppingClock{}
	sc.cur.Store(start.UnixMilli())
	return sc
}

func (c *steppingClock) Now() time.Time {
	ms := c.cur.Add(1000) - 1000
	return time.UnixMilli(ms).UTC()
}

type collidingSuffixIDGen struct {
	idgen.Generator
	suffixes        []string
	idx             int
	commentSuffixes []string
	cmtIdx          int
}

func (g *collidingSuffixIDGen) NewTicketSuffix() (string, error) {
	if g.idx < len(g.suffixes) {
		s := g.suffixes[g.idx]
		g.idx++
		return s, nil
	}
	return g.Generator.NewTicketSuffix()
}

func (g *collidingSuffixIDGen) NewCommentSuffix() (string, error) {
	if g.cmtIdx < len(g.commentSuffixes) {
		s := g.commentSuffixes[g.cmtIdx]
		g.cmtIdx++
		return s, nil
	}
	return g.Generator.NewCommentSuffix()
}

func newTestHarness(t *testing.T, clock core.ForReadingTime, ids core.ForGeneratingIDs) (*core.App, *memstore.Store, *memsearch.Engine) {
	t.Helper()
	store := memstore.New()
	search := memsearch.New()
	if clock == nil {
		clock = fixedClock{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	}
	if ids == nil {
		ids = idgen.Generator{}
	}
	return core.NewApp(store, search, clock, ids), store, search
}

func initAndOpen(t *testing.T, app *core.App, store *memstore.Store, root, prefix string, opts nitpicking.OpenOptions) *core.Workspace {
	t.Helper()
	store.MkdirAll(root)
	if err := app.Init(t.Context(), root, prefix); err != nil {
		t.Fatalf("Init(%q, %q) failed: %v", root, prefix, err)
	}
	ws, err := app.Open(t.Context(), root, opts)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", root, err)
	}
	t.Cleanup(func() {
		// Best-effort cleanup of test workspace handle.
		_ = ws.Close()
	})
	return ws
}
