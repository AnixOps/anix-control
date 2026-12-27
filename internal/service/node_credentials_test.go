package service

import (
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/nodesecrets"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const oldSS2022Key = "old-user-key"

// nodeCredentialsDB holds user 7 with a stored Shadowsocks 2022 key and two
// WireGuard peers, user 8 with a peer and no key.
func nodeCredentialsDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSS2022Key{}, &model.WireGuardPeer{},
		&model.SubscriberChange{}, &model.SubscriberRequest{}, &model.IdentityRevocation{}, &model.IdentitySessionRevocation{}))
	require.NoError(t, db.Create(&[]model.User{
		{ID: 7, Email: "a@x", Token: "token-a", UUID: "uuid-a"},
		{ID: 8, Email: "b@x", Token: "token-b", UUID: "uuid-b"},
	}).Error)
	require.NoError(t, db.Create(&model.UserSS2022Key{UserID: 7, UserKey: oldSS2022Key, CreatedAt: time.Now()}).Error)
	require.NoError(t, db.Create(&[]model.WireGuardPeer{
		{ID: 1, NodeProtocolID: 10, UserID: 7, PeerIP: "10.77.0.2", PrivateKey: "private-1", PublicKey: "public-1", PresharedKey: "psk-1"},
		{ID: 2, NodeProtocolID: 20, UserID: 7, PeerIP: "10.88.0.2", PrivateKey: "private-2", PublicKey: "public-2", PresharedKey: "psk-2"},
		{ID: 3, NodeProtocolID: 10, UserID: 8, PeerIP: "10.77.0.3", PrivateKey: "private-3", PublicKey: "public-3", PresharedKey: "psk-3"},
	}).Error)
	require.NoError(t, nodesecrets.SeedForTest(db, nodesecrets.TableWireGuardPeer))
	return db
}

func rotateNodeCredentials(db *gorm.DB, requestID string, userID uint) (bool, error) {
	applied := false
	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		applied, _, err = RotateNodeCredentialsTx(tx, requestID, SubscriberReissueMethod, userID, nil, time.Now())
		return err
	})
	return applied, err
}

type nodeCredentialState struct {
	UUID, Token, Key string
	Peers            []model.WireGuardPeer
}

func nodeCredentialsOf(t *testing.T, db *gorm.DB, userID uint) nodeCredentialState {
	t.Helper()
	var user model.User
	require.NoError(t, db.Take(&user, userID).Error)
	keys, err := SS2022UserKeys(db, []uint{userID})
	require.NoError(t, err)
	var peers []model.WireGuardPeer
	require.NoError(t, db.Where("user_id = ?", userID).Order("id").Find(&peers).Error)
	for i := range peers {
		nodesecrets.ResolveWireGuardPeers(db, &peers[i])
	}
	return nodeCredentialState{UUID: user.UUID, Token: user.Token, Key: keys[userID], Peers: peers}
}

func TestRotateNodeCredentials(t *testing.T) {
	db := nodeCredentialsDB(t)
	before := nodeCredentialsOf(t, db, 7)
	other := nodeCredentialsOf(t, db, 8)

	applied, err := rotateNodeCredentials(db, "rotate:1", 7)
	require.NoError(t, err)
	require.True(t, applied)

	after := nodeCredentialsOf(t, db, 7)
	require.NotEqual(t, before.UUID, after.UUID)
	require.NotEqual(t, before.Key, after.Key)
	require.NotEmpty(t, after.Key)
	require.Equal(t, before.Token, after.Token, "the subscription token is kept")
	require.Len(t, after.Peers, 2)
	for i := range after.Peers {
		require.Equal(t, before.Peers[i].ID, after.Peers[i].ID)
		require.Equal(t, before.Peers[i].PeerIP, after.Peers[i].PeerIP, "addresses are kept")
		require.NotEqual(t, before.Peers[i].PublicKey, after.Peers[i].PublicKey)
		require.NotEqual(t, before.Peers[i].PrivateKey, after.Peers[i].PrivateKey)
		require.NotEqual(t, before.Peers[i].PresharedKey, after.Peers[i].PresharedKey)
		require.Len(t, after.Peers[i].PrivateKey, 44)
	}
	require.Equal(t, other, nodeCredentialsOf(t, db, 8), "other users are untouched")
	require.EqualValues(t, 1, countRows(t, db, &model.SubscriberChange{}, "user_id = ?", 7))

	// A retried request changes nothing.
	applied, err = rotateNodeCredentials(db, "rotate:1", 7)
	require.NoError(t, err)
	require.False(t, applied)
	require.Equal(t, after, nodeCredentialsOf(t, db, 7))
	require.EqualValues(t, 1, countRows(t, db, &model.SubscriberChange{}, "user_id = ?", 7))
}

func TestRotateNodeCredentialsWithoutAStoredKey(t *testing.T) {
	db := nodeCredentialsDB(t)
	applied, err := rotateNodeCredentials(db, "rotate:8", 8)
	require.NoError(t, err)
	require.True(t, applied)
	after := nodeCredentialsOf(t, db, 8)
	require.NotEqual(t, "uuid-b", after.UUID)
	require.Empty(t, after.Key, "the next subscription pull creates the key")

	_, err = rotateNodeCredentials(db, "rotate:missing", 99)
	require.ErrorIs(t, err, ErrUserNotFound)
	require.Zero(t, countRows(t, db, &model.SubscriberRequest{}, "request_id = ?", "rotate:missing"))
}

func TestRotateNodeCredentialsRollsBackTogether(t *testing.T) {
	db := nodeCredentialsDB(t)
	before := nodeCredentialsOf(t, db, 7)
	// Without the change log the nodes cannot hear of it: nothing changes.
	require.NoError(t, db.Migrator().DropTable(&model.SubscriberChange{}))

	_, err := rotateNodeCredentials(db, "rotate:fail", 7)
	require.Error(t, err)
	require.Equal(t, before, nodeCredentialsOf(t, db, 7))
	require.Zero(t, countRows(t, db, &model.SubscriberRequest{}, "request_id = ?", "rotate:fail"))
}
