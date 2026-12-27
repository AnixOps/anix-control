package native

import (
	"context"
	"fmt"

	kernelsubscriberv1 "github.com/AnixOps/anix-control/sdk/api/kernelsubscriber/v1"
	"github.com/AnixOps/anix-control/sdk/pluginhostsdk"
)

// UserNodeCredentialsResetRouteID is a user's reset of their own node
// credentials, POST /api/v2/user/node-credentials/reset.
const UserNodeCredentialsResetRouteID = "identity.user.node_credentials.reset.post"

// userResetNodeCreds is the user's own node credential reset, for
// ResetRequestID.
const userResetNodeCreds = "user_reset_node_credentials"

const nodeCredentialsResetLimited = "too many node credential reset attempts, please try again later"

// Node credential resets are limited like subscription resets, and counted
// apart from them.
func nodeCredentialsResetKey(userID uint64) string {
	return fmt.Sprintf("node_credentials_reset|%d", userID)
}

// ResetOwnNodeCredentials is POST /api/v2/user/node-credentials/reset: the
// signed-in user re-authenticates as for a subscription reset and Control
// replaces the credentials they connect to nodes with
// (KernelSubscriber.ResetCredentials, node_credentials; the subscription
// token is kept). The answer carries no credential.
func (s *Service) ResetOwnNodeCredentials(ctx context.Context, request pluginhostsdk.NativeRequest) (pluginhostsdk.NativeResponse, error) {
	userID := uint64(request.Principal.ActorID)
	return s.afterStepUp(ctx, request, nodeCredentialsResetKey(userID), nodeCredentialsResetLimited, func() (pluginhostsdk.NativeResponse, error) {
		_, err := s.Subscriber.ResetCredentials(ctx, &kernelsubscriberv1.ResetCredentialsRequest{
			RequestId: ResetRequestID(userResetNodeCreds, userID, s.requestToken(request)), UserId: userID, NodeCredentials: true,
		})
		if err != nil {
			return s.resetFailed("重置节点凭据失败", err)
		}
		return s.panel(map[string]any{"message": nodeCredentialsReset})
	})
}
