package meshnative

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/features"
	"github.com/AnixOps/anix-control/v5/internal/meshnative/wire"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// mergeWindow is how often at most changes make a new version (section
	// 11.3); refreshAfter is when an unchanged graph is signed again, within
	// the 30 minutes of the specification.
	mergeWindow  = time.Minute
	refreshAfter = 25 * time.Minute
	// publishEvery is how often the worker looks for changes.
	publishEvery = 10 * time.Second

	// A restored database is behind the versions and node ids that were given
	// out since its backup. The version jumps by less than half of the 2^20 a
	// member accepts at once and by far more than can have been published.
	restoreVersionJump = 1 << 18
	restoreNodeIDJump  = 1 << 16
	restoreMarkFile    = "mesh-native.restored"
)

// publishedStates are the states in which a network has a graph.
var publishedStates = []string{model.MeshNativeStatePreparing, model.MeshNativeStateActive, model.MeshNativeStateDisabling}

var (
	publishedMu     sync.Mutex
	publishedSignal = make(chan struct{})
)

// Published answers a channel that closes at the next graph version this
// process publishes. Another replica's versions do not close it: a watcher
// also looks on its own.
func Published() <-chan struct{} {
	publishedMu.Lock()
	defer publishedMu.Unlock()
	return publishedSignal
}

func announcePublished() {
	publishedMu.Lock()
	defer publishedMu.Unlock()
	close(publishedSignal)
	publishedSignal = make(chan struct{})
}

// Publish signs and stores a new graph version of the network when one is due:
// at once for the first version and for a new revocation or suspension, at
// most once a minute for other changes, and after 25 minutes without one. It
// answers whether it did. Any number of replicas may call it: a version is
// built and signed by one of them.
func Publish(ctx context.Context, db *gorm.DB, nativeID uint, now time.Time) (bool, error) {
	now = now.UTC().Truncate(time.Second)
	published := false
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		network, err := lockNetwork(tx, nativeID)
		if err != nil {
			return err
		}
		if !slices.Contains(publishedStates, network.State) {
			return nil
		}
		var previous []model.MeshNativeGraph
		if err := tx.Omit("manifest").Where("native_id = ?", nativeID).Order("version DESC").Limit(1).Find(&previous).Error; err != nil {
			return err
		}
		profiles, err := memberProfiles(tx, network)
		if err != nil {
			return err
		}
		if err := revokeDeparted(tx, network, profiles, now); err != nil {
			return err
		}
		if err := reissue(tx, network, profiles, now); err != nil {
			return err
		}
		version := network.GraphVersion
		if len(previous) == 1 {
			version = max(version, previous[0].Version)
		}
		version++
		built, err := buildContent(tx, network, profiles, version, now)
		if err != nil {
			return err
		}
		keyID, _, err := signingKey(tx, network, now)
		if err != nil {
			return err
		}
		graph := &built.graph
		graph.Version, graph.IssuedAt, graph.ValidUntil = version, unix(now), unix(now.Add(graphLifetime))
		ca, err := CASigner(ctx, tx, nativeID, keyID)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrCAUnavailable, err)
		}
		defer clear(ca)
		signed, err := graph.Sign(keyID, ca)
		if err != nil {
			return err
		}
		if len(previous) == 1 && !built.urgent() {
			age := now.Sub(previous[0].IssuedAt)
			if age < mergeWindow {
				return nil
			}
			var hashes []string
			if err := tx.Model(&model.MeshNativePage{}).Where("native_id = ? AND last_version = ?", nativeID, previous[0].Version).
				Pluck("hash", &hashes).Error; err != nil {
				return err
			}
			next := make([]string, 0, len(signed.Pages))
			for _, page := range signed.Pages {
				next = append(next, hex.EncodeToString(page.Hash[:]))
			}
			slices.Sort(hashes)
			slices.Sort(next)
			if slices.Equal(hashes, next) && age < refreshAfter {
				return nil
			}
		}
		for _, page := range signed.Pages {
			row := model.MeshNativePage{NativeID: nativeID, Hash: hex.EncodeToString(page.Hash[:]), Kind: uint8(page.Kind),
				Data: page.Data, LastVersion: version, CreatedAt: now}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "native_id"}, {Name: "hash"}},
				DoUpdates: clause.Assignments(map[string]any{"last_version": version})}).Create(&row).Error; err != nil {
				return err
			}
		}
		if err := tx.Create(&model.MeshNativeGraph{NativeID: nativeID, Version: version, Manifest: signed.Manifest,
			ManifestHash: hex.EncodeToString(signed.Hash[:]), IssuedAt: now, ValidUntil: now.Add(graphLifetime), CreatedAt: now}).Error; err != nil {
			return err
		}
		if err := markListed(tx, built, version); err != nil {
			return err
		}
		if err := tx.Model(&network).Updates(map[string]any{"graph_version": version, "updated_at": now}).Error; err != nil {
			return err
		}
		keep := version
		if len(previous) == 1 {
			keep = previous[0].Version
		}
		published = true
		return prune(tx, nativeID, keep, now)
	})
	if err != nil {
		return false, err
	}
	if published {
		announcePublished()
	}
	return published, nil
}

