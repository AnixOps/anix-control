package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AnixOps/anix-control/v5/internal/authn/authntest"
	"github.com/stretchr/testify/assert"
)

// Every mesh route is an administrator's: a request without a session is
// unauthorized and a user's is forbidden, before the feature gate.
func TestKernelMeshRoutesAreAdminOnly(t *testing.T) {
	r, _ := setupTestRouter(t)
	defer teardownTestRouter(t)
	user := authntest.Token(t, 2, "user@example.com", false)
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v4/kernel/mesh/regions"},
		{http.MethodPost, "/api/v4/kernel/mesh/regions"},
		{http.MethodPut, "/api/v4/kernel/mesh/settings"},
		{http.MethodGet, "/api/v4/kernel/mesh/devices"},
		{http.MethodPost, "/api/v4/kernel/mesh/devices/1/address"},
		{http.MethodPut, "/api/v4/kernel/mesh/devices/1/subnets"},
		{http.MethodPost, "/api/v4/kernel/mesh/changes"},
		{http.MethodPost, "/api/v4/kernel/mesh/changes/1/approve"},
		{http.MethodGet, "/api/v4/kernel/mesh/names"},
		{http.MethodGet, "/api/v4/kernel/mesh/regions/1/native"},
		{http.MethodPost, "/api/v4/kernel/mesh/regions/1/native/prepare"},
		{http.MethodPost, "/api/v4/kernel/mesh/regions/1/native/activate"},
		{http.MethodPost, "/api/v4/kernel/mesh/regions/1/native/cancel"},
		{http.MethodPost, "/api/v4/kernel/mesh/regions/1/native/disable"},
		{http.MethodPost, "/api/v4/kernel/mesh/regions/1/native/members/node:proxy-1/suspend"},
		{http.MethodPost, "/api/v4/kernel/mesh/regions/1/native/members/node:proxy-1/resume"},
		{http.MethodPost, "/api/v4/kernel/mesh/regions/1/native/members/node:proxy-1/reset"},
		{http.MethodPost, "/api/v4/kernel/mesh/enrollments"},
		{http.MethodPost, "/api/v4/kernel/mesh/regions/1/rotate-secret"},
		{http.MethodPost, "/api/v4/kernel/mesh/devices/1/revoke"},
		{http.MethodGet, "/api/v4/kernel/mesh/nodes/proxy-1/local-legacy"},
		{http.MethodPost, "/api/v4/kernel/mesh/nodes/proxy-1/local-legacy"},
		{http.MethodDelete, "/api/v4/kernel/mesh/nodes/proxy-1/local-legacy/1"},
		{http.MethodGet, "/api/v4/kernel/mesh/legacy-networks/1/members"},
		{http.MethodPost, "/api/v4/kernel/mesh/legacy-networks/1/members"},
		{http.MethodPost, "/api/v4/kernel/mesh/legacy-networks/1/members/migrate-out"},
		{http.MethodPost, "/api/v4/kernel/mesh/legacy-networks/1/members/cancel-replace"},
		{http.MethodGet, "/api/v4/kernel/mesh/legacy-networks/1/progress"},
		{http.MethodGet, "/api/v4/kernel/mesh/legacy-networks/1/decommission"},
		{http.MethodPost, "/api/v4/kernel/mesh/legacy-networks/1/decommission"},
		{http.MethodPost, "/api/v4/kernel/mesh/legacy-networks/1/decommission/cancel"},
		{http.MethodPost, "/api/v4/kernel/mesh/legacy-networks/1/decommission/drop-nodes"},
	} {
		for token, want := range map[string]int{"": http.StatusUnauthorized, user: http.StatusForbidden} {
			request := httptest.NewRequest(route.method, route.path, strings.NewReader(`{}`))
			request.Header.Set("Content-Type", "application/json")
			if token != "" {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			recorder := httptest.NewRecorder()
			r.ServeHTTP(recorder, request)
			assert.Equal(t, want, recorder.Code, "%s %s", route.method, route.path)
		}
	}
}
