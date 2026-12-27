package service

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/AnixOps/anix-control/sdk/v2compat"
	"github.com/AnixOps/anix-control/v5/internal/authn"
	"github.com/AnixOps/anix-control/v5/internal/database"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/AnixOps/anix-control/v5/internal/subscriber"
	"gorm.io/gorm"
)

// UserService 用户服务
type UserService struct {
	db *gorm.DB
}

// ErrUserNotFound is returned when a mutating user operation targets no row.
var ErrUserNotFound = errors.New("用户不存在")

// NewUserService 创建用户服务
func NewUserService() *UserService {
	return &UserService{
		db: database.Get(),
	}
}

// GetByID 根据ID获取用户
func (s *UserService) GetByID(id uint) (*model.User, error) {
	var user model.User
	err := s.db.Preload("Plan").First(&user, id).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// ActiveUsersForNodeQuery restricts a v5_user query to the users a node
// serves: the active subscribers (subscriber.Active) of the node's plan
// group, or every active subscriber when groupID is nil. The Agent Control
// user deltas read it.
func ActiveUsersForNodeQuery(db *gorm.DB, groupID *uint, now time.Time) *gorm.DB {
	query := subscriber.Active(db, now)
	if groupID != nil {
		query = query.Where("group_id = ?", *groupID)
	}
	return query
}

// UserListParams 用户列表查询参数
type UserListParams struct {
	Page     int
	PageSize int
	Email    string
	PlanID   *uint
	Status   string // all, active, expired, banned
	// OrderBy is an ORDER BY clause from v2compat.ParseListSort over
	// UserSortColumns, never request text; empty keeps the default order.
	OrderBy string
}

// UserSortColumns are the columns GET /api/v2/admin/users sorts by (the
// sort and order query values, v2compat.ParseListSort). The identity
// package's native list sorts by the same keys
// (packages/identity-platform/native), so both answer the same order.
// "traffic" is the used traffic, u + d; a user without an expiry (NULL) sorts
// last ascending.
var UserSortColumns = map[string]v2compat.SortColumn{
	"id":              {Expr: "id", Unique: true},
	"email":           {Expr: "email", Unique: true},
	"created_at":      {Expr: "created_at"},
	"expired_at":      {Expr: "expired_at", Nullable: true},
	"traffic":         {Expr: "(u + d)"},
	"transfer_enable": {Expr: "transfer_enable"},
}

// UserSortTiebreaker orders users that share a sorted value, so pages
// neither repeat nor skip a user.
const UserSortTiebreaker = "id DESC"

// UserListResult 用户列表结果
type UserListResult struct {
	Total int64          `json:"total"`
	List  []UserListItem `json:"list"`
}

// UserListItem is one user in the administrator's list: the account
// (e-mail, administrator, staff and ban flags), the subscription summary
// (plan, group, traffic, limits, reset day, expiry, balances) and the plan's
// id and name: the columns of kapi_user_directory_v1,
// kapi_subscriber_entitlement_v1 and kapi_plan_name_v1. A plan that no
// longer exists is left out. It carries no credential: the subscription
// token and proxy uuid, and the rest of the row, are read one user at a time
// from GET /api/v2/admin/users/:id. identity-platform's native list answers
// the same fields (packages/identity-platform/native/directory.go).
type UserListItem struct {
	ID                uint      `json:"id"`
	Email             string    `json:"email"`
	Balance           int64     `json:"balance"`
	CommissionBalance int64     `json:"commission_balance"`
	DeviceLimit       *int      `json:"device_limit"`
	SpeedLimit        *int64    `json:"speed_limit"`
	FlowResetTime     int64     `json:"flowResetTime"`
	TransferEnable    int64     `json:"transfer_enable"`
	U                 int64     `json:"u"`
	D                 int64     `json:"d"`
	PlanID            *uint     `json:"plan_id"`
	GroupID           *uint     `json:"group_id"`
	ExpiredAt         *int64    `json:"expired_at"`
	Banned            int       `json:"banned"`
	IsAdmin           int       `json:"is_admin"`
	IsStaff           int       `json:"is_staff"`
	CreatedAt         time.Time `json:"created_at"`
	// Plan is never loaded with the row.
	Plan *UserListPlan `gorm:"-" json:"plan,omitempty"`
}

// UserListPlan names a listed user's plan: its id and name, never the rest
// of the plan row.
type UserListPlan struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

// revokingUserFields are the user columns whose change ends the user's
// sessions: tokens issued before it stop working.
var revokingUserFields = []string{"password", "email", "is_admin", "banned"}

// UpdateUserTx updates a user in tx. When the change ends the user's
// sessions it also records the revocation and returns it; apply it with
// authn.Remember after the commit.
func UpdateUserTx(tx *gorm.DB, id uint, updates map[string]any) (*authn.Revocation, error) {
	return UpdateUserTxWithTokenVersion(tx, id, updates, 0)
}

// UpdateUserTxWithTokenVersion is UpdateUserTx for a change identity made:
// tokenVersion, when positive, is the account's new token version, so the
// revocation ends identity tokens by version rather than by time.
func UpdateUserTxWithTokenVersion(tx *gorm.DB, id uint, updates map[string]any, tokenVersion uint64) (*authn.Revocation, error) {
	reason, err := sessionEndingChange(tx, id, updates)
	if err != nil {
		return nil, err
	}
	if err := tx.Model(&model.User{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, err
	}
	if subscriber.TouchesNodeFields(updates) {
		if err := subscriber.RecordChangesTx(tx, []uint{id}, false, time.Now()); err != nil {
			return nil, err
		}
	}
	if reason == "" {
		return nil, nil
	}
	revocation := authn.UserRevocation(id, reason)
	revocation.TokenVersion = tokenVersion
	if err := authn.Write(tx, revocation); err != nil {
		return nil, err
	}
	return &revocation, nil
}

// sessionEndingChange names the first revoking field that updates actually
// changes; forms that resend unchanged values keep the user's sessions.
func sessionEndingChange(tx *gorm.DB, id uint, updates map[string]any) (string, error) {
	present := false
	for _, field := range revokingUserFields {
		if _, ok := updates[field]; ok {
			present = true
			break
		}
	}
	if !present {
		return "", nil
	}
	var current model.User
	if err := tx.Select("id", "password", "email", "is_admin", "banned").Where("id = ?", id).Take(&current).Error; err != nil {
		return "", err
	}
	was := map[string]string{
		"password": current.Password,
		"email":    current.Email,
		"is_admin": fmt.Sprint(current.IsAdmin),
		"banned":   fmt.Sprint(current.Banned),
	}
	for _, field := range revokingUserFields {
		if value, ok := updates[field]; ok && fmt.Sprint(value) != was[field] {
			return "user " + field + " changed", nil
		}
	}
	return "", nil
}

// DeleteUserTx deletes a user, its WireGuard peers and its Shadowsocks
// 2022 key in tx and records the revocation of its tokens; apply it with
// authn.Remember after the commit.
func DeleteUserTx(tx *gorm.DB, id uint) (authn.Revocation, error) {
	revocation := authn.UserRevocation(id, "user deleted")
	if err := deleteWireGuardPeers(tx, "user_id = ?", id); err != nil {
		return revocation, err
	}
	if err := tx.Where("user_id = ?", id).Delete(&model.UserSS2022Key{}).Error; err != nil {
		return revocation, err
	}
	res := tx.Delete(&model.User{}, id)
	if res.Error != nil {
		return revocation, res.Error
	}
	if res.RowsAffected == 0 {
		return revocation, ErrUserNotFound
	}
	if err := subscriber.RecordChangesTx(tx, []uint{id}, true, time.Now()); err != nil {
		return revocation, err
	}
	if err := subscriber.ForgetActivityTx(tx, id); err != nil {
		return revocation, err
	}
	return revocation, authn.Write(tx, revocation)
}

// ResetTraffic 重置用户流量. A non-empty requestID (AdminUserResetRequestID)
// applies a retried reset once, through the subscriber request ledger.
func (s *UserService) ResetTraffic(id uint, requestID string) error {
	if err := s.ensureUserExists(id); err != nil {
		return err
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		_, err := subscriber.ResetTrafficTx(tx, requestID, []uint{id}, time.Now())
		return err
	})
}

// SubscriberReissueMethod is the subscriber request ledger's method for a
// new subscription token, proxy uuid or node credentials (KernelSubscriber.ResetCredentials
// and the administrator's subscription reset).
const SubscriberReissueMethod = "reset_credentials"

// Administrator resets of one user, for AdminUserResetRequestID.
const (
	AdminUserResetTraffic   = "reset_traffic"
	AdminUserResetSubscribe = "reset_subscribe"
)

// ForwardUserResetRequestID names an administrator's subscriber traffic
// reset through the Flux-style POST /api/v2/user/reset (type 1) in the
// subscriber request ledger, so a retried request is applied once. token
// identifies the HTTP request, as for AdminUserResetRequestID. (Until
// v4.2 the forward package's native handler derived the same id; since F5d
// the kernel serves the route alone.)
func ForwardUserResetRequestID(userID uint, token string) string {
	sum := sha256.Sum256([]byte(token))
	return fmt.Sprintf("forward.reset_traffic:%d:%x", userID, sum[:12])
}

// UpdateUserOnceTx applies updates to an existing user through UpdateUserTx
// once per request id, recording it in the subscriber request ledger: a
// repeated id changes nothing and reports applied false. A user that does
// not exist is ErrUserNotFound, and nothing is recorded. The revocation, if
// any, is for authn.Remember after the commit. An empty request id applies
// every time.
func UpdateUserOnceTx(tx *gorm.DB, requestID, method string, userID uint, updates map[string]any, now time.Time) (bool, *authn.Revocation, error) {
	return updateUserOnceTx(tx, requestID, method, userID, updates, now, nil)
}

// updateUserOnceTx is UpdateUserOnceTx with before, when not nil, run ahead
// of the update, once the request is known to be new and the user to exist.
func updateUserOnceTx(tx *gorm.DB, requestID, method string, userID uint, updates map[string]any, now time.Time, before func() error) (bool, *authn.Revocation, error) {
	var previous struct{}
	seen, err := subscriber.Replay(tx, requestID, &previous)
	if err != nil || seen {
		return false, nil, err
	}
	var found []uint
	if err := tx.Model(&model.User{}).Where("id = ?", userID).Limit(1).Pluck("id", &found).Error; err != nil {
		return false, nil, err
	}
	if len(found) == 0 {
		return false, nil, ErrUserNotFound
	}
	if before != nil {
		if err := before(); err != nil {
			return false, nil, err
		}
	}
	revocation, err := UpdateUserTx(tx, userID, updates)
	if err != nil {
		return false, nil, err
	}
	return true, revocation, subscriber.Record(tx, requestID, method, userID, struct{}{}, now)
}

func (s *UserService) ensureUserExists(id uint) error {
	if id == 0 {
		return ErrUserNotFound
	}

	var user model.User
	if err := s.db.Select("id").First(&user, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrUserNotFound
		}
		return err
	}
	return nil
}
