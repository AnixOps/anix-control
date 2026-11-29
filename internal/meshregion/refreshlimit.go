package meshregion

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"

	"gorm.io/gorm"
)

// Reports that flip a node's hold or transition port state (localReportChanged)
// tell every member to rebuild. An Agent whose report flips back and forth
// would make that a refresh of all members per report, so the refresh a
// report asks for is limited per node: the first one in a window runs at once,
// later ones in the same window are folded into one more refresh at the end of
// the window (the last state is not lost: peers are rebuilt from the rows as
// they are then). A change an administrator makes is not limited.
//
// The trailing refresh of a window is a timer in memory only: a restart of the
// panel loses at most one such refresh per node. The next report that flips the
// state, or any change an administrator makes, rebuilds every member again, so
// the loss is bounded and repaired without further action.

// reportRefreshWindow is the window of the limit.
const reportRefreshWindow = 30 * time.Second

// The clock and the timer of the limit; tests replace them.
var (
	refreshClock = time.Now
	refreshAfter = func(wait time.Duration, run func()) { time.AfterFunc(wait, run) }
)

// refreshKey is a node of a database: the limit is per database, so that the
// databases of two tests (or two panels in one process) do not share it.
type refreshKey struct {
	pool *sql.DB
	node string
}

func refreshKeyOf(db *gorm.DB, nodeRef string) refreshKey {
	pool, _ := db.Statement.ConnPool.(*sql.DB)
	return refreshKey{pool: pool, node: nodeRef}
}

var refreshLimit = struct {
	sync.Mutex
	last    map[refreshKey]time.Time
	pending map[refreshKey]bool
}{last: map[refreshKey]time.Time{}, pending: map[refreshKey]bool{}}

// refreshAll tells every member to rebuild its configuration.
func refreshAll(ctx context.Context, db *gorm.DB) error {
	return change(ctx, db, func(*gorm.DB) error { return nil })
}

// reportRefresh is refreshAll for a report of nodeRef, at most once per window
// and node.
func reportRefresh(ctx context.Context, db *gorm.DB, nodeRef string) error {
	key := refreshKeyOf(db, nodeRef)
	refreshLimit.Lock()
	now := refreshClock()
	for other, at := range refreshLimit.last {
		if now.Sub(at) >= reportRefreshWindow && !refreshLimit.pending[other] {
			delete(refreshLimit.last, other)
		}
	}
	last, seen := refreshLimit.last[key]
	if !seen || now.Sub(last) >= reportRefreshWindow {
		refreshLimit.last[key] = now
		refreshLimit.Unlock()
		return refreshAll(ctx, db)
	}
	if refreshLimit.pending[key] {
		refreshLimit.Unlock()
		return nil
	}
	refreshLimit.pending[key] = true
	wait := reportRefreshWindow - now.Sub(last)
	refreshLimit.Unlock()
	refreshAfter(wait, func() {
		refreshLimit.Lock()
		delete(refreshLimit.pending, key)
		refreshLimit.last[key] = refreshClock()
		refreshLimit.Unlock()
		if err := refreshAll(context.Background(), db); err != nil {
			slog.Warn("mesh: the refresh of every member after a node's report failed", "node", nodeRef, "error", err)
		}
	})
	return nil
}
