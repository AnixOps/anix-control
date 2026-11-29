### Fixed

- Network routes: a route that allows private targets
  (`TARGET_POLICY_ALLOW_PRIVATE`, administrators' routes only) now tells
  the exit so. Control lists the route's targets in the exit's
  `Forwarding.private_targets` for the route's last transport (new
  `anixops.network.v1` field, additive), and the accepting end may dial
  exactly those addresses and ports; every other private, loopback or
  link-local destination stays refused. Before, the setting was dropped
  for network routes and a route to a LAN address behind the exit never
  connected. The exit needs an Agent that passes the list on.
