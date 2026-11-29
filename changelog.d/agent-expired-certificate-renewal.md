### Fixed

- A node that was offline longer than its Agent certificate's 7 days comes
  back by itself: `AgentEnrollment.Renew` accepts a certificate that expired
  at most 90 days ago when it is not revoked and the node is enabled, and
  issues a new one. Before, such a node needed a new enrollment token and a
  rerun of the install command. Needs the matching Agent release. An expired
  certificate still authenticates nothing else; a revoked or disabled node
  never renews. Behind an nginx gRPC edge the expired certificate is refused
  by nginx, as before.
