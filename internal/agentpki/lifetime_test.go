package agentpki_test

import (
	"testing"
	"time"

	"github.com/AnixOps/anix-control/v5/internal/agentpki"
	"github.com/AnixOps/anix-control/v5/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A node with its own lifetime gets it at enrollment and at every renewal,
// renews at two thirds of it, and the other node of the same id keeps the
// default.
func TestNodeCertificateLifetime(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, f *fixture) {
		require.NoError(t, agentpki.SetCertificateDays(t.Context(), f.db, agentpki.LifetimeRequest{
			Node: f.proxyNode(), Days: 90, CreatedBy: 1, Actor: "admin@example.com", IP: "198.51.100.1",
		}))
		var audit model.OperationLog
		require.NoError(t, f.db.Where("action = ?", agentpki.AuditActionCertificateLifetimeSet).First(&audit).Error)
		assert.Equal(t, "admin@example.com", audit.Username)
		assert.Contains(t, audit.Content, `"days":90`)

		issued, err := f.enroll(t, agentpki.Bootstrap{Node: f.proxyNode(), Secret: f.token(t, f.proxyNode(), time.Hour)})
		require.NoError(t, err)
		lifetime := 90 * 24 * time.Hour
		assert.Equal(t, f.clock.Now().Add(lifetime), leafOf(t, issued).NotAfter)
		assert.Equal(t, f.clock.Now().Add(lifetime*2/3), issued.RenewAfter)

		f.clock.Advance(lifetime * 2 / 3)
		_, csr := newCSR(t)
		renewed, err := f.pki.Renew(t.Context(), leafOf(t, issued), csr)
		require.NoError(t, err)
		assert.Equal(t, f.clock.Now().Add(lifetime), leafOf(t, renewed).NotAfter)

		other, err := f.enroll(t, agentpki.Bootstrap{Node: f.forwardNode(), Secret: f.token(t, f.forwardNode(), time.Hour)})
		require.NoError(t, err)
		assert.Equal(t, f.clock.Now().Add(agentpki.DefaultCertificateLifetime), leafOf(t, other).NotAfter)

		// Forward nodes have their own setting.
		require.NoError(t, agentpki.SetCertificateDays(t.Context(), f.db, agentpki.LifetimeRequest{Node: f.forwardNode(), Days: 30}))
		_, csr = newCSR(t)
		other, err = f.pki.Renew(t.Context(), leafOf(t, other), csr)
		require.NoError(t, err)
		assert.Equal(t, f.clock.Now().Add(30*24*time.Hour), leafOf(t, other).NotAfter)
	})
}

func TestSetCertificateDaysBounds(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, f *fixture) {
		for _, days := range []int{-1, 0, 6, 91} {
			err := agentpki.SetCertificateDays(t.Context(), f.db, agentpki.LifetimeRequest{Node: f.proxyNode(), Days: days})
			require.Error(t, err, days)
		}
		for _, days := range []int{7, 90} {
			require.NoError(t, agentpki.SetCertificateDays(t.Context(), f.db, agentpki.LifetimeRequest{Node: f.proxyNode(), Days: days}))
		}
		err := agentpki.SetCertificateDays(t.Context(), f.db, agentpki.LifetimeRequest{
			Node: f.proxyNode(), Days: 30,
		})
		require.NoError(t, err)
		missing := f.proxyNode()
		missing.ID += 100
		err = agentpki.SetCertificateDays(t.Context(), f.db, agentpki.LifetimeRequest{Node: missing, Days: 30})
		require.ErrorIs(t, err, agentpki.ErrInvalidNode)
		var count int64
		require.NoError(t, f.db.Model(&model.OperationLog{}).Where("action = ?", agentpki.AuditActionCertificateLifetimeSet).Count(&count).Error)
		assert.EqualValues(t, 3, count, "only accepted changes are audited")
	})
}

// A retired CA stays trusted until the last certificate it may have signed,
// the longest lived included, is past the renewal grace.
func TestTrustBundleCoversTheLongestLifetime(t *testing.T) {
	forEachDatabase(t, func(t *testing.T, f *fixture) {
		require.NoError(t, agentpki.SetCertificateDays(t.Context(), f.db, agentpki.LifetimeRequest{Node: f.proxyNode(), Days: agentpki.MaxCertificateDays}))
		_, err := f.enroll(t, agentpki.Bootstrap{Node: f.proxyNode(), Secret: f.token(t, f.proxyNode(), time.Hour)})
		require.NoError(t, err)
		_, err = f.authority.Rotate(t.Context())
		require.NoError(t, err)
		f.clock.Advance(25 * time.Hour)
		require.NoError(t, f.authority.Maintain(t.Context()))

		// 150 days in: the certificate ended 60 days ago and its Agent may
		// still renew it, so the CA that signed it is still trusted.
		f.clock.Advance(149 * 24 * time.Hour)
		bundle, err := f.pki.TrustBundle(t.Context())
		require.NoError(t, err)
		assert.Len(t, bundle, 2)

		f.clock.Advance(32 * 24 * time.Hour)
		bundle, err = f.pki.TrustBundle(t.Context())
		require.NoError(t, err)
		assert.Len(t, bundle, 1)
	})
}