// markListed records the version that first lists certificates, revocations
// and suspensions.
func markListed(tx *gorm.DB, built *content, version uint64) error {
	for _, set := range []struct {
		table  any
		column string
		ids    []uint
	}{
		{&model.MeshNativeCertificate{}, "graph_version", built.listed},
		{&model.MeshNativeRevocation{}, "since", built.revocations},
		{&model.MeshNativeSuspension{}, "since", built.suspensions},
	} {
		for chunk := range slices.Chunk(set.ids, 500) {
			if err := tx.Model(set.table).Where("id IN ?", chunk).Update(set.column, version).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// prune drops what no graph or member needs any more: the pages of neither of
// the last two manifests (keep is the older one's version), graphs whose
// transition entries are gone, certificates and revocations 30 days past
// their use. The revocation of a whole node or of a key stays in the table,
// though no graph lists it any more: it also refuses new certificates.
func prune(tx *gorm.DB, nativeID uint, keep uint64, now time.Time) error {
	if err := tx.Where("native_id = ? AND last_version < ?", nativeID, keep).Delete(&model.MeshNativePage{}).Error; err != nil {
		return err
	}
	if err := tx.Where("native_id = ? AND version < ? AND valid_until < ?", nativeID, keep, now.Add(-2*transitionGrace)).
		Delete(&model.MeshNativeGraph{}).Error; err != nil {
		return err
	}
	certificates, nodes := model.MeshNativeCertificate{}.TableName(), model.MeshNativeNode{}.TableName()
	if err := tx.Where("native_id = ? AND not_after < ? AND generation < (SELECT n.generation FROM "+nodes+
		" n WHERE n.native_id = "+certificates+".native_id AND n.node_id = "+certificates+".node_id)", nativeID, now.Add(-revocationKept)).
		Delete(&model.MeshNativeCertificate{}).Error; err != nil {
		return err
	}
	return tx.Where("native_id = ? AND type = ? AND min_generation < ? AND since > 0 AND expires_at < ?", nativeID,
		wire.RevokeNode, uint32(math.MaxUint32), now).Delete(&model.MeshNativeRevocation{}).Error
}

// Publisher keeps the graphs of the native networks current.
type Publisher struct{ DB *gorm.DB }

// Run publishes due graphs until ctx ends. Without the feature it does nothing.
func (p *Publisher) Run(ctx context.Context) {
	if !features.Enabled(Feature) {
		return
	}
	ticker := time.NewTicker(publishEvery)
	defer ticker.Stop()
	for {
		if err := p.RunOnce(ctx, time.Now()); err != nil && ctx.Err() == nil {
			slog.Warn("mesh native: publishing failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce switches off the networks whose members are done switching off and
// publishes what is due; one network's failure does not stop the
// others.
func (p *Publisher) RunOnce(ctx context.Context, now time.Time) error {
	var ids []uint
	if err := p.DB.WithContext(ctx).Model(&model.MeshNativeNetwork{}).Where("state IN ?", publishedStates).Order("id ASC").Pluck("id", &ids).Error; err != nil {
		return err
	}
	var failures []error
	if err := settleDisabling(ctx, p.DB, now); err != nil {
		failures = append(failures, err)
	}
	for _, id := range ids {
		if _, err := Publish(ctx, p.DB, id, now); err != nil {
			failures = append(failures, fmt.Errorf("network %d: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

// MarkRestored records in the data directory that the database was restored:
// the next start advances the counters (ApplyRestore).
func MarkRestored(dataDir string) error {
	return os.WriteFile(filepath.Join(dataDir, restoreMarkFile), nil, 0o600)
}

// ApplyRestore advances the graph versions, node ids and certificate
// generations of a restored database past what was given out after its backup,
// when MarkRestored said so, and drops the nonces, used ones of which the
// backup may hold as unused. It runs before anything publishes or issues. A
// member's certificate is then behind its generation, and reissue signs a new
// one: the graph would not list a certificate issued since the backup.
func ApplyRestore(ctx context.Context, db *gorm.DB, dataDir string) error {
	mark := filepath.Join(dataDir, restoreMarkFile)
	if _, err := os.Stat(mark); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if db.Migrator().HasTable(&model.MeshNativeNetwork{}) {
		err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// Version 0 too: the first graph may have come after the backup.
			if err := tx.Model(&model.MeshNativeNetwork{}).Where("1 = 1").Updates(map[string]any{
				"graph_version": gorm.Expr("graph_version + ?", restoreVersionJump),
				"next_node_id":  gorm.Expr("next_node_id + ?", restoreNodeIDJump),
			}).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.MeshNativeNode{}).Where("generation < ?", math.MaxUint32-2*generationAhead).
				Update("generation", gorm.Expr("generation + ?", generationAhead)).Error; err != nil {
				return err
			}
			return tx.Where("1 = 1").Delete(&model.MeshNativeNonce{}).Error
		})
		if err != nil {
			return err
		}
	}
	return os.Remove(mark)
}
