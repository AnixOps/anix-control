package service

import (
	"maps"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/authn"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Node credentials are what a user's devices connect to the nodes with: the
// proxy uuid (and every credential derived from it), the stored Shadowsocks
// 2022 key and the keys of the user's WireGuard peers. The subscription
// token is not one of them: it only fetches the subscription.

// RotateNodeCredentialsTx replaces a user's node credentials in tx, once per
// request id: a new proxy uuid, a new stored Shadowsocks 2022 key when there
// is one (without one, the next subscription pull creates it) and new keys
// for the user's WireGuard peers, which keep their ids and addresses.
// updates are other changes of the v5_user row made with them; a uuid there
// is replaced. The change is recorded for the nodes in the same transaction.
// The answers and the request id are those of UpdateUserOnceTx.
func RotateNodeCredentialsTx(tx *gorm.DB, requestID, method string, userID uint, updates map[string]any, now time.Time) (bool, *authn.Revocation, error) {
	next := make(map[string]any, len(updates)+1)
	maps.Copy(next, updates)
	next["uuid"] = uuid.NewString()
	// The keys change before the v5_user row, so the change log is written
	// after the other row locks (subscriber.RecordChangesTx).
	return updateUserOnceTx(tx, requestID, method, userID, next, now, func() error {
		if err := replaceSS2022UserKeyTx(tx, userID, now); err != nil {
			return err
		}
		// A database without the peer table has no peers.
		if !tx.Migrator().HasTable(&model.WireGuardPeer{}) {
			return nil
		}
		_, err := rotateWireGuardPeersTx(tx, "user_id = ?", userID)
		return err
	})
}
