package native

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/AnixOps/anix-control/sdk/pluginhostsdk"
	"github.com/stretchr/testify/require"
)

// nodeReset sends a user's node credential reset and returns the answer.
func (f *resetFixture) nodeReset(t *testing.T, userID uint, body string) map[string]any {
	t.Helper()
	handler, ok := f.service.Handlers()[UserNodeCredentialsResetRouteID]
	require.True(t, ok)
	response, err := handler(context.Background(), pluginhostsdk.NativeRequest{
		RouteID: UserNodeCredentialsResetRouteID, Method: "POST", Body: []byte(body),
		Principal: pluginhostsdk.Principal{ActorID: userID},
		Metadata:  pluginhostsdk.RequestMetadata{Headers: map[string][]string{"Idempotency-Key": {"key-1"}}},
	})
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(response.Body, &decoded), "%s", response.Body)
	return decoded
}

func TestResetOwnNodeCredentialsNeedsStepUp(t *testing.T) {
	f := newResetFixture(t)
	requireRefused(t, f.nodeReset(t, 2, `{}`), "password required")
	requireRefused(t, f.nodeReset(t, 2, `{"password":"wrong"}`), "invalid password")
	requireRefused(t, f.nodeReset(t, 5, `{"password":"`+resetPassword+`"}`), "mfa code required")
	require.Empty(t, f.kernel.resets)

	answer := f.nodeReset(t, 2, `{"password":"`+resetPassword+`"}`)
	require.Equal(t, float64(0), answer["code"], "%v", answer)
	require.Equal(t, map[string]any{"message": "节点凭据已重置"}, answer["data"], "no credential is answered")
	require.Len(t, f.kernel.resets, 1)
	reset := f.kernel.resets[0]
	require.Equal(t, ResetRequestID("user_reset_node_credentials", 2, "key-1"), reset.GetRequestId())
	require.True(t, reset.GetNodeCredentials())
	require.False(t, reset.GetSubscriptionToken(), "the subscription link is kept")
	require.Equal(t, "t2", f.kernel.tokens[2])
}

// Node credential resets are counted apart from subscription resets.
func TestResetOwnNodeCredentialsHasItsOwnLimit(t *testing.T) {
	f := newResetFixture(t)
	right := `{"password":"` + resetPassword + `"}`
	for range 3 {
		requireRefused(t, f.nodeReset(t, 2, `{"password":"wrong"}`), "invalid password")
	}
	requireRefused(t, f.nodeReset(t, 2, right), "too many node credential reset attempts, please try again later")
	require.Empty(t, f.kernel.resets)

	answer, _ := f.reset(t, 2, right, nil)
	requireIssued(t, answer)
}
