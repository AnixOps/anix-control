### Added

- Reset node credentials, next to the subscription link reset: the signed-in
  user (订阅 page, `POST /api/v2/user/node-credentials/reset`, with the same
  re-authentication and a limit of its own) and an administrator (用户 page,
  `POST /api/v2/admin/users/:id/reset-node-credentials`) replace the proxy
  UUID, the stored Shadowsocks 2022 key and the WireGuard peer keys together.
  Nodes receive the new values at once and old configurations stop working, so
  every device must update its subscription. The subscription link is kept, and
  resetting the link still changes only the link.
