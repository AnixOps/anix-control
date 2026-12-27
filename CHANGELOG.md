# Changelog

## Unreleased

## 5.0.19 - 2026-12-27

### Added

- Add a hosting type to nodes: `standard` or `big_cloud` (big-cloud machines that run only the Agent and forward with nftables). Dev builds only. The node page shows the relay, Agent and boot-configuration warnings, `--no-kernel` joins the install command of such a node, and DNAT rules the Agent finds on the machine are adopted as forward routes.
- Sends expiring regional address classifications to compatible mesh kernels
  through the existing Agent and device configuration paths.
- 受管接入设备发现当前池地址冲突时，可用设备令牌申请新地址。面板只分配空闲地址，并暂时保留原冲突地址，等待对端更新路由。
- Track database changes to mesh migration forwarding authority in a transactional generation fence.
- Define the configuration compiler and cross-repository digest samples for legacy-network and region-network forwarding. Preflight uses the same final network items and gateway registrations. Grants are delivered only when the administrator enables `mesh.legacy_forwarding` (off by default) and the Agent negotiates the capability.
- Add the operator key `mesh.legacy_forwarding` (default `false`, read at start). Only when it is enabled does Control negotiate mesh migration forwarding support on the current authenticated Agent stream, which must also support configuration, mesh and package reports. With it off, the capability is not answered and no grant is sent.
- Label the mesh refusal statuses reported by kernel 0.4.1 (`GET /v1/mesh`): `unencrypted_refused` and the new `handshake_refused` name the peer's underlay address, and `secret_mismatch` and `security_mismatch` now show it too; the label falls back to a no-address form when the kernel sends none. The panel only shows these statuses and offers no action to relax encryption.
- The mesh member and device lists warn about unallocated peer addresses
  observed in running regional networks. The admin API includes the addresses.
- Control now sends `waypoint_relay: true` on a node's network entry only where the node is a waypoint of a delivered custom path in that region, so custom paths work in managed deployments. Other networks and nodes are sent no value.
- `waypoint_relay` delivery pairs with kernel 0.4.0, which enables `mesh_paths` by default, and ships with the matching Control and Agent release; with an older Control or Agent, a managed node used as a waypoint of a custom path does not relay and the path falls back.
- Add the host firewall report and the kernel forwarding capability to the device network contract, so an Agent can forward with nftables without a kernel core and report the host's own forwarding rules.
- Reset node credentials, next to the subscription link reset: the signed-in
  user (订阅 page, `POST /api/v2/user/node-credentials/reset`, with the same
  re-authentication and a limit of its own) and an administrator (用户 page,
  `POST /api/v2/admin/users/:id/reset-node-credentials`) replace the proxy
  UUID, the stored Shadowsocks 2022 key and the WireGuard peer keys together.
  Nodes receive the new values at once and old configurations stop working, so
  every device must update its subscription. The subscription link is kept, and
  resetting the link still changes only the link.

### Changed

- Control installs Agent v5.0.15 on nodes (was v5.0.14).
- CI runs through the GitHub merge queue. Pull requests run the fast lane, the
  merge queue runs the full lane once per batch, and a push to `main` no
  longer re-runs CI. The single required check is now "CI summary". The
  `:edge` image is published by `edge-image.yml`, and dev builds take the
  `main` head whose "CI summary" check succeeded.
- Reserve migration route advertisements for mesh migration forwarding and keep independent boundary and LAN routes in ordinary mesh configuration. After the upgrade, ordinary configuration no longer carries the routes between legacy and region networks; they come only from forwarding grants, which stay off until `mesh.legacy_forwarding` is enabled.
- Document that migrations 0068, 0069 and 0070 cannot be undone in place: roll back by restoring the pre-upgrade backup and starting the previous release, which loses data written after the upgrade.
- Upgrade Agents before Control. A port forward that allows private targets
  (`TARGET_POLICY_ALLOW_PRIVATE`) now runs on transports of its own over its
  whole chain: hops that name no transport get `auto-private-*` transports,
  and a hop that names one gets a copy of it with the same settings and its
  own link key. Paths and other forwards keep the named transport. The exit's
  `Forwarding.private_targets` now lists only host names, private (RFC 1918,
  ULA) addresses and `100.64.0.0/10` addresses. Existing routes move when
  Control starts.
- The admin command palette finds 过境应急 (`/admin/forward/standby`) and, when
  the panel offers the mesh, 组网 (`/admin/forward/mesh`).
- 过境应急: "Prepare" is the primary action until a channel exists; the
  switches of every channel to REALITY or XHTTP are in one menu next to
  "All off".

### Fixed

- An Agent that disconnects while Control is still writing an operation to it
  now fails the operation as `NODE_OFFLINE` (retryable, "agent connection
  closed before operation ACK"), as a disconnect after the write does. It
  could be reported as `BACKEND_FAILED` with "send desired operation: ...
  agent session ended".
- Keep PostgreSQL desired configuration transactions usable on schemas without the node credential split table while keeping credential redaction in effect.
- Build and store desired configuration from one database snapshot on automatic refresh and node sync.
- Withdraw stored migration forwarding authorization when a local legacy hold preserves the mesh network membership.
- The network model refuses a path whose segments return to a node they
  already passed (`segments[i]: revisits <node> (cycle)`), so a forwarding
  path without a data-plane TTL cannot loop.
- 旧网桥接的地区网或旧网报告已撤回子网通告时，面板不再将该桥接计为在线。
- The plugin host tests that check a lifecycle operation or shutdown cancels a
  pending watchdog restart no longer fail on a slow runner: the restart timer
  no longer races the operation; the test fires the pending restart by hand
  after the operation and checks it restarts nothing (test-only fix).
- 过境应急: the bulk switch menu is labelled "批量切换" / "Switch all channels"
  for screen readers and its tooltip, instead of the page title.

### Security

- Control, the SDK and the identity module build with Go 1.26.12 (standard
  library fixes in `net/http` and `mime/multipart`), `golang.org/x/net`
  v0.64.0 and `github.com/go-openapi/swag/yamlutils` v0.27.1.
- The web frontend ships axios 1.22.0. The development tools move to fixed
  releases of `domutils` (through `htmlparser2` 12.0.0 under `postcss-html`),
  `parse5`, `postcss-selector-parser` and `semver`.
- Send old-network forwarding authorizations only to the negotiated Agent session while the recorded source generation and delivered configuration remain current. Delivery requires the administrator to enable `mesh.legacy_forwarding`, which is off by default.
- Require current Agent session and source authority at stream dispatch for mesh migration forwarding grants.
- Frontend dependencies are upgraded to fix npm audit findings. `vue-i18n` is
  raised to `^11.4.25`, with `@intlify/core-base`, `@intlify/shared`,
  `@intlify/message-compiler` and `@intlify/devtools-types` at 11.4.25
  (vue-i18n advisories GHSA-9qc3-h48f-7h96 and the escapeParameter sanitizer
  advisory). Development tooling is updated: `cross-spawn` 7.1.2, `ws` 8.23.1
  (GHSA-37g9-w4hg-h9qr), `eslint` 10.16.0 and `@eslint/config-array` 0.23.7
  (`minimatch` 11), and `glob` 15 and `editorconfig` 4 under `js-beautify`
  through package overrides. The two expiring audit waivers are removed.

## 5.0.18 - 2026-11-29

### Changed

- The subscription page warns instead of hiding the AnixOps Net downloads when
  the reverse proxy marks a request from mainland China
  (`X-AnixOps-Region: mainland`, the AnixOps-ansible default
  `control_region_mode=warn`). A `451` (block mode) still hides the files.
- Mesh: the intranet mesh runs in release builds; feature `mesh` is now
  stable, so the mesh routes no longer answer `feature_disabled` and the Agent
  negotiation offers `mesh.v1` in releases. The four default regions stay
  disabled until an administrator enables them. A node receives a mesh
  configuration only as a member of an enabled region (or while it waits for
  its region), and a legacy network is delivered only to the bridge nodes and
  delivery members registered for it, so nothing changes on a node until a
  region is enabled or a legacy network is registered.
- `TERMS.md` follows terms 2.2.1: the region clause no longer says our own
  download channels refuse requests from mainland China. Wording only.

### Fixed

- TestAgentControlServerAdvertisesTheDataPlane and the other Agent Control tests that read the manager right after the HelloAck no longer fail at random: they now wait for the session, which the server registers just after the ack by design (test-only fix, no product change).
- The protocol runtime compatibility tests no longer fail at random when two
  Agent Control fixtures drew the same node id: ids now count up within the
  test process and inherit no revision from an earlier test.
- The forward configuration push test no longer fails at random: it now waits for the snapshot counter, which is bumped just after the send, instead of reading it the instant the snapshot arrives.
- A test-only fix makes the lease tests wait for the lease elector to stop before the test's temporary database is removed.
- Release: the Release Tag workflow with `replace_unreleased` also deletes the
  old tag from its own checkout, so it can create the new tag instead of
  failing with "tag already exists" after deleting the remote one.

## 5.0.17 - 2026-11-29

### Changed

- Control installs Agent v5.0.14 on nodes (was v5.0.13).
- Migration 0062 is one-way: upgrading from a release before 5.0.16 runs it, it seals the mesh network keys in the new form and converts the stored configuration hashes to `h1:` MACs, and a program from before it opens neither. Restore a backup instead of running an older release on a migrated database; see `docs/manual-intervention.md`. It needs the root key when a value must be converted.

## 5.0.16 - 2026-11-29

### Added

- An administrator can give a node a longer Agent certificate lifetime, 7 to 90 days (default 7), for machines that stay offline for long periods: the 凭据 tab of the node page has a 证书有效期（天） field and `PUT /api/v4/kernel/agents/certificate-lifetime` sets it (audited as `agent_certificate_lifetime_set`). It applies from the node's next enrollment or renewal, for every Agent version; the trust bundle keeps retired CAs for the longest lifetime. Migration `0067_agent_cert_lifetime` adds the column to `v5_node` and `v5_forward_node`. Forward link certificates are unchanged.
- Mesh: a node that is in no region reports its platform and features with no networks (Agent #223). The report is accepted and only the platform and features are kept; it is not a member status, makes no member view and writes no warning log. A report with networks from such a node is still refused.
- Mesh: a delivered network held back because its port clashes with a kept local legacy network shows the danger warning "Conflicts with the port of a kept local legacy network" with the port and no takeover hint. A delivered network whose alert has no or an unknown reason shows "Local legacy network not managed (reason unknown)".
- Mesh: the host groups page shows which node advertises each group now (the gateway, the backup gateway or none), and notes when the gateway withholds the range because its host cannot carry it. It reads the `hostGroups` of the status each node reports; a node without it shows nothing extra.
- Mesh: alert labels for `subnets_left_out`, `advertise_withdrawn`, `ipv6_forwarding_off`, `subnet_router_lock_held` and `reverse_zones_truncated`.
- Mesh: a legacy network has a delivery set of members next to its bridge nodes (table `v5_mesh_legacy_member`, migration 0065; no key is stored in it). `GET/POST /api/v4/kernel/mesh/legacy-networks/{id}/members` lists the members and adds one node (`node_ref`, `address`) or several (`members: [{node_ref, address}]`), all or none. A member gets the legacy network item with its address and the network's `listen_port` (listen, and peers that point to the other nodes of the delivery set); it does not forward, so the item advertises nothing, its region network advertises no legacy range and it is not counted among the bridge nodes. The node must be in a region, must not bridge the network, must not be in the delivery set of another legacy network, and the port must be free on it (as for a bridge); any platform is accepted. Audited as `mesh_legacy_member_add`.
- Mesh: `POST /api/v4/kernel/mesh/legacy-networks/{id}/members/migrate-out` (`node_ref` or `node_refs`, all or none) takes nodes out of a legacy network. The node must report the network of its region running in a report received within 3 minutes (409 `legacy_migrate_region_not_running`), and a bridge is refused (400 `legacy_bridge_cannot_migrate`). The state becomes `migrating_out`, the next build leaves the item out, the node and the nodes that pointed to it are rebuilt, and the state turns `migrated` once the node's report no longer lists the network (an item with its code, or a `legacy-local*` item with its name). Audited as `mesh_legacy_member_migrate_out`. There is no way to delete a member.
- Mesh: when the node's report lists a `legacy-local*` network with the legacy network's name, the panel never delivered it and cannot withdraw it. The node is put in the delivery set first when it is not in it (at the address that network reports, or the given one), the item keeps being delivered (`phase` `replacing`), and it is withdrawn once the report no longer lists the local network and shows the item running. That needs `mesh_legacy_keep` in the report (409 `legacy_migrate_needs_keep`) and one legacy network of that name (409 `legacy_migrate_name_ambiguous`).
- Mesh: the legacy network list has a "Delivery members…" action: the members with their state (active, migrating out, migrated) and time of joining, adding one node or several, and migrating out, with a confirmation that says the node leaves the network, its legacy connections break and its Agent will not merge the local item back.
- Mesh: a node whose Agent keeps the legacy network configured by its local installer (reported as `legacy-local`, `legacy-local-2`, ...) is accepted. The network shows on the node as "Local legacy network kept" with a hint to register it under "Legacy networks"; it is not counted in region statistics, bridge online counts or the node state. A delivered network that reports the local legacy configuration unreadable shows the warning "Local legacy configuration unreadable".
- Mesh: legacy networks for a migration (`/api/v4/kernel/mesh/legacy-networks`, migration 0059). An administrator registers the name, key, mode, virtual subnet, business subnets and access addresses of an existing network; the key is stored sealed and never appears in an answer, an audit record or an error. Mesh nodes designated as bridges get the legacy network next to their home region network, and the home region network advertises the legacy ranges.
- Mesh: a legacy network warns with `legacy_bridge_insufficient` while a region has fewer than two online bridge nodes; the configuration is delivered all the same. Region, host group, full node and external bridge ranges are checked against the legacy ranges in both directions, and a bridge node cannot move or leave the mesh until its bridge is removed.
- Mesh: a "Legacy networks" section on the mesh page to register, edit and delete legacy networks and to add and remove their bridge nodes.
- Mesh: migration 0066 adds the legacy membership record (`v5_mesh_legacy_seen`) and the decommission columns of a legacy network. Each bridge report, bridge peer list and local legacy item is recorded per address (kept 30 days, written at most every 5 minutes per row).
- Mesh: `GET /admin/kernel/mesh/legacy/:id/progress` shows migrated, still-in-legacy and offline counts, the nodes that still use the legacy network and the readiness conditions (a bridge is present, all bridges report, no member remains, statistics are complete) held for 24 hours.
- Mesh: `GET` and `POST /admin/kernel/mesh/legacy/:id/decommission` and `POST .../decommission/cancel` start, inspect and cancel the decommission. While withdrawing, the network is delivered to nobody and no region advertises its ranges, without holding any node. When every node of the confirmation set has confirmed the withdrawal, the sealed secret is deleted, the members become migrated and the system writes the operation log `mesh_legacy_key_deleted` (legacy id, code and nodes, never the key). A node confirms only when its report received after the confirmation no longer lists the network and shows its home region network running, its stored desired configuration has no item of the network, and the configuration it applied (revision and hash) is that configuration; a failed apply or a restart that reports no networks never counts.
- Mesh: `POST .../decommission/drop-nodes` (`node_refs`, `confirm: true`) stops waiting for nodes of the confirmation set while the network is withdrawing, for nodes that will never confirm, and then settles at once (the key is deleted when no node is left pending). It is audited per node (`mesh_legacy_decommission_drop_node`); the web UI offers it as "Stop waiting" on the pending nodes with a dialog that states the consequences.
- Mesh: the legacy members list shows `unmanaged_reason`, the reason of the Agent alert on the network item, for a member in the replacing phase, and the web UI shows why the replacement does not end.
- Mesh: `POST .../members/cancel-replace` returns a member in the replacing phase to active.
- Mesh: the web UI has a progress and decommission sheet, a cancel-replace button, and a node picker with an optional address to replace a non-member.
- Mesh: error codes `legacy_decommission_not_ready`, `legacy_decommission_done`, `legacy_decommissioning`, `legacy_delete_not_decommissioned`, `legacy_bridge_delivered`, `legacy_region_has_legacy_nodes` and `legacy_member_address_mismatch` (409) have zh-CN and en text, as do the PR-B1 codes.
- Mesh: a legacy bridge node's platform is the `platform` its Agent reports, else the system recorded when the node joined (`v5_node.server_os`, `<os>/<arch>`), else unknown. The legacy network list shows it for each bridge (`platform`) and warns `legacy_bridge_platform_unknown` when neither source says what a bridge node runs; the item is delivered to such a node all the same.
- Mesh: assigning a bridge and changing the `listen_port` of a network that has bridges are compared with the listening ports the panel knows of the node: the enabled inbound protocols of a proxy node, the ports of a forward node (port, API, metrics), the forwarding hops planned on it, its hop ingress port and the ports the forwarding inventory reserves. A conflict is refused with 400 and names the use. Ports of the host that the panel has no row for (other services, raw configuration, temporary proxies) are not compared.
- Mesh: a managed network now carries `region_info` (the region's code, the directory of enabled regions with their subnets, and the virtual addresses of the region's border nodes) for a device whose kernel lists `mesh_region_info`, and always for Agent nodes (the Agent passes it on only to a kernel that lists the capability). It is display information only; a device without the capability gets no key, and legacy networks never have it.
- The mesh refuses a configuration in which a node would carry more than 256
  route prefixes in one network (its advertised ranges plus the host groups it
  is gateway or backup gateway of), which the kernel would reject as a whole.
  Creating or changing a host group, adding a legacy network bridge, changing a
  legacy network's business subnets and making a node a boundary node answer
  `409 mesh_route_prefixes_exceeded` with the node, the network and the count.
- Mesh: a node whose report lists the Agent feature `mesh_hold` and whose mesh network key cannot be unsealed now holds only its mesh configuration. The panel sends the mesh member as `{"hold": true}` with the usual region object and no `networks`; the other sections (protocols, users, routes, QoS) are built and pushed as usual, and the stored hash is that of the delivered bytes. Nodes that do not report `mesh_hold` keep the whole-node hold (no new snapshot). The member list shows 「组网配置暂缓中」 (`mesh_held`) while an Agent reports `held: true`.
- `anix-control mesh reseal-secrets --old-root-key <file>` re-seals both key tables and the stored desired configuration after a root key change; the nodes receive one full redelivery.
- Mesh: the setting `transition_port` (default 11012, 1024 to 65535). It differs from the region port, the responder port and every legacy `listen_port`, and the responder port and a legacy `listen_port` are refused when they equal it. A node whose legacy network comes from the machine (installer registration, a reported `legacy-local*` network, or a `legacy_network_unmanaged` alert with reason `kept` or `name_taken`) gets its region network on that port, and its peers use it too; the member view shows `on_transition_port`.
- Mesh: administrators register the names of the local legacy networks a node already runs (`GET/POST /api/v4/kernel/mesh/nodes/{node_ref}/local-legacy`, `DELETE .../local-legacy/{id}`, table `v5_mesh_node_local_legacy`, migration 0064, operation logs `mesh_local_legacy_add` and `mesh_local_legacy_remove`). A node with a registered name that is not yet entered under legacy networks, and whose Agent does not report `mesh_legacy_keep`, keeps its stored mesh section byte for byte (other sections update as usual); the member view lists the names in `held_for_local_legacy` and the page asks to enter the legacy network first. A registered node that never reported its features gets only the waiting member.
- Mesh: the legacy network list warns `legacy_port_conflict` when its listen port is another known listening port of a bridge node; the reverse proxy, temporary proxy, L2 standby and forwarding inventory ports avoid legacy listen ports and the transition port.
- Mesh: the settings page edits the responder port and the transition port.

### Changed

- Mesh: `legacy_network_unmanaged` on a delivered network is classified by its reason alone and the detail is shown only; the exact-detail matching and the old long form of the kept-network detail are removed. A missing or unknown reason is no longer read as an unreadable configuration. A kept entry is named by its `name`, then by the detail of the reason `kept`.
- Mesh: a Windows node can no longer be chosen as a host group gateway or backup gateway, because it cannot carry the group's range and yields it. Creating or changing a host group with such a node is refused with 400 `mesh_host_group_gateway_windows`; a node whose platform is unknown is still allowed. A stored host group whose gateway or backup gateway runs Windows shows the warning `gateway_windows` and is not changed. The gateway and backup gateway pickers disable Windows nodes.
- Mesh: the kernel capabilities of a node are read from the `kernel_features` array of its `mesh.status` report when the Agent sends it (Agent #224), apart from the Agent's own `features`. A report without the key is read as before. An empty `kernel_features` means the kernel status was unreadable and is treated as unknown, so it never shows the external bridge as unsupported.
- Mesh: the settings page asks for a second confirmation when the transition port or the responder port changes, because nodes switch ports and their connections are briefly asymmetric.
- Mesh: the member view (`transition_port_conflict`) and the registration of a local legacy network report another known listener on the transition port of the node; the registration is kept.
- Mesh: the refresh of every member that a node's report asks for (its hold or transition port state flipped) runs at most once per 30 seconds and node; a flip back inside the window is one more refresh at the end of it, so the last state is not lost. Changes an administrator makes are not limited.
- Mesh: a node in the delivery set of a legacy network cannot be moved out of its region or the mesh, and a legacy network that still has delivered members cannot be deleted; they leave only by migrating out.
- Mesh: a legacy network can be deleted only when it is decommissioned or has no bridge or member, and a bridge whose node still has the network delivered cannot be removed.
- Mesh: the reported local address of a kept legacy item wins when a member is added or replaced; a different given address is refused, and an address used by another node is refused.
- Mesh: a legacy bridge is online only when its report is fresh and both the legacy network item and the network of the node's home region (its id is the region code) are running, so a bridge whose region network is down no longer counts toward the bridge alerts.
- Mesh: assigning a legacy bridge is refused with 400 `legacy_bridge_platform_unknown` when neither the report nor the join record says what the node runs (it must first report with a new Agent or be recorded when it joins); a known non-Linux node is still refused with `legacy_bridge_linux_only`. A bridge node that is known not to run Linux is not given a legacy network item it never had (the region network is delivered as usual) and the list warns `legacy_bridge_platform_unsupported`. An item it already has is kept in its configuration as it is until the network is migrated out, because the Agent retires an item that is left out.
- Mesh: the name of a legacy network never changes after registration (an update with another name is refused with 400), it is unique among the legacy networks by bytes and is never the network name `mesh-<code>` of a region.
- Mesh: the form suggests a free port from 11011 that is not 11010 (region network), 11012 (transition) or 11013 (responder).
- Mesh: the local legacy networks a node keeps are classified by the reason of their alert alone; the name of a kept network is the one the entry reports, and none is taken from the text of an alert.
- Mesh: the comments and the README state that zeroing opened network keys is best effort, because Go strings and the runtime may keep copies.
- Mesh: the limit of 256 route prefixes per node in one network now also counts the routes of the node's external network bridge (`external_bridge.routes`, home network only), as the kernel does. The build of the node's configuration holds it, the save of a bridge (create or update) and of every other change checks it and answers 409 `mesh_route_prefixes_exceeded` (the message lists the advertised ranges, the external bridge routes and the host groups), and the list of held nodes counts the same way.
- Creating a mesh region, enabling it, changing its range, adding a boundary
  node and moving a node to another region (also by approving a region change)
  answer `409 mesh_route_prefixes_exceeded` when a node would carry more than
  256 route prefixes in a network, instead of leaving the node's mesh
  configuration held when it is built.
- Enabling a mesh region also counts the route prefixes of the nodes in it and
  answers `409 mesh_route_prefixes_exceeded` when one of them would carry more
  than 256, instead of leaving its mesh configuration held when it is built.
- Migration 0062 is one-way: it seals the mesh network keys in the new form and converts the stored configuration hashes to `h1:` MACs, and a program from before it opens neither (every mesh node would be held, and each node's configuration pushed again every minute). Restore a backup instead of running an older release on a migrated database; see `docs/manual-intervention.md`.
- Mesh: a legacy bridge node that is not known to run Linux is not counted online and its region network does not advertise the legacy subnets; the legacy network item itself is still delivered.
- Mesh: the suggested legacy listen port skips the saved responder and transition ports and the other known ports of the bridge nodes.
- Mesh: the design document describes the zeroing of unsealed keys as best-effort.

### Fixed

- Frontend E2E: the axe sweep of the forward route editor (copy and HA scenarios) no longer samples the Save button half way through its enable fade, which reported a flaky `color-contrast` finding. The fixture waits for the preview to finish, the button to be enabled and its transitions to end; CI also prints per-test durations with the `list` reporter.
- The Agent installer checks the host's identity as the Agent's user. Run as root, the check reported the identity as invalid, so running the same install command again without a token failed with "this host's Agent has no valid identity: a token (-t) is required".
- Mesh: Linux bridge nodes were reported as unsupported because the Agent feature `mesh_legacy_keep` was read as a kernel capability. Agent-only features are now excluded from the kernel capability checks.
- Mesh: a legacy bridge node that does not forward (known non-Linux, or platform unknown) no longer advertises the region ranges in its legacy network item either; the item is still delivered under the usual rule.
- Mesh: when the hold of a node for its local legacy network ends, or its transition port state changes, every member is told to rebuild its configuration, so the peers that point to the node follow its port.
- Mesh: a settings request without `transition_port` or `responder_port` keeps the saved value (0 is still the default).
- Mesh: a legacy network item no longer listens on the same port as the region network of its bridge node. Each legacy network has a required `listen_port` (migration 0060, 1024 to 65535, not the region network port or the responder port, unique among the legacy networks); the item's `listen` and the peers that point to the network's other bridge nodes use it, and registered peers keep the port as entered. The form suggests the first unused port from 11011.
- Mesh: the bridge counts are `bridge_alerts` (`legacy_bridge_missing` when no designated bridge of a region is online, `legacy_bridge_insufficient` with one, one `legacy_bridge_missing` without a region when no bridge is designated); `legacy_bridge_insufficient` is no longer in `warnings`. Regions without designated bridges are not alerted.
- Mesh: business subnets of a legacy network are checked against full node subnets, external bridge routes and the other legacy networks, and the range against their subnets, in both orders.
- Mesh: creating or changing a legacy network answers the same view as the list. Region and legacy network codes starting with `legacy-local` are refused. The list zeroes the opened key bytes at once. `bridge_address_conflict` warns when a report shows another peer on a bridge address. The page asks before the designated bridges of a region stay or drop below two.
- Mesh: the ids the panel delivers to a node (`delivered_ids`) skip disabled regions and the legacy networks bridged from them; the page treats a reported network as a kept local one only outside them. A delivered network held back by the name of a kept local network warns with `local_legacy_name_taken`, the Agent's text is a hint, each kept network shows whether it runs and whether the kernel refused it, and the takeover and registration hints are corrected.
- Mesh: legacy bridge nodes must run Linux. Adding a bridge is refused with 400 `legacy_bridge_linux_only` when the node's latest `mesh.status` reports a top-level `platform` other than `linux` (Agent #222); a missing `platform` counts as linux because older Agents are Linux-only builds, and no status at all is allowed. A listed network whose bridge now reports another platform carries the warning `legacy_bridge_platform_unsupported`.
- Mesh: a region with live legacy bridge or delivered member nodes can no longer be disabled.
- Mesh: migrating out checks the member state before the region and freshness checks, and one address belongs to at most one non-migrated member of a network (partial unique index).
- Migration 0063 gives each legacy network after the first one a listen port of its own. Migration 0060 had given every existing network 11011, so a node that bridged two of them listened on one port twice. By id, the first network keeps 11011 and each later one that has the same, an invalid or a reserved port gets the next free one that is not 11010, 11012 or the saved responder port (default 11013). A second run changes nothing; bridge nodes get the configuration again with the new port.
- The list of nodes held for carrying too many route prefixes now counts host
  groups as the built configuration does: a node that has not reported an
  instance id is not shown as held for its host groups.
- A node that would still exceed 256 route prefixes when its configuration is
  built (for example after a new region) keeps the configuration it has: the
  mesh configuration is held, nothing is cut, and the member shows
  `route_prefixes_exceeded` and `mesh_config_held`.
- Mesh: a device without an Agent that reads its configuration (or enrolls) while its region's network key cannot be unsealed now gets `503` with the error code `mesh_config_held`, instead of a configuration with an empty `networks` list, which a device reads as "stop this network". The answer holds no network and no key. The device keeps the configuration it has and reads again later; `401` is never used for this case.
- Mesh: the Agent feature `mesh_hold` is listed as an Agent-only name, so a bridge node that reports it is no longer flagged as `bridge_unsupported`.
- Mesh: sealed network keys are authenticated with additional data that also covers the format version and the root key's version (`v1|<kek_id>|region:<id>`), so a value whose version or key id is changed no longer opens. Migration 0062 seals every region, legacy and orphan value again in the same transaction, gives the stored desired configurations the new references (hash recomputed, revision raised by one, so each affected node gets its configuration once more), and opens each new value at once to compare it with the original; a difference fails the migration and rolls it back. At runtime only the current form opens: the unprefixed AES-GCM values of migration 0059 and the old additional data are read by migrations alone.
- Mesh: `mesh reseal-secrets` writes an operation log entry of type `mesh_secret_reseal` with the row counts and the old and new key ids, never a key.
- Mesh: a device enrollment whose region network key cannot be unsealed is answered `503` with the error code `mesh_config_held` and rolls back as a whole: the one-time enrollment credential is not used up, no device or token is written, and the device enrolls again with the same credential while it is valid, once the key opens. `401` is never used for this case, and neither the answer nor the log holds a key.
- Backup: `backup verify` (and the verification of a restore) accepts a snapshot taken before migration 0062 whose mesh network keys are still in the old sealed form (additional data without the version and the key id, or the unprefixed legacy keys of migration 0059) when the bundle's root key opens them in that form. It reports that the snapshot needs migration 0062 instead of failing with "the bundle's root.key and database are not a pair", also when the snapshot has no CA. A key the root key opens in no form still fails.
- The node page shows the Agent version the connected Agent reported, the same value as the node list. It showed `server_version`, which is only the version stored when the node joined and never updates.

### Security

- Mesh: a delivered legacy network item is withdrawn only by migrating the node out; a hold, a platform, a port clash or a changed setting never takes it from a member.
- Mesh: the sealed legacy secret is cleared once the decommission completes; the decommission operation logs never contain secrets.
- Mesh: the configuration hashes an Agent reports (`v4_kernel_node_config_status.reported_hash` and `applied_hash`) are stored as `h1:` and the HMAC-SHA256 of the hash under a key derived from the root key (label `anixops config hash mac v1`), instead of the raw hash of a document that holds network keys, which a database reader could use to guess a weak legacy network key offline. A reported hash is compared by taking the MAC of the freshly computed hash; the hash of each stored row is kept in a small in-memory cache so a verdict or a list does not unseal the keys again. The two columns are not returned by any API. Migration 0062 converts the stored values in place and fails clearly when there is a value to convert and no root key. The previous changelog entry said the delivered hash is never stored; the hash an Agent reports was, and no longer is.
- Mesh: a database backup taken before migration 0061 holds the network keys in plaintext; see `docs/manual-intervention.md`.
- Mesh: network keys are sealed in the database. Region keys (new column `secret_sealed`, migration 0061) and legacy network keys use XChaCha20-Poly1305 under keys derived from the root key, stored as `v1:<kek_id>:<base64>` with the row as additional data. The old plaintext `secret` column is cleared and never written again, and the unprefixed AES-GCM values of migration 0059 are re-sealed to the new format.
- Mesh: the stored desired configuration holds a reference to the sealed key instead of the key. The key is opened in memory only when the configuration is pushed, so the document an Agent receives is unchanged. The stored hash covers the reference form; the hash sent and compared is that of the delivered document (the wire hash, computed from the stored row), which is what the Agent checks and echoes. The delivered document and its hash are not stored as such: the hash an Agent reports is stored only as a keyed MAC of it (see the Security entry of the following release). A document without a reference has the same two hashes. Migration 0061 rewrites existing rows (no plaintext left, hash recomputed, revision raised).
- Mesh: when any network key of a node (a region's or a legacy network's) cannot be unsealed, the panel holds the node's whole mesh configuration instead of dropping that item, because the Agent retires a dropped item for good. No new desired configuration is stored (the old row stays), nothing is pushed, and a document with a corrupted reference is never sent partly. The region or legacy network is marked `secret_unavailable` and the node `mesh_config_held`. When a stored plaintext network matches no region or legacy record, migration 0061 does not fail (a failing migration would keep the panel from starting) and does not drop it: it seals the key under a new `orphan` reference kind (label `anixops mesh orphan secret v1`, additional data `orphan:<node ref>:<network id>`), logs one warning per orphan with the node and network and never the key, and the push path never opens it, so the node stays held with no snapshot sent. The next rebuild of the node replaces the row and ends the hold: a connected config.v1 Agent triggers it on Hello and every minute; the panel does not rebuild at startup, so for any other node an admin "sync node" clears the hold. `mesh reseal-secrets` re-seals orphan references too. `rootkeycheck` verifies region and legacy keys.

## 5.0.15 - 2026-11-29

### Added

- 节点: the Agent section of an offline node names when its certificate runs out: ends within two days (renews once the node is online), expired but still renewable until a date (90 days), or no longer valid and the node must be enrolled again. The `agent_certificate_expiring` alert says the same for an expired certificate, so the administrator is notified once the grace has passed.
- 访问统计: filter by transport (`transport=tcp|udp` on the admin and user destination routes). The answer splits the traffic into TCP and UDP and lists each destination's transports, and the console shows both.
- Nodes can be moved into a node group by hand, one row at a time or the
  selected rows together (移动到节点组), or taken out of every group
  (`POST /api/v4/kernel/node-groups/move`, audited per node as
  `node_group_move`). The group's join defaults are not applied; its relays
  reach the nodes at their next configuration refresh. A group's node cap
  limits joins only.
- The node list shows the node group column by default and filters by group
  (`?group=<id>`, `0` for nodes without a group; `GET /api/v4/admin/nodes`
  takes `node_group_id=0`).
- The groups tab (now 分组) lists the mesh regions as network groups next to
  the node groups: a node is in one node group and, independently, in one
  mesh region.
- 组网: node status names two more reasons the Agent holds a network back: the node kernel does not take the admission list, and the network's kind is neither managed nor legacy.
- Mesh custom paths: a waypoint without a static key in the admission
  list is marked `path_waypoint_not_admitted`. The node alert
  `paths_unsupported` is labelled. Subnet targets are IPv4 only, and the
  form now says so.
- Mesh: custom paths. An administrator can define, for one node or full
  node device of a region, the path to a peer or a private subnet through
  1 to 6 waypoints (`/api/v4/kernel/mesh/paths`, section 自定义路径 of the
  组网 page). Paths are stored by member and delivered in each network's
  `routing.paths` with the members' current addresses; a path whose member
  no longer resolves is left out and flagged, and a device without an Agent
  gets paths only when its kernel lists `mesh_paths`. The list shows the
  state the source reports for each path.
- Mesh: external network bridges (R36). A node of the mesh can advertise
  chosen addresses and subnets of another overlay network in its home
  region (`/api/v4/kernel/mesh/bridges`): its external interface, the
  routes (single addresses also inside 100.64.0.0/10 and
  fd7a:115c:a1e0::/48, private subnets outside them and outside the
  mesh's own ranges) and the members, devices and host groups allowed
  through it. The node gets the section `external_bridge` with the allow
  list expanded to current addresses. An address or segment that leaves
  an allow list is not given out again until the bridge node reports a
  list without it applied (migration 0051).
- Mesh: the intranet name list marks a name that a bridge node's gateway
  publishes for an address inside the bridge's external routes as an
  external network device (source `external`, spec section 15.12 item 5).
  The names delivered to the nodes are unchanged.
- Mesh: a local device name whose address lies inside the external
  routes of another bridge node lists those nodes (`bridged_by`), shown
  as 「经 … 桥接」 in the name list, since the traffic goes through their
  bridge. The device name form says to pick the bridge node as the
  gateway of an external network device. The design document lists every
  name source.
- Mesh: `bridged_by` lists only the bridge nodes of the gateway's own
  region, since a bridge advertises its routes only in its home region.
- Mesh: the node list marks nodes that run a network without forward secrecy (the Agent-reported `networks[].forward_secrecy` of running networks). Nothing is shown when the field is missing.
- 组网: an enrollment credential of the role 完整节点 enrolls a router or server without an Agent as a full mesh node. It gets a fixed address of its region's server segment (given on the credential and kept until it is used, or the lowest free one), which is never reclaimed, listens on TCP and UDP 11010, and advertises only the local subnets an administrator confirms in the device list (`PUT /api/v4/kernel/mesh/devices/:device_id/subnets`, audited as `mesh_device_subnets`; migration 0048).
- Mesh: a host group is warned (`gateway_instance_shared`) when another
  node of its gateway's region reports the instance id of the gateway or
  the standby gateway, since the group names its gateways by instance id.
  Nodes without a membership in that region are not counted.
- 组网: every region network is sent as a managed network with its admission list, `native_keys`: the static public keys of its member nodes, as their Agents report them, and of its enrolled devices without an Agent, which give their key at enrollment or in their first report after it and cannot change it afterwards. A new or changed key reaches the region's nodes at once. Revoking or deleting a device takes its key off the list, so the nodes refuse it at once instead of needing a new network key. The device list marks devices that have not given a key yet or report another one, and node status shows a refused peer that is not on the list (migration 0050).
- 组网: a network the node kernel holds until the admission list names its key shows as on hold, with the reason. Only a report sent with the device's current token binds its static key, a revoked device releases its key, a key a member or another device has is not bound, and a retried enrollment cannot change a bound key.
- Mesh: region directory, preferred region and automatic region choice for
  kernel 0.4 (appendix D of the mesh protocol). A credential can name a
  `preferred_region`, and the mesh settings hold a default one and the
  responder port (migrations 0055, 0056): when the device's latencies
  choose the region, the preferred region's latency counts 0.8 times, ties
  go by sort then id. Devices read the directory with a credential (not
  consumed) or a device token (`GET /api/v5/mesh/device/directory`). The
  configurations carry the `region` object (current region, basis, directory,
  the probe responder of a border node) and the per-network `region_request`
  state, for the kernel capabilities `mesh_region_probe` and
  `mesh_region_request_state` (the basis is stored, migration 0057). A
  pending region request can be withdrawn (`DELETE
  /api/v5/mesh/device/region-change`, the Agent payload
  `{"withdraw": true}`). An administrator can add an Agent node with an
  automatic region (`/api/v4/kernel/mesh/auto-members`, migration 0058):
  its reported latencies place it. A node's region suggestion is kept and
  answered as `region_suggestion` in the member and device lists.
- Mesh: node and device configurations carry the region's resolver address
  as `dns.resolver_address` (spec section 15.9.2, item 8): nodes no longer
  derive it. While a device still holds the address from before it was
  reserved, it is not delivered and the region is marked
  `resolver_address_held`; it is delivered once the device takes another
  address. Agents leave the field out for kernels that do not take it.
- Mesh: subnet requests from full nodes (R35). A full node without an
  Agent, such as a router, asks with its device token to advertise its
  local subnets (`POST /api/v5/mesh/device/subnet-request`, at most 16
  private IPv4 networks; an empty list withdraws the request). The device
  list shows the pending request, and an administrator approves it, which
  replaces the confirmed subnets under the usual overlap checks, or
  rejects it (`/api/v4/kernel/mesh/devices/:device_id/subnet-request`;
  migration 0052).
- Node groups hold their region relays (`relays`, host:port) and the
  relays' release caches (`release_caches`, https), migration 0049. The
  group's install command and a group node's enrollment command carry
  `--relay` and `--release-cache`; `install.sh` checks Control through the
  relays (one working is enough, none fails the preflight), joins through
  them and writes `GRPCRelays` and `ReleaseCaches` into the Agent's
  configuration. Nodes that already joined get the route in their desired
  configuration as `control_route` (an Agent without support ignores it).

### Changed

- `TERMS.md` follows the baseline 2.2.0: section 1 adds 「提供地区」, the
  AnixOps Net client is not offered in mainland China. A new clause, so no
  new consent is asked.
- The ANX client section of the subscription page states that the client is
  not offered in mainland China. When the reverse proxy answers the client
  route with `451`, the section says downloads are not available in this
  region instead of hiding (docs/reference/client-downloads.md, Region).
- 访问统计: the categories are finer. Updates, cloud storage, development, productivity, shopping and payments, ads and analytics and network services are their own categories, so `web` no longer hides most of the traffic; the download category keeps game content servers and torrent sites. The QoS defaults put download, update, cloud storage and developer traffic at low priority.
- The node group sheet labels its defaults as applying only to nodes that
  join later.
- Mesh: a device without an Agent gets its region network only when its
  kernel lists `mesh_native_keys` (region networks admit only the keys
  they list, which an older kernel ignores), and `dns.resolver_address`
  only with `mesh_resolver_address`. The capabilities come from the
  `features` of the enroll request or of `GET /api/v5/mesh/device/config`
  (comma separated), or else from the top-level `features` of the
  device's latest report. The device list marks an enrolled device that
  has not named `mesh_native_keys` (`native_keys_unsupported`).
- 组网: an intranet name that more than one entry has goes to the nodes with each of its addresses (R28); the kernel answers them all and marks the name. Name normalization replaces combining marks too and encodes a node's name whole before cutting it to 63 bytes. A reserved range (an old network during a migration) has the regions' prefix length. A region change request to a disabled region is refused, and approving one whose region was disabled since is refused.
- Mesh: the host group list returns `gateway_shared_with` and
  `standby_shared_with`, the nodes that report the same instance id, and the
  standby has its own warning, `standby_instance_shared`. The page names the
  nodes and explains the usual cause.
- Upgrade: a domain suffix saved earlier under `home.arpa` (or any other
  suffix outside `internal`) stops intranet names on every node as soon
  as the panel is upgraded. Open 组网 → 设置 before or right after the
  upgrade and save a suffix under `internal`, such as `mesh.internal`.
  Until then the settings, the name list and the device list say the
  names are not delivered, and the devices show no full names.
- Mesh: while the saved suffix breaks the rule, the disabled `dns`
  section carries no `resolver_address` either, so no node intercepts
  queries it would not answer. The suffix is lowercased for ASCII letters
  only, as in the client and the settings form.
- Mesh: the intranet domain suffix now follows the kernel's rule. It must
  have at least two labels and lie under `internal` (default
  `mesh.internal`). It is compared without one final dot and in
  lowercase, and has at most 172 characters. The root, any single label,
  `arpa` and everything under it (including `home.arpa`), `local` and
  everything under it, and every other domain are refused. The settings
  page explains the reason before saving. A suffix saved before this rule
  is no longer delivered: nodes get `dns.enabled: false` with no names,
  and the settings show `name_suffix_invalid` until a valid suffix is
  saved.
- 组网: intranet names use the character data of Unicode 15.1.0 from a generated table shared with the node kernel: each character takes its simple lowercase mapping (İ becomes i), and characters unassigned in that version become hyphens. A long non-ASCII name drops whole characters until its encoded label fits in 63 bytes, instead of being cut inside the encoding.
- 组网: the enrollment page states that credentials are for this platform's clients, installer and router package only; nodes of other implementations do not join a managed network directly and stay in the old network, bridged by this platform's nodes.
- Mesh: the last usable address of each region's range (for example
  `.255.254` of a /16) is the region's fixed resolver address (spec
  section 15.9.2, item 8) and is given to no node, so the device pool is
  one address smaller. The region list returns it as `resolver_address`.
  A device that held it before is marked `reserved_address`, is never
  reclaimed, and can take a pool address with "Assign new address".
- Mesh: a region range, the host group supernet, a host group segment or a
  full node's advertised subnet overlapping 100.64.0.0/10 is marked
  `shared_address_space` (spec section 15.4, coexistence with other
  overlay software). The region, settings and advertised subnet forms
  show the warning as the range is typed. Such ranges are still accepted.
- Mesh: the device pool usage counts only pool addresses, not a full
  node's fixed address nor a reserved resolver address.
- Control's `/install*` routes rate limit region relays (`grpc.relay_sources`)
  with a budget of their own (50/s, burst 200) instead of the public
  per-address one (5/s, burst 10): every install of a region reaches
  Control from its relay's address.
- `install.sh` takes any HTTP answer through a relay (TLS completed with
  Control's certificate) as the relay carrying Control; a busy Control
  (HTTP 429) is retried by the downloads instead of ruling the relay out.
  A metadata failure through a relay names the relay and Control's load
  instead of suggesting a direct request.
- With several relays, the rendered command tries each in turn for the
  script and reads it whole before bash runs it.
- An Agent zip from a release cache is installed only with its release
  signature; the signature comes from the mirror or from Control through
  the relay.
- Re-running a group's command on a node whose configuration lacks the
  route sets `GRPCRelays` and `ReleaseCaches` in place and keeps every
  other line (the Forward section, manual edits); a configuration that
  cannot be edited line by line is rewritten as before, the old one kept.
- A zip from a release cache needs OpenSSL 3 to check its signature: the
  installer requires `openssl` with `--release-cache`, and refuses the zip
  when its OpenSSL cannot verify Ed25519.
- A configuration rewritten for the route (one that cannot be edited line
  by line) keeps the node's one-line Forward section.
- Running a group's command with relays removes the route the Agent stored
  from Control (`control-route-*.json` in the stream state directory), so
  the command's route applies; Control sends its current route again over
  the stream.
- With `--relay`, `install.sh` never contacts Control directly (R34): every
  request to Control's https address goes through the first relay that
  forwards Control's https port (same port number, AnixOps-ansible
  `region_relay_control_https`); the rendered command fetches the script
  through the first relay too (`curl --connect-to`). `/install/ip` is not
  asked through a relay. With `--release-cache`, the Agent zip comes from
  the caches first, by its SHA-256.
- Re-running a group's command with relays on a node installed directly
  rewrites its configuration with the route (backup kept), so it moves
  behind the relays.
- Relay and cache ports must be plain numbers (no sign, no leading zero),
  as the installer requires.
- The `control_route` contract: an empty or missing relay list never means
  "reach Control directly"; only an explicit `direct: true`, which Control
  does not send yet, would.

### Removed

- The node tag `legacy-node` (the only tag of the nodes from before the 5.0
  Agent) is cleared (migration 0053, data only).

### Fixed

- A node that was offline longer than its Agent certificate's 7 days comes
  back by itself: `AgentEnrollment.Renew` accepts a certificate that expired
  at most 90 days ago when it is not revoked and the node is enabled, and
  issues a new one. Before, such a node needed a new enrollment token and a
  rerun of the install command. Needs the matching Agent release. An expired
  certificate still authenticates nothing else; a revoked or disabled node
  never renews. Behind an nginx gRPC edge the expired certificate is refused
  by nginx, as before.
- 组网: choosing a node's, a full node's or a device's address locks its region on PostgreSQL, so two changes at once can no longer give one address to two members; saving two full nodes' subnets at once takes turns, so overlapping subnets are refused. A full node credential keeps its address only until it expires; a region's new range clears the addresses its unused credentials keep, and deleting a region removes its unused credentials. The advertised subnets request is limited to 16 KiB.
- 组网: changing or deleting a region locks it first, so a node or device joining at the same time can no longer keep an address outside the new range or in a deleted region. Changes that choose addresses in several regions lock every region in one order, and a deadlock or serialization failure runs the change again. Giving a device its address reads the device again under the region's lock. A new region code alone keeps the addresses unused full node credentials reserve. Regions, the host group supernet and reserved ranges can no longer overlap a full node's confirmed subnets, and these changes take turns. The address locks are tested with concurrent changes on PostgreSQL in CI.
- 组网: a static key a node reports is not taken when a device or another node has it, so revoking that device always takes its key off the admission list.
- 组网: a region change request no longer locks its target region after the member or device, the order opposite to approvals and moves, so a request at the same time as a move no longer ends in a database error. Deleting a device or removing a node locks its row before its pending changes, in the order an approval takes them. A device's configuration that gives it an address uses the region as read under the lock.
- Mesh custom paths: a host group can no longer be created over a path's
  subnet target, which made the kernel refuse the source node's whole
  configuration. An explicit segment holding a target is refused, and an
  automatic segment skips it. Saving a path and creating a group take the
  same lock. A conflict that already exists is checked again at delivery:
  the path is left out and marked `path_target_in_host_group`.
- Deleting a device or removing a node from the mesh deletes every path
  that names it, so a node rejoining under the same identity does not
  inherit old paths. The audit records of both actions carry
  `paths_deleted`.
- 组网: renaming a device while it moves to another region or gets a new address no longer writes back its old region and address; each change writes only its own fields. A full node's new address locks the device before its full node record, in the order a delete takes them. A host group or name whose gateway is removed at the same time is refused instead of keeping a gateway that left the mesh.
- Mesh: a device without an Agent gets the `dns` section only when its
  kernel lists `mesh_dns`. The `features` of a configuration read are
  limited to 4 KiB and 64 names, those of an enroll request to 64 names
  (400 otherwise).
- Mesh: a bridge node's report without `externalBridge` no longer releases
  the addresses held for it. Only an explicit `null` observed after the
  bridge was removed shows the node no longer bridges; a missing value is
  unknown, as the kernel may still bridge with the old allow list. A
  report with the alert `external_bridge_unsupported` and no
  `externalBridge` counts as a node running no bridge.
  Two consecutive reports received after the removal must both show the
  release, so a late or out-of-order report cannot release alone.
  A node's report observed before the stored one is dropped, and reading
  the previous report, storing the new one and releasing holds happen
  under one lock.
  Only a report received within two minutes of the stored one counts as
  out of order (logged and counted); later, an earlier observed time is
  taken as the node's clock set back and the report is accepted.
  While a network reports `external_bridge_downgrade_residue` (old bridge
  rules may remain after a kernel downgrade), nothing held there is
  released, even with `null` or `external_bridge_unsupported`; the alert
  is shown as 外部网络桥接规则可能残留，请清理后删除记录文件.
  The alert `external_bridge_lock_held` (another process on the host holds
  the bridge lock) is labelled and, like
  `external_bridge_downgrade_residue`, releases nothing while reported:
  the holder may be an old instance that hangs with its rules in force.
- 组网: two region change requests for one member at once no longer both stay pending on PostgreSQL, and a direct move settles only changes still pending.
- Mesh: a host group whose standby reports the gateway's instance id no longer
  delivers `backup_gateway`; the kernel rejected the region's configuration
  when it equalled the gateway.
- Mesh: the shared instance id warning of a host group also counts the boundary
  nodes of other regions that are members of the gateway's region.
- 组网: the region list marks a node whose static key a device or another node has, including a repeat from before the check, instead of only writing a server log line; the node's key is written only if no other owner took it in the same statement.
- 组网: a device or node deleted while it was being moved, renamed or given an address no longer comes back. Writes to devices, regions, host groups and names now refuse a row deleted meanwhile, and a node is moved only while it is still in the mesh. A region change request locks its target region first, so the region cannot be deleted while a request for it is written. A device's configuration read just as its region is disabled answers no network.
- Mesh: the `paths_deleted` count in the `mesh_device_delete` and
  `mesh_member_remove` audit records is now the number of paths the
  deletion itself removed. Before, it was read before the deletion
  transaction.
- 组网: every change that gives an address reads its region under the region's lock, so a range changed at the same time can no longer leave a node, device or credential with an address of the old range; an enrollment by latency checks again that the chosen region is still enabled. A boundary node added while a region is created joins the new region too. A change that collided waits a short random time before it runs again. The name table's SHA-256 is checked by the tests, so the copy the node kernel uses cannot drift apart unnoticed.
- 组网迁区：网络的 `region_request` 只反映成员自己提出的申请；最近一条为管理员发起的变更、
  或目标地区已删除时为 `null`，不再下发空的地区代码。
- 组网迁区：成员撤回（设备 `DELETE /api/v5/mesh/device/region-change`、Agent 的
  `{"withdraw": true}`）只处理成员自己的申请，不再取消管理员发起的待执行移动。
- Network routes: a route that allows private targets
  (`TARGET_POLICY_ALLOW_PRIVATE`, administrators' routes only) now tells
  the exit so. Control lists the route's targets in the exit's
  `Forwarding.private_targets` for the route's last transport (new
  `anixops.network.v1` field, additive), and the accepting end may dial
  exactly those addresses and ports; every other private, loopback or
  link-local destination stays refused. Before, the setting was dropped
  for network routes and a route to a LAN address behind the exit never
  connected. The exit needs an Agent that passes the list on.
- Route detail: on an ANX route (entry and exit on the network model) the
  entry checks each target through the whole path, entry to exit to target.
  These checks were shown as the entry's own upstreams ("hop 1 has an
  upstream with an open circuit"), which read as if the entry dialed the
  target directly. They now appear under the targets ("checked end to end by
  <entry>"), the banner names them end-to-end checks and says when no target
  is reachable, the health table labels them "End to end", and they no
  longer mark the entry's dot or feed the entry latency card, which keeps
  the entry-to-next-hop link round trip.

### Security

- `anix-relay` cache: a source is compared and remembered in one canonical
  form (lower-case host, re-encoded path; a query or fragment is refused),
  so another spelling of an allowed file cannot start a new download. A
  source's learned SHA-256 is forgotten after an hour, so a replaced release
  can be fetched again.
- `anix-relay`: the per-source limits count an IPv6 /64 as one source, both
  `max_connections_per_source` and the cache's `max_requests_per_source`.
- `anix-relay` cache: new `max_connections` (1024) bounds the open
  connections from everyone together, and a response may take at most one
  minute plus twice `fetch_timeout`, so a reader that stops reading cannot
  hold a connection for ever.
- `grpc.relay_sources` refuses IPv4-mapped IPv6 ranges such as
  `::ffff:0.0.0.0/96`, which Go reads as all of IPv4: write IPv4 ranges as
  IPv4.
- `anix-relay` cache: downloads are shared per source, whatever hash each
  request asks for, and keep the file under its real SHA-256; a request
  that waited for a download slot finds a download that finished meanwhile.
  New `max_misses_per_source` (30 an hour) bounds the downloads one address
  starts, and one address never waits on as many sources as there are
  download slots.
- `grpc.relay_sources` refuses prefix lengths with a leading zero
  (`10.0.0.0/08`), which took effect as `/8` without the width check.

## 5.0.14 - 2026-11-25

### Added

- Intranet mesh addresses and names (组网, gated feature `mesh`). 节点 → 组网
  gains the sections 设备, 宿主组, 内网域名, 地区变更 and 设置:
  personal devices take an address from their region's device pool (the
  upper half of the range) that stays theirs until it has gone unused for 30
  days, and only then goes to the next device when the pool is full; host
  groups behind a gateway node take a segment of the host group range
  (10.127.0.0/16 by default, outside the regions) with an optional standby
  gateway of the same region; gateway nodes publish names for the hosts of
  their host groups and their local networks; the intranet name list shows
  every node, device and published name as `name.region-code.suffix` and
  marks duplicates; region change requests of nodes and devices are
  approved (the member moves and gets a new address) or rejected, and a
  direct move settles a pending request; the settings hold the domain
  suffix, the host group range and the reserved ranges no region may
  overlap. A gateway node moves or leaves only after its host groups and
  names change. Routes under `/api/v4/kernel/mesh/` (`summary`,
  `settings`, `devices`, `host-groups`, `device-names`, `names`,
  `changes`); tables `v5_mesh_settings`, `v5_mesh_device`,
  `v5_mesh_host_group`, `v5_mesh_device_name`, `v5_mesh_region_change`
  (migration 0046, back up the database before upgrading); audited in the
  operation log (module `mesh`).
- 组网 devices without an Agent, behind the gated feature `mesh`. 节点 →
  组网 → 设备 issues one-time enrollment credentials (hostname, a region or
  the lowest latency, 1 to 168 hours; the token is shown once and only its
  SHA-256 is stored). A device enrolls with one at
  `POST /api/v5/mesh/device/enroll` and joins as a personal device with a
  pool address; with its device token it then reads its network
  (`GET /api/v5/mesh/device/config`), sends a read-only status
  (`POST /api/v5/mesh/device/report`, answered 204) and asks to change
  region (`POST /api/v5/mesh/device/region-change`). Every read or report
  uses the address. The device list shows the reported status; a token can
  be revoked. Tables `v5_mesh_enrollment`, `v5_mesh_device_token`
  (migration 0047, back up the database before upgrading); audited (module
  `mesh`). Contract: `docs/design/mesh-regions/agent-contract.md`, section 4.
- Intranet mesh (组网, gated feature `mesh`): each region network of a
  node's configuration now carries the intranet names (`dns`: the suffix and
  every name as `name.region-code` with its address; duplicate names are
  left out and stay marked in the panel) and the host groups whose gateway's
  home is the region (`host_groups`: the segment and the instance ids of the
  gateway and the standby). The Agent's `mesh.status` may carry the node's
  `instance_id`; a host group is sent once its gateway has reported one, and
  a gateway's new instance id pushes the configuration at once. Changes to
  devices, host groups, names and the mesh settings now push the members'
  configurations too.
- Intranet mesh: a node asks for another region itself with the Agent's
  package report `mesh.region_request` (recorded as a member's pending
  change for the network manager), and a device whose pool address went to
  another device gets a new one (设备 → 分配新地址,
  `POST /api/v4/kernel/mesh/devices/{device_id}/address`, audited as
  `mesh_device_address`). The region list warns about an enabled region
  with fewer than two boundary nodes (`few_boundary_nodes`).
- Intranet mesh regions (组网), behind the gated feature `mesh` (dev builds
  only until the node kernel runs the mesh). 节点 → 组网 lists the regions
  (four defaults: 中国大陆 `cn` 10.150.0.0/16, 亚太 `apac` 10.151.0.0/16,
  欧洲 `eu` 10.152.0.0/16, 北美 `na` 10.153.0.0/16, all disabled) and the
  nodes in them. A node gets the lowest free fixed address of its region's
  server segment (the lower half of the range); a boundary node gets an
  address in every region. The desired configuration of a node in an enabled
  region carries the member `mesh` (its networks, peers and advertised
  ranges; forward secrecy always on), and every change pushes it at once.
  The node's Agent reports `mesh.status` on `mesh.v1`, shown with its
  alerts and a lost control link after three minutes. Routes under
  `/api/v4/kernel/mesh/`; tables `v5_mesh_region`, `v5_mesh_member`,
  `v5_mesh_status` (migration 0045, back up the database before upgrading);
  audited in the operation log (module `mesh`). Contract with the Agent:
  `docs/design/mesh-regions/agent-contract.md`.
- Region relay `anix-relay` (`cmd/anix-relay`, `docs/design/region-relay`):
  a machine inside a region, mainland China first, that forwards the
  region's node connections to Control byte for byte (TLS and the client
  certificate stay end to end, so the relay cannot read or forge a stream)
  and keeps a read-only cache of release files addressed by SHA-256. It has
  no web interface and no API.
- `grpc.relay_sources` (`ANIX_CONTROL_GRPC_RELAY_SOURCES`): the relays'
  addresses. Their connections must open with a PROXY v2 header, whose
  address then stands for the node's; no header is read from any other peer.
  Not combinable with `grpc.edge_proxies`. The configuration is now eleven
  operator keys.
- Temporary SOCKS5 proxies on proxy nodes. 节点 → 协议 → 临时 SOCKS5 代理
  opens a SOCKS5 proxy on an internal address of the node (10/8, 172.16/12,
  192.168/16, 100.64/10, link-local, loopback or fc00::/7; never a wildcard or
  public address) for 1 to 1440 minutes, 15 by default, so that devices of
  that network send traffic out through the node. Control generates the
  username and password and shows the password once. The node's kernel
  closes the proxy at its end time by itself; it can also be closed early.
  At most 8 open proxies per node. Routes: `GET`/`POST
  /api/v4/kernel/nodes/:id/temporary-proxies`, `DELETE
  /api/v4/kernel/nodes/:id/temporary-proxies/:proxy_id`; table
  `v5_node_temporary_proxy` (migration 0044); audited in the operation log
  (module `temporary_proxy`). The desired configuration carries the open
  proxies in `temporary_proxies`. It needs an Agent and anx-node kernel that
  run temporary proxies: an older Agent ignores the member, and a newer
  Agent on an older kernel reports the configuration as failed while a proxy
  is open.

### Changed

- Admin dashboard, monitoring, settings, notifications, security, payments, plans, users, coupons, orders, invite codes, referrals, tickets, Help Center, subscription groups, API tokens and device licenses now use formal, concise wording in Chinese and English: no spoken phrasing, no explanatory sentences, “暂无…”/“…加载失败” in place of “还没有…”/“…没有加载出来”, and no contractions. Behaviour is unchanged.
- Interface wording is formal and concise: the sign-in, registration and
  claim pages, the user portal (overview, subscription, help, tickets, plans,
  orders, site statistics), the account page, the shell and the component
  library drop spoken phrasing and explanatory sentences, in Chinese and
  English (English without contractions). Message keys and behavior are
  unchanged. The rules are in `docs/reference/frontend-design.md` ("Copy").
- Interface wording is formal and concise in the forwarding area: overview,
  routes, route editor and detail, diagnosis, forwarding nodes, DNS
  providers and entry high availability, egress routes, cross-border
  standby and reverse proxies, in Chinese and English. Hints that described
  removed engines or internal mechanisms were shortened. Message keys and
  behavior are unchanged.
- Interface wording is formal and concise on the node pages: the node list
  and node page (overview, Agent connection, deployment, traffic,
  credentials, services, logs, protocol form), join and node groups, Agent
  upgrades, entries, network, forward ports, exit policy, reachability,
  diagnostics, Reality targets, topology and lines, in Chinese and English.
  Message keys and behavior are unchanged.

### Fixed

- Intranet mesh: a device's pool address now counts as used whenever a
  mesh node reports it among its peers, so only an address really unused
  for 30 days goes to another device. Every region has the same prefix
  length, a region code ends with a letter or digit and stays while the
  region has members or devices, and the domain suffix lies under
  `internal` or `home.arpa` and keeps full names within 253 characters.
  Node names become intranet names the way the node kernel normalizes them
  (lowercase, `xn--` Punycode for other than ASCII, other characters to
  hyphens) instead of being left out. Concurrent address allocations retry
  and end in a conflict instead of a server error; two decisions on one
  region change no longer both apply; an administrator's direct move
  records the administrator. Status reports of nodes that are in no region
  are refused.

### Security

- Intranet mesh devices without an Agent: a device key no longer claims an
  existing device. A credential for a new device refuses a key another
  device has; re-enrolling a device takes a credential issued for it
  (`device_id`), and a registered key must match. A credential is claimed
  atomically, so two requests at once cannot both use it; within 10 minutes
  of a use the same credential and key may enroll again for a lost answer.
  The enrollment and region change bodies are limited to 16 KiB and the
  reported latencies are checked. A used credential stays as the record of
  its device. A region's network key can be changed
  (`POST /api/v4/kernel/mesh/regions/{id}/rotate-secret`, 更换网络密钥),
  which keeps a revoked or deleted device out. Device configurations now
  carry the intranet names, and token use is written at most once a minute.
- The PROXY v2 listener no longer clears gRPC's handshake deadline after
  reading a relay's header, so a peer that sends one byte and stays silent
  is timed out instead of holding the connection.
- `anix-relay`: Control must answer within `handshake_timeout` (30 s) of the
  node's first bytes; `max_connections_per_source` (256) bounds one node
  address; `dial_timeout` defaults to 2 s, under the Agent's 5-second wait.
  The cache refuses another hash for a source whose SHA-256 it already
  knows instead of downloading it again, bounds open requests per address
  (`max_requests_per_source`), can serve `allowed_sources` only, follows
  redirects only to the origins' hosts and `redirect_hosts`, refuses more
  reserved ranges (including NAT64 and 6to4), and keys concurrent downloads
  by hash and source.
- `grpc.relay_sources` refuses a CIDR wider than /24 (IPv6 /64).

## 5.0.13 - 2026-11-24

Installs Agent v5.0.11 on nodes (`config/AGENT_RELEASE`). Carries migration
`0043_lease_generation`: back the database up before the upgrade; rollback
is restoring that backup and the previous release.

### Changed

- Comments, documents and admin form text describe ANX only through its
  public boundary names: no private spec or roadmap references, no mechanism
  or rationale. The ANX form groups read 回落目标 / Fallback target, 用户入口 /
  User entry and 握手调优 / Handshake tuning; field names, stored settings and
  behavior are unchanged. CI step "Public wording"
  (`config/scripts/check_public_wording.sh`) keeps it that way.
- Migration `0043_lease_generation` adds `v4_kernel_lease.generation`
  (additive). Back the database up before the upgrade; a previous release
  does not open a database with this step.
- Documented and tested the accounting time of Agent traffic: a batch
  counts in the day, month and quota period in which Control applies it,
  including a batch resent after a long outage. The report window's end
  time only orders online sets. No behaviour change.

### Removed

- The memory cache's set operations (`SAdd`, `SCard`, `Expire`, `Keys`) and
  the unused `ServerService.GetUserOnlineCount`, whose pattern never matched.
- The protobuf contracts `anix.pluginhost.v1` (`sdk/api/pluginhost/v1`, the
  kernel-to-host protocol, unused since the kernel calls the built-in hosts
  directly) and `anixops.modulepki.v1` (`sdk/api/modulepki/v1`, network
  module enrollment, never served in production) are retired: their generated
  code and their lines in `contracts/proto/descriptors.golden` are gone, and
  `check_proto_golden.py` lists them as retired. The Agent contract and every
  other contract are unchanged.

### Fixed

- Each Agent control stream has one writer: heartbeat, report and
  maintenance acknowledgements are written before waiting configuration,
  user, alive-list and operation messages, and an Agent that stops reading
  its stream for 2 minutes has its session ended, so the stream's receive
  loop and the senders waiting on it no longer block until the connection
  dies (backend review ARC-001).
- A configuration snapshot an Agent could not apply for a passing reason
  (`config_apply_failed`, for example a port still in use) is sent again
  at each configuration refresh (every minute) until it applies, instead
  of waiting for a reconnect or the next configuration change. A snapshot
  the Agent refused as invalid (`config_invalid`) is not resent until the
  configuration changes.
- Leases are fenced (backend review ARC-003): a lease's generation is
  raised each time another Control process takes it, and the singleton
  work's high-risk writes (Agent upgrade campaigns, reverse proxy
  certificates, automatic Reality target switches) check holder,
  generation and expiry in their transaction, so a process that lost the
  lease writes nothing more. Lease times come from the database clock
  (PostgreSQL `now()`), not from each host's clock.
- A node's online users expire 5 minutes after its last traffic report.
  The sets used to stay in memory until the next report of the same node,
  so a node that went offline kept its users online for the device limit
  (alive list) indefinitely, outside the cache's size limit. Each node's
  set is now replaced as a whole and only by a report whose window ends no
  earlier than the current one's, so a replayed older batch no longer
  brings back users who have left, and readers never see a half-written
  set.
- The dashboard's online user count counts the users online on any node.
  It read a set nothing wrote and always showed 0.
- Concurrent sign-outs, password changes or bans of one user no longer lose
  a revocation. Writing a user's revocation bounds read the row and wrote
  it back without a lock, so on PostgreSQL a later commit could restore an
  older token version or not-before time (re-validating tokens that had
  been revoked), and two first revocations of a user could fail on the
  primary key. The row is now created if missing, locked, merged and
  updated in one transaction; the bounds only move forward.
- A node's traffic report is not counted at rate 1 when the node's rate
  cannot be read. The batch is now left unacknowledged (or acknowledged as
  `report_unavailable` to Agents that negotiated it) and counted once, at
  the node's rate, when the Agent resends it.
- A node's rate is applied to reported traffic in integer arithmetic: the
  rate to 1/1000 and the result rounded down to the byte, exactly for
  every 64-bit counter (floating point lost the last bytes of counters
  above 2^53). A user's or batch's total that would pass the 64-bit
  counters is refused with `report_counter_overflow` instead of wrapping
  to a negative number. A rate that is not a positive number counts as 1.

### Security

- An open Agent control stream is checked by Control itself, not only when
  the Agent sends a heartbeat: the client certificate is checked again
  every 30 seconds (with the 30-second revocation cache, a revoked or
  expired certificate ends the stream within a minute), and a stream that
  has sent nothing for three heartbeat intervals (60 s, or 180 s on
  forward nodes) is closed. A revocation check that fails, for example
  while the database is down, keeps the stream for at most 5 minutes after
  the last check that succeeded instead of indefinitely.
- `github.com/gorilla/websocket` moves to the upstream fix of GO-2026-6278
  (weak mask key PRNG), `v1.5.4-0.20240701034025-d67f41855da4`.
- A node's traffic report counts only for the users the node serves: the
  users of the node's plan group (every user when the node has no group),
  whether active, expired, over quota or banned. Entries for users of
  another group or unknown ids are not counted, the rest of the batch is,
  and the agent-control log records the node, batch id and user ids with
  reason `traffic_user_not_served`. Traffic of a user moved to another
  group is counted only if it reaches Control before the move.

## 5.0.12 - 2026-11-23

### Removed

- `plugins.control_host_runtime_dir` (2026-11 slimming, class C1c-3): no
  package host uses a socket any more, so the key is ignored (a start that
  finds it set says so). `scripts/install.sh` drops it from `config.yaml` and
  no longer creates `runtime/plugin-hosts/`. Upgrade notes in
  [`docs/UPGRADE.md`](docs/UPGRADE.md#upgrading-to-the-release-after-5011-package-hosts-use-no-sockets).

## 5.0.11 - 2026-11-22

### Added

- `source_url` (default `https://github.com/AnixOps/anix-control`): the source
  code address the sign-in page and the account menu link to, the AGPL-3.0
  offer of the source to the panel's users. An operator who runs modified
  code points it at their own repository. `GET /api/v4/public/config` returns
  it.
- `internal/quota`: the check before a new user (identity platform
  `CreateSubscriber`) or node (manual node, node group join, forward node) is
  created. The community edition sets no check, so nothing is limited; a test
  fails if public code ever sets one. The commercial edition sets it from its
  license.
- `web/src/extensions`: the routes and menu items the commercial edition adds
  to the web app. Empty in the community edition.
- `LICENSING.md` states what the community and commercial editions contain,
  the license timeline (5.0.x stays MIT; the community edition moves to
  AGPL-3.0 in 5.1) and four public commitments. `CLA.md`, `CONTRIBUTING.md`
  and `NOTICE` (the V2Board MIT notice) are new. A "CLA" workflow checks that
  the author of a pull request is listed in `.github/cla-signatures.txt`. No
  runtime change; the repository is still MIT until the 5.1 switch.
- Reachability probe (`internal/reachprobe`): mark proxy nodes as domestic
  or overseas vantages (`PUT /api/v4/kernel/reach/vantages`, audited), and
  every 10 minutes their Agents (5.0.9+, `reach.probe`) open and close a TCP
  connection to the enabled protocol ports of every other node. Control keeps
  the latest answer per vantage and node (migration `0039_reach_probes`) and
  `GET /api/v4/kernel/reach` answers each node's status: `ok`,
  `region_unreachable` (reachable from overseas only), `overseas_unreachable`,
  `unreachable` or `unknown`. The node list shows it in a 可达性 column.

### Removed

- Code with no runtime caller (2026-11 slimming, `docs/audit/slim-2026-11.md`):
  about 40 unused functions, the never-installed node secure logger, and the
  undocumented `cmd/migrate` XBoard importer.
- `POST /api/v2/user/telegram/unbind` and `POST /api/v2/user/telegram/notify`,
  which only ever answered "not implemented"; they now answer 404. Members
  unbind with `DELETE /api/v4/user/telegram` or the bot's `/unbind`.
- The `/metrics` counters `anixops_control_requests_total`,
  `anixops_control_requests_success_total` and `anixops_control_requests_error_total`, which
  nothing incremented (always 0).
- The flux forwarding models (tables dropped by 0028 in 4.2) and the always
  empty `legacy_rules` and `tunnels` of a forward node's desired
  configuration: each forward node gets one new configuration revision after
  the upgrade, with the same content for its Agent.
- The Agent plugin dispatcher (`KernelOperationBridge`) and its plugin
  lifecycle queue, retry and reconcile code, which a constant kept off since
  5.0.0-rc.1. Node assignments and Agent configuration changes keep recording
  the desired state, as before; deleting an assignment of an inactive plugin
  still removes it at once. The "Control to Agent Process E2E" tag gate,
  which exercised only that dispatcher, is gone; the real-Agent
  "Cross-Repo E2E" stays.
- Code that nothing reached (2026-11 slimming, class B2): the Control
  dependency lifecycle plans (never queued), the cohort advance and generation
  rollback of package rollouts (never wired), and the topology observed-state
  write-back left from the topology API removed in 5.0.0. Operation views drop
  the never-set `topology_*` fields. The tables stay until a later migration.
- The package WebUI extension system (2026-11 slimming, class B3): the
  extension catalog `GET /api/v3/extensions` and its bundle asset route
  (both 404 now), the browser extension runtime and the 扩展 menu group, the
  package builder's bundle support, and the forward package's only bundle,
  a page that linked to the core forwarding pages. The admin app reads
  `GET /api/v3/capabilities` instead (`forward.v4` opens the forwarding
  pages, under the same conditions as before).
- The remote module runtime (2026-11 slimming, class B4), which production
  never enabled: the mTLS module listener, module enrollment
  (`/api/v4/kernel/modules/enrollment-tokens`, `trust-bundle`, `runtimes`
  now 404; `anix-control module token|runtime` gone), the module SDK's
  remote mode, the `module_certificate_expiring` alert, `Dockerfile.module`,
  the Compose and Helm module files and their CI smokes. The seven
  `module_runtime.*` runtime keys are ignored with a warning; the kernel CA
  that signs Agent certificates, its key and its rotation are unchanged.
- The tables of the removed features (2026-11 slimming): migration
  `0042_drop_topology_and_plugin_leftovers` drops the seven
  `v3_kernel_topology*` tables, the two `v3_kernel_plugin_lifecycle_plan*`
  tables, `v3_kernel_plugin_webui_asset`, `v4_kernel_module_enrollment`,
  `v4_kernel_module_certificate` and `v4_kernel_plugin_runtime`, and the
  seven `topology_*` and `lifecycle_plan_*` columns of `v3_kernel_operation`.
  Irreversible: back the database up first. Upgrade notes in
  [`docs/UPGRADE.md`](docs/UPGRADE.md#the-tables-of-the-removed-features-are-dropped).
- The standalone package host (2026-11 slimming, class C1c-1b):
  `anix-control package-host <id>`, `packages/builtin/cmd/package-host`, the
  subprocess launcher, the full package format with host binaries (the
  builder makes the slim built-in set only) and the import of
  `identity-platform` from `plugins.identity_bootstrap_package_dir`, which
  every binary now ignores. A plain `go build` without `make build` installs
  no package and logs a warning. Upgrade notes in
  [`docs/UPGRADE.md`](docs/UPGRADE.md#the-standalone-package-host-and-the-full-package-format-are-gone).
- The gRPC transport between the kernel and the built-in package hosts
  (2026-11 slimming, class C1c-2a): the per-host Unix socket, the
  `pluginhost.v1` server in `sdk/pluginhostsdk` (`NewServer`, `ServerConfig`,
  `HostServerOptions`, `RecoveryServerOptions` and the response envelope
  limits) and the kernel's gRPC host client. The kernel calls each package's
  `pluginhostsdk.Package` directly; packages hand it over through
  `modulesdk.InProcess.Ready`. Requests, WebSockets, migrations, health, the
  response limit and panic isolation behave as before. The Agent transport
  (`anix.agent.v1`, enrollment, the gRPC listener and its certificates) is
  unchanged. `plugins.control_host_runtime_dir` is still read but no longer
  used; it is retired in a later step.
- The package bridge socketpair (2026-11 slimming, class C1c-2b): each host
  reaches its bridge session and the kernel contracts (KernelIdentity,
  KernelOrder, KernelSettings and the others) through an in-process
  connection instead of gRPC over a Unix socketpair.
  `packagebridgesdk.DialFile` and `Client.Close` are replaced by
  `packagebridgesdk.NewClient`, and `modulesdk.InProcess.Bridge` is a
  `grpc.ClientConnInterface`. Capabilities, fencing, limits and the bridge
  behaviour are unchanged; the Agent transport is unchanged.
- `install.sh` no longer migrates or detects the `/opt/v2board`,
  `/usr/local/v2board` and `v2board.service` layouts: the `preflight` and
  `migrate` commands, a `rollback` without `--version`, `--plan` and the
  `bin/v2board` link are gone (`update` deletes the link), as are the
  `V2BOARD_*` environment variables of the installer and the scripts, and
  `docs/guide/control-migration.md`. `deploy_panel.sh`,
  `scripts/migrate_latest_sqlite_to_postgres.sh` and `sqlite2postgres` no
  longer look for `v2board.service`, `/opt/v2board` or `/etc/v2board`, and
  `config/scripts/v2board.service` is deleted.

### Changed

- The built-in package hosts run inside the Control process (2026-11
  slimming, class C1a) instead of as twelve `anix-control package-host <id>`
  child processes. Requests, the package bridge, migrations, health,
  restarts and the 内置包 page work as before; a panic while a host starts,
  in its background work or in a request ends only that host or request.
  Upgrade notes in
  [`docs/UPGRADE.md`](docs/UPGRADE.md#the-built-in-package-hosts-run-inside-control).
- The generated API document is committed once, as `docs/docs.go`
  (`docs/swagger.json` and `docs/swagger.yaml` are gone), and CI fails when
  it is out of date. `/swagger/doc.json` now comes from the binary, so binary
  installs serve it too, and it matches the current routes.
- The "CLA" check now covers every commit author of a pull request, not only
  the pull request author, accepts new signature lines only for the pull
  request author, and rejects removed or changed signatures
  (`.github/scripts/check_cla.py`, with a self-test). `CLA.md` documents the
  rules. `docs/audit/commercial-5.1.md` records the 5.1 licensing decisions,
  the evidence of each step and how each public commitment is enforced.
- The names Control kept from V2Board, the project it was forked from, are
  gone ([`docs/BRAND_MIGRATION.md`](docs/BRAND_MIGRATION.md), upgrade notes
  in [`docs/UPGRADE.md`](docs/UPGRADE.md)):
  - `/metrics` names its metrics `anixops_control_*` instead of `v2board_*`.
  - The default SQLite file is `config/data/control.db`, no longer
    `config/data/v2board.db`. `install.sh update` writes the old file into a
    SQLite configuration that names none, so the panel keeps its data.
  - The browser keeps the theme choice under `app.theme`.
  - CI's PostgreSQL databases are `anix_control_test`,
    `anix_control_migration_test` and `anix_control_restore_rehearsal`, and
    the Agent checkout is `anix-agent`; the Agent archives of the dev and
    hotfix releases no longer carry the `V2bX` link.
- Wording follows the AnixOps Design neutral terminology
  (`guidelines/terminology.md`): the VLESS + Reality template description,
  the ANX bare port help text on the node form and code comments describe
  network behaviour neutrally. CI runs a "Neutral terminology" check.
  `TERMS.md` follows the baseline 2.1.2 (wording in section 5 only, no new
  consent).
- PostgreSQL is the default database. A configuration file without a
  database driver now means PostgreSQL (`127.0.0.1:5432`, role and database
  `anix_control`), no longer SQLite; SQLite needs `database.driver: sqlite`
  and suits trials only. Control never falls back to SQLite: when PostgreSQL
  cannot be reached it stops with the server it tried and how to configure
  it. The `database.*` keys are operator keys again, no longer deprecated.
- `install.sh install` asks for PostgreSQL (`--database-dsn`); without it
  the install stops, and at a terminal it first asks whether to use SQLite.
  `--sqlite` chooses SQLite. `install.sh update` writes `driver: sqlite` for
  an install that ran SQLite without a driver, so it keeps its database.
  Configurations that name their driver (PostgreSQL or SQLite) are
  unchanged.
- Shadowsocks 2022 server keys are stored instead of computed: migration
  `0041_ss2022_server_keys` stores, for every 2022 protocol without a
  `server_key`, the key earlier releases computed from its node's creation
  time, so clients keep their key; Control no longer computes keys. A new or
  edited Shadowsocks 2022 protocol needs a `server_key`: the admin form fills
  a random one of the cipher's length. Upgrade notes in
  [`docs/UPGRADE.md`](docs/UPGRADE.md#shadowsocks-2022-server-keys-are-stored).
- The 51 tables Control kept from V2Board lose the `v2_` prefix: migration
  `0040_table_prefix` renames them to `v5_` (`v2_user` is `v5_user`), with
  their `idx_` indexes and, on PostgreSQL, the constraints and id sequences
  named after them; the node secret split's records follow. Data, columns,
  grants and the kernel API views stay. The official packages adopt the new
  names. Upgrade notes in [`docs/UPGRADE.md`](docs/UPGRADE.md#table-names-lose-the-v2_-prefix).
- `sqlite2postgres` refuses a SQLite source whose schema is behind the
  program's, instead of skipping the tables a later migration renamed.

## 5.0.10 - 2026-11-18

Installs Agent 5.0.8 on nodes (passes revoked ANX devices to anx-node
0.1.0-alpha.24).

### Changed

- Revoking an ANX device takes effect on the nodes within a minute instead of
  when its license runs out. While ANX licensing is on, the anx inbound gets
  `license_revoked` (`<user_id hex>:<device_id hex>` of each revoked device
  whose last license has not expired), so nodes that require a license drop
  the device and refuse it. The same device under another account keeps
  working. Needs an Agent and anx-node that know the field; older ones ignore
  it.

## 5.0.9 - 2026-11-15

Installs Agent 5.0.7 on nodes (firewalls egress relay ports to the route's
source nodes).

### Added

- An egress route's relays only accept its source node. Every exit (the main
  one and the fallbacks) gets `allow` with the source node's host and the
  public address it joined from, and Agent 5.0.7+ drops every other address
  on the relay port. Older Agents ignore it and leave the port open.

## 5.0.8 - 2026-11-15

Installs Agent 5.0.6 on nodes (passes egress route fallbacks to anx-node
0.1.0-alpha.23).

### Added

- Egress routes (转发 → 分流) take ordered backup exits (`fallbacks`: node,
  optional address, relay port). Every exit serves a relay with the route's
  key; the source node's kernel tries the exits in order, skips one that
  fails to connect for 30 seconds and takes it back once it recovers, so the
  route's domains keep working when the exit node is down. Migration
  `0038_egress_route_fallbacks` adds `v5_egress_route.fallbacks`. Needs an
  anx-node with egress fallbacks; an older one keeps using only the exit node.

### Fixed

- Pages of the admin UI no longer show "didn't load" when a quick page change
  spends the API rate limit. The admin APIs share one bucket per client
  address (10 requests a second, burst 20); a read refused with 429 is now sent
  again after the server's `Retry-After` (at most 5 s, at most twice). Writes
  are never repeated.

## 5.0.7 - 2026-11-14

Installs Agent 5.0.5 on nodes (passes ANX licensing settings to anx-node
0.1.0-alpha.22).

### Changed

- An ANX device holds a seat of the user's device limit for 7 days after its
  last license request (was 30), the lifetime of one license: a reinstalled
  or replaced device frees its old seat within a week.

## 5.0.6 - 2026-11-14

### Added

- Control hosts the ANX edition of the AnixOps Net client for subscribers
  (docs/reference/client-downloads.md). Super administrators, or the anx
  release workflow with their admin API token, upload a signed release with
  `POST /api/v4/kernel/client-releases` (SHA256SUMS signed by the anx release
  key, as for anx-node); `GET` lists the stored releases and `DELETE
  /api/v4/kernel/client-releases/{version}` removes one. Releases are kept in
  `agent_install.artifact_dir/anixops-net-anx/`.
- Subscribers download the newest release with their subscription token:
  `GET /{subscribe_path}/{token}/client` and
  `GET /{subscribe_path}/{token}/client/{version}/{file}` (banned or expired
  subscribers get 403). The subscription page shows an "AnixOps Net (ANX
  edition)" section with the Windows, macOS, Linux and Android files and the
  iOS TestFlight invitation when Control holds a release; without one the page
  is unchanged.
- To use it, set `agent_install.artifact_dir` and let the reverse proxy in
  front of Control accept uploads of a few hundred MB on
  `/api/v4/kernel/client-releases` (nginx `client_max_body_size`).
- ANX licensing on the panel side, off by default (`internal/entitlement`).
  A generic feature entitlement with `anx` as its first
  feature: the panel's license CA, derived from the root key, signs a
  7-day ANX device certificate when a client refreshes its subscription with
  `X-AnixOps-Device`, while the plan includes ANX or the account's one trial
  runs and a seat of the user's device limit is free. Devices are kept in
  `v5_entitlement_device` (migration `0037_entitlement_devices`). With
  `entitlement.anx.enabled` on, ANX nodes get `license_ca` and, with
  `entitlement.anx.require`, `require_license`.
- 安全 → 设备授权 (`/admin/security/licenses`): the ANX licensing switches,
  trial days, the plans that include ANX, the license CA, and the devices
  that asked for a license with revoke and restore. API:
  `GET|PUT /api/v4/kernel/entitlements/anx`,
  `GET /api/v4/kernel/entitlements/anx/devices`,
  `POST /api/v4/kernel/entitlements/anx/devices/:id/(revoke|restore)`, all audited
  (module `entitlement`).
- Lines carry their forwarding policy and limits: `POST`/`PUT /api/v5/net/lines` take `policy` (PROXY protocol,
  balance over fixed targets, health check, circuit breaker, bandwidth, max connections), `hop_balance`,
  `quota_bytes` and `expires_at_unix_ms`, which `GET /api/v4/kernel/network/lines` now also answers. The line sheet
  edits them under 高级设置 / Advanced, so they stay editable once the old route editor goes.
- 网络 → 线路 creates, edits, copies and deletes lines (`/api/v5/net/lines`).
  创建线路 opens a sheet: pick the entries (several back each other up), the
  devices the line passes in order and the exit, then a protocol on the exit
  or fixed targets; a preview shows the path as it will be. A stored line's
  sheet has 编辑 and, under `⋯`, 复制线路 and 删除线路, which asks for the
  line's name. A protocol's own direct line is still edited with the
  protocol.
- 节点 → 协议 → 网络 has a 扫描云 switch: lines through a machine on a cloud
  that scans its hosts forward in the kernel there.
- Lines can be written: `POST /api/v5/net/lines`, `PUT /api/v5/net/lines/{id}`
  and `DELETE /api/v5/net/lines/{id}` (docs/design/network-lines, section 8).
  A line names its chain of devices and the exit device's protocol it serves
  or fixed targets, and whether it is offered in subscriptions; it is stored
  and planned as a forward route. `GET /api/v4/kernel/network/lines` gives
  each stored line's `revision`.
- A device's network settings (`/api/v4/kernel/nodes/{id}/network`) carry
  `scan_cloud`: a device on a cloud that scans its machines forwards in the
  kernel on the lines written after.

### Changed

- Forward routes are stored as lines. Migration
  `0036_forward_routes_as_lines` moves every route of
  `v4_kernel_forward_route` into `v5_line` (the route stays as protojson in
  its `route` column) and drops the old table; the forward API reads and
  writes `v5_line`. After every accepted plan Control writes each route's
  line columns (name, entries, chain, exit, protocol) and the transports
  from the routes, so the line table always matches them. Rolling back to
  an earlier Control needs the database backup taken before the upgrade.
- `PUT /api/v5/net/lines/{id}` replaces the line's policy and limits with the draft's instead of keeping the stored
  ones; send what the read answered to keep them.

### Fixed

- Saving a device's network settings no longer clears its `scan_cloud` flag.

### Security

- The nightly frontend audit (Nightly Security, `npm audit (web)`) passes again.
  Development tools move to fixed releases: vitest, `@vitest/ui` and
  `@vitest/coverage-v8` 4.1.12, vite 8.3.8 (and with it launch-editor 2.14.2),
  happy-dom 21.0.4, markdown-it 14.3.3 and fast-uri 3.1.9.
  `web/audit-allowlist.json` drops the braces entry that no longer applies and
  waives, until 2026-12-13, the two advisories that have no fix the current
  eslint and js-beautify accept (minimatch GHSA-g3hv-75wg-m249, glob
  GHSA-3g3m-2fjr-6pw4). Nothing in the shipped frontend changes.

## 5.0.5 - 2026-11-12

### Added

- `anix-control forward lines` prints how the forwards the network's lines
  plan differ from today's, the comparison of
  `GET /api/v4/kernel/network/lines`, by id and without addresses, so it can
  run on a production host into a shared log.
- The network's lines and transports have their own tables (`v5_line`,
  `v5_transport`, migration `0035_network_lines`), and a device's network
  settings say whether it is on a cloud that scans its machines
  (`scan_cloud`). Nothing reads them yet: the planner still plans from the
  forward routes until the data moves over (docs/design/network-lines,
  step 2).

## 5.0.4 - 2026-11-12

### Added

- 网络 → 线路 (`/admin/lines`): every line a user can connect to, read from
  the network as lines (`GET /api/v4/kernel/network/lines`). Each row shows
  the path from entry to exit, where the protocol is served, the rate and the
  last 24 hours of traffic; the filters separate relay lines, direct lines,
  fixed-target forwards and lines that need attention. Opening a line shows
  its devices, protocol, port and split rules. The page is read-only: lines
  are still changed under 节点 and 转发.
- The network as lines, step 1 of the move to devices, entries, transports,
  exits and lines (`docs/design/network-lines/README.md`):
  `GET /api/v4/kernel/network/lines` reads what Control stores today (nodes
  and their protocols, node entries, forward routes and their subscriptions,
  egress routes, exit policies) as lines and compares the forwards those
  lines plan with the ones the routes plan now. It is read-only; nothing is
  stored and no node changes.
- A node's network settings (`GET` / `PUT /api/v4/kernel/nodes/{id}/network`)
  have `region`, where the device is, as a place key for the topology map;
  the lines snapshot answers it on each device (migration `0033_node_region`).
- 网络 → 拓扑 (`/admin/topology`): every device and the lines between them,
  as a world map (全球地图) and as columns from entry to exit (抽象拓扑).
  Selecting a device or a line lights its path and shows its details. It is
  built from the node list, the forward routes and the egress routes, with no
  new API. A device's place is read from its name and tags (a region code or
  a city, such as `JP` or `tokyo`); a device nothing matches is listed under
  the map.
- Node protocol type `snell`: Snell served by the Agent's kernel, on TCP with
  the protocol's own encryption (no TLS, no transport). A protocol has one
  PSK (`settings.psk`, generated in the admin form; 12 bytes or more for
  version 6) plus `version` (1 to 6, default 4), `obfs` (`http`, versions 1
  to 4) and `mode` (version 6). Each user logs in with their UUID as the user
  key, so traffic stays per user and an expired user is locked out. The
  add-protocol picker has a Snell template.
- The Surge subscription lists Snell nodes (`psk`, `version`, `userkey`); the
  other formats leave them out. `userkey` is not in Surge's manual and has
  not been checked with a real Surge client yet.
- Agent protocol revision 3: the `snell` node type. Upgrade the Agent of a
  node before adding a Snell protocol to it; an older Agent answers
  `config_invalid` for that protocol and keeps running the others
  (`docs/reference/agent-versioning.md`). The node also needs an anx-node
  with the snell inbound, which no anx-node release has yet.
- A device has a region: 节点 → 协议 → 网络 → 地区 picks where it is, with
  the place its name suggests offered until one is saved. 网络 → 拓扑 puts
  the device there on the map, and shows which devices forward in the
  kernel, how many protocols a device serves directly and what a line
  serves.

### Changed

- ANX `dest_behavior` / `dest_behaviors` accept the session resumption
  keys (`ticket_lifetime`, `ticket_ids`, `ticket_prefix`, `ticket_reuse`,
  `resume_exts`, `resume_flight`, `resume_tickets`, `resume_ticket_ids`,
  `bad_binder`), so a whole line can be pasted. A non-zero `ticket_lifetime` without
  `ticket_ids` and `resume_exts` is refused, as anx-node would not start.
- Dev builds run on a manual dispatch of `dev-release.yml` only, no longer
  after every green `main` or every three hours, and only the newest one is
  kept, so the Releases page holds real releases.
- 节点协议表单里 ANX 的设置按用途分成“回落目标”“用户入口”和默认折叠的“高级设置”三组，说明较长的字段一行一个。
- ANX 协议表单默认只显示端口和回落目标（域名、目标站）；“用户入口”“握手调优”“高级设置”折叠起来，改过默认值时自动展开，折叠组里有提示时在标题旁标出。TLS 和传输都固定的协议不再单独显示“传输与安全”一节（摘要栏已写明）。
- On pull requests the browser accessibility sweeps run two theme and
  viewport combinations (light desktop, dark phone) instead of four; the
  full lane still runs all four.
- **Breaking, on upgrade:** Control starts only once identity is finalized.
  A database with users whose identity authority is not `finalized` is
  refused before any migration runs; on 5.0.3, import, cut over and finalize
  first ([UPGRADE.md](docs/UPGRADE.md)). A fresh database, or one without
  users, is recorded as finalized at start.
- identity-platform's 23 account routes (login, registration, MFA, the
  administrator's user management and MFA configuration, the profile, the
  dashboard and the resets) run natively only. Their answers are recorded
  in `internal/tests/identitycompat/testdata`, taken while CI proved them
  equal to the kernel's handlers.
- identity-platform creates its first signing key when it first signs, so
  the administrator of a fresh install can log in right after the claim
  instead of after the next key rotation pass (up to a minute, during which
  the failed logins counted toward the login limit). Control fetches
  identity's keys while it answers the first request that carries a token
  of an unknown key, so that request is no longer refused as expired, and
  retries a failed key refresh every 10 seconds instead of every 5 minutes,
  so that tokens keep verifying when the identity host stops soon after
  Control started.
- The first administrator's claim waits up to 15 seconds for the identity
  host after a start instead of answering `503 identity_unavailable` at
  once. A build without identity-platform (a source image) cannot claim.
- Creating an admin API token needs a sign-in at most 10 minutes old
  (`403 step_up_sign_in_stale` otherwise). The kernel holds no password or
  second factor, so the `password`, `code` and `method` fields of the
  request are no longer read, and `step_up_required`, `step_up_failed` and
  `step_up_rate_limited` are no longer answered.
- The admin API token form no longer asks for a password, authenticator code
  or recovery code; a stale sign-in still offers *Sign in again*.
- **Behaviour change on upgrade:** these 5 routes switch from the kernel's
  handler to the package's native handler. Their compatibility tests proved
  the two answer the same bytes; the answers are now recorded in `testdata`.
- The compatibility tests of these routes (`platformcompat`,
  `machinetelemetrycompat`, `notificationcompat`) no longer compare with a
  legacy handler: they compare each native answer, on SQLite and
  PostgreSQL, with the one recorded in `testdata` while the route still
  matched its legacy handler byte for byte. `PACKAGECOMPAT_RECORD=1`
  records the answers again after an intended change.
- **Behaviour change on upgrade:** these 10 routes switch from the kernel's
  handler to the package's native handler. Their compatibility tests proved
  the two answer the same bytes; the answers are now recorded in `testdata`.
- A node protocol write the gateway cannot seal is no longer served by the
  legacy handler: a body that is not JSON, a protocol id that is not a
  number and a settings document that is not JSON (for example a
  `custom_config` of plain text, which no node configuration ever used) are
  refused with 400 `plugin_request_invalid`.
- Creating a diagnostic task with a negative `timeout` answers 400 instead
  of falling back to the legacy handler.
- `pluginhostsdk.RouterConfig.Flagged` names the routes of a `NativeOnly`
  host that still follow the kernel's route modes and may fall back to the
  legacy handler. Subscription keeps 2 such routes (a group's protocols,
  the protocol pool), proxy-node 3 (node list, detail, delete) and
  protocol-runtime 10 (node protocols, synchronization, Agent Control and
  the agent routes): they still run their legacy handler in production.
- 节点的“添加协议”抽屉重做为两步：先从列表选一个起点（各协议模板或自定义，说明、传输、TLS 和端口一目了然，长说明自动换行），再填表单。表单分为基本信息、传输与安全（TLS 用分段选择，协议固定的 TLS/传输直接写明）、协议设置和发布（运行、订阅显示带说明的开关）；表单/高级 JSON 切换和“更换”模板放在顶部摘要栏，原 JSON 编辑器里的“从模板加载”对话框随之移除。
- Node protocols offer only what the Agent's kernel runs, listed in
  `contracts/agent/v1/protocol-combinations.json`; tests in Control, the web
  editor and the Agent read that file, so a combination cannot be offered
  without being mapped. Two more combinations that never ran are gone with it:
  - Reality is VLESS directly on `tcp`. Reality with Trojan, or on `grpc`, is
    refused when a protocol is saved: the Agent refused Reality on gRPC and
    served a Trojan Reality protocol with the node's own certificate.
  - Trojan is always TLS in the editor, as the node always serves it with its
    certificate; a stored Trojan protocol with another TLS mode opens as TLS.

### Removed

- The daily `Artifact prune` workflow. `Artifact Cleanup` already deletes
  Actions artifacts older than a day every six hours, so the 3-day prune had
  nothing left to delete.
- CI no longer runs the Forward Runtime Regression job (every test it named
  was removed with the old forward runtime), nor the gRPC Core Tests, CLI
  Tests and Smoke Tests jobs: Backend Tests already runs those packages.
  Backend Tests now enforces the 80% coverage of `internal/grpc`. The
  `forward` change class is gone with its only job.
- The model tests that only compared table names and constants with
  themselves.
- The kernel's legacy login, registration, MFA and user administration
  handlers and the services only they used.
- The identity cutover API (`GET /api/v4/kernel/identity`, `POST
  /api/v4/kernel/identity/import`, `/cutover`, `/rollback`, `/finalize`),
  the gateway's route freeze (`503 package_route_frozen`) and the alerts
  `identity_import_stalled` and `identity_cutover_not_finalized`.
- The kernel's own HS256 user tokens: Control signs no user token and
  verifies identity's (EdDSA) only.
- The full identity import (only the first administrator's claim still
  hands identity its account), the legacy credential mirror of
  `KernelIdentity.CreateSubscriber` and `ApplyAccountProjection` (identity
  no longer sends it), and the `authority_state` and `legacy_token_issuer`
  fields of `GetIdentitySettings`.
- The rehearsed route list (`config/package-route-defaults.json`) and the
  route modes `GetPackageConfig` answered: every built-in package serves its
  routes natively.
- The setting `alerts.phase_stuck_after` (already ignored).
- Migration `0034_drop_identity_leftovers` drops `v2_mfa_login_attempt` and
  `v4_kernel_identity_cutover`.
- The kernel's legacy handlers for 5 v2 routes that ran them in production
  until now: the node list, detail and deletion (proxy-node) and a
  subscription group's protocols and the protocol pool (subscription). The
  package hosts serve them natively only; a host whose storage lease lacks
  the node tables (impossible since the kernel refuses to start before the
  node credential split is finalized) now fails the request instead of
  falling back.
- The kernel's legacy handlers for the plan and wireguard routes (8 v2
  routes), the plan service methods only they used, and their
  native-vs-legacy compatibility tests (`plancompat`, `wireguardcompat`).
  The plan and wireguard package hosts now run every route natively from
  the start (`pluginhostsdk.RouterConfig.NativeOnly`), as knowledge and
  ticket already do.
- The wireguard keypair route keeps a test of its own in the package
  (`packages/wireguard/native`), which the removed comparison test carried.
- The kernel's legacy handlers for the 27 v2 routes the platform (audit
  log), machine-telemetry (dashboard, hourly traffic, user traffic ranking)
  and notification (23 routes) packages already answered natively in
  production, with the kernel statistics and Telegram bot service methods
  only they used. The three package hosts now run these routes natively
  from the start (`pluginhostsdk.RouterConfig.NativeOnly`).
- The kernel's legacy handlers for the last 10 protocol-runtime routes that
  ran them in production: a node's protocols (list, creation, update,
  deletion), node synchronization, Agent Control status and operations, the
  agent list, the monitoring data and diagnostic task creation. The package
  host serves all its routes natively only, and the SDK router's `Flagged`
  option is gone with them.
- The kernel's legacy handlers for 25 more v2 routes their packages already
  answered natively in production: subscription (20: groups, templates, a
  group's protocol links, plan and user groups, statistics, the protocol
  types and the user's subscription summary), proxy-node (2: node
  statistics and node logs) and protocol-runtime (3: protocol templates,
  diagnostic task history and detail), with the `SubscriptionService`
  methods only they used. The package hosts run these routes natively from
  the start; their compatibility tests compare with recorded answers.
- Node protocols no longer offer the `h2` transport, and Reality on `h2` is
  refused when a protocol is saved: neither the Agent nor the kernel has an
  h2 transport, so such a protocol never started. A stored protocol on `h2`
  keeps showing it; move it to `tcp`, `ws`, `grpc` or `httpupgrade`. The JSON
  tab takes `h2` or `quic` only for a protocol that already has it.
- Five v2 administrator routes no client called, with their native and
  legacy handlers and tests: `GET` and `PUT /api/v2/admin/nodes/:id/raw-config`
  and `POST /api/v2/admin/nodes/validate-config` (the node update route
  carries the raw configuration), `POST /api/v2/admin/agent/execute` (it was
  `POST /api/v2/admin/agent/tasks` without the `type` field) and
  `GET /api/v2/admin/subscription/formats`.

### Fixed

- ANX 协议表单因一条说明文字里的 `@` 被当成 i18n 链接语法而渲染失败、整个表单空白的问题。
- A password or second-factor change an administrator makes in identity
  ends the account's sessions again. Since finalize the kernel kept no
  credentials to compare, so only an email, administrator or ban change
  revoked tokens; a projection whose token version rose now revokes the
  older tokens itself.

### Security

- Go 1.26.11 (toolchain, CI and the build images): a standard library
  vulnerability that govulncheck reports in 1.26.10.

## 5.0.3 - 2026-11-10

### Added

- l2 reverse links hand the egress the rendezvous key an Agent reports as
  `anx_reverse_a2` (a copy of its anx-server key that does not rotate), and
  the anx-server key when an older Agent reports none. The anx-server key
  can then rotate without breaking those links.

- ANX nodes with a dest list take per-dest behavior (`dest_behaviors`: dest
  `host:port` to its overrides on top of `dest_behavior`). Control sends only the entries of
  the current dest list (anx-node refuses others; stale ones stay stored and
  the form flags them), and the missing site data warning checks each dest on
  its merged behavior. Needs an anx-node with per-dest behavior
  and the matching Agent.

- The ANX protocol form takes `dest_stack` (openssl, boringssl, go, rustls)
  and `dest_behavior` (a whole `"dest_behavior": {…}` line or an object);
  Control checks its keys and value shapes and sends both to the Agent only
  when set. The form warns while a node with a dest lacks `session_tickets`
  or `flight_records` (`"none"` counts as set), and when `dest` lists
  several sites. Needs
  the matching Agent.

- The ANX protocol form takes a bare jacket TCP port (`bare_listen_port`).
  Control accepts it only with `allow_no_sni`, and on a port other than
  `wg_listen_port`. Control
  sends it to the Agent only when set; the AnixOps Net subscription adds
  `bare_port` to the `anx://` link (moved through NAT entries like
  `wg_port`, dropped by entries and routes that do not carry it). Needs an anx-node whose ANX
  inbound serves the bare jacket and the matching Agent; the TCP port has to
  be open in the node's firewall.
- Server IP addresses are masked on the admin pages by default
  (`203.0.113.7` shows as `203.*.*.7`, `2001:db8::1` as `2001:****`), so a
  screen share or a screenshot does not give them away: the node list and
  node overview, entries and IWAN lines, joining machines, the live monitor,
  forward node and route details, and the entry HA card's records and node
  addresses. Account menu → 显示服务器 IP (or the command palette) shows
  them; the choice lasts for the browser tab, and a new tab starts masked
  again. Forms, copy buttons, diagnostics output and the API keep the real
  values.
- ANX nodes have two handshake generation settings (admin node editor, ANX
  protocol): `wire_gen` and `min_wire_gen`, each 1 or 2, empty = 1. With
  `wire_gen` 2 the subscription publishes the node's server public key with
  the suffix `@2`, so clients log in with the second handshake generation
  (they never fall back to the first). With `min_wire_gen` 2 the node config
  carries `min_wire_gen: 2` and anx-node refuses first-generation logins;
  `min_wire_gen` 2 needs `wire_gen` 2. Both stay out of the node config and
  the key text until set, so nodes and clients older than the second
  generation are unaffected. Switch a node only after its anx-node and all
  of its clients know the second generation.
- Control logs a warning when two devices report the same ANX server public
  key (`network model: devices share a server key`): every server is meant to
  have its own key, so that a login recorded at one cannot be replayed at
  another.
- Cross-border standby channels (节点 → 过境应急, `internal/l2standby`):
  each cross-border transport of the network model (kind `anx`, not
  trusted) gets public-protocol standby channels between the same proxy
  nodes, tier 1 VLESS + REALITY + Vision and tier 2 VLESS + XHTTP behind our
  own domain's TLS front, prepared ahead (`POST
  /api/v4/kernel/network/standby/prepare`) and switched per transport or all
  at once, and back (`POST /api/v4/kernel/network/standby/switch`, tier
  `reality`, `xhttp` or `off`). A switch reaches both nodes within a minute
  as VLESS egress relays and a catch-all egress route. Needs node kernels
  with VLESS egress relays (networkcore node-runtime) and an Agent that
  passes the relays' `settings` and `listen` through. The drill manual and
  the manual plan are in `docs/guide/cross-border-standby.md`.
- Alerts `cross_border_link_down` (a cross-border transport down for 10
  minutes; critical without a standby, warning once switched) and
  `cross_border_wide_outage` (half or more down at once).
- Entry pools (`internal/entrypool`, `docs/guide/entry-pools.md`): a node
  entry can belong to a pool and is then offered only to that pool's
  subscribers; subscribers are dealt into `shard-N` pools by user id, new
  and plan-less accounts into a quarantine pool, or assigned by an
  administrator (canary addresses of one subscriber). `GET
  /api/v4/kernel/entry-pools/leak` names the subscribers who were given a
  leaked address, `POST /api/v4/kernel/entry-pools/split` halves a pool to
  bisect a leak. The node entries sheet has a pool field.
- AnixOps Net client failure reports: `POST /{subscribe_path}/{token}/report`
  takes per-node connection outcomes (ok, fallback, timeout, refused,
  reset, after handshake, keepalive lost, stopped), once per 10 minutes per
  subscriber; `GET /api/v4/kernel/client-failures` sums them per node.

### Changed

- `anx://` links in the AnixOps Net subscription no longer carry `fp=chrome`.
  The client then uses the TLS ClientHello shape of its own platform: Safari's
  on iOS and macOS, Chrome's elsewhere (a Chrome ClientHello from an Apple
  device is unusual on the wire). Clients released before that choice existed
  read a missing `fp` as `chrome`, so nothing changes for them.
- A scheduled workflow (`artifact-cleanup.yml`, every six hours) deletes
  GitHub Actions artifacts older than one day. Artifacts only carry files
  between the jobs of one run; release assets are not touched.
- CI artifacts are kept for 3 days instead of the 90-day default, and the
  daily `Artifact prune` workflow deletes older ones, so the organization's
  shared artifact storage quota no longer fills up.
- Control refuses to start while a node secret split table
  (`v2_node`, `v2_node_protocol`, `v2_wireguard_peer`) holds rows and is not
  finalized with `finalized_at` set. The check runs before the migrations and
  changes nothing. Finish the split on 5.0.2 first (`docs/UPGRADE.md`,
  "Upgrading To 5.0.3"). An empty table and a fresh database are marked
  finalized at start.
- Migration `0031_drop_legacy_originals` deletes the original JSON documents
  finalize kept for `unsplit` (`v4_kernel_protocol_secret` rows of scope
  `legacy_original`). Stop every 5.0.2 process before the first 5.0.3
  start (no rolling update). The pre-migration backup runs; going back to
  5.0.2 means restoring it.
- `GetCapabilities` of `KernelNodeOps` answers `FINALIZED` for the three
  split tables, and the kernel API views and adoptions of the split's
  credential-free remainder are always available.
- Subscriptions list trunk nodes first in each group: a node whose users
  reach the internet through a domestic ingress and a shared link (a network
  model path with a transport, a forward route published in subscriptions, a
  Panabit iWAN line), before nodes subscribers dial across the border
  directly. Within each kind the group's order is unchanged, so a group's
  first entry, and the default of clients that start on it, is a trunk node
  whenever the group has one (默认路径规则).
  No node is removed and no node configuration changes.
- The AnixOps Net subscription (`format=anixops`) puts a
  `#anixops:path=trunk` line before each trunk node's link. Clients that do
  not know it skip it as a comment.

### Removed

- The node secret split is finalized-only. The commands
  `anix-control node-secrets backfill`, `verify`, `phase`, `finalize` and
  `unsplit` are removed (they exit 2 with the usage); `node-secrets status`
  and `node-secrets validate` stay. Update runbooks and scripts that call
  them.
- The metric `anixops_node_secrets_fallback_total` is removed: readers no
  longer fall back to the legacy columns. Remove it from dashboards and alert
  rules; `anixops_node_secrets_invalid_total` stays.
- The alert kinds `node_secrets_split_stalled` and
  `node_secrets_finalize_interrupted` are removed. Open alerts of these kinds
  are resolved at the next scan.

## 5.0.2 - 2026-11-08

### Added

- Exit nodes can refuse mainland-China destinations. 节点 → 协议 → 出口策略
  has a switch per proxy node, off by default
  (`GET`/`PUT /api/v4/kernel/nodes/<node>/exit-policy`, audited as
  `exit_policy_set`; migration `0029_node_exit_policy`). While it is on, the
  node's desired configuration carries `exit_policy`, the Agent has the
  anx-node kernel refuse connections to mainland-China addresses (the list
  ships with the Agent) and reports the refusals on its heartbeat. Control
  counts them on the section and raises the alert
  `exit_mainland_destinations` when the node refused some within 24 hours:
  mainland traffic reaches the exit, so check the entries and the clients'
  routing. It needs an Agent and kernel of 5.0.2 or later; older ones ignore
  the setting.
- Manual kernel install. 升级节点 → 只升级内核 can upload the files of an
  anx-node release (`SHA256SUMS`, `SHA256SUMS.sig` and the packages), one
  package per request: `POST /api/v4/kernel/agents/kernel-releases`
  (multipart field `files`, super administrators). Control checks the
  signature against the kernel release key built into Control (the one the
  install script and the Agent embed) and no other, checks each package
  against `SHA256SUMS` and stores the release in
  `agent_install.artifact_dir/anx-node/<version>/`. Push it with a kernel-only
  upgrade, which installs the newest release stored there. Errors:
  `kernel_release_invalid` (signature or digest), `kernel_release_conflict`
  (another `SHA256SUMS` for that version), `agent_install_unconfigured` (no
  `agent_install.artifact_dir`).

### Changed

- A forward route or reverse proxy on the network model is refused when it
  is saved if its listen port is taken on the same node by another forward,
  reverse proxy or kernel forward hop, a network-model ingress, a node
  protocol or an egress relay. The v4 forwarding API answers `409 refused`
  with a `port_in_use` violation on `listen.port` naming the owner, a
  reverse proxy answers `400`. Before, the route was stored and waited in
  the plan. Routes that already conflict are left as they are until they
  are saved again.

### Security

- Shadowsocks 2022 user keys are no longer only derived from the UUID. A
  user gets a random key at the first subscription pull
  (`v5_user_ss2022_key`, migration `0030_ss2022_user_keys`); users.v1 sends it
  to the nodes as extra `ss2022_key`, and Agents of protocol revision 2
  (5.0.2 and later) serve it as a second user next to the legacy
  UUID-derived key. Subscriptions offer the new key only at nodes whose Agent
  reported revision 2 over the mTLS stream (Control now stores each node's
  revision, `v4_kernel_agent_transport.protocol_revision`); other nodes keep
  the legacy key. Existing users are not forced to change anything: their
  configured clients keep working, and the next subscription pull switches
  them. Server keys are unchanged. A user who uses both keys on one node is
  counted twice by the kernel's per-user speed and device limits.

## 5.0.1 - 2026-11-04

### Added

- Kernel forwarding hops: a route's first hops may run `ENGINE_NFTABLES`.
  Each of their nodes forwards the route's port in the kernel (nftables
  DNAT, no process on the port) to the next hop's nodes, balanced by
  `policy.next_hop`, or to the targets on the last hop. The hop after a
  kernel hop is reached RAW at its port (the route's when 0) and dial
  address, and may have several nodes; the network hops after it run as
  before. Plans carry them as `NetworkPlan.kernel_forwards` (network.v1,
  additions only); the Agent reports each as a port forward of the route.
  Only the entry nodes meter a route. The route editor offers 内核转发 per
  hop. Needs an Agent that runs kernel forwards.
- Agent protocol revisions and version compatibility
  (`docs/reference/agent-versioning.md`). Agents name their protocol revision
  (`protocol.revision`) and the oldest anx-node they work with
  (`kernel.anx-node.min`) in the Hello; Control judges every session
  (compatible, warning, incompatible) in the transport inventory and the
  upgrade plan, logs problems once per session, and the node list shows a
  badge with the reasons.
- The release tag gate requires `config/AGENT_RELEASE` to share Control's
  major.minor from 5.0.0 on.
- `releases.v1`: `AgentArtifacts.DownloadRelease` streams the Agent and
  anx-node files of an `agent.upgrade` operation from
  `agent_install.artifact_dir` over the session's mTLS gRPC connection, in
  1 MiB chunks from any offset, so a node resumes a cut download and makes
  no separate https request to Control. The operation keeps its https URL
  for Agents without the capability.
- The Agent installer takes `--install-name NAME` (also for `uninstall`):
  the account, units, directories, polkit rule, sysctl drop-in and binaries
  are all called NAME (the kernel `core` and `core-server`), the unit runs
  the binary without arguments, and the files it writes carry no comments
  or links naming AnixOps. The Agent derives the same layout from its path.

### Changed

- Control and the Agent number their patches independently since 5.0.0. An
  upgrade campaign accepts an Agent patch newer than Control's and refuses a
  target on another major.minor (`agent_version_line_mismatch`) unless
  `allow_version_line_mismatch` is set; a target on a newer line than Control
  is always refused.
- `install.sh --offline` makes no https request to Control: it no longer
  reads `/install/agent.env` or `/install/ip` nor checks Control's https
  address; the node only opens the gRPC connection.

### Removed

- Migration `0028_drop_flux_tables` drops the 4.1 flux forwarding tables
  (`v2_forward`, `v2_forward_tunnel`, `v2_forward_user_tunnel`,
  `v2_forward_port_binding`, `v2_speed_limit`, `v2_forward_runtime_job`,
  `v2_forward_traffic_cursor`, `v2_forward_agent_bridge_task`,
  `v2_forward_rule`, `v2_forward_route`, `v2_forward_log`, `v2_forward_stats`)
  and the v4.2 upgrade's records (`v4_forward_legacy_archive`,
  `v4_forward_legacy_node`, `v4_forward_legacy_drop`), with the
  `internal/forwardlegacy` package. `v2_forward_node` stays. **Irreversible:
  back the database up before upgrading.** Node operations on a flux forward,
  tunnel or legacy rule answer not found.

## 5.0.0 - 2026-11-03

The 5.0 release. It ships with anix-agent v5.0.0 (5af4e72) and anx-node
0.1.0-alpha.15 (destination statistics for TCP, UDP/QUIC and Mux, BBR on
inbound listeners). There are no database migrations since 5.0.0-rc.29.
From here on Control and the Agent share the major and minor version and
number their patches independently; a fix to 5.0.0 is 5.0.1, not a hotfix.

### Fixed

- The cross-repository E2E graceful-restart scenario looks for the Agent's
  "Took the forwarding state" line: anix-agent 5.0.0 (#131, forward driver
  framework removed) no longer logs "Applied the forwarding state", so the
  v5.0.0 tag build failed although the Agent reapplied generation 1.

### Changed

- The 4.0.x RC roadmap and evidence snapshot moved to `docs/archive/`.

### Removed

- The last readers of the forward planner's allocations: route
  subscriptions offer an entry on the route's listen port, and route
  health comes from the network model only (a route left on a removed
  engine has none). The `v4_kernel_forward_allocation` table stays in the
  schema but nothing reads or writes it.
- The kernel's forward check client (`NodeChecker.Check`,
  `kernelnodeops.ForwardChecks.Check`): route diagnosis on the network
  model never runs the Agent's hop checks. Diagnosis still shows whether
  each node's Agent is connected. The administrator's node diagnostics keep
  the forward actions of `agent.diagnostic`.
- Forwarding routes run on the network model only. Control's validation
  refuses a hop on any other engine (`engine_not_enabled`) or a link on any
  other security (`link_unsupported`), and the planner only validates: the
  port and mark allocation, the hop wiring of `NodeForwardState` and the
  planner goldens (`contracts/forward/v1`) are gone, so a node's forward
  state carries vantage probes and no hops. `PlanRoute` answers violations
  only. A stored route still on a removed engine stays unplanned (flagged
  `gost_removed`) until it is edited onto the network model or deleted; its
  diagnosis is the enforcement step alone.
- The entry HA controller judges every entry on the network model (the
  device's status and the route's port forward); the hop-report rules and
  the `not_in_inventory` reason are gone. Route diagnosis runs the network
  model's steps; the hop-based steps and the Agent forward checks it
  called are no longer used.
- `forward.anixops_experimental` no longer reaches the kernel: the
  `kernelforward.Service` `AnixOps` and `Cluster` hooks were removed.
- The kernel's legacy handlers for the knowledge and ticket routes (14 v2
  routes) and their native-vs-legacy compatibility tests. The knowledge and
  ticket package hosts now run every route natively from the start
  (`pluginhostsdk.RouterConfig.NativeOnly`), so the routes no longer depend
  on the host's first route-mode poll. First batch of the legacy-handler
  removal; the other packages keep theirs for now.
- `sdk/forward/driver` (the engine driver interface, its fake driver and
  conformance suite) and `sdk/forward/leastconn`. Every engine driver was
  already gone and the Agent no longer imports either package (Agent #131):
  routes run on the network model.
- Package hosts no longer support the `shadow` route mode, and
  `sdk/shadowsample` is gone. Route modes come only from
  `config/package-route-defaults.json`, which lists native routes; nothing
  ever selected `shadow` after the 4.1 rehearsal. The
  `anixops_package_shadow_*` metrics are no longer exported.
- `cmd/wgrotate` no longer falls back to `/etc/v2board/config.yaml`; it reads
  `/opt/anixops/control/config/config.yaml` unless `-config` is given.

### Fixed

- Entry HA vantage probes use the route's listen port. They read the entry
  hop's port from the node's planned state, which network routes never had,
  so no vantage probe was ever planned for them.

## 5.0.0-rc.29 - 2026-11-02

### Added

- The panel shows each node's anx-node kernel and can upgrade only the
  kernel. An Agent names the anx-node release it has installed in its
  Hello (label `kernel.anx-node`, Agents from the next release on); the
  transport inventory (`GET /api/v4/kernel/agents/transports`) answers it
  as `kernel_version` per node and per live session, and the upgrade plan
  answers the newest release Control holds (`kernel_version`) and each
  node's. The node list shows it under the Agent version, the node page in
  Agent connection with 升级内核, and the node menu has 升级内核 too.
- 升级节点 has a third mode, 只升级内核 (`POST /api/v4/kernel/agents/upgrades`
  with `nodes` and `kernel_only`): the target is the Agent release the
  ticked nodes run now, so each Agent keeps its binary and installs the
  newest anx-node release in `agent_install.artifact_dir`, then restarts
  once. The nodes must run one Agent release, and that release must still
  be in the artifact directory.
- The node page's 协议 tab has a 转发端口 section: the port range the forward
  planner allocates listen ports from on the node, and its reserved ports.
  It shows the range in force (the node's own, else the built-in
  30000–39999) and saving keeps it as the node's own and replans the routes
  through the node. Before, the range was only editable on the forwarding
  area's node page, which the node page no longer links to.

### Removed

- The node configuration snapshot no longer carries `legacy_pull`, the old
  name of `runtime` that rc.28 still sent for rc.27 Agents. Every node's
  configuration hash changes once, so each Agent receives one new revision
  after the upgrade; Agents older than rc.28 no longer find a runtime
  configuration and must be upgraded first.

- Agent enrollment no longer accepts a proxy node's API key or a forward
  node's token: `AgentEnrollment.Enroll` takes only a one-time enrollment
  credential (`anixagt_...`) or a node-group join token. Enrolled Agents
  keep their certificate and renew with it; a node without one needs an
  enrollment credential from the panel.
- Agent sessions and the transport inventory no longer have an API-key
  case: every Agent Control session is `mtls` with the agent's SPIFFE ID,
  and the inventory records only `mtls-stream`. Old `apikey-stream` rows no
  longer count as a stream connection (upgrade campaigns, node groups,
  network model).
- `GET /api/v3/agent/plugin-releases/*` (the node API key plugin download)
  is gone and answers 404. Agents download plugin releases over
  `AgentArtifacts` with their client certificate.
- Hysteria v1: the `hysteria` server type, its `v2_server_hysteria` model
  and the per-type server readers that only tests used. Migration
  `0026_drop_server_hysteria` drops the Xboard-era `v2_server_hysteria`
  table (it holds Hysteria v1 and v2 rows a Xboard import brought along;
  nothing reads them). It cannot be undone: back up the database before
  this release runs its migrations.
- The v2 gateway no longer forwards an agent node identity to packages:
  the `node_id` and `trusted_agent_websocket_*` request metadata and the
  `internal/agentws` context keys, which nothing set since the agent
  WebSocket was removed. The `websocket` Agent transport and the
  `http-legacy`, `websocket` and `clean-agent` transport names are gone
  too. Package WebSocket routes (`/api/v2/admin/ws/monitor`) are unchanged.
- Node API keys, node shared secrets, forward node API tokens and clean
  agents: nothing authenticated with them since Agents moved to mTLS.
  `GET /api/v2/admin/nodes/:id/credentials`, `rotate_api_key` of
  `POST /api/v4/kernel/agents/rotate-credentials` (and `api_key_rotated` in
  its answer and audit entry), the API key part of the node page's 凭据
  section, and every credential kind of `IssueCredential` but
  `AGENT_ENROLLMENT` are gone. The credential half of the node secret split
  goes with them: `node-secrets` now covers the protocol secrets only
  (`v2_node.raw_config`, `v2_node_protocol`, `v2_wireguard_peer`).
  Migration `0027_drop_node_credentials` drops `v2_node.api_key`,
  `api_key_hash` and `secret`, `v2_forward_node.api_token`, the tables
  `v2_forward_clean_agent` and `v4_kernel_node_credential`, and the views
  `kapi_node_credential_status_v1` and `kapi_forward_clean_agent_v1`. It
  cannot be undone: back up the database before this release runs its
  migrations.
- Node registration keys: `GET`, `POST /api/v2/admin/auth-keys` and
  `DELETE /api/v2/admin/auth-keys/:id` are gone and answer 404. Nothing used
  a key since node registration was removed. Migration 0025 drops
  `v2_authorized_key`, the `kapi_registration_key_v1` view and the keys'
  moved credentials. The KernelNodeOps kinds `regkey.issue` and
  `regkey.revoke` stay in the contract and answer `UNIMPLEMENTED`; the
  proxy-node package no longer holds `kernel.nodeops.credentials.v1`.

### Fixed

- A freshly installed Agent now gets anx-node. The Agent installer only
  installed the Agent, and anx-node came only with an upgrade campaign, so a
  new node had no core for its protocols: every configuration failed with
  "the node type is not support" and the node showed as never reported.
  `/install/agent.env` now names the anx-node release Control holds in
  `agent_install.artifact_dir` (`kernel anx-node <version>`), and the
  installer downloads it from Control, checks the release's SSH signature
  (`ssh-keygen -Y verify`, the anx release key) and the SHA-256s, and
  installs `anx-node`, `anx-server` and `anx-node.json` exactly as the
  Agent's updater does. A host that already has a kernel keeps it; any
  failure leaves the Agent installed and says how to get the kernel later.
- ANX links offered through a node entry or a published forward route now
  carry the jacket port subscribers can reach. The link kept the exit node's
  own `wg_port`, so a client dialed that UDP port at the entry's address,
  where nothing listens, and fell back to A2; behind an entry that only lets
  the UDP jacket through, the node never connected. A NAT entry now maps the
  jacket port through its port ranges, a route that forwards the jacket port
  offers it at the route's port, and an entry or route that does not carry the
  jacket leaves `wg_port` out of the link.
- Subscription groups: each protocol row's actions offer 编辑节点 again.
  It edits the nodes the protocol gives in the group one by one (one per
  node entry), so NAT entries that map the same port can get their own
  names. The action had slipped out of the row menu, leaving only the
  protocol-wide rename.
- A batch that rolls back no longer tells a node that already ran the
  target before the campaign (a kernel-only upgrade) to reinstate a
  previous Agent release.

## 5.0.0-rc.28 - 2026-11-01

### Changed

- The node configuration snapshot (`anixops.nodeconfig/v1`) carries the
  runtime configuration under `runtime`. `legacy_pull` still carries the
  same map for Agents of the previous release and is removed in the next
  one.

### Removed

- The node API key and request-signature middleware of the removed node
  HTTP APIs, `POST /api/v2/internal/auth-keys` and the node registration
  code behind the removed `/api/v2/node/register`. `NODE_DEFAULT_AUTH_KEY`
  no longer seeds a registration key at startup.
- `app.api_token` (`ANIX_CONTROL_APP_API_TOKEN`) is ignored; remove it.
  Automation uses admin API tokens (`anixadm_...`).
- UniProxy (`/api/v1/server/UniProxy/*`, `/api/v2/server/UniProxy/*`), the
  `v2board.*` gRPC services and the old V2Board subscription route
  `/api/v1/client/subscribe` are gone and answer 404 (gRPC `Unimplemented`).
  Nodes connect only over the mTLS Agent Control stream; third-party node
  software (V2bX, XrayR) can no longer connect. Clients use
  `/{subscribe_path}/<token>` (default `/s/<token>`).
- `grpc.api_token` (`ANIX_CONTROL_GRPC_API_TOKEN`) is ignored; remove it.
- `anix-control agents transports` no longer has a `third-party` status: a
  node that never connected over the stream is `unseen`.
- `scripts/install-agent.sh` (the V2bX migration installer, which could not
  download any Agent release) and the V2bX/XrayR client compatibility guide
  are removed.

## 5.0.0-rc.27 - 2026-11-01

### Added

- The ANX protocol form offers every option of the A2 jacket: 无 SNI 模式
  (`allow_no_sni`: the node also accepts connections without SNI, and
  subscriptions leave `sni` out of the `anx://` link so clients dial the
  IP; needs an anx-node newer than alpha.7), turning traffic shaping off
  (`shape_plain`) and max streams per session (`max_streams`, 1 to 65535,
  default 256). Security shows as the A2 jacket instead of "no TLS". Control sends the new options to the Agent only when set, so
  nodes on an older anx-node keep working; needs the matching Agent.
- The network model runs kind `anx` (the A2 jacket) reversed as well
  (`anx_line.reverse`): the accepting
  device opens no port and dials back to the dialing device's
  `reverse_host:reverse_port` as the jacket's client, on c1. Its plan
  carries the dialing device's `server_public`, and the path waits until
  that device has reported its ANX-Line server key.
- The ANX protocol form takes a wg jacket UDP port (`wg_listen_port`).
  Control sends it to the Agent only when set, and the AnixOps Net
  subscription adds `wg_port` to the `anx://` link. The UDP port has to be open in
  the node's firewall. Needs an anx-node with the wg jacket and the matching
  Agent.
- Hotfixes: `.github/workflows/hotfix.yml` ships a fix merged to `main` as
  `<release>.hf.<n>` (`v5.0.0-rc.25.hf.1`) without a whole release. It picks
  the named commits onto `hotfix/<release>`, tests only what they touch,
  builds and signs Control (and the Agent when Agent commits are named), and
  with `deploy` installs it on the running Control after a database dump,
  restoring the previous release when the health check fails; a cold standby
  gets the files only. Release tags with `.hf.<n>` are accepted wherever dev
  tags are (`agentinstall.IsHotfix`, `install.sh`, the Agent upgrade
  payload), and a hotfix Agent is served from the Control release of the
  same tag (docs/RELEASING.md, "Hotfixes").
- 系统设置 → 通用 → 订阅域名 has a switch "只在订阅域名上提供订阅"
  (`app.subscribe_domains_only`, off by default). On, the subscription paths
  (`/s/<token>` and `/api/v1/client/subscribe`) answer only on the
  configured subscription domains; the panel's own domain and any other host
  answer 404. It keeps the panel domain out of what clients fetch, so a
  blocked subscription domain can be swapped without touching the panel. It
  does nothing while no subscription domain is configured.
- Telegram binding without the bot's commands: users link Telegram on the
  Account page (a QR code / button for a one-time t.me link to the bot, 10
  minutes) and unlink there; administrators link a user to a Telegram ID by
  hand and unlink from Notifications → Telegram → 已绑定用户.
  `GET/DELETE /api/v4/user/telegram`, `POST /api/v4/user/telegram/bind-link`,
  `POST /api/v4/admin/telegram/bindings`,
  `DELETE /api/v4/admin/telegram/bindings/{user_id}`.
- Dynamic traffic categories: 访问统计 now judges the categories by the
  built-in rules, remote sources (domain and network lists fetched from a
  URL on a schedule, in plain, v2fly domain-list-community or Clash format)
  and the administrator's own rules (domain, network or protocol), each
  layer overriding the one before, without a release. Edited at 流量与监控 →
  流量分类 (with a test of where a destination falls) and through
  `/api/v4/admin/traffic/categories`; changes apply to the recorded history
  at once (migration 0024, docs/reference/destination-stats.md).
- QoS for the proxy nodes (流量与监控 → 流量分类 → QoS,
  `/api/v4/admin/traffic/qos`): a priority for each traffic category
  (downloads low by default), the nodes' download capacity and per-user caps
  by domain (Steam downloads at 5 Mbit/s per user by default). The settings
  reach the nodes as the member `qos` of their configuration; anixcore with
  the `qos` feature lets lower classes yield when a link or a user's limit
  is full and enforces the caps.

### Changed

- Payment, order, coupon and invite commission (the `payment`, `order` and
  `affiliate` packages, `internal/payment`, `internal/kernelorder` and their
  handlers, services and `/api/v2` routes) moved to the private
  `anix-control-commercial` repository. This repository is now the community
  edition: it builds and tests without them, the public config reports
  `edition: community`, and the commercial build overlays them back. Invite
  codes stay in the community edition. The route catalogs and package list
  describe the community set (12 packages).
- The commercial set links into Control through files of its own: the package
  host table (`builtin.Register`), the `/api/v2` payment, order, coupon and
  invite routes (`router_commercial.go`), the payment gateways and order
  reconciler, and the KernelOrder provider. Behaviour is unchanged; a build
  without those files is the community edition. The v2 route inventory reads
  every `router_*.go` next to `router.go`.

### Removed

- The Agent end-to-end suite (`internal/tests/agente2e`) no longer sets up
  gost: the `gost` shim, the gost-aware `systemctl` stand-in, the
  `Forward.Gost` configuration and `ANIXOPS_GOST_BIN` are gone, since the
  Agent no longer runs gost.
- `scripts/upgrade_legacy_panel_v2.5.0.sh`, the one-off upgrade helper for
  the old native v2board layout on pl-1, and its `docs/UPGRADE.md` section.
  Production runs the installer layout on OVH-PL.
- The dev release and hotfix workflows no longer build the Agent's
  `anixops-relay` (the experimental anixops forwarding engine is removed
  from the Agent; routes run on the network model) or download
  `geoip.dat`/`geosite.dat` into the Agent package (only the removed Xray
  and sing-box cores read them).
- The experimental AnixOps relay prototype in the SDK:
  `sdk/forward/relay` (with `relay/link`), `sdk/forward/driver/anixops`
  (with `relayd`/`relayctl`), its contract fixtures
  `contracts/forward/v1/anixops/`, the network-namespace CI step and the
  nightly relay fuzz job. Production has no relay routes; the Agent drops
  the relay in the same release. `docs/architecture/anixops-protocol.md`
  stays as the design record.
- The Control Center (`control-center/`: Go CLI/TUI, Vue web, Flutter client
  and its Cloudflare Workers API) and its `control-center`,
  `control-center-release` and `control-center-workers` workflows. It kept
  its own users and nodes apart from Control, several of its pages were
  mocks, and Control's admin UI already covers its plugin lifecycle page.
  The Cloudflare Worker (`api.anixops.com`) and its D1 database are not
  touched by this change and are retired by hand.

### Fixed

- An ANX node protocol with the default ALPN `h2,http/1.1` saves again.
  The settings check refused `/` in every list entry, which rejected the
  RFC 7301 ID `http/1.1`; ALPN entries now refuse only whitespace and `,`
  (at most 255 bytes), and server names still refuse `/`.
- The dev build deploy no longer installs on a cold standby Control (a
  stopped service): only the running Control takes a dev build.
- The hotfix deploy dumps the database of the running Control before it
  upgrades it, also on a host managed by AnixOps-ansible (its backup script,
  into `/var/backups/anixops/pg`), and refuses to upgrade when it cannot
  dump; it used to skip the dump silently on a host without
  `/root/pg-backups`.
- The hotfix deploy's database dump runs outside `/root`: the AnixOps-ansible
  backup script runs as `postgres`, whose `find` failed to return to `/root`
  and stopped the deploy before the upgrade.
- Telegram bot: `/bind` ignored its argument, so no member could bind. It now
  binds with the member's subscription link or token, in a private chat only,
  and respects the bot's "allow bind" switch (an e-mail alone is not accepted:
  it does not prove ownership). `/sub` answers the real subscription link
  (first subscription domain, else the panel domain) instead of
  `your-domain.com`.

### Security

- CI: the `ci`, `control-center` and `control-center-workers` workflows run
  with a read-only `GITHUB_TOKEN` by default; the jobs that publish images or
  releases keep their own explicit permissions.
- Control Center web: follow-redirects 1.16.1 → 1.16.2
  (GHSA-mrwp-f3q8-3g9p, high: credentials could follow redirects).
- A login token (JWT) in the URL (`?token=`) is accepted only on a WebSocket
  handshake (the live monitor), not on ordinary API requests, and the text
  access log no longer writes query strings, so node `api_key`/`token`,
  subscription tokens and WebSocket JWTs stay out of the logs (the JSON
  access log already logged the path only).

## 5.0.0-rc.25 - 2026-10-31

### Added

- Nodes with several NICs (uplinks) choose which one the traffic to each
  next device of a route leaves by. On the node page, 协议 → 网络 →
  上联网卡 lists the uplinks (interface, source address and gateway per
  family); each next device gets 自动 (lowest latency) or a pinned uplink.
  Each uplink probes the next device's hop ingress every 10 seconds and the
  page shows the round trip per uplink and the uplink in use. In auto mode
  Control starts on the fastest uplink, leaves a down one at once, and moves
  to a faster one only when it is faster by 10 ms and 15% for three status
  reports and the current one has been used for three minutes.
  `GET/PUT /api/v4/kernel/nodes/{id}/network` carry `uplinks`,
  `uplink_default` and `uplink_choices` and answer `uplink_hops`. Needs the
  matching Agent, which routes each link's peer through its uplink.

## 5.0.0-rc.24 - 2026-10-31

### Added

- An ANX route hop whose network transport is automatic can pick its
  transport mode in the route editor: ANX with the A2 jacket (the default,
  hop port 24443), the bare ANX-Line for trusted lines (hop port 24445, TCP
  and QUIC, with carrier order, multipath and FEC), or a dial-back bare
  ANX-Line whose next device dials the previous one's port 24444 and opens
  no port. The API takes it as `LinkTransport.network_mode`,
  `network_carriers`, `network_multipath` and `network_fec`. Open TCP and
  UDP 24445 on devices that accept a bare ANX-Line, and TCP 24444 on the
  device a dial-back link starts from.
- Upgrade campaigns offer the arm64 anx-node package (`anx-node-<version>-aarch64-linux-musl.tar.gz`)
  when the release in `agent_install.artifact_dir/anx-node/<version>/` lists it in
  `SHA256SUMS`. A release without it still works: arm64 nodes just get no kernel from it.
  The private anx release workflow now builds and signs both x86_64 and aarch64.
- 反向代理 (Reverse proxies), under 节点 → 反向代理
  (`/admin/forward/reverse-proxies`, `GET/POST /api/v4/kernel/reverse-proxies`,
  `PUT/DELETE /api/v4/kernel/reverse-proxies/{id}`). A reverse proxy publishes
  HTTP(S) sites on entry nodes. Each request goes by host name
  (`example.com`, `*.example.com`, `*`) and path prefix to a route's upstreams,
  with balancing, health checks and a circuit breaker. The upstreams are dialed
  from the entry, or from an exit node that Control links to over ANX-A, as it
  does for a forward route's hops. TLS uses an automatic certificate or an
  uploaded one, and an optional HTTP port redirects to HTTPS. Control seals the private key under
  `module_runtime.ca_kek`, and no answer returns it.
  - The entry nodes run it on anixcore and need an Agent and an anx-node with
    the `reverse_proxy` feature.
  - Automatic certificates: Control obtains them from Let's Encrypt (or the
    directory in `ANIX_CONTROL_ACME_DIRECTORY_URL`) with a DNS-01 challenge.
    The TXT records are written through one of the forwarding DNS providers
    (Cloudflare, Alibaba Cloud DNS, DNSPod, Huawei Cloud DNS, webhook) in the
    zone you name. Control renews them 30 days before expiry and retries a
    failure after an hour, and the page shows the error. Only the
    singleton-worker process issues them.
  - The forwarding DNS providers also write TXT records.
  - Migration `0022_reverse_proxies` creates `v5_reverse_proxy` and
    `v5_reverse_proxy_acme_account` (the ACME account, its key sealed).
- SDK: `NetworkPlan.reverse_proxies` (an HTTP(S) reverse proxy listener:
  sites by host, routes by path prefix to balanced upstreams, optional TLS
  certificate, next hop an egress or a route transport) and
  `NetworkStatus.reverse_proxies`, with plan and status validation. Needs
  a kernel with the `reverse_proxy` feature.

### Changed

- The panel no longer shows the commercial entry points. The public
  configuration (`GET /api/v4/public/config`) reports the `community` edition
  and hides the `affiliate`, `order` and `payment` packages, so the 商业 menu
  group (orders, coupons, payment, invite commission) and the user plans and
  orders pages are gone. The plans admin page is listed as subscription
  templates. The routes themselves are unchanged until the commercial set
  moves to its own repository.
- The admin agent list, task and diagnostic routes (`/api/v2/admin/agent/*`)
  act on the Agent Control stream; `GET /api/v2/admin/agent/monitor` answers
  404 for every node because monitor snapshots came from the retired REST
  channel.

### Removed

- The legacy Agent channels are gone: the node API key on the Agent Control
  stream, `/api/v2/agent/*` (register, heartbeat, tasks, result, monitor,
  WebSocket) and `/api/v2/node/*` (register, heartbeat, runtime-health,
  WebSocket) now answer 404. Agents authenticate with enrolled client
  certificates only; `Enroll` takes only one-time enrollment credentials.
  UniProxy and the v2board gRPC services are unchanged.
- `agent_control.mtls` (`off`, `optional`, `preferred`) and
  `agent_control.legacy_sunset` are removed and ignored with a startup note;
  the `anixops_agent_legacy_requests_total` and `anixops_agent_mtls_mode`
  metrics are gone.
- `GET /api/v4/kernel/agents/transports` no longer reports `mode` or `sunset`.
- `POST /api/v4/kernel/network/migrate-gost` and the "Move gost routes to ANX" dialog on the Routes page. FR-test and the Agents hold no gost routes any more; a stored route that still has an ENGINE_GOST hop stays unplanned (flagged `gost_removed`) until it is edited onto the network model or deleted.

### Fixed

- The dialing end of a QUIC carrier reaches a NAT hop ingress at its mapped
  public port, as TCP already did.
- A route's detail page no longer shows "未上报" for a hop node that runs the
  route on the network model but never joined the forward inventory (for
  example an exit device of an ANX route). `GET /api/v4/forward/nodes` now
  also lists the proxy nodes that have a network model device, with the
  reports of their network status.

## 5.0.0-rc.23 - 2026-10-31

### Fixed

- Pins Agent rc.23: a node whose snapshot still names a retired core (xray,
  sing) now runs on anixcore instead of stopping the Agent, which made the
  rc.22 upgrade campaign roll back on such nodes.

### Notes

- The C2 / C3 reverse dial-back of rc.22 (a reversed `anx_line` transport
  whose `carrier_order` names `c2` / `c3`) needs anx-node
  `0.1.0-alpha.4` or later on both ends: older kernels reject
  `--reverse-quic` / `--reverse-faketcp` and `anx_line.reverse_quic` /
  `reverse_faketcp`. Copy the release into
  `agent_install.artifact_dir/anx-node/0.1.0-alpha.4/` and run a kernel
  upgrade campaign before giving a reversed transport `c2` / `c3`. An empty
  order (C1 only) works with any kernel that has reverse dial-back.

## 5.0.0-rc.22 - 2026-10-31

### Added

- A reversed `anx_line` transport keeps its `carrier_order`: with `c2` / `c3`
  the egress also dials back over QUIC (the reverse port, UDP) and fake TCP
  (the reverse port + 1, IPv4 only), which Agent #100 wires to anx-server and
  anx-node. An empty order is still `c1`. `c3` is refused with an IPv6
  `reverse_host` or `reverse_port` 65535.
- ANX-A is a node protocol users connect to. A node protocol of type `anx`
  (default port 8443, A2 jacket over TCP) runs on the node's anx-node kernel
  with `server_names`, `dest` and `alpn` settings. The AnixOps Net
  subscription format carries it as an `anx://` link with the user's key
  (derived from the UUID), the SNI and the server public key the Agent
  reported; other subscription formats leave ANX nodes out. The protocol
  editor has an ANX form. A node that has not reported its server key yet has
  no link.
- `config/commercial-boundary.json` and `check_commercial_boundary.py` record
  which code forms the commercial set (payment, order, coupon, invite
  commission) and fail a change that adds a dependency on it from the
  rest of Control. No behavior changes; see
  `docs/architecture/commercial-boundary.md`.
- Backups cover PostgreSQL. A PostgreSQL panel now gets the daily, pre-migration
  and manual bundles, their verification, the retention, the alerts and the
  `backup` commands, like a SQLite one. The database member of a bundle is a
  `pg_dump` custom-format archive (`database.pgdump`, manifest
  `database_kind: postgres`) taken from one exported snapshot, so the row counts
  in the manifest are exactly the dumped state. A bundle is verified by
  restoring it into a scratch database on the same server, so the database role
  needs `CREATEDB`. `backup restore` restores into an empty database; with
  `--replace` an existing one is renamed to `<name>_replaced_<UTC time>`, never
  deleted.
  Install `pg_dump` and `pg_restore` (the `postgresql-client` package, the
  server's major version or newer) on the machine Control runs on. Without them
  a PostgreSQL panel starts and migrates as before (no pre-migration bundle),
  the backup page says what is missing and the stale-backup alert fires.
- A route's entry node behind NAT can be given a public address by hand. The
  route editor has a public address field per entry node (host, host:port or
  [v6]:port), stored as the route label `entry-public/<node ref>`. Without it
  the entry follows the node's NAT entry (public address and mapped port).
- A subscription group edits the nodes its protocols produce: name, address,
  port, SNI and other display fields (and an advanced JSON), per node and per
  entry, without changing the source node. "Edit nodes" is in the group's
  protocol list; "Reset all edits" restores the source values.
  `GET/PUT /api/v4/admin/subscription-groups/:id/protocols/:protocol_id/nodes`
  and `DELETE /api/v4/admin/subscription-groups/:id/node-overrides`. The
  protocol type and the credentials stay the source's.
- The nodes a protocol produces for each entry can be reordered in the same
  panel (`order` in the `PUT .../nodes` body); reset restores the entries'
  own order.
- `GET /api/v5/settings/catalog` lists the options 系统设置 offers (key,
  section, kind, choices, limits, the value in force); the console draws
  the 通用 links and the 数据与保留 choices from it.

### Changed

- The cross-repository Agent E2E drops the nftables-only forward scenarios and the root/netns lane, because the Agent removed the nftables engine.
- The cross-repository Agent E2E runs the Agent's VLESS node on anixcore (built
  from the pinned `networkcore_anixops`, `NETWORKCORE_REF`) instead of the
  sing-box core, which the Agent no longer carries. The Agent is built with
  `-tags anixcore`; the dev release workflow drops the removed core tags.
- The order admin routes, the dashboard's order and income figures, the
  order-paid notification and invite-code registration moved behind small
  extension points (`RegisterDashboardContributor`, `RegisterInviteRedeemer`)
  so nothing outside the commercial set references it. Routes and responses
  are unchanged.
- Node groups no longer have a kind, a protocol template or subscription groups. A machine that joins a group is a clean node without protocols (migration `0020_node_groups_without_templates`); the group keeps its token and the defaults its nodes copy. The join dialog's quick-create form asks only for a name, and the old forward-node compatibility in groups is gone.
- The node protocol editor is a form first, like 3x-ui: choosing a protocol,
  TLS mode and transport shows only the fields that apply (VLESS flow,
  Shadowsocks cipher, WebSocket/gRPC path, host and service name, TLS SNI and
  fingerprint, Reality target, short id and keys, Hysteria2 bandwidth and
  obfuscation, TUIC congestion control). The whole protocol as JSON is the
  Advanced JSON tab and stays in step with the form; `custom_config` and keys
  the form does not know are kept.
- The node group template editor shows the same protocol and transport fields.
- Migration `0021_drop_load_balancer` drops the unused `v2_load_balancer`
  table (SQLite and PostgreSQL).
- 系统设置 is sorted into sections you pick from: 通用 (subscription domains
  and links to the mail and sign-in security settings), a new 数据与保留
  (the access statistics switch and a preset retention list), and a new 高级
  that holds the raw configuration key table, with a troubleshooting warning.
  The configuration key list no longer shows the scheduler's internal
  `scheduler.*` keys (`GET /api/v2/admin/system/configs`).

### Removed

- The legacy handlers of the affiliate, order and payment routes. The 43
  routes (invite commission, orders and coupons, payment gateways, callbacks
  and records) are `native` in `config/package-extraction.json`: the package
  hosts, which already served them by default, answer alone and the router
  binds the bare gateway. The old handler tests and the legacy-versus-native
  parity packages `ordercompat` and `paymentcompat` are gone with them, and
  the generated Swagger documents no longer list those routes.
- The 部署编排 page (`/admin/deployments`) with its topologies, node roles and
  operation timeline is gone from the admin panel; the old URL redirects to 节点.
  Nodes and relays are configured on the node page and the ANX network model.
- The node list and the node page no longer show the 旧版 (Legacy) and API key
  stream connection types: the Agent channels are the mTLS stream, third-party
  node software and offline. `GET /api/v4/kernel/agents/transports` drops
  `summary.legacy`, `legacy_only`, `connection.type` values `legacy` and
  `apikey_stream`, `status: legacy` and the `legacy` required blocker; sightings
  of the retired channels (API key stream, REST, WebSocket, clean agent) are not
  listed. `anix-control agents transports` loses `--legacy-only`, and the
  startup warning only names nodes that never enrolled.
- The load balancer feature. Nothing ever selected a node through it: the
  system settings page 负载均衡, the `/api/v2/admin/loadbalancers*` routes
  (and their `proxy.loadbalancer.*` package routes, `LoadBalancerService`
  and the proxy-node `kernel.storage.adopt:v2_load_balancer`,
  `kernel.view:kapi_forward_node_v1` and `kernel.nodeops.diagnose.v1`
  capabilities) are gone. Forward load balancing and failover are
  unaffected.
- The `nftables-forward` and `nat-egress` official packages (扩展 → nftables
  Forward and NAT Egress) are gone. Relays run on the network model (ANX), and
  a node's egress NIC, source and gateway are set on its node page (网络), so
  both plugins did the same work twice. On the first start of this release
  Control disables any installation of them (the rows and releases stay for the
  record); nothing else needs to be done. The nftables Ansible playbooks and
  `v2b_forward_nft.sh` are removed with them; `forward_legacy_cleanup` still
  deletes the old nftables tables from a host.
- The forward SDK's nftables driver (`sdk/forward/driver/nftables`), its nft
  golden scripts (`contracts/forward/v1/nft`) and the netns end-to-end suite
  (`sdk/forward/e2e`) are deleted, together with the "Forward Netns E2E" job and
  the nftables kernel check in Backend Tests. Nothing imports them any more: the
  Agent retires nftables forwarding and relays run on the anixops driver.
- The `/api/v3` topology and deployment endpoints (`/topologies*`, `/deployments*`,
  `/observed-states`), the topology deployment executor, diagnosis and delete
  services. Agent plugin dispatch stays off until M4. The `v3_kernel_topology_*`
  tables are left in place; a later migration can drop them.
- The V2bX Ansible node deploy helper (`config/deploy/ansible/nodes/`:
  `deploy_v2bx.yml`, `deploy_from_inventory.sh`, `bootstrap_ssh_key.yml` and
  their templates). Nodes are onboarded and upgraded by the AnixOps Agent
  through Control; no third-party node program is deployed from this repository.

### Fixed

- Control's probe of an entry listener dials the node's NAT entry or the
  route's public address at the mapped port, not the route's listen port on
  the node's first public address; subscriptions offer the same address.
- An ANX route no longer shows every node, the exit included, as never
  reported, nor only its first hop. A node on the network model reports in its
  `NetworkStatus` (network.v1), which now fills its summary, and
  `GET /routes/{id}/health` adds each hop's own transport and exit egress with
  the round trip its device measured. Needs an Agent that reports link round
  trips for them to show.

### Security

- The web build uses `follow-redirects` 1.16.2, which fixes advisory
  GHSA-mrwp-f3q8-3g9p (credentials following redirects). The Frontend Build
  audit gate failed on it for every pull request.

## 5.0.0-rc.21 - 2026-10-30

### Added

- The JumpServer workflow's `control` action fills
  `@@DETECTED:<node>:<interface>:<field>@@` in `api_body` with an address or
  gateway the node's Agent detected, masked, so a node's network settings can
  be set from the public workflow without typing addresses.

### Fixed

- A node with anx-server reports its network status again. The anx-server
  hybrid key (X25519 and ML-KEM-768) is about 2.5 KB of text, past the
  1 KB text cap, so the Agent refused to build the status and Control never
  got the key: every ANX route into that node stayed pending. Public keys and
  `anx_line.server_public` now take up to 8 KB.

## 5.0.0-rc.20 - 2026-10-30

### Added

- The node page's 网络 settings offer the interfaces the node's Agent
  detected: pick the egress interface, and its source addresses and
  gateways fill in, instead of typing them (手动填写 still types them).
  `GET`/`PUT /api/v4/kernel/nodes/{id}/network` answer `detected`
  (`name`, `addresses_v4`, `addresses_v6`, `gateway_v4`, `gateway_v6`) and
  `detected_at`, from the interfaces in the Agent's network status (Agent
  5.0.0-rc.20 or later).

### Changed

- Nodes install Agent v5.0.0-rc.20, which reports the host's interfaces,
  addresses and default gateways for the node page's network settings.

## 5.0.0-rc.19 - 2026-10-30

### Added

- ANX-Line reverse dial-back in the network model: a transport's
  `anx_line.reverse` (with `reverse_host`, `reverse_port`, default 24444)
  has the accepting device open no port and dial the dialing device's
  reverse listener instead. Plans carry `reverse`, `reverse_listen` (dialing
  end) and `reverse_dial` (accepting end) and no carrier addresses; only
  bare `anx_line` (l1, c1) runs reversed.

### Changed

- Nodes install Agent v5.0.0-rc.19. A node whose network plan routes over
  ANX (Control's automatic routes) no longer refuses the plan after the
  upgrade with `this Agent does not run COMPONENT_EGRESS hop v1`: anixcore
  with anx-node lists the hop egress. Because of that refusal, the rc.18
  Agent upgrade rolled back. The Agent also runs ANX-Line reverse dial-back.

## 5.0.0-rc.18 - 2026-10-30

### Added

- Node network settings for NAT and multi-homed machines. The node page's
  协议 tab has a 网络 section (`GET`/`PUT /api/v4/kernel/nodes/{id}/network`,
  audited as `network_node_settings`) for the egress interface, the IPv4/IPv6
  source address and gateway, and the hop port. The automatic line, egresses
  and hop ingress of the routes through the node follow these settings
  instead of the default route. When a NAT entry's port map covers the hop
  port, the hop ingress is of kind `nat` at the entry's host, and the
  previous device dials the mapped public port.

### Changed

- Nodes install Agent v5.0.0-rc.18. The anixcore core now takes panel proxy
  nodes. Before, it refused their tags, and every node fell back to xray or
  sing-box.

## 5.0.0-rc.17 - 2026-10-30

### Added

- Manual Agent upgrade: **升级节点** has a 手动选择 mode that upgrades only
  the ticked nodes, at once in a single batch without the 30 minute
  minimum (a failed node is still rolled back). The upgrade plan lists the
  eligible nodes with their name and current Agent version, and
  `POST /api/v4/kernel/agents/upgrades` takes `"nodes"` for it.
- ANX routes can have several entry devices for entry HA (with
  `listen.entry_hostname`). Each entry device runs the route's port
  forward: the first on the transport the route names, the others on a
  transport of their own into the same ingress (or, on a single-hop route,
  an internet egress of their own), chosen by the network model. An entry
  without one waits on its own while the others run. Health, latency,
  diagnosis and the DNS binding judge every entry device, so DNS fails
  over between them.
- ANX routes get health, latency history, diagnosis and DNS entry failover.
  The entry's anixcore checks each target through the whole route and the
  Agent reports the result in the port forward's status
  (`PortForwardStatus.targets`). Control serves it as the route's health
  (`GET /routes/{id}/health`, now with `node_ref` on each item), folds it
  into the latency history, diagnoses the route from the network model
  (device plan, port forward, transports, egress, target health, a dial of
  the entry), and lets the DNS binding judge the entry device by the same
  facts. The route page reads its health table from the route's health.

### Changed

- Pins Agent v5.0.0-rc.17: port forwards report their targets' health,
  and an Agent with anx-node installed starts again (the anixcore runtime
  directory moved below the unit's `RuntimeDirectory`; the rc.16 upgrade
  was reverted for it).

- ANX routes no longer need a hand-written network model: the route editor
  lists every node whose Agent is connected, and a hop's transport and the
  exit's egress default to 自动. Control then adds what the route needs to
  the plans (a line on the device, an internet egress, and an ANX link on
  port 24443 with its link key), under `auto-` ids the model document
  cannot use. `GET /api/v4/kernel/network` returns these devices as
  `nodes`.
- Install commands no longer carry `--forward`, and new route hops run only
  on the network model (ANX): the route editor has no engine picker for them.
  A route still on nftables keeps showing its engine. The script still
  accepts `--forward` from older commands.
- The node page's engine card no longer lists gost (removed) and anixops
  (never enabled), which an Agent still reports as unavailable. It lists ANX,
  the network model's anx-node, instead. The route editor no longer offers
  the anixops engine; a hop already on gost or anixops still shows it.

### Removed

- `POST /api/v4/kernel/nodes/forward-<id>/convert` is gone, with the rest of
  the proxy/forward split: there is nothing left to convert to. Node groups
  no longer take or show a `kind`; every group makes regular nodes, and one
  without protocols makes nodes that only run the network model (ANX).
- Nodes no longer come in two kinds. The node page drops the role column, the
  "Forward hosts" tab, the unconverted-node banner and the convert-to-forward
  buttons; node groups drop the regular/relay choice. A group with no
  protocols ("None" preset) gives nodes that only run the network model (ANX).
  `/admin/forward/inventory` now opens the node page.

### Fixed

- The JumpServer `run` action (and the dev build deploy that uses it) no
  longer fails because one host in the fleet has no Python: Ansible cannot
  run the command there, so the run warns and goes on.

## 5.0.0-rc.16 - 2026-10-30

### Changed

- Pins Agent v5.0.0-rc.16: kernel upgrades install anx-server (ANX-Line's
  accepting end) next to anx-node, the cross-border l2 jacket falls back to
  the site it wears (`--dest`), the forwarding sysctl drop-in raises the
  socket buffers to 8 MiB, and the Agent accepts dev build versions.

### Added

- Dev builds, an internal test channel (`docs/RELEASING.md`, "Dev builds"):
  after every green `main`, `.github/workflows/dev-release.yml` publishes a
  pre-release such as `v5.0.0-rc.15.dev.42` holding Control and the Agent at
  the same version, signed with the official key. A manual run with `deploy`
  installs it on the production Control after a database dump. Release tags,
  `install.sh`, `agent_install.agent_version`, the Agent installer and Agent
  upgrade requests accept these versions, and the node page's github mirror
  downloads a dev Agent from the Control pre-release.
- Feature flags for unfinished work (`internal/features`): a feature in the
  dev stage runs in dev builds only. `GET /api/v4/kernel/features` lists the
  build's channel and the gated features.

### Fixed

- The Agent unit the install script writes adds `CAP_NET_RAW` to its ambient
  and bounding capabilities: ANX-Line's fake-TCP carrier (c3), which anx-node
  and the Agent's anx-server run, needs raw sockets and failed without it.
  Re-run the install script on a node to rewrite its unit.

## 5.0.0-rc.15 - 2026-10-29

### Changed

- Control and the Agent release together again: this release pins Agent
  v5.0.0-rc.15 (unchanged from Agent rc.13, which treats an empty VMess/VLESS
  network as tcp). From here on every Control release ships an Agent release
  with the same number.

### Fixed

- The install readiness check (节点 → Agent 版本) checks the Agent release
  this Control was built with. Before, a Control-only release such as
  5.0.0-rc.14 looked for an Agent of its own number in
  `agent_install.artifact_dir` and warned to set `agent_install.agent_version`,
  although install commands and upgrade campaigns already used the pinned
  Agent release.

## 5.0.0-rc.14 - 2026-10-29

### Changed

- The sidebar has no 转发 item any more. 节点 is the one network area: the
  node page, 转发概览, 路由, DNS and 分流 share one segmented control at the
  top of each page, and the command palette finds the forwarding pages as
  sections of 节点. Links and bookmarks to `/admin/forward/...` keep working.

## 5.0.0-rc.13 - 2026-10-29

### Changed

- The console has one node page. 节点 (`/admin/nodes`) lists every machine
  with a 角色 column: 落地 for a node with protocols, 中转 for one without
  protocols or carrying forward-route hops, with its hop count and hop
  errors. The forwarding area loses its 节点 section: `/admin/forward/inventory`
  opens the node page's new 转发主机 tab, which holds Ansible hosts and
  forward nodes not yet converted (with 转为常规节点). A node's 转发设置 is in
  its row menu.

## 5.0.0-rc.12 - 2026-10-29

### Added

- Agent upgrade campaigns install anx-node, AnixOps' own node kernel with
  ANX, with the Agent. Control serves an anx-node release copied into
  `<agent_install.artifact_dir>/anx-node/<version>/` at
  `/install/kernel/anx-node/<version>/<file>`. `agent.upgrade` gains
  `kernels`, which carries the newest release's package, its `SHA256SUMS` and
  the SSH signature that the Agent verifies. With kernels, nodes that already
  run the target are offered the upgrade too, so their Agent installs a
  kernel it lacks. A campaign refuses to start while the release there is
  incomplete.

### Fixed

- Upgrading to 5.0.0-rc.11 from a release that had the gost-mesh package
  enabled no longer fails every built-in package. Before, the leftover
  gost-mesh installation named the removed nodex settings, every package
  failed with `enabled plugin gost-mesh is invalid`, the identity gateway did
  not start and `install.sh update` rolled back to a release that cannot read
  the migrated database. Control now disables the installation of a retired
  package at start, audited as `retired`. On an rc.11 Control that is stuck
  this way, disable it by hand and restart:
  `UPDATE v3_kernel_plugin_installation SET enabled = false, state = 'disabled' WHERE plugin_id = 'gost-mesh';`

## 5.0.0-rc.11 - 2026-10-28

### Added

- The `Release Tag` workflow tags a commit of `main` after the version
  check and starts the CI/CD Pipeline on the tag, for releases cut without
  a machine that may push tags (`docs/RELEASING.md`).
- Entry HA can judge entry addresses from the clients' side: a DNS
  binding's optional `vantage` selector (a node label such as `region=cn`)
  has the forwarding nodes carrying it dial every published entry address
  (`NodeForwardState.vantage_probes`, reported back as
  `NodeForwardReport.vantage`). An address more of them find down than up
  leaves the DNS records, with the never-empty rule kept, and the route's
  DNS status shows the unreachable addresses (migration 0015). The binding
  form and the entry HA card on the route page show both. Agents need the
  matching probe loop to report results; until then nothing changes.
- Forwarding keeps a latency history: every upstream health check the
  nodes report is folded into five-minute buckets per route, hop, node and
  upstream (`v4_kernel_forward_latency`, migration 0014), kept for 7 days.
  `ForwardControl.GetLatency` and `GET /api/v4/forward/routes/{id}/latency`
  answer them, and the route page draws each hop's latency over the last
  24 hours or 7 days with the failed checks counted.
- Panabit iWAN lines: third-party iWAN ingresses (a real Panabit device
  carrying traffic over an IPLC, for example) that AnixOps Net logs into with
  each line's one shared account. Control runs nothing on a line.
  - `GET`/`POST /api/v4/kernel/iwan-lines` and
    `PUT`/`DELETE /api/v4/kernel/iwan-lines/{id}` manage them: name, host,
    port, username, password (never answered; an empty one on an update keeps
    it), MTU and XOR masking. A line that node entries use cannot be deleted.
    Writes are in the operation log (module `iwan_line`) without the login.
  - Node entries have a third kind, `iwan` (`iwan_line_id`): the node's
    VMess, VLESS, Trojan and Shadowsocks protocols are offered again,
    reached at the entry's host through the line, besides the node's host
    or its other entries. The node's own protocol encrypts the whole path;
    iWAN does not.
  - The node page's 入口 sheet offers the iWAN kind, and its "iWAN lines"
    sheet manages the lines.
- Subscription format `anixops` (AnixOps Net, chosen by its User-Agent
  `AnixOpsNet/...`): the V2Ray link list plus each line as an `iwan://` link
  and `via=<line name>` on the links reached through it. Other formats leave
  the lines and those links out. Older AnixOps Net versions skip `iwan://`
  links; a VMess link with `via` needs a version that reads it.
- The network model planner takes forward routes (`networkmodel.Forward`:
  entry node, listen port, targets, policy, transports, egress) and plans
  each as a port forward on the entry device, with its transports planned
  once and shared with paths and other forwards that continue the same way.
  A forward that cannot be planned yet (broken chain, missing key, a
  transport that continues elsewhere, a taken port, a bad policy) is listed
  under `pending` with `forward` instead of failing the document.
  `sdk/network.CheckPortForward` checks a port forward on its own. Nothing
  feeds forwards in yet.
- `anixops.network.v1` port forwards carry their route's policy:
  `PortForward.policy` (`ForwardPolicy`: balance `round_robin` / `random` /
  `ip_hash` / `least_conn` / `failover`, TCP health checks, circuit breaker,
  PROXY header `off` / `v1` / `v2`, `bandwidth_bps`, `max_conns`) and target
  `weight` / `priority`, as the kernel's forward inbound runs them
  (networkcore #139). `sdk/network` checks the values and bounds.
- forward.v1 ENGINE_NETWORK routes are planned on the network model: the
  SDK validates them when `validate.Options.EnableNetwork` is set (every
  hop ENGINE_NETWORK on one device, an explicit listen port, each link a
  `network_transport_id`, the exit a `network_egress_id`, PROXY protocol
  v1 or v2) and the forward.v1 planner leaves them out of NodeForwardState.
  Control turns each into a port forward of its entry device's
  NetworkPlan in the same transaction as the route change, pausing it
  while the kernel enforces the route's expiry or quota.
- The port forwards' byte counters in NetworkStatus meter the route's
  entry hop, so traffic statistics and quotas work as for other engines;
  a lower value than the last one starts a new counter epoch.
- `POST /api/v4/kernel/network/migrate-gost` moves every gost forward route
  onto the network model in one plan (`dry_run` reports without changing
  anything): adjacent hops get a network model transport (bare `anx_line`
  between nodes labelled `link=iepl`/`link=iplc`, the A2-jacketed `anx`
  kind with the gost link's server name otherwise) with the hop egress and
  ingress it needs, the exit an internet egress, and the entry keeps its
  allocated port. nftables routes stay; routes the model cannot carry yet
  (several nodes on a hop, a device without a line, an untrusted link
  without a server name) are listed with the reasons.
- Agent Control serves `network.v1`: an Agent that lists it with its
  `device_capabilities` (and config.v1) gets its stamped `NetworkPlan` as
  the configuration member `network`, pushed as soon as a model write moves
  its plan generation. Its `NetworkStatus` arrives as a package report
  (`network` / `network.status` / `v1`, forward nodes included); Control
  keeps the latest one per device (shown under `devices[].status` of
  `GET /api/v4/kernel/network`) and its public keys, and a new ANX-Line
  server key plans the paths that were waiting for it.
- The device network model on Control (`internal/networkmodel`,
  migration 0016): an administrator declares lines on nodes, user and hop
  ingresses, internet and hop egresses, ANX-Line transports between
  devices and paths as one document (`GET`/`PUT /api/v4/kernel/network`,
  with an optional revision check). Every device's `NetworkPlan` must pass
  the planner (sdk/network checks plus the cross-device rules) before the
  document is stored. Each ANX-Line transport gets a random link key
  sealed under `module_runtime.ca_kek`
  (`POST /api/v4/kernel/network/transports/{id}/rotate-key` rotates it);
  devices get a new plan generation when their plan changes, and
  `GET /api/v4/kernel/network/devices/{id}/plan` shows a plan with the
  keys redacted. Paths wait (listed as pending) until the accepting device
  reports its ANX-Line server key.
- Draft device network contract `anixops.network.v1`
  (`sdk/api/network/v1`, docs/design/network-model): the per-device
  `NetworkPlan` (lines, ingresses, egresses, transports with ANX-Line link
  settings, paths, relay forwarding), the `DeviceCapabilities` an Agent
  offers with the capability `network.v1`, and its `NetworkStatus`.
  `sdk/network` carries them over the Agent Control stream (Hello
  attribute, nodeconfig member `network`, PackageReport), checks plans
  against the planner invariants, hashes and stamps them. Golden plans for
  the Agent and the kernel live in `contracts/network/v1`. Control does not
  serve it yet.
- Contracts for moving forward routes onto the device network model, the
  first step of replacing gost (design: docs/design/network-model,
  第 5 步):
  - `anixops.network.v1`: `NetworkPlan.port_forwards` (`PortForward`: a
    listen endpoint, tcp/udp, 1 to 64 targets, and an internet egress or a
    dialing transport as next) and `NetworkStatus.port_forwards` with
    cumulative byte counters. `sdk/network` checks both.
  - `anixops.forward.v1` (additions only): `ENGINE_NETWORK`,
    `LINK_SECURITY_NETWORK` with `LinkTransport.network_transport_id`, and
    `Hop.network_egress_id`, and `PROXY_PROTOCOL_V1`. Route validation
    refuses all of these until Control plans network routes.
- `POST /api/v4/kernel/nodes/forward-<id>/convert` turns an Agent forward
  node into a regular node without protocols, moving its route hops, ports
  and DNS rows in one step (dry run first; super administrators only). The
  forward Nodes page offers it as "Make a regular node" and then shows the
  new node's install command.
- Panel: the route editor can build ANX network routes (engine "ANX", network transport per link, network egress on the exit, PROXY protocol on the exit), and the Routes page has a "Migrate gost routes" dialog with dry-run and apply.

### Changed

- The systemd Control installer (`scripts/install.sh`) keeps the Agent
  release Control installs nodes with: an empty `agent_install.artifact_dir`
  is set to `<data_dir>/agent-releases`, and after a healthy install or
  update the release `/install/agent.env` names is downloaded into
  `<artifact_dir>/<tag>/` (both zips with their `.dgst` and `.sig`,
  `SHA256SUMS` and `SHA256SUMS.sig`, checked against the official key).
  Nodes then download the Agent and its checksum from Control, so hosts
  that cannot reach GitHub (mainland China) install with the copied command
  alone. A failed download is a warning; nodes then use GitHub as before.
- The Agent install script writes `net.ipv6.conf.<if>.accept_ra = 2` for
  SLAAC interfaces by default when it turns forwarding on, so a forward
  node keeps its IPv6 default route without `--accept-ra`. `--no-accept-ra`
  turns it off; `--accept-ra` is still accepted.
- Database migration `0013_iwan_lines` adds `v5_iwan_line` and
  `v5_node_entry.iwan_line_id`.
- The accepting end of an `anx_line` transport gets its listen addresses in
  its plan (`tcp_addr` / `quic_addr` / `faketcp_addr`: the hop ingress's
  listen address with the transport's port per carrier); `server_public`
  stays the dialing end's only.
- Network model transports: bare `anx_line` is only for trusted segments
  (IX, private line, domestic) and needs `trusted: true` in the document.
  Every other segment, cross-border ones above all, takes the new kind
  `anx` (ANX-A): planned as an `anx_line` link under the A2 jacket (`l2`,
  server name required, c1 only), which anx-server shapes. WireGuard is not
  used across borders.
- One machine is one node: a relay is a regular node without protocols
  (`docs/design/node-unification`). Node groups make regular nodes (a
  group without protocols makes relays; existing forward groups are
  migrated), new forward nodes are Ansible hosts only, and the install
  command of a relay carries `--forward`, which turns forwarding on for the
  regular node.
- The nightly Go Race Detector runs in three shards and builds the pure-Go
  SQLite (`modernc.org/...`) without race instrumentation, so it finishes
  inside its timeout again; the Makefile `-race` targets use the same flag.
- The Agent install script no longer creates `anixops-gost.service`, the
  `anixops-gost` account or `/var/lib/anixops-gost`; it retires them with
  the rest of the legacy forward runtime when an earlier install left them.
  The Agent unit drops the `anixops-gost` supplementary group and the polkit
  rule only lets the Agent restart its own unit. `--uninstall` removes only
  the Agent's own account; the retired `anixops-gost` account goes with the
  legacy cleanup.

### Removed

- The v3 flux forwarding panel and its runtime, replaced by forward.v1 on
  the network model: the admin forward, tunnel, NodeX, test-connection and
  forward statistics routes, the speed-limit routes, the user forward
  routes, the forward-agent register/heartbeat/report routes,
  `/api/v2/forward/agent/rules`, `/flow/upload` and the internal forward
  traffic routes now answer 404. `POST /api/v2/user/reset` stays and
  accepts only `type: 1` (the user's own traffic).
- The NodeX, local and Ansible forward runtimes, the gost and Ansible
  statistics workers, the flux flow-reset worker, the latency prober, the
  forward-agent bridge worker and `anix-control forward legacy`. The
  `forward_runtime.*` configuration keys are ignored (a warning names them)
  and the 系统设置 › 运行时 page is gone. The v3 forward tables stay in the
  database untouched.
- The KernelNodeOps `forward.*`, `diagnose.forward`, `diagnose.node_stats`,
  `diagnose.tunnel`, `diagnose.forward_backend` and `cleanagent.issue`
  kinds answer UNIMPLEMENTED; `diagnose.endpoints` stays.
- The `gost-mesh` official package (its Control host, WebUI, release
  gate and pinned gost runtime). Control now builds 17 official packages.
- 诊断's generic actions name only `anix-agent`: the Agent no longer runs
  gost, so `gost` is refused as a service (the cross-repo E2E reads the
  Agent's own unit instead).
- The WireGuard dual-node relay (a domestic entry carried to an overseas
  exit over a gost `relay+quic`/`relay+wss` tunnel), removed with gost; the
  Agent already refuses a WireGuard node with relay settings. Control
  refuses `settings.relay` on a WireGuard protocol (clear it to save the
  protocol), no longer adds a default gost relay or `tunnel_type` to the
  node config, and the protocol editor has no relay section. A protocol
  stored with a relay keeps reaching its Agent as stored, which refuses it
  rather than egress from the entry. The protocol templates describe a
  single-node WireGuard (a node group template with a relay is refused
  too), and `scripts/deploy_wireguard_gost_quic.sh` is
  gone. Cross-border paths run on the network model (ANX-A).
- The gost forward engine is retired. Control refuses a route with an
  `ENGINE_GOST` hop on create and update. A stored route still on gost is
  no longer planned: it shows "gost removed" and keeps its ports until it
  is moved to ANX (`POST /api/v4/kernel/network/migrate-gost`) or deleted.
  The SDK's gost driver (`sdk/forward/driver/gost`), its rendered goldens
  and the gost end-to-end tests are gone. The route editor offers nftables
  and ANX, and no longer suggests inserting a gost relay. The SDK still
  validates and plans `ENGINE_GOST`, so the contract fixtures stay readable.
  The cross-repo Agent end-to-end suite runs its forward route on nftables
  in the netns lane only; the main lane skips it.

### Fixed

- A flaky Agent Control test no longer fails when the hello ack reaches the
  client before Control registers the session.

## 5.0.0-rc.10 - 2026-10-27

### Added

- Forward routes in subscriptions (加入订阅, node-onboarding Phase 10). A
  route whose target is a proxy node's enabled protocol (the node's host or
  the protocol's own host and the protocol's port, or a loopback target of
  a last hop on the node) can be published from the 订阅 card of its page:
  the protocol's subscription groups then offer it again at each entry
  node's address and allocated port (or at the route's entry HA hostname),
  with the protocol's settings and keys, named "<protocol> | <route>" or a
  display name. A paused route, or one that does not forward the protocol's
  TCP or UDP, stays published and is left out until fixed. API:
  `GET`/`PUT /api/v4/kernel/forward-routes/{id}/subscription` (audited,
  module `forward_route_subscription`); migration
  `0012_forward_route_subscriptions` adds `v5_forward_route_subscription`.
  This replaces the child relay node (`parent_id`), which ran no Agent and
  so never reached a subscription.

## 5.0.0-rc.9 - 2026-10-27

### Changed

- CI runs the Frontend E2E shards in the official Playwright image
  (`mcr.microsoft.com/playwright`, the visual job's image) instead of
  installing Chromium and its system packages on every run. A step fails the
  job when `@playwright/test` in `web/package-lock.json` no longer matches the
  image tag, so bump both together.

## 5.0.0-rc.8 - 2026-10-27

### Added

- Panabit iWAN nodes. A node protocol of type `iwan` (anixcore's iWAN
  inbound, a UDP layer-3 tunnel without encryption) carries `pool`, `mtu`,
  `dns_upstream`, `allow_encrypt`, `allow_client_to_client` and
  `fixed_addresses` (panel user id to address) to the Agent over UniProxy
  and gRPC; the settings are validated when the protocol is saved. The admin
  protocol editor has an iWAN form that marks the protocol unencrypted.
  Users log in with their user id and the first 16 hex digits of their UUID;
  the subscription format `iwan` (`?type=iwan`) gives them an iwand
  configuration. Needs an anix-agent with the anixcore `iwan` mapping.
- Route diagnosis checks a target that is a proxy node's address against
  the node's protocols (Control's records, `CONFIG` step with the target).
  It fails as `target_no_protocol` when no enabled protocol of the node
  listens on the target's port, listing the node's ports (a route to
  `:11113` on a node whose Shadowsocks runs on 11111 and 11112 connected and
  then failed in the client, and its UDP probe only ever said
  inconclusive), and as `target_l4_mismatch` when the route does not
  forward the protocol's transport (a UDP-only route to Shadowsocks, or a
  TCP-only route to Hysteria2, TUIC, WireGuard or iWAN). A matching target
  reports `target_protocol` with the node and protocol.
- Subscription groups can order their node protocols and give each one a
  display name. 订阅分组 → 节点协议 has an 排序与名称 sheet: drag a row (or
  use ↑/↓ on its handle, or the arrow buttons) into place and type the name
  subscribers see; an empty name keeps "<node> - <protocol>", and a node with
  entries still appends " | <entry>". Subscriptions list each group's
  protocols in that order at once; linked protocols the order leaves out
  follow by id. The table shows each protocol's name in the subscription.
  `GET` and `PUT /api/v4/admin/subscription-groups/{id}/protocol-layout`
  read and replace the order and names (table
  `v5_subscription_group_protocol`, migration
  `0011_subscription_group_protocols`).

### Changed

- CI: the mocked browser E2E gate runs in three parallel jobs, Frontend E2E
  (1/3 to 3/3), against the production bundle (`vite preview` of `public/`)
  instead of the dev server, and records traces and videos only for a
  retried test instead of every test. The rest of the old Frontend Build job
  is now Frontend Checks; Frontend Build, still the required check, passes
  when Frontend Checks and every shard passed. Locally `npm run test:e2e`
  still uses the dev server.
- The proxy node page's 加入转发清单… button is now 用作转发节点…, and its
  dialog says what it does: routes may use the node as an entry, relay or
  exit hop. It does not convert the node or change any subscription; to
  have users connect through a forwarder, add the forwarder's address and
  port as an entry on the landing node. A node without an Agent (a legacy
  node) gets a warning that it cannot run a hop until the Agent is
  installed.
- A subscription that combines several subscription groups lists the nodes
  group by group, in the user's group order, instead of by protocol id.

### Fixed

- A Reality protocol (tls 2) saved without a private key now gets a new
  X25519 key pair (`private_key` and `public_key` in its reality settings),
  and one with a private key but no public key gets its public key. Before,
  Control stored it as it was: the Agent could not build the Reality inbound
  (`empty "privateKey"`), refused the node's whole new configuration, and
  kept running the old one, so the protocol's port never listened.
- The Agent install script tries a download again over HTTP/1.1 (twice)
  when the transfer breaks other than with an HTTP error answer. From
  mainland China, GitHub and other overseas links often cut HTTP/2 streams
  (`curl: (18) HTTP/2 stream 1 was not closed cleanly`), which curl's
  `--retry` does not retry, and the install stopped at the checksum or the
  Agent download.
- The Agent installer installs nftables (apt-get, dnf, yum, apk, pacman or
  zypper) on a forward node that lacks `nft`, before its forward checks.
  A host that joined through a node group and only then turned out a
  forward node used to stop after the join with "nft is missing" and an
  Agent that never started (shown offline); it now installs nftables and
  starts the Agent. When no package manager can install it, the check
  fails as before with the command to run.
- The node page warns when a node's entries leave a protocol out of every
  subscription. A node with enabled entries is offered only through them, so
  an enabled protocol whose port no enabled entry offers (a NAT map written
  with the public ports as machine ports, as on leikwanhost-sh) disappeared
  from subscriptions while it still showed online. 入口 now lists those
  protocols above the table, and `GET`/`PUT /api/v4/kernel/nodes/{id}/entries`
  answer them as `uncovered_protocols`.
- The node protocol editor offers only the transports and TLS modes the
  chosen protocol runs on: Shadowsocks is TCP without TLS, Hysteria2 and TUIC
  are UDP with TLS, VLESS/VMess/Trojan take tcp, ws, grpc, h2 and
  httpupgrade, and Reality (VLESS and Trojan) runs on tcp, grpc and h2.
  Switching the type no longer keeps the previous type's transport (a
  Hysteria2 protocol switched to Shadowsocks showed UDP and every stream
  transport). Saving refuses a combination no kernel runs, in the editor and
  in Control (`ValidateNodeProtocol`); the transport label older editors
  stored for Shadowsocks, Hysteria2 and TUIC (tcp or udp) is still accepted.

## 5.0.0-rc.7 - 2026-10-26

### Added

- Node entries (入口): the addresses subscribers reach a proxy node at beyond
  its host, for machines with several lines or address families, such as a
  domestic relay with a CN2 and a 9929 line where each line has a native
  IPv6 address and a provider NAT IPv4 address. An entry is direct (the
  address on each protocol's own port) or NAT (a public address whose port
  ranges map to protocol ports, typed in by hand). A node with enabled
  entries is offered in subscriptions once per entry and protocol, in place
  of its host, named `<node> - <protocol> | <entry>`; a protocol port that a
  NAT entry does not map is left out for that entry. Nodes without entries
  are unchanged. `GET /api/v4/kernel/nodes/{id}/entries` lists them and
  `PUT /api/v4/kernel/nodes/{id}/entries` replaces the list (at most 32,
  audited, module `node_entry`). They are stored in the new table
  `v5_node_entry` (migration 0010). The node page shows them under 协议 with
  an editor sheet (port map lines such as `21000-21099 -> 30000-30099`,
  public ports first).
- Reality target probing (目标站探测, phase 1). A proxy node's Agent probes
  candidate REALITY targets (dest and SNI) from the node's own network with
  the new `agent.diagnostic` action `reality.probe` (anix-agent advertises
  the capability `reality.probe`), and Control ranks the answers and
  recommends one, instead of every node borrowing `www.microsoft.com`.
  `POST /api/v4/kernel/nodes/{id}/reality-targets/probe` probes the
  candidates (your own `candidates`, host or host:port, plus a built-in list
  unless `include_defaults` is false; at most 24, 8 at a time) and answers
  the ranked report; `GET /api/v4/kernel/nodes/{id}/reality-targets` answers
  the latest one, the target each Reality protocol of the node uses now and
  whether its Agent can probe. A target passes on TLS 1.3, ALPN h2, an X25519
  key exchange, a certificate valid for the name, no redirect to another
  host and a real REALITY handshake through it on the node (a loopback
  REALITY server and client in the Agent; www.microsoft.com passed every TLS
  check from the Germany node and still broke REALITY); passing targets are scored by the node's address prefix, handshake
  time, post-quantum key exchange, OCSP stapling and chain size, less a CDN
  and the other nodes already using the target. Probes are stored in the new
  table `v5_reality_target_probe` (migration 0008) and every run is in the
  operation log (module `reality_target`). Needs an anix-agent with
  `reality.probe`; an older Agent answers `reality_probe_unsupported`.
- Applying a Reality target. `POST /api/v4/kernel/nodes/{id}/reality-targets/apply`
  (`protocol_id`, `server_name`, `port`, `force`) writes the target into one
  Reality protocol of the node: `reality_settings` `dest`, `server_name` and,
  where listed, `server_names`, and `tls_settings` `server_name`, the SNI of
  the subscription links. The private key and every other setting stay. The
  node must have probed the target with verdict ok unless `force` is true.
  Clients must refresh their subscription after a change, or they keep the
  old SNI and cannot connect. Audited (action `reality_target_apply`).
- The node page has a 目标站 (Targets) section between 诊断 and 日志: the
  current target of each Reality protocol, a probe run (your own candidates
  and the built-in list), the ranked results with the reasons a target
  fails, the recommendation, and an Apply button per protocol, confirmed.
- Automatic Reality target selection (目标站探测, phase 3), per proxy node and
  off by default: `PUT /api/v4/kernel/nodes/{id}/reality-targets/auto`
  `{"enabled": true}` or the switch in the node page's Targets section.
  The singleton worker then probes the node's current targets and the
  built-in candidates every 6 hours. A Reality protocol whose target failed
  in two runs in a row (the second 15 minutes after the first) moves to the
  recommended target, the way apply does. A probe that gave no answer is not
  a failure, and a target that still passes is never replaced for a better
  score. Each switch is in the operation log (module `reality_target`,
  action `reality_target_auto_switch`). The state (next and last run, last
  switch, the last run's outcome) is in the new table
  `v5_reality_target_auto` (migration 0009) and in the targets report.
  Clients pick up a switched SNI with their next subscription refresh.

### Changed

- Control installs anix-agent v5.0.0-rc.7 on nodes. That release probes REALITY
  targets on the node (`reality.probe`, with a real REALITY handshake), runs egress
  routes on the anixcore core and no longer logs limiter errors for egress relays.

### Fixed

- 诊断 on a proxy node could neither read nor restart the Agent: the Agent
  runs as `anixops-agent`, which may not read the journal ("No journal files
  were opened due to insufficient permissions") and which polkit let manage
  only `anixops-gost.service`. The installer now adds `systemd-journal` to the
  Agent unit's `SupplementaryGroups` (where the host has that group) and lets
  `anixops-agent` restart `anix-agent.service`. Re-run the node's install
  command to apply it to an installed node.
- Share links (vless, trojan, ss, hy2, tuic, anytls) and Quantumult X lines
  put an IPv6 server address in brackets (`[2001:db8::1]:443`); without
  them the link did not parse.

## 5.0.0-rc.6 - 2026-10-26

### Added

- Domain egress routes (转发 → 分流). An egress route sends what a proxy
  node's users open on chosen domains out through another proxy node, for
  example AI services from Hong Kong through Japan, while other traffic keeps
  leaving from the node itself. `GET/POST /api/v4/kernel/egress-routes` and
  `PUT/DELETE /api/v4/kernel/egress-routes/{id}` manage them; the list shows
  whether each node's Agent applied the route. Both nodes get the route in
  the member `egress` of their desired configuration (additive: a node
  without routes has no such member and keeps its hash). The hop is a
  Shadowsocks 2022 relay on the exit node with a key Control generates; it is
  never answered, audited or put in a subscription. The member names no
  kernel (domains, relay protocol, host, port, method, key), so a later Agent
  core such as networkcore takes the same routes. Needs an Agent with egress
  support; only protocols on its Xray core take routes.
- 诊断 on every proxy node: the generic actions (service status, restart,
  log tail) also accept the service `anix-agent`, the node's Agent itself.
  `GET /api/v4/kernel/nodes/{id}/diagnostics` lists the services per node in
  `services`: `anix-agent` on a proxy node, plus `gost` where it forwards; a
  forward node keeps `gost`. The panel offers a service choice when a node
  runs more than one. Needs anix-agent 5.0.0-rc.6 or later, which advertises
  `agent.diagnostic` on every proxy node.

### Changed

- Control installs anix-agent v5.0.0-rc.6 on nodes. That release runs egress
  routes on the Xray core and offers 诊断 on every proxy node.

## 5.0.0-rc.5 - 2026-10-26

### Changed

- Control installs anix-agent v5.0.0-rc.5 on nodes. That release fixes 访问统计
  on Xray nodes, which recorded connections with zero upload and download, and
  records VLESS Vision links, which it skipped.

### Fixed

- VLESS Reality subscriptions: sing-box and Loon output now carry the
  protocol's `flow` (`xtls-rprx-vision`), so a Vision inbound no longer
  rejects those clients with "client flow is empty". A Reality protocol
  without a `tls_settings.fingerprint` gets `chrome` (Xray refuses an empty
  fingerprint and sing-box needs uTLS for Reality), and the SNI falls back
  to `reality_settings.server_name` when `tls_settings` has none.
- The agent configuration refresh test (`TestAgentControlConfigRefresh`) no
  longer fails when another session's refresher counts a snapshot at the
  same time: it waits for the process-wide refresh counter to move rather
  than to reach an exact value. Test-only; nothing changes for operators.

## 5.0.0-rc.4 - 2026-10-26

### Added

- 访问统计: each user's traffic by destination domain and by category
  (video, music, messaging, social, gaming, AI, downloads, websites,
  unknown). Administrators read it under 流量与监控 → 访问统计
  (`/admin/monitor/destinations`, `GET /api/v4/admin/traffic/destinations`)
  and every user reads their own on the new 访问统计 page (`/user/traffic`,
  `GET /api/v4/user/traffic/destinations`). Only registrable domains are
  recorded, never URLs or content, in the new table `v5_destination_stat`
  (migration `0006_destination_stats`). The statistics are off by default:
  turn them on and set the retention (7 to 180 days, default 30) on the
  same page (`PUT /api/v4/admin/traffic/destinations/settings`), and tell
  your users what is recorded. They need an anix-agent release that
  sends the new `DestinationReport` (`destinations.v1` on the Agent Control
  stream); `docs/reference/destination-stats.md` has the details.

### Changed

- The default branch of `AnixOps/anix-control` is `main` (was `go_dev`). CI,
  the nightly security run, the `:edge` image build and Cloudflare Workers
  Builds follow `main`, and the documentation links in the admin UI, the
  installers and the systemd units point at `main`. Update a local clone with
  `git branch -m go_dev main && git fetch origin && git branch -u origin/main main && git remote set-head origin -a`.

## 5.0.0-rc.3 - 2026-10-26

### Added

- The JumpServer workflow's `control` body can say `@@NEW_REALITY_PUBLIC_KEY@@`
  next to `@@NEW_REALITY_KEY@@`, so a Reality protocol is created with its
  key pair in one request.

### Changed

- CI: a pull request that leaves `web/` alone skips Frontend Build's lint,
  unit tests and mocked Playwright gate (about 14 of its 16 minutes); the
  job, its live Control WebUI gate, the build and the bundle budget still
  run, and the full lane runs everything. Playwright uses 4 workers in CI.

### Fixed

- The admin live monitor (Traffic & Monitoring → Live nodes) connects again
  instead of closing right after the handshake and reconnecting forever. A
  package WebSocket route's bridge capability was revoked as soon as the relay
  opened, before the package host could redeem it; it now stays live for the
  relay and is revoked when the relay ends.
- Subscriptions offer a relay node (a node with a parent) again while the
  landing node it forwards to is online. A relay runs no Agent and never
  heartbeats, so every relay was dropped as offline.

## 5.0.0-rc.2 - 2026-10-25

### Added

- `grpc.edge_proxies` (`ANIX_CONTROL_GRPC_EDGE_PROXIES`): a reverse proxy on
  another machine terminates the nodes' TLS with the public certificate and
  sends their gRPC to Control in plain HTTP/2 over the private network. The
  gRPC listener admits the proxy's addresses only (any other connection is
  closed before the gRPC layer), takes the node's client certificate from
  `x-anix-client-cert` and its address from `x-forwarded-for`, and reads
  those headers from those addresses only. Control verifies the certificate
  itself and holds no gRPC certificate in this mode. Requires
  `tls.mode: external`; `grpc.tls_cert_file` and `tls.cert_file` must be unset.
- Deployment guides: [two-host deployment](docs/guide/deploy-two-hosts.md)
  (the panel on machine A, an nginx edge on machine B that holds every public
  certificate) and [single-host deployment](docs/guide/deploy-single-host.md).
  The nginx example is `config/deploy/examples/nginx/edge-two-hosts.conf`.
- The JumpServer workflow gains two actions. `control` calls Control's
  administrator API with an Admin API token kept in the `production`
  environment (`CONTROL_ADMIN_TOKEN`), prints the answer with node keys and
  other secrets replaced by `***`, and can generate Reality and Shadowsocks
  2022 keys inside the request body so they never appear in the public
  inputs or log. `install-agent` issues a node's install token and runs
  Control's install command on one JumpServer host without printing the
  token.
- The JumpServer workflow's `run` command can name a secret as
  `@@CLOUDFLARE_API_TOKEN@@`: `jms.py` fills it in from the `production`
  environment's secret of that name just before sending the job and masks it
  in the log, so a host can get the token for certbot's DNS-01 renewal
  without it passing through the workflow inputs.
- A manual GitHub Actions workflow, JumpServer, reaches the node fleet through
  JumpServer (`docs/guide/jumpserver.md`). `scripts/jumpserver/jms.py` signs
  its requests with the Access Key of the `production` environment and
  checks the key, lists the hosts, or runs a shell command on them through
  the job center (Ansible). The repository and its workflow logs are public,
  so in Actions host addresses and names are masked and per-host output is printed
  only on request.
- A node runs every enabled protocol, also two of one type (shadowsocks
  `aes-256-gcm` and shadowsocks 2022 on two ports). The configuration
  snapshot's `legacy_pull` gains `protocols`: each enabled protocol's
  UniProxy answer, by protocol id. UniProxy's config pull takes
  `protocol_id` for the same answer. Left out when the node has a raw
  configuration. Agent 5.0.0-rc.2 runs each of them in its own inbound;
  older Agents keep running the node's first protocol.

### Changed

- The configuration is ten operator keys: `grpc.edge_proxies` is read only in
  the edge mode.
- `init-secrets.sh` no longer warns about a missing gRPC certificate when
  `ANIX_CONTROL_GRPC_EDGE_PROXIES` is set.

### Fixed

- The JumpServer workflow's `run` action works end to end: `jms.py` marks its
  job as a one-off (`is_periodic: false`), which JumpServer's job serializer
  otherwise assumes true; with `show_output` it reads the job's Ansible log,
  which holds each host's output, from JumpServer's task log websocket (the
  only place current JumpServer serves it); a log it cannot fetch no longer
  fails a job that succeeded; and a command containing `{{ }}` is no longer
  rejected by Ansible's templating.
- `jms.py run --show-output` no longer prints the NUL padding that ends
  JumpServer's job log.
- **Tests:** `TestWebSocketRelayRegistersBeforeOpeningStream` no longer fails
  now and then under load (5 of 3000 runs). Its fake host client opened the
  stream when the test released it even if the relay's context was already
  cancelled, because the test could finish `Drain` and release the open before
  the client goroutine reached its `select`, which then picked either ready
  case.

### Security

- **Go 1.26.10.** The root, `sdk`, `identity` and Control Center modules, the
  CI and nightly toolchain and the Control and module images
  (`golang:1.26.10-alpine`, pinned by digest) move to Go 1.26.10, which fixes
  GO-2026-6809 in `crypto/x509` (compromised intermediate certificates are
  distrusted). Control reaches it through the Agent certificate check
  (`agentpki.VerifyPeer`).
- **follow-redirects 1.16.1** in the panel frontend and the Control Center web
  app (through `axios`), which fixes
  GHSA-q3jh-wrc6-jgq8 and GHSA-8r9p-f939-6h3c (credential headers kept across
  a cross-origin redirect).
- **The sprintf-js npm audit waiver is dropped.** GHSA-hp3w-g68c-fv3c has no
  fixed version, but the package was reached only through Histoire's
  `gray-matter`, `js-yaml` 3 and `argparse` 1, and `js-yaml` 3 uses `argparse`
  only in its command-line tool. `web/package.json` now overrides the
  `argparse` that `js-yaml` asks for to `^2.0.1`, `sprintf-js` is no longer in
  `web/package-lock.json`, and its entry is removed from
  `web/audit-allowlist.json`. The braces waiver (GHSA-vfj7-8cjw-p6xm) is
  unchanged. Nothing in the shipped frontend changes.

## 5.0.0-rc.1 - 2026-10-13

### Highlights

The first release candidate of 5.0, the single-binary Control, published as a pre-release. Read
["Upgrading From 4.2.x To 5.0.0-rc.1"](https://github.com/AnixOps/anix-control/blob/v5.0.0-rc.1/docs/UPGRADE.md#upgrading-from-42x-to-500-rc1)
in docs/UPGRADE.md before upgrading: back up the database and its key first (the CA key of 4.2.x;
`data_dir/root.key` from this release on), because the first start migrates the schema.

- **A node joins with one command.** 接入节点 on the node page shows a node group's
  `curl -fsSL <panel>/install.sh | sudo bash -s -- -u <panel> -t <token>`: the machine installs the Agent and
  joins the group as a node with its own certificate and the group's defaults. Nodes install Agent `v5.0.0-rc.1`.
- **One binary with the packages inside.** The 18 official packages are built into the Control binary and
  installed, upgraded and enabled at every start: nothing to import, no editions, no packages archive. Binaries
  for linux/amd64 and linux/arm64 only.
- **Control's own certificate, and a CDN mode.** With `domain` set Control obtains and renews its certificate over
  ACME and serves https on 443 and the node gRPC listener; `tls.mode: external` with `grpc.public_name` runs
  behind a CDN or reverse proxy, and `tls.mode: files` serves your own certificate.
- **One root key and nine configuration keys.** `data_dir/root.key` seals or derives Control's secrets, and the
  configuration is nine operator keys. A 4.x file still loads (each old key is read or ignored with a warning);
  `anix-control config check` and `anix-control config rewrite` help move it.
- **The first administrator claims the panel** with a one-time link (`anix-control admin claim-link`): no
  administrator password is configured anywhere.
- **Built-in backups with verification** on SQLite: daily, before every schema migration and on request, each
  verified by a test restore (`anix-control backup`, 系统设置 → 备份).

### Fixed

- `curl <panel>/install.sh | sudo bash` works behind a reverse proxy that sends the whole host to the 4.x web
  port (3000, as the Nginx, Caddy and Helm examples of the 4.2 docs did): there the install paths (`/install.sh`,
  `/install.sh.sig`, `/install/agent.env`, `/install/agent/:tag/:asset`) answered the web app's `index.html`.
  Every listener now serves the same handler ("One HTTP listener", under Changed).
- The node installer asks for the Agent release the Control was released with, not for `v` + the Control's version.
  A Control patch release can ship an unchanged Agent (4.2.1 pins Agent v4.2.0), and the Agent repository then
  has no tag with the Control's number, so `/install/agent.env` named a release that does not exist and every node
  install failed with 404. `config/AGENT_RELEASE` holds the tag; the release binaries embed it
  (`-X main.agentRelease`), the Makefile, the Dockerfile (`AGENT_RELEASE` build argument) and `deploy_panel.sh`
  inject it too. `agent_install.agent_version` still overrides it, and a development build keeps its own
  version. `prepare_release.py` takes `--agent-tag` (default: keep the file's value), and
  `check_release_version.py` and the release workflow check require a `vX.Y.Z[-rc.N]` tag in the file and in
  the release build step.
- A plan created in the admin UI is on sale. `v2_plan.show` defaulted to 0, the plan form had no `show` field, and
  the user's plan list holds only `show = 1`, so a new plan was invisible to every user. `POST /api/v2/admin/plans`
  now stores `show = 1` when the body omits `show` (or sends `null`); an explicit `show: 0` is kept, and updates
  still write the body as given. The plan form has an 上架 / On sale switch (on for a new plan, the stored value on
  edit), and the plan list and details show a 在售 / 已下架 badge. The kernel handler and the plan package's
  native route, which serves the request, behave alike (`internal/tests/plancompat`); the built-in `plan` package
  carries the default.
- The container image's health check works in every `tls.mode`. It probed `http://127.0.0.1:8080/readyz` only,
  which exists in `external` mode; with `domain` set and the default `acme` mode, or in `files` mode, Control
  listens on 443 and 80 and not on 8080, so the container turned `unhealthy` after its start period. The probe
  now falls back to `https://127.0.0.1:443/readyz`.
- A `migrate` run (the Compose `migrate` service) or a server in a container with a read-only root file system and no
  volume at `data_dir` no longer stops with "open control.lock: read-only file system". The shared lock a restore
  needs exclusively is only taken where the process can create the lock file; elsewhere there is nothing to protect.
- `cmd/sqlite2postgres` no longer fails on the kernel tables keyed by a text
  id (`v3_kernel_plugin`, ...) when it resets the sequences.
- An empty `database.log_level` logs SQL errors only, like the built-in
  default `error`. A configuration file without a `database` section (the
  installer's) left it empty, and Control then logged every statement at
  info level (values were never logged).
- `.gitignore` no longer hides new source files under
  `packages/<id>/control/`: only the binary a `go build` leaves there is
  ignored.
- The systemd unit `scripts/install.sh` writes has `AmbientCapabilities=CAP_NET_BIND_SERVICE`. A non-root Control
  binds `:443` and `:80` in `tls.mode` `acme` (the default once `domain` is set) and `files`; the unit gave it no
  capability, so a fresh install that followed the one-key configuration stopped at the start with
  `https on :443: listen tcp :443: bind: permission denied`. `tls.mode: external` was unaffected.

### Added

- The Agent contract has an `AgentEnrollment.Join` RPC (`JoinRequest`, `JoinResponse`), and the SDK names
  the join token prefix `anixjoin_` (`agentcontrol.JoinTokenPrefix`): a machine exchanges a node group's join token and a CSR for
  the certificate of a new node of the group, or of its earlier node (`sdk/api/agent/v1/PROTOCOL.md`,
  "Joining a node group"). The change is additive, so Agents in the field are unaffected.
- Node groups (5.0 node onboarding, `docs/design/node-onboarding`): a group (`v5_node_group`, kind `proxy` or
  `forward`) owns an `anixjoin_` join token and the defaults of the nodes it creates (rate, tags, monthly traffic
  limit and reset day, sort, a protocol template and subscription groups). The token is stored as its SHA-256 and
  sealed with AES-256-GCM under a key derived from the root key (HKDF-SHA256), so a super administrator
  can show the install command again; resetting it invalidates every earlier command. Names are unique among live
  groups; deleting a group is a soft delete, refused while it has live nodes. Administrator API under
  `/api/v4/kernel/node-groups` (list, create, get, update, delete; `GET .../command` and `POST .../reset-token` for
  super administrators), every write and token read audited (`docs/guide/api-reference.md`).
- Control serves `AgentEnrollment.Join`: in one transaction it finds the group by the token's hash, rejoins a
  reinstalled machine's earlier node when the rejoin rule holds (same group and fingerprint, its last public address
  among the machine's, not seen on the Agent Control stream for 5 minutes, no reset; the old certificates are
  revoked), or creates a node (requested name or host name, made unique with `-2`, `-3`; the group's defaults; for a
  proxy group the template's protocols with per-node Reality keys and short IDs, Shadowsocks 2022 and WireGuard keys
  and fixed or random ports, in the group's subscription groups; for a forward group a forward node created as the
  forward inventory creates one), records a `join_token` enrollment, issues the certificate and audits
  `agent_join`. Unusable tokens (unknown, deleted group, expired, at `max_nodes`) get `PermissionDenied` with
  `join_rejected` and no detail, audited with the reason (`agent_join_rejected`); joins are rate limited per peer.
  Every join notifies the administrators after the commit (`node.joined`: in-app, e-mail, Telegram).
- Approval per group (`require_approval`): a pending node gets its certificate and connects, but Control sends it no
  configuration (`config.v1`) and no users (`users.v1`), and subscriptions leave its protocols out, until an
  administrator approves it
  (`POST /api/v4/kernel/nodes/:id/approve`), which pushes its configuration at once; rejecting
  (`.../reject`) disables the node and revokes its certificates.
- `GET /install/ip` answers the caller's address as Control sees it (`server.trusted_proxies` applied), rate
  limited like the other `/install` routes; the install script hands the IPv4 and IPv6 answers to the join.
- Proxy and forward nodes have `node_group_id`, `machine_fingerprint`, `approval` (`approved` for every existing
  node) and `last_public_address`. They and `v5_node_group` are in the schema `0001_baseline`, and the first start
  adds them to an existing database (`docs/reference/database-migrations.md`).
- Topologies can be deleted: `DELETE /api/v3/topologies/:id` (audited like the rest of `/api/v3`) and 删除 on
  部署编排 → 拓扑 and in the topology workspace, after a confirmation. Rows are never removed: the topology gets
  `deleted = 1` and `deleted_at`, disappears from the list and every `/api/v3/topologies/:id/...` route (404),
  and its name can be reused; its revisions, deployments and operations stay in the activity timeline. A
  topology without an active revision is deleted at once (200). One whose active revision runs on nodes is
  first torn down by a teardown deployment that disables every plugin vertex (202, shown as 删除中); it is
  deleted when the teardown succeeds and kept when the teardown fails or is rolled back. The teardown needs
  topology execution, which is off in this release (under Changed), so such a topology answers 409
  `topology_execution_disabled` for now. A running deployment
  blocks the delete (409 `topology_deployment_busy`); planned deployments are cancelled and can no longer be
  applied. At startup the schema gains the flag columns and swaps the unique index on the topology name for
  one on live topologies (`ux_topology_live_name`); see docs/UPGRADE.md.
- The node list has a 服务状态 (Services) column: each node's systemd services from machine-telemetry
  ("3/3 正常", "1 个失败", 等待上报, 不支持, 数据过期), loaded for the page in one call to the package's new
  `GET /api/v3/plugins/machine-telemetry/nodes/services?ids=` route. Without the plugin host, the package or
  `machine-telemetry.api` it shows "—" and the list works as before; it can be hidden in the table settings.
- 接入节点 (5.0 node onboarding): the node page has one entry point for a new machine. It checks first, without any
  network call, that its command can work (`GET /api/v4/kernel/agents/install-readiness`: the https address nodes
  reach, the gRPC target and its TLS, the CA key, `agent_control.mtls`, the Agent release, the script signature) and
  shows each failing check with its fix instead of a command that would fail. A panel without a node group gets the
  default one the first time (`POST /api/v4/kernel/node-groups/default`: "默认", one VLESS Reality protocol on a random
  port from 20000 to 40000 in the default subscription group), so the first node needs no input. The dialog shows
  the group's command with the mirror tabs, copy, the token's end, 重置令牌 and the uninstall command, and lists the
  machines as they join (`GET /api/v4/kernel/node-groups/:id/nodes`, polled every three seconds).
- 节点组 tab on the node page: the groups with their live and pending nodes, the approval switch, the token's end and
  the row actions 接入节点, 编辑 and 删除 (a group with nodes answers "组内还有节点"). The edit sheet has the defaults,
  the token's validity, the node cap, approval, the subscription groups and the protocol template editor (type,
  transport, TLS none or Reality, a port or a range, the Reality site), with the API's validation errors.
- Nodes that wait for approval: a 待确认 filter and badge, 批准 and 拒绝 in the row menu, and a banner for every
  machine that waits, forward groups included. The console reads `GET /api/v4/admin/nodes`: the `/api/v2` node
  rows with `approval`, `node_group_id` and `node_group_name` (filters `approval` and `node_group_id`); the
  `/api/v2/admin/nodes` shape is unchanged.
- Node diagnostics API: `POST /api/v4/kernel/nodes/:id/diagnostics` (`:id` is `proxy-<id>` or `forward-<id>`) runs
  one whitelisted `agent.diagnostic` task on the node's Agent Control stream and answers its result in the request
  (`service_status`, `log_tail` and `service_restart` for `gost`, and the forward checks `forward.listen`,
  `forward.port_conflict`, `forward.connect`, `forward.udp_probe` when the Agent advertises `diag.v1`).
  `timeout_seconds` is 1 to 120, default 30; the answer is 409 `node_offline`, `diagnostics_unsupported`,
  `node_pending_approval` or `diagnostic_busy`, 502 `agent_error`, or 504 `diagnostic_timeout`. A restart needs a
  super administrator; every call is a `v2_operation_log` row (module `node_diagnostic`) written before the task is
  sent. `GET` on the same path says what the node's session runs and lists a proxy node's newest tasks. The
  response's write deadline is extended past the server's write timeout for the request's own wait.
- The node page has a 诊断 section (and the forwarding node page a card with the same component): service status,
  restart after a confirmation, log tail of 100, 500 or 1000 lines, the forward checks of a hosted hop, and the
  result with its duration and a copy button, with an empty state for an offline node or an Agent without
  diagnostics.
- 升级节点: a sheet (⌘K → 升级节点, or `openAgentUpgrade()` from any page) that starts a staged Agent upgrade. It
  shows the Agent release Control pins, the batches (default 5%, 25%, 100%; the 30 minute minimum is shown and
  fixed), how many nodes would be upgraded, and the campaign card; starting asks for a confirmation. New
  `GET /api/v4/kernel/agents/upgrade-plan` answers the release, the eligible node count, the batches and whether the
  caller may start one.
- The official packages are built into Control. Every package host is
  linked into the binary (`packages/builtin`) and runs as a child process of
  the same binary, `anix-control package-host <id>`, with the usual host
  socket, package bridge and environment. The signed slim packages
  (`build_package.py --all --builtin`: no host or Agent binary, a manifest
  whose `control_entrypoint` is `{"builtin": "<id>"}`) are embedded
  (`internal/builtinpkg`). At every start Control verifies each one against
  `plugins.official_public_key`, installs or upgrades it to the binary's
  version (the package migrations run for the new lifecycle generation) and
  enables it, in dependency order; a restart with the same binary changes
  nothing. There is no package to import. `make build` and `make run` build
  a development-key set first (`make dev-package-key`).
- A built-in package that does not verify or does not run is named in the
  start log and raised as the critical kernel alerts
  `builtin_package_invalid` and `builtin_package_failed` (dashboard and
  digest); only its own routes are unavailable and Control starts anyway.
- The release signs `SHA256SUMS.txt` with the official package key
  (`SHA256SUMS.txt.sig`), and `scripts/install.sh` verifies it (OpenSSL 3)
  before it trusts a checksum. Control logs the path and SHA-256 of its own
  executable, the file every package host runs.
- `config/scripts/bump_agent_ref.py <sha> <agent-tag>` moves every Agent pin of a release pull request at once:
  `AGENT_REF` in `ci.yml` and its literal in `check_release_workflow.sh`, the Agent module path and version label
  of the cross-repository E2E build (`ci.yml`, `internal/tests/agente2e/build_test.go`) and `config/AGENT_RELEASE`.
  It refuses a commit that is not a full lowercase SHA and a malformed tag, changes nothing unless it finds every
  pin, and runs the release workflow check (`docs/RELEASING.md`).
- A retention worker, run by the process that holds the singleton-workers
  lease, deletes every hour, in batches of 5000 rows, the rows of
  `v2_server_log` and `v2_audit_log` older than 400 days and of `v2_node_log`
  older than 30 days, and on SQLite returns freed pages to the file and runs
  `PRAGMA optimize`. Archive older rows before upgrading if you need them
  (`docs/reference/traffic-stats-operations.md`).
- Control backs itself up on SQLite (`internal/backup`,
  `docs/reference/backups.md`). A bundle is one tar file in
  `data_dir/backups` (0700, files 0600) named
  `anix-control-<UTC time>-<type>.tar`, holding a consistent snapshot of the
  database (`VACUUM INTO` on its own connection: the panel's writer keeps
  committing meanwhile), `root.key`, the configuration file Control loaded
  and a manifest (format, program and schema version, type, host, domain,
  the root key's fingerprint, every member's size and SHA-256, key row
  counts). Bundles are not encrypted: treat them like the root key.
- Backups run every day at the panel's own time between 03:00 and 05:00
  local (derived from the domain), before every pending schema migration of
  a database that is not empty (`pre-migration`; when it fails, nothing is
  migrated and the start stops) and on request: `anix-control backup create`
  or 系统设置 → 备份 → 立即备份.
- Every bundle is verified by restoring it into `data_dir/tmp`: checksums,
  `PRAGMA integrity_check`, the migration records, and that the bundle's root
  key opens the snapshot's CAs and sealed keys. Results are in the new table
  `v5_backup` (migration `0005_backups`); kernel alerts
  `backup_verify_failed` and `backup_stale` (no verified bundle younger than
  36 hours) join the alert scan, and the dashboard shows the last verified
  backup with its age.
- Retention: the newest 7 daily bundles, one per week for the 4 weeks before,
  every pre-migration bundle of 30 days, the newest 3 manual ones; the newest
  verified bundle is never removed, nor a bundle being read.
- `anix-control backup create [-type manual|daily|pre-migration|verify]`,
  `backup list [-json]`, `backup verify [<bundle>]` and
  `backup restore <bundle> [--replace] [--data-dir D]`. A restore refuses
  while Control runs (a running Control holds a shared lock on
  `data_dir/control.lock`), refuses a target that is not empty unless
  `--replace` moves it into `data_dir/replaced-<UTC time>/` (never deleting),
  and refuses a bundle a newer Control migrated. Exit status 0 done, 1 failed,
  2 usage, 3 refused.
- `GET /api/v5/backups`, `POST /api/v5/backups` and
  `GET /api/v5/backups/:id/download` (a super administrator only, written to
  the audit log as `backups/download`). The audit log now covers `/api/v5`.
- Control builds its database schema from ordered, numbered migrations
  (`internal/database/migrations`) and records them in two new tables:
  `v5_schema_migration` (version, name, checksum, time, program version) and
  `v5_control_meta` (schema version, the program version that last opened the
  database, creation time). The first migration, `0001_baseline`, is the schema
  a fresh 4.2.1 install creates. See `docs/reference/database-migrations.md`.
- Control obtains and renews its own certificate. With `domain:
  panel.example.com` (one line) `tls.mode` is `acme`: Control serves the
  web app, the API, subscriptions and `/install.sh` over https on 443,
  answers the ACME HTTP-01 challenge and redirects to https on 80, and
  serves the same certificate on the node gRPC listener (`grpc.port`,
  50051), which `domain` turns on. Certificates come from the public CA
  over TLS-ALPN-01 (443) or HTTP-01 (80), are renewed a third of their
  lifetime before the end and reach new connections without a restart.
  They are kept in the new table `v5_acme_cache` (created by the schema
  migration `0003_acme_cache` at the first start), sealed with the root key
  (`data_dir/root.key`), so a restore does not request them again. While no certificate can be obtained Control starts
  anyway with a self-signed one.
- The CDN mode: `tls.mode: external` with `listen` (default loopback)
  serves plain http for a CDN or reverse proxy that terminates TLS, and
  `grpc.public_name` names a DNS-only host for the nodes; Control obtains
  its certificate over ACME and hands it out in `/install/agent.env`
  (`grpc_target`). `tls.mode: files` serves your own `tls.cert_file` and
  `tls.key_file`, reloaded when they change.
- `GET /api/v5/panel/status` and `POST /api/v5/panel/certificates/retry`
  (administrators), and a banner in the admin console while a certificate
  fails, is pending, fails to renew or is not publicly trusted, with the
  reason and the fix.
- `anix-control tls status`, `anix-control tls retry` and `anix-control
  doctor` (configuration, root key, certificates, DNS records against this
  machine's addresses including a CDN hint, ports).
- Alerts `panel_certificate_expiring` and
  `panel_certificate_renewal_failing`.
- Install readiness checks `panel_certificate` and `grpc_certificate`: the
  join command is withheld while the panel or gRPC certificate is not valid
  and publicly trusted, because Agents verify it and fail closed.
- The root key: `data_dir/root.key` (`/var/lib/anix-control`, mode 0600 in
  a 0700 directory) holds 32 random bytes in a versioned text format. The
  server generates it at its first start, or adopts a configured
  `module_runtime.ca_kek` into it so that the CA, ACME keys, DNS credentials
  and join tokens stay readable. The JWT secret and the identity signing key
  KEK are derived from it with HKDF-SHA256 (`anixops jwt v1`, `anixops
  identity kek v1`); an explicitly set `jwt.secret` or `identity.kek` is
  recorded in `root.key` and kept until a rotation. Every start checks, after
  the migrations, that the root key opens the stored CA keys and refuses
  otherwise, naming what to restore; `anix-control doctor` reports the same
  check. Back up `root.key` with the database.
- `anix-control config check [--file]` loads a configuration strictly and
  prints its warnings, layout and root key state (exit 1 when Control would
  refuse it). `anix-control config rewrite --in <old> --out <new>` turns a
  4.x file into the operator keys (`docs/UPGRADE.md`, "Configuration Rewrite
  On Upgrade").
- The `-debug` flag runs a development instance (gin debug mode, debug
  logging); `make run` uses it with its database and root key in `.dev/`,
  the web app and API on `127.0.0.1:19080` and gRPC on `127.0.0.1:50052`.
- The first administrator claims the panel with a one-time link.
  `anix-control admin claim-link [-ttl 24h]` prints
  `https://<domain>/claim#anixclaim_…` on its terminal only (never a log),
  plus `https://<the machine's public address>/claim#…` while the panel's
  certificate is not publicly trusted yet. The link works once, for 24
  hours; running the command again replaces it. Only the token's SHA-256 and
  expiry are stored (`v5_control_meta`, key `admin_claim`). Once the panel
  has an administrator the command exits 1. Containers run it with
  `docker compose ... exec control /app/anix-control admin claim-link` or
  `kubectl exec ... -c control -- /app/anix-control admin claim-link`;
  `make claim-link` prints the development instance's link.
- The claim page `/claim` (no sign-in) reads the token from the URL
  fragment, which the browser never sends, removes it from the address bar,
  and posts it with the chosen email and password to the public,
  rate-limited `POST /api/v5/claim`: 201 creates the administrator, consumes
  the token in the same transaction and signs in; 404 once an administrator
  exists, 403 `claim_invalid`, 410 `claim_expired`, 422 `weak_password`
  (the password needs at least 12 characters and at most 72 bytes), 409
  `email_taken`. Once identity holds
  the credentials the account is created through identity. The body is never
  logged; the audit row holds `admin_claimed`, the email and the source
  address. `GET /api/v5/claim/status` answers `{claimable}`, and the sign-in
  page says how to claim a panel that has no administrator yet.
- 系统设置 → 内置包 (`/admin/system/packages`) shows the built-in packages:
  each one's name, version, state and last error, a confirmed host restart,
  the settings of a package that declares them, and the WebUI extension load
  errors. It replaces 插件中心: `/admin/plugins` and
  `/admin/plugins/route-modes` redirect to it, and the sidebar's 扩展 group
  now holds only the packages' own WebUI menus.

### Changed

- The required "Frontend Build" job audits only the shipped frontend dependencies, strictly
  (`npm audit --omit=dev --audit-level=moderate`). The development tools are audited by the nightly
  `Nightly Security` run (`npm audit (web)`, `npm run audit:check`), which keeps `web/audit-allowlist.json` and
  its expiry dates: the braces and sprintf-js waivers (2026-11-02, 2026-11-05) can no longer turn pull requests
  red, and an expired or new development advisory fails the nightly run instead.
  `check_release_workflow.sh` requires the strict production audit in the job and refuses the waiver check there.
- A package's WebUI bundle is optional. `build_package.py` builds, signs and verifies a manifest without
  `webui` (an empty `frontend_sha256`, which the kernel and the Agent already accepted), and refuses a
  `webui/` directory the manifest does not declare. Such a package stores no WebUI asset and the extension
  catalog leaves it out; `packages/shared/tests/webui_contract.mjs` checks only the packages with a bundle.
- 部署编排 has its own subtitle and moved from the 扩展 group of the sidebar to 网络.
- The WebUI bundles of forward, gost-mesh, nat-egress and nftables-forward use only the WebUI class contract
  (plus one `<package>-extension` class on their root), not unstyled names such as `page-header` or
  `stats-grid`; `pluginWebuiClasses.test.js` enforces it.
- The live Control WebUI gate loads the nftables-forward WebUI and checks that identity-platform and
  machine-telemetry, which have none, stay out of the catalog.
- The node list shows 证书, Agent 版本 and 最后在线 from the Agent inventory (the Agent's own version and last
  sighting, falling back to the node's own); 连接方式 starts hidden and the table settings bring it back. 最后在线
  replaces 最后心跳 and sorts by the last check.
- 部署 on the node page is 换到新机器 (a single-use enrollment command for this node, formerly 复制安装命令), the
  uninstall command and the certificate's state. The command palette's 添加节点 is 接入节点 (`?join=1`).
- `/admin/agent` and every path below it redirect to the node list. The node page opens on `?section=diagnostics`.
- The install command is `curl -fsSL <control>/install.sh | sudo bash -s -- -u <control> -t <token>` for both a node
  group's join token and a node's one-time enrollment token (`-u`/`--control`, `-t`/`--token`; the token names its
  node or group). After installing the Agent the script runs `anix-agent join` synchronously as `anixops-agent`
  (with `--name`, `--host`, the addresses from `/install/ip` and `--reset`), writes `config.json` for the node the
  join named (no token in it), and only then turns on IP forwarding (a forward node) and starts the Agent. A machine
  that a join makes a forward node gets the forward preflight checks after the join, before its Agent starts. A
  machine with a valid identity skips the join. The script ends with a reminder that the command is in the shell
  history. The install-token API answer renders the same command shape. Needs an anix-agent release with
  `anix-agent join`.
- Releases build the packages before the binaries, publish linux/amd64 and
  linux/arm64 binaries only, and list the built-in packages in
  `RELEASE_MANIFEST.json`. The release image no longer carries an identity
  package. `plugins.identity_bootstrap_package_dir` is ignored by a binary
  with built-in packages (a development build without them still reads it).
  Agent dispatch and topology execution stay off: the release builds no
  Agent plugin.
- `GET /api/v4/public/config` answers `edition: commercial` and an empty
  `hidden_packages` on every installation, so the web app shows every page.
- Changelog entries are one file per change, `changelog.d/<slug>.md` (format in `changelog.d/README.md`), instead of
  bullets under `## Unreleased` in `CHANGELOG.md`, so a merged pull request no longer makes every other open pull
  request conflict in the changelog and rebase into a new CI run. A fragment starts with a `### Added`,
  `### Changed`, `### Deprecated`, `### Removed`, `### Fixed` or `### Security` line and lists `- ` entries. The
  "Documentation Sync Check" job validates them (`config/scripts/changelog_fragments.py check`) and accepts a
  fragment as the documentation evidence of a change. `prepare_release.py` merges the fragments into the release
  section, joining the headings already under `## Unreleased`, and deletes them. Entries written directly under
  `## Unreleased` stay legal and are released with the fragments.
- SQLite: a database file is opened with one writer connection and a pool of
  four read connections (GORM dbresolver), WAL, `synchronous=NORMAL`, a
  10 second `busy_timeout` and, for a database file created by this version,
  incremental auto-vacuum. Writes and transactions queue in Control instead of
  waiting inside SQLite, and reads no longer wait for the writer. The settings
  are built in; `database.max_open_conns` and its siblings stay PostgreSQL
  only. The package hosts that share the file use the same timeout and
  `synchronous` setting (`docs/reference/configuration.md`).
- The traffic log `v2_server_log` holds hourly buckets: a node's reports of a
  UTC hour are one row per user, server type and rate (the bytes add up), where
  every report was a row. All readers give the same numbers; a row's `log_at`
  is the hour's start. The first start merges rows that already share a bucket
  key and adds the unique index `idx_v2_server_log_bucket`
  (`docs/reference/traffic-stats-operations.md`).
- A traffic report updates the subscribers' `u` and `d` counters 100 to a
  statement instead of one statement each, with the same results.
- An Agent's heartbeat, traffic report and log batch write the node's
  `last_check_at` and status at most once a minute per node
  (`AgentLivenessWriteInterval`); the Hello of a stream always writes. Readers
  ask for nodes seen in the last five minutes, so nothing they show changes.
- The token revocation tables are read every five seconds as before but pruned
  at most every five minutes, and only when a row has expired.
- 系统设置 → 备份 lists the bundles with their verification, the last
  verified backup and the next automatic one, backs up and downloads; it no
  longer restores. Restore on the server with Control stopped.
- `anix-control forward legacy drop` accepts a verified Control bundle of
  the last 24 hours as its database backup, besides `--backup-taken`.
- The schema no longer depends on `env`: development and test stop running
  GORM's AutoMigrate at every start, and production stops creating only the
  missing tables. The first start of this release (or `anix-control migrate`)
  adopts an existing database once: it adds the tables, columns and indexes a
  fresh install has and the database lacks, never changes or drops one, and
  logs what it added and the differences it kept. A non-empty database that a
  Control start did not prepare is refused and left unchanged.
- Control refuses to start on a database a newer Control migrated (an unknown
  migration, or a `min_program_version` above it) and on a released migration
  that was changed, and says what to do: install that version or a newer one,
  or restore the backup taken before the upgrade. Rolling back the binary
  after an upgrade now needs that backup (`docs/UPGRADE.md`, "Database
  Migrations").
- `cmd/sqlite2postgres` prepares the PostgreSQL schema with the same
  migrations and keeps the target's own migration records.
- One HTTP listener: the API listener (8080) and the web listener (3000)
  with its reverse proxy to the API are one handler. Without `domain` and
  `listen`, Control binds `server.host:server.port` (default
  `127.0.0.1:8080`) and, when a 4.x file sets `frontend.port` with
  `frontend.enable`, `server.host:frontend.port` with that same handler; a
  path under `/api/`, `/install/` or the subscription path that matches no
  route answers 404 instead of the web app's HTML.
- The built-in `server.host` is `127.0.0.1` (an empty one is loopback
  too); the container image sets `ANIX_CONTROL_LISTEN=0.0.0.0:8080`
  instead. Configuration files that set `server.host` keep it.
- `grpc.tls_cert_file`/`grpc.tls_key_file` are reloaded when the files
  change instead of read once at start.
- `agent_install.public_url` defaults to `https://<domain>` and
  `agent_install.grpc_target` to `<grpc.public_name or domain>:<grpc.port>`.
- `tls.enable` is not read: with `tls.cert_file` and no `tls.mode` Control
  refuses to start (use `domain` and `tls.mode: files`, https on 443);
  otherwise it is ignored with a log line. `tls.domain` is not read either
  (set `domain`).
- The configuration is nine operator keys: `domain`, `tls.mode`,
  `tls.cert_file`, `tls.key_file`, `listen`, `grpc.port`, `grpc.public_name`,
  `subscribe_path` and `data_dir`. A configuration file overrides the built-in
  values key by key instead of replacing them, and then the `ANIX_CONTROL_*`
  variables. The file is read strictly: every 4.x key is in the deprecated
  list (`internal/config/deprecated_keys.yaml`, the table in
  `docs/reference/configuration.md`) and is logged once, either still read
  (its feature still exists: the database, the flux
  forward runtime, the legacy listener and gRPC keys, the registration
  policy, the legacy API tokens, `agent_install.*`) or ignored (the 4.2
  default stands); any other key stops the start, naming the closest key.
  `environment-variables.md` lists the nine variables.
- `config/config.yaml.example` is the one-line template `domain:
  panel.example.com`; `config/config.prod.yaml` and
  `config/config.dev.yaml.example` are gone. The systemd installer writes the
  template (its domain line kept a comment) and nothing else, no longer
  `env`, `jwt.secret`, `app.api_token` or an administrator, and its unit sets
  `ANIX_CONTROL_DATA_DIR=<install dir>/data`.
- Containers listen on one port (`ANIX_CONTROL_LISTEN=0.0.0.0:8080`; the web
  port 3000 is gone) and keep the root key in a `control-data` volume (Helm:
  an in-memory directory, the CA key Secret being the lasting copy; the chart
  refuses to render without it).
- No start creates an administrator any more, and an empty database no
  longer refuses to start without a password: a panel without an
  administrator logs one line, ``No administrator yet. Run `sudo
  anix-control admin claim-link` to get the claim link.``. An existing
  administrator is not affected.
- The systemd installer writes no administrator and no
  `.bootstrap-admin-password` file; after a successful install or update it
  prints the claim link while the panel has no administrator. Its
  `--admin-email` and `--admin-password` options are refused with the
  reason.
- Commands that print a result on stdout (`admin`, `module`, `agent`,
  `agents`, `forward`, `tls`, `doctor`) send the text SQL log to stderr.
- The Compose files, `control.env.example` and the Helm chart (0.5.0) no
  longer carry `ANIX_CONTROL_ADMIN_*`; their notes name the claim command.
- The root Go module is `github.com/AnixOps/anix-control/v5` (it was `.../v4`): `go.mod`, every import, the
  protobuf `go_package` of `api/grpc/v2board.proto` (regenerated), the CI package filters and the gates that
  name the path. Only the import path changes; the product version and every wire contract stay as they are.
  The SDK and identity modules keep their paths.
- Route modes come only from the rehearsed list
  (`config/package-route-defaults.json`): a listed route runs natively once
  the installed package is at least the listed release, identity group A
  follows the identity authority, and every other route runs its legacy
  handler. The first start runs the `0004_drop_route_modes` migration: it
  drops `v4_kernel_route_mode_revision` and
  `v4_kernel_shadow_mismatch_sample`, removes the stored route-mode map (the
  `routes` key) from every Control package configuration in a new revision,
  and writes each removed map to the audit log first (action
  `route_modes_removed`). A route pinned to `legacy` that the list names runs
  natively again; a route switched to `shadow` or `native` that the list does
  not name runs its legacy handler. A configuration `PUT` that sets `routes`
  is refused. The identity cutover and rollback move only the authority.
- Agent plugin dispatch and topology execution are off until M4 with no
  setting (`service.AgentPluginDispatchEnabled`,
  `service.TopologyExecutionEnabled`); the code paths stay. Node assignments
  and Agent configuration changes record the desired state without an Agent
  operation, and deployment apply and rollback answer
  `409 topology_execution_disabled`. The built-in packages' hosts always
  run.
- `plugins.control_execution_enabled`, `plugins.dispatch_enabled`,
  `plugins.dispatch_poll_interval`, `plugins.topology_execution_enabled`,
  `plugins.topology_poll_interval` and `package_routes.default_mode` (and
  their `ANIX_CONTROL_*` variables) are no longer read. A configuration that
  still sets one loads and logs `Ignoring the removed configuration key ...`
  once per key. `scripts/install.sh` no longer writes
  `control_execution_enabled` and drops the five `plugins.*` lines from an
  existing `config.yaml`.
- `POST /api/v3/plugin-installations/:id/actions` accepts only
  `"action":"restart"`; any other action answers
  `400 unsupported_plugin_action`.
- The live Control WebUI gate builds the signed built-in packages it needs
  into a temporary Control (`go build -overlay`) instead of importing them,
  and the frontend job no longer checks out the Agent. The cross-repository
  Agent suite writes its packages into the database the way the bootstrap
  does, and its Agent plugin scenarios skip while dispatch is off.
- The Agent this Control is released with is anix-agent `v5.0.0-rc.1` (commit `9c74e3b5`, `AGENT_REF`): the
  cross-repository and process end-to-end tests build that Agent, the installer's default Agent release
  (`config/AGENT_RELEASE`) names its tag, and `anix-agent join` in it is what `install.sh -u/-t` runs.

### Deprecated

- `env`, `server.mode`, the timeouts and CORS lists, `auth` rate limits,
  `alerts.*`, `agent_control.*`, `jwt.expire`, `forward.anixops_experimental`,
  `forward_runtime.latency.*`, the `plugins.control_host_*` limits and
  timeouts, `cache.*`, `app.name`, `app.version`, `app.traffic_log_enable`,
  `tls.domain` and `log.output`/`file_path`/`max_*` are ignored: their
  built-in values are the 4.2 defaults (registration rate limiting and the
  alert monitor always on, Agents always enrolled).

### Removed

- The placeholder WebUI pages (a heading and the package version) of subscription, proxy-node, plan, ticket,
  knowledge, protocol-runtime, affiliate, identity-platform, notification, order, payment, platform and
  wireguard, and the machine-telemetry extension page, with their `/admin/extensions/*` sidebar entries.
  The features are on the core pages; machine-telemetry keeps its control routes for the node pages. The
  web app's test-only local module registry and its machine-telemetry module are gone too.
- The NodeX Agents page (`/admin/agent`, its agent list, remote terminal and task history) and the Agent
  连接方式 page (`/admin/agent/transports`) with their sidebar entry, locale strings, tests and the four
  `/api/v2/admin/agent/*` client functions only they used. Their work moved to the node page's 诊断 section, the
  node list's connection and certificate columns and the 升级节点 sheet. Every backend route stays, and so does
  `GET /api/v4/kernel/agents/transports`.
- From the console: the 注册密钥 sheet and panel, the 部署父节点 sheet with its settings and the `useNodeDeploy`
  composable (the Agent `config.json` example and the Ansible inventory), the manual create mode of the node form
  (添加节点; editing stays), and in the node page's 部署 the registration key panel, the connection settings and the
  Ansible helper. Machines join a node group with its command instead. The `/api/v2` registration key and
  node create routes stay until the node-onboarding removal phase.
- The install script's `--node` and `--group` flags (an old command stops with a pointer to the new one), its wait
  for the Agent to enroll after starting it, and the `enroll.credential` file it wrote.
- The unused `NodeGroup` model (`v2_node_group`); the staging seed keeps its plan group ids without the table.
- The community and commercial editions: `app.edition`
  (`ANIX_CONTROL_APP_EDITION`), `config/editions.json`, the router's edition
  filter, the forward v4 API's reserved commercial prefixes, the
  `Commercial Packages` workflow and `build_package.py --edition`. Orders,
  payments and affiliate are installed in every installation; a
  configuration that still sets `app.edition` loads and the key is ignored.
- The release assets `anix-control-packages-<version>.tar.gz` (+ `.sig`),
  the `identity-platform` package files and the Windows and macOS binaries,
  and `build_package.py --release-archive` / `--verify-release-archive`.
- The backup settings (automatic backups, interval, retention, contents,
  local folder, S3), which nothing executed, the backup statistics,
  deletion and the online restore, with the routes
  `/api/v2/admin/system/backup/config` (GET, PUT), `/backup`, `/backups`,
  `/backup/stats`, `/backups/:id` and `/backups/:id/restore` (they answer
  404), the platform package's backup handlers and the KernelSettings
  `backup` namespace. The tables `v2_backup_config` and `v2_backup_record`
  stay, unused, until a cleanup migration drops them.
- `admin.email` and `admin.password` (and `ANIX_CONTROL_ADMIN_EMAIL`,
  `ANIX_CONTROL_ADMIN_PASSWORD`) are ignored with one warning each; remove
  them from the configuration (`docs/UPGRADE.md`, "The First Administrator
  Claims The Panel").
- The plugin center's import, install, update, rollback, enable and disable
  (`POST /api/v3/plugin-releases`, `POST /api/v3/plugin-releases/:id/artifact`,
  `PUT /api/v3/plugin-installations`) and the route-mode administration
  (`GET` and `POST /api/v4/kernel/route-modes`, `/rollback`, `/revisions`,
  `/mismatches`): the routes answer `404`. Control installs, upgrades and
  enables its built-in packages at every start.
- `anix-control routes` (`list`, `set`, `rollback`, `history`): running it
  exits with status 2 and says why.
- The shadow mismatch sample collector (`internal/shadowsamples`), the
  route-mode page, the release import, installation and detail dialogs, and
  the staging rehearsal (`scripts/staging`, its guide and the Staging
  Rehearsal Smoke job).

### Security

- No HSTS header over Control's own TLS: a browser that remembered it could
  not open the panel while the self-signed fallback is served. HSTS stays
  when a trusted proxy reports https.

## 4.2.1 - 2026-10-12

### Changed

- CI installs golangci-lint from its pinned, checksum-verified release binary instead of compiling it
  on every run.

### Security

- Subscriptions no longer carry a WireGuard node's server private key. The JSON and base64 JSON formats
  included it in the node settings, so any subscriber could impersonate the node. Clients keep the server
  public key and their own peer key.

- The first administrator is never generated or printed. On an empty database the server refuses to start
  unless `admin.password` is set (`ANIX_CONTROL_ADMIN_PASSWORD`, or `ANIX_CONTROL_ADMIN_PASSWORD_FILE`).
  Databases that already have an administrator are unaffected, and the installer already writes the password
  it generates. **Fresh Docker Compose, production compose and Helm installs must set the password before the
  first start.** For Helm, add `admin_password: ANIX_CONTROL_ADMIN_PASSWORD` to `secrets.files` and provide the
  value in the Secret.
- The Telegram webhook accepts only updates that carry the secret registered with `setWebhook`
  (`X-Telegram-Bot-Api-Secret-Token`). Before, anyone who knew a Telegram user ID could forge
  `/sub` and receive that user's subscription token. The secret is derived from the bot token.
  **After upgrading, set the webhook once in the admin console** (Telegram → Set webhook):
  until then Telegram's updates are rejected. Changing the bot token also needs a new webhook.

### Fixed

- UniProxy traffic reports are billed with the node's own `rate`, as the gRPC and Agent Control reports
  already were. The rate used to come from a legacy server row with the same ID, so a node with a rate
  other than 1 was billed at 1.0 when no such row existed, and at that row's rate when one did. Traffic
  that was already recorded is not recalculated.

- Saving an edit in the admin plan form keeps the plan's group, visibility, renewal, sort, content
  and the prices the form does not show. The form used to send only five fields to `PUT /admin/plans/:id`,
  which replaces the whole plan, so a renamed plan lost its group, dropped off the storefront and
  lost its other prices. The API contract is unchanged: `PUT` still replaces the whole plan.

- Sending a test notification over Telegram or webhook now returns an error that the channel is not
  implemented. It used to log a stub line and report success although nothing was delivered.
- Runtime diagnostics and the web admin point operators at the existing relay onboarding guide,
  `docs/guide/forward-relay-onboarding.md`. A duplicate bullet in the 4.1.0-rc.6 section is removed.
- Subscriptions again include only nodes that reported within the last five minutes. The online
  check had been commented out while debugging, so nodes that were offline were served to clients.
  Nodes that have not reported recently are now left out of subscriptions. The debug `[Subscription]`
  output on that path is removed.

## 4.2.0 - 2026-10-10

### Highlights since 4.1.0

This is the first stable 4.2 release. It rolls up 4.2.0-rc.1 to rc.4 (CHANGELOG.md has a section
with every change for rc.1, rc.2 and rc.4; rc.3 has none of its own: the `v4.2.0-rc.3` tag was
pushed but not published, and the rc.4 section carries its changes) plus the changes listed after
this summary. Read
[docs/UPGRADE.md](https://github.com/AnixOps/anix-control/blob/v4.2.0/docs/UPGRADE.md) before
upgrading:
["The Official Signing Root Changes (v4.2)"](https://github.com/AnixOps/anix-control/blob/v4.2.0/docs/UPGRADE.md#the-official-signing-root-changes-v42)
when coming from 4.1.0, and
["Upgrading From 4.2.0-rc.4 To 4.2.0"](https://github.com/AnixOps/anix-control/blob/v4.2.0/docs/UPGRADE.md#upgrading-from-420-rc4-to-420)
when coming from a release candidate.

- **Forwarding is the v4 model.** The flux forwarding API and pages are removed; routes are
  chains of hops under `/api/v4/forward/*`. Among the v2 routes that answer 404 are those that
  create, update, delete, pause, resume or diagnose a forward, the administrator's legacy rule,
  forward node, Ansible machine and clean agent routes, tunnel update and diagnose, permission
  update and removal, and speed limit update. Still served, without pages, until the legacy
  cleanup are reads (the forward, tunnel, permission and speed limit lists, statistics, runtime
  status and doctor), some writes (the forward order, tunnel creation and deletion, permission
  assignment, speed limit create and delete, the user traffic reset) and the node-facing endpoints
  (the clean agents' register, heartbeat and report, the internal traffic upload).
  ["Flux Forwarding API Removed (v4.2)"](https://github.com/AnixOps/anix-control/blob/v4.2.0/docs/UPGRADE.md#flux-forwarding-api-removed-v42)
  lists both. The first start archives the old forwarding data where the data directory is
  writable; on the read-only Compose and Helm containers it cannot, so write the archive with
  `anix-control forward legacy archive -o <dir>`. The old tables are dropped only by the
  explicit, irreversible `anix-control forward legacy drop`.
- **`agent_control.mtls` defaults to `required`:** legacy API-key Agents are refused on the
  AnixOps Agent channels. `anix-control agents transports --check-required` lists the nodes it
  would refuse.
- **A new official signing root.** Every package except `identity-platform` stays down until you
  import its 4.2 build (`identity-platform` recovers by itself from rc.2 on), and the commercial
  packages need the `Commercial Packages` workflow run with the release tag.
- **Staged Agent upgrades:** Control pushes Agent releases to the nodes in canary batches
  (`anix-control agent upgrade`).
- **The console APIs of the admin UI** (server-side sort, bulk actions, per-node traffic,
  credential rotation, administrator API tokens, a Telegram test message, certificate alerts).
- **Security and dependencies:** the identity fixes of rc.3 (they live in the `identity-platform`
  package), no reachable Go vulnerability in any Control module (Go 1.26.9, `x/net` v0.60.0), and
  a nightly security workflow. From this release the signed Agent packages are built from an
  Agent that carries the `x/net` fix (below). The Agent's main binary still reaches four
  advisories in its Hysteria2 and QUIC dependencies when scanned with the release build tags;
  [the Agent's CHANGELOG](https://github.com/AnixOps/anix-agent/blob/v4.2.0/CHANGELOG.md#known-gaps)
  ("Known Gaps", in `AnixOps/anix-agent`) names each one with the configuration that exposes it.
- **The systemd installer finishes on a new host.** On a host with no previous release
  `scripts/install.sh` stopped with exit 1 and no message before it installed the binary or the
  service (since v4.0.0).
- **Dropping the flux tables no longer stops Control.** After `forward legacy drop` the 4.2.0
  release candidates exited 1 with `no such table: v2_forward`; the only way out was the backup.
- **Experimental, off by default:** the `anixops` forward driver and the relay process (A3).
- **Known limits** are in
  ["Known Limits In 4.2.0"](https://github.com/AnixOps/anix-control/blob/v4.2.0/docs/UPGRADE.md#known-limits-in-420): among them,
  `cmd/sqlite2postgres` cannot move a 4.x SQLite database to PostgreSQL, and on PostgreSQL the
  first 4.2 start after 4.1.0 alters a kernel table, so it must run as the table owner.

### Changed

- **The systemd installer installs a named release tag.** `scripts/install.sh` requires
  `--version <tag>` (or `ANIX_CONTROL_VERSION=<tag>`) for `install` and `update` and no longer
  resolves GitHub's `releases/latest`, so publishing a release cannot change what an unpinned
  command installs. The one-command entry points `install.sh` and `panel_install.sh` fetch the
  installer at that tag instead of from the `go_dev` branch and refuse a command that names no
  tag (`INSTALL_REF` still overrides, for a developer who installs another ref, and names the tag
  for `preflight`, `enable-agents` and a `rollback` without `--version`). The installer is no
  longer described as frozen. `scripts/tests/test_install_tag.sh` covers all three scripts.
- **More test and policy jobs gate the tag.** `release-binaries` now also waits for Release Workflow Policy Check, Deployment Script Checks, Package Storage PostgreSQL, Docker Build Smoke, Kubernetes Smoke and E2E Tests, and `plugin-package-publish` waits for Go Quality Gates, Go Security Scans and Backend Tests. Before, a failing E2E, Docker or Kubernetes smoke, package storage, deployment script or release policy job did not stop the tag from being published, and the signed packages did not wait for the Go gates. `config/scripts/check_release_workflow.sh` enforces each gate, and its self-test checks that removing any one of them fails the check.
- **One Agent pin, and a vulnerability scan of the Agent plugins that ship in the signed
  packages.** Every anix-agent checkout in `ci.yml` (the official packages, the cross-repository
  E2E, the chaos E2E and the live WebUI gate) takes its ref from one `AGENT_REF`. It moves from
  the rc.3 commit `acf54a02` to the Agent's `v4.2.0` commit `95fa91b7`. Scanned with
  `govulncheck`, the four plugin commands at the old pin reach four `golang.org/x/net` v0.58.0
  advisories (GO-2026-6603, GO-2026-6611, GO-2026-6612 and GO-2026-6617); at the new pin they
  carry x/net v0.60.0 and reach none. The signed packages of 4.2.0-rc.4 were built from the old
  pin. `Plugin Package Release Contracts` now runs the same scan over `nftables-forward`,
  `gost-mesh`, `machine-telemetry` and `nat-egress` and fails for a vulnerability their call graph
  reaches. `config/scripts/check_release_workflow.sh` enforces the single pin and that every
  checkout uses it; of the scan it checks only that the step still scans `nftables-forward`.

### Fixed

- **A fresh systemd install completes.** On a host with no previous release
  `scripts/install.sh install` stopped with exit 1 and no message before it installed the binary,
  the unit or the service (`backup_current_release` returned the status of its failed test;
  present since v4.0.0), and a successful `install` or `update` also exited 1. Also fixed: the
  default administrator `admin@localhost` was refused by Control's login check (the default is now
  `admin@anixops.local`, the server's own); an administrator email or password containing a
  backslash was corrupted in `config.yaml` (`ab\qcd` did not load; a double quote is now accepted
  too); `install.sh` and `panel_install.sh` run from a pipe used a `./scripts/install.sh` or
  `./install.sh` in the current directory and skipped the tag pin; a bare `--version` exited 1
  without a message. A bootstrap email or password that `config.yaml` or the login check cannot
  carry (a control character such as a tab or a carriage return, U+2028 / U+2029, bytes that are
  not UTF-8) is refused with a reason before the file is written; it used to make the install fail
  late or run with a changed value. A host where an earlier installer stopped keeps its
  `config.yaml`: remove it first (`docs/guide/release-installation.md`, "After an install that
  stopped without a message"). `scripts/tests/test_install_fresh_main.sh` runs the real `main()`
  on an empty installation.
- **A fresh systemd install runs in production mode.** The installer (`scripts/install.sh`) writes
  `env: "production"` into the `config.yaml` of a fresh install. The template said
  `env: "development"`, so host installs ran a full AutoMigrate on every start and skipped the
  production JWT-secret check. `update` never changes `env` in an existing config; an install from
  an earlier release can set `env: "production"` by hand (`docs/guide/release-installation.md`).
- **Control starts after `forward legacy drop`.** `anix-control migrate`, the server and
  `forward legacy status` exited 1 with `no such table: v2_forward` (PostgreSQL: `relation
  "v2_forward" does not exist`) once the flux tables were dropped: the start seeded the old
  runtime's settings and rewrote the retired iptables backend in the dropped tables. The start now
  skips what no longer exists; a legacy agent's result report (which answered 500) and a clean
  agent's heartbeat no longer fail on the dropped bridge and job tables, and a legacy agent's task
  poll, which already answered without bridge tasks, no longer logs a warning on every poll. Only the
  database's own "table does not exist" counts as dropped: any other failed statement is still an
  error, so a result report is retried instead of being acknowledged as a diagnostic task. The
  drop itself is unchanged, and a database dropped by a 4.2.0 release candidate needs no repair.
  The flux v2 routes that are still served and use a dropped table answer the database error.
- **Rollback to 4.1.0 no longer stops at the first package without a 4.1.0 release.**
  `config/scripts/rollback_installations.py` lists the installations that have no release of the
  requested version (`order`, `payment` on a 4.0 build answered `release_not_found` and left
  everything after them on 4.2) up front, skips them, moves the rest and ends with a
  rolled back / skipped / failed summary. It exits `3` when something was skipped unless
  `--allow-skipped` is given. A `--version` that no installation can reach (a typo, a `v` prefix)
  moves nothing and is an error, exit `1`, with or without `--allow-skipped` and in the dry run;
  a network, authorization or 5xx error still stops the run, and a dropped connection is
  reported as an error instead of a traceback (docs/UPGRADE.md, "Rolling Back After The Import").
- **Stripe and PayPal checkout and the user Telegram settings no longer answer a fake success.**
  `POST /api/v2/payment/fiat/create` answered a simulated Stripe or PayPal checkout link and stored
  a pending payment record that nothing could pay. Neither checkout is implemented, so both
  providers are refused (`code` -1, "Stripe 支付尚未实现，未创建支付订单 (Stripe checkout is not
  implemented; no payment was created)", the same for PayPal) and no record is created.
  `POST /api/v2/user/telegram/unbind` and `POST /api/v2/user/telegram/notify` answered success
  while changing nothing; they answer `code` -1 "not implemented" and leave the binding and its
  notification switches as they were. To unbind, send `/unbind` to the bot; administrators can
  change a member's switches with `PUT /api/v2/admin/telegram/users/:id/notify`. The refusal is
  the v2 envelope (HTTP 200, `code` -1), and these routes run natively by default, so they change
  with the 4.2.0 builds of `notification` and of the commercial `payment` package. The Stripe and
  PayPal webhooks, the EPay callback and `/api/v2/user/payment/create` are unchanged.
- **The Helm chart's default image is the release.** `appVersion`, the chart's default image tag,
  was still `4.0.0`. It is now the release version, set by `prepare_release.py` and checked by the
  release tag gate (`check_release_version.py`).
- **Docs: stale install examples and Agent statements.** The install examples in README, the
  release-installation guide, DEPLOYMENT and BRAND_MIGRATION name the release being installed
  (`v4.2.0`) instead of `v4.0.0` (which paired the v4.0.0 installer with `--grpc-name`, a flag it
  does not have) and `v4.0.1` (a tag that does not exist); the rollback example names `v4.1.0`.
  README and `docs/intro/README.md` no longer claim a "sixteen-package cohort" and "immutable V4
  evidence": a release ships the 15 community packages and no evidence bundle (v4.0.0 only). The
  systemd installer is no longer called frozen. `docs/UPGRADE.md` and
  `docs/architecture/forward-sdk.md` no longer say the 4.2 Agent is not out, and the upgrade order
  is what works: from 4.1 a Control has no one-command installer (`/install.sh`,
  `/install/agent.env`), so nodes with an anix-agent move first with its own installer and the
  others after the upgrade under `agent_control.mtls: preferred`; from a 4.2 release candidate,
  Control first and then the Agents, because a Control hands out only its own Agent release. The
  4.2 start adds 23 tables, 2 views and 1 column, not 20 tables. The migration guide no longer
  pins the unpublished `v3.0.0-alpha.2` and says `scripts/install-agent.sh migrate` cannot run,
  and a unit test (`config/scripts/docs_release_claims_test.py`) keeps documented install pins to
  released tags and the Agent order to what the code supports.

### Tooling

- **CI:** every Linux job runs on `ubuntu-24.04` instead of `ubuntu-latest`, which GitHub moves to
  Ubuntu 26.04 from 2026-10-19 to 2026-11-19. `postgres-restore-rehearsal`, a release gate,
  installs `postgresql-client-16`, a package Ubuntu 26.04 does not have, so tag builds would start
  failing with nothing changed in the repository (docs/RELEASING.md, "Runner Image").
- **CI:** the `Classify Changes` step fails when the classifier crashes. It ran without `pipefail`,
  so a crash left the job green with empty outputs, every job gated on them was skipped, and a
  skipped required check counts as passed.
- **CI:** a push to `go_dev` or `release/**`, the nightly and a manual run no longer share a
  concurrency group with the next run of the same branch. GitHub dropped the pending push run when
  a newer one queued (8 `go_dev` pushes between 2026-10-05 and 2026-10-06 had no CI at all). Pull
  request runs still cancel superseded runs, and a release tag keeps one group per tag.
- **Tests:** the visual-regression captures no longer depend on where the page happens to be
  scrolled. A full-page screenshot paints the sticky admin sidebar and topbar and the fixed skip
  link at the scroll offset, and the offset can change during the capture itself (the viewport
  resize and restore moved it from 345 to 321 px), so `admin-dashboard-alerts-resolved` failed now
  and then on `go_dev` (CI runs 37544603715 and 37861273822; about 6 of 240 runs with 0-600 ms of API
  latency). `web/e2e/visual/visual.spec.js` now scrolls to the top before each capture, and the 10
  baselines that had a non-zero scroll baked in (`admin-dashboard-alerts-resolved` light, dark and
  phone, and the seven `admin-telegram-test-*` screens) were regenerated in the CI-pinned
  Playwright image. Retries stay at 0.

## 4.2.0-rc.4 - 2026-10-09

> The `v4.2.0-rc.3` tag was pushed, but its release pipeline failed the Go security gate, so rc.3 was not published. This rc.4 carries the rc.3 changes plus the fixes below.

### Highlights since 4.2.0-rc.2

- **The identity security fixes ship in the `identity-platform` package, not in the Control
  binary.** Login, registration and reset attempts are limited atomically per account, the second
  factor is limited per account and can no longer be replaced by a session alone, an unknown
  e-mail costs the same work as a wrong password, and infrastructure error text no longer reaches
  unauthenticated clients. None of it takes effect until the rc.4 package is imported and the
  installation is moved to it (docs/UPGRADE.md, "4.2.0-rc.2 To 4.2.0-rc.3").
- **Credential revocation can no longer lose a race with a renewal:** an Agent or module
  certificate that was being issued while its credentials were revoked is covered by the
  revocation. After identity's cutover is finalized gRPC also stops accepting the kernel's HS256
  tokens.
- **A plugin operation created before a one-off Agent operation is no longer stuck** (the
  4.2.0-rc.2 known issue), and an Agent's configuration status survives the end of its control
  session.
- **Dependencies and scanning:** no reachable Go vulnerability in any module (the Control Center
  module moves to Go 1.26), the web apps move past two new npm advisories, and a nightly
  security workflow runs the scans and the relay fuzz targets.
- **Experimental, off by default:** the `anixops` forward driver and the relay process
  (A3); the Agent ships its half in the same release.
- **Tests:** several tests that failed now and then on a loaded machine were made deterministic.

### Known issues of 4.2.0-rc.2: status

- Plugin operation refused with "revision N is not newer than M": **fixed** (below).
- Rolling back to 4.1.0 after the import: `config/scripts/rollback_installations.py` does it in
  order (below).
- Commercial packages without a new-root build: the signed 4.2.0-rc.2 builds exist (attached to
  the v4.2.0-rc.2 release); rc.4 builds appear when the `Commercial Packages` workflow is run
  with the rc.4 tag.
- API token creation after the identity cutover needs a sign-in at most ten minutes old: **still
  so**, but a stale sign-in now has its own code, `step_up_sign_in_stale`.
- `x/crypto`: v0.57.0 in the root, Control Center and `sdk` modules.

### Security

- **Go 1.26.9 and `golang.org/x/net` v0.60.0** clear the advisories published after rc.3 was cut:
  GO-2026-6599, 6600, 6603, 6604, 6605, 6607, 6608, 6609, 6610, 6611, 6612, 6613 and 6617
  (the standard library's `net/http`, `net/textproto`, `crypto/tls`, `html/template` and `os`
  fixed in Go 1.26.9; `x/net/http2` fixed in v0.60.0). The root and Control Center modules, the CI
  and nightly toolchain and the Control and module images (`golang:1.26.9-alpine`, pinned by
  digest) move to them, and the `sdk` and `identity` modules move to `go 1.26.0` with the same
  `x/net` v0.60.0. The standalone Agent release `v4.2.0-rc.4` builds with Go 1.26.9 and `x/net`
  v0.60.0 in its own module; four reachable advisories in its hysteria and quic-go dependencies
  are not fixed there, and the Agent's CHANGELOG lists them.
  **The four Agent plugin binaries in this release's signed packages archive (`machine-telemetry`,
  `nftables-forward`, `gost-mesh` and `nat-egress`) do not have these fixes.** They were built from
  the Agent's rc.3 source (commit `acf54a02`, the commit the CI workflow pins) with Go 1.26.9 and
  carry `x/net` v0.58.0, which `govulncheck` reports for GO-2026-6603, 6611, 6612 and 6617. The
  fix reaches them with the next build.

- **Security:** the server logs a startup `WARNING` for each weak shared secret (`jwt.secret`,
  `app.api_token`, `grpc.api_token`): set but shorter than 32 bytes, a template value, or only a few
  distinct characters. It names the setting and how to rotate it and never prints the value; nothing
  refuses to start, so installations with short secrets keep working (docs/UPGRADE.md).
- **Security (identity and kernel):** `POST /user/mfa/totp/setup` no longer replaces the secret and the
  backup codes of an account whose second factor is already enabled. A stolen session could swap the
  factor (locking the owner out and learning the new secret and codes) without the password; it is now
  refused with "MFA already enabled; disable it first" (disabling asks for the password), both in
  the identity module and in the kernel's own handler. A setup that was never enabled is still replaced.
  The web app only offers the setup while the second factor is off.
- **Security (identity):** the second-factor and password re-checks of an account are now limited per
  account, whichever address they come from. The admin MFA settings `max_attempts` and
  `lockout_duration` were stored but never applied, and the login limit counts per e-mail and
  address, so someone who knew a password could try one-time codes from many addresses without
  a lockout. A sign-in's own session can no longer guess the password through the MFA disable
  endpoint either (it is limited like the login). Defaults are 5 failures and 15 minutes.
- **Security (identity):** the unauthenticated login and registration answers no longer carry the text of
  an infrastructure failure (a database host, a table, a driver message) to the client; it reads
  "服务暂时不可用，请稍后重试". Refusals meant for the
  caller (wrong password, taken e-mail, registration policy, an invalid invite code) read as before.
- **Security (identity):** login, registration and the subscription-link reset now count an
  attempt before the guarded check runs, in one transaction on the throttle row. Before, the limit was
  read first and recorded after the password check, so parallel guesses at one account all passed
  the check and every one of them was tried; a lockout held only against requests that came one
  after the other. A correct password that waits for its second factor gives its attempt back, and
  the first attempt of a key now also counts exactly once (a concurrent first insert used to reset
  the count). The v2-compatible answers and Retry-After headers are unchanged.
- **Security (identity):** an unknown e-mail at login now costs the same bcrypt work as a wrong password.
  It answered without hashing, so the response time told which e-mails have an account, and the login
  limit (per e-mail and address) did not slow that down.
- **Security:** revoking a node's Agent credentials (rotation, revocation,
  disabling or deleting the node) now also covers an Agent certificate,
  enrollment or forward link certificate that was being issued at that
  moment. On PostgreSQL a renewal, an enrollment or a link certificate
  request that began before the revocation committed could record a live
  credential after it; an Agent certificate then stayed valid for up to 7
  days. Issuing now holds the node's row until it commits and the
  revocation takes the same row, so one waits for the other. No operator
  action is needed.
- **Security:** after identity's cutover is finalized the gRPC services no
  longer accept the kernel's own HS256 tokens. Finalizing already refused
  them on the HTTP APIs and the admin monitor WebSocket, but the gRPC
  authentication read `jwt.secret` directly, so that secret stayed an
  administrator credential there. The `grpc.api_token` is a separate
  credential and is unchanged.
- **Security (control-center web):** the control-center web app also moves its lockfile past
  GHSA-g2v6-rqmx-r4w6 (`@vue/server-renderer`) and GHSA-68fv-2mgg-jv7q (`source-map-js`), and its
  workflow installs golangci-lint v2 built with the module's Go, since the v1 release binary
  (built with Go 1.24) refuses a Go 1.26 target; its config is migrated to the v2 format.
- **Security (Go dependencies):** `govulncheck` now reports no reachable
  vulnerability in any module. The root module moves to `golang.org/x/crypto`
  v0.57.0 (GO-2026-6354, GO-2026-6355) and `golang.org/x/mod` v0.40.0
  (GO-2026-6179, GO-2026-6180) and its `go` directive to 1.26.0, which the CI
  and release toolchain (1.26.8) already used. The Control Center module
  (`control-center/`) moves from Go 1.24 to 1.26 (its workflows and Dockerfile
  too) and from x/crypto v0.23.0, x/net v0.25.0, x/text v0.15.0, x/sys,
  golang-jwt v5.2.0 and gorilla/websocket v1.5.1 to current releases; that
  cleared 35 reachable advisories, most of them in the Go 1.24 standard
  library. The `sdk` module is on `golang.org/x/crypto` v0.57.0 too, with the same `go 1.26.0`
  directive. GO-2026-5932 (the unmaintained
  `x/crypto/openpgp`) has no fixed version and nothing here imports it.
- **Security:** revoking a module's enrollment now also revokes a certificate
  that was being renewed at that moment. On PostgreSQL a renewal that began
  before the revocation committed could record a certificate after it, which
  stayed valid until it expired (24 hours by default). The renewal now holds
  the enrollment's row until it commits, so the revocation waits for it and
  covers its certificate. No operator action is needed.
- **Security:** the web app moves to Vue 3.5.43 and source-map-js 1.2.2, which fix
  GHSA-g2v6-rqmx-r4w6 (`@vue/server-renderer`, XSS) and GHSA-68fv-2mgg-jv7q
  (`source-map-js`, denial of service) that `npm audit` began reporting for the
  shipped dependencies. The development-only sprintf-js advisory
  (GHSA-hp3w-g68c-fv3c, no fixed version exists) is waived until 2026-11-05.

### Fixed

- `scripts/install.sh` applies the plugin-only identity bootstrap to every major version from v4 on. The gate matched only `v4.*`, so a `v5.x` install would have skipped the identity bootstrap and its login check.
- **Fixed:** an Agent's `ConfigStatus` is no longer lost when its control session ends right
  after it (the data plane ends a session after applying a snapshot it cannot hold users
  for). Control recorded the status with the stream's context, so a session that ended in
  that moment failed the write ("context canceled"), the status was never repeated, and the
  node showed as unapplied until the next revision (up to a minute, seen as the
  `config_snapshot_applied` failures of the Cross-Repo E2E). The status is recorded whole
  with its own timeout, and a Hello that reports the desired revision is sent that snapshot
  again when the kernel never recorded it as applied, so the Agent reports it again.
- **Admin API tokens:** a token's name is limited to 100 characters on the
  server too (it counted bytes, so a 34-character Chinese name was refused
  while the form accepted it), and the list answers each token's owner email
  as `owner_email`, which the page shows in the owner column instead of
  "Administrator #id".
- **Fix: a stale sign-in has its own refusal code when an administrator creates
  an API token.** When identity holds the credentials and the sign-in is older
  than 10 minutes, `POST /api/v4/kernel/api-tokens` answers `403
  step_up_sign_in_stale` (message unchanged); it used to share
  `step_up_required` with "a password is required", which a client could only
  tell apart by the message text. This release's web app understands both codes and shows the *Sign in again* prompt
  for either, so a newer web on an older Control works; the rc.2 web app does not know the new
  code and shows a generic error (only a browser holding the old bundle is affected: the web app
  is served with Control). Clients that match `step_up_required` for this case must also match
  the new code (docs/reference/admin-api-tokens.md).
- **Fix: the `gost` forward driver's configuration takes the group of its
  directory,** as the `anixops` driver's files do: `gost.json` is written group
  readable, and a gost that runs as its own user (the installer's unit) can read
  it when the directory is that user's group. Best effort: only root or a member
  of the group can change it.
- **Fixed: a plugin operation created before a one-off Agent operation but sent
  after it is no longer stuck.** A durable plugin operation takes its node
  revision when it is created; a one-off operation (a diagnostic, a reload, a
  ping) takes the next one when it is sent. When the one-off operation went out
  first, the durable operation was refused with "revision N is not newer than
  M", stayed `dispatching`, and every retry was refused the same way (the Agent
  supersedes anything at or below the revision it observed, so the old number
  could never be sent). The operation bridge now renumbers it above the node's
  cursor and sends it, and moves the pending operations behind it in the same
  order, so a plugin install, configure and enable chain keeps its sequence. No
  schema change. This closes the known issue listed under 4.2.0-rc.2 and
  "Still open" in the rc.1 notes.

### Added

- **forward.v1 contract additions for the AnixOps engine, A4 (additions only;
  owner review).** The contract additions of `docs/architecture/anixops-protocol.md`
  section 6.5, with new field numbers only: `enum AnixOpsCarrier` and
  `LinkTransport.carrier = 5`, `enum ProxyProtocol`, `Policy.proxy_protocol = 7`
  and `NodeHop.proxy_protocol = 17`, and the capability fields
  `EngineCapabilities.carriers = 12`, `.proxy_protocol = 13` and
  `.protocol_versions = 14`. `sdk/forward/validate` gains the rules and the codes
  `carrier_unsupported`, `plain_untrusted`, `server_name_unsupported` and
  `proxy_protocol_unsupported`: field sanity and the refusal of PROXY protocol
  on a gost or nftables exit are unconditional, the ANIXOPS link and inventory
  rules need `Options.EnableAnixOps` (off by default); the planner renders
  ANIXOPS links multiplexed and
  sets `NodeHop.proxy_protocol` on the last hop only. New fixture
  `contracts/forward/v1/plan-anixops-experimental.json`; no existing fixture or
  descriptor line changed, and a route that uses none of the new fields plans
  byte-identically. Nothing is reachable by default: the `anixops` driver that uses it (A3, below)
  is experimental and off.
- **AnixOps relay, A3: the `anixops` forward driver and the relay process
  (`sdk/forward/driver/anixops`, prototype, off by default).** The next phase of
  the owner-approved H22 design (`docs/architecture/anixops-protocol.md` sections
  6.1, 6.2 and 6.8). `anixops` is the `driver.Driver` for `ENGINE_ANIXOPS`
  (Render, Apply, Observe, SetUpstreams, Remove, Probe, the systemd and process
  supervisors, `anixops-relay.service`) and passes the conformance suite with
  nothing skipped; `relayd` is the relay it controls over a unix socket: RAW
  client listeners and AnixOps carrier listeners (TLS_TCP, QUIC, AUTO, PLAIN),
  one Selector and a small carrier pool per upstream, TCP proxying with
  half-close, a UDP association table (60 s idle), the five strategies with
  breakers, `max_conns`, bandwidth, an exact quota, pause, counter epochs, hot
  per-hop applies that bind every new listener before they change anything, and
  the retired counters of ended epochs. `relayctl` is their shared document and
  control API. Goldens are in `contracts/forward/v1/anixops` (cases, hop errors,
  the planner's states of the fixture's route, the unit file). Capabilities
  report the RAW and ANIXOPS links, the carriers the host serves, the wire
  versions of the binary (`anixops-relay -V`) and `proxy_protocol` false: PROXY
  protocol v2, the Prometheus socket, the 7-day carrier age and `LEAST_CONN`
  re-weighting by the Agent are not implemented yet. New setting
  `forward.anixops_experimental` (`ANIXOPS` engine and link allowed in routes;
  default `false`) sets the planner's and the validation's `EnableAnixOps`.
  The Agent's `anixops-relay` binary and unit ship in the Agent repository.
  Tested with the conformance suite, the relay on loopback (all carriers, under
  the race detector), a fuzz test of the document parser, and a privileged suite
  in network namespaces (`ANIXOPS_RELAY_E2E=1`, run by CI under sudo) that runs
  the real relay on three nodes through the driver.

### Tests

- The `internal/grpc` agent listener tests no longer depend on test order. The process-wide
  agent managers retain desired operations per node id, so an earlier test's retained `pending`
  operation was replayed to the next test's node (every fresh database numbers its first node 1),
  and `TestAgentListenerBindsEnvelopesAndRequestsToTheCertificate` read it instead of the
  expected `PermissionDenied` under `-shuffle` (seeds 4 and 6 failed every time with `-v`).

- **Tests:** the relay driver tests pick their ports below the kernel's ephemeral range
  (`relaytest.FreePort`). A port taken with `:0` and released lies inside that range, where
  another process's outbound connection may take it as its source port before the test
  listens; `TestConformance` and the relayd tests then failed with `address already in use`
  (2 of 120 runs with a parallel test process, none of 200 and 150 after).
- **Tests:** `TestQUICStatelessReset` and `TestQUICStatelessResetEndsTheCarrier` no longer fail
  now and then on a loaded machine (about 1 run in 100 and 1 in 120). A stateless reset answers
  only packets longer than 42 bytes, so an idle dialler's 25-byte keep-alives never trigger one;
  the one larger packet after the restart could land before the new listener held the port.
  The tests now keep sending application data after the restart, like a connection in use.
- **Tests:** `TestWebSocketAdapterRelaysFramesToAnExactLegacyHandler` no longer fails when the
  adapter finishes before the test looks: the echo and the completion were both ready and
  `select` could consume the completion early, so the wait after the close frame timed out.
- **Tests:** `TestUDPThroughTheChain` waits for the entry and exit packet counters instead of
  reading them the moment the client holds its fifth echo, which failed once on CI with
  four counted down packets.
- **Tests:** the gost driver's `TestApplyCancelledInFlight` no longer depends on a 100 ms
  wall-clock deadline. When the deadline fired before the driver asked gost to reload (a loaded CI
  machine), the failure the test had injected for the reload stayed armed and the recovery's own
  start consumed it, so the previous artifact was not running again. The context now ends when the
  fake gost has loaded the file, and a second test covers a context that ends before gost is asked.
  The driver was correct in both cases.
- **Tests:** the Cross-Repo E2E suite no longer picks the same port for the API and gRPC
  listeners of a Control. `freePort` closed each probe at once, so the kernel could
  hand the same port to the next call, and Control failed to start with
  `address already in use`.
- **Tests:** `TestListenAutoRefusesBadConfigs` no longer fails when another
  process on the CI machine holds the picked port for TCP; a real leak of the
  TCP listener still fails every attempt.

### Tooling

- **CI:** the cross-repository jobs pin the Agent at anix-agent `acf54a02` (4.2.0-rc.3), whose
  Control SDK pin carries the gost configuration-group fix.

- **Security scanning:** a nightly `Nightly Security` workflow runs `govulncheck`
  on every Go module, the `gosec` gates, `npm run audit:check` for the web app
  and a 60-second real fuzz run of every relay fuzz target, so a newly
  published advisory or a crash input is found the next morning instead of
  failing an unrelated pull request (docs/RELEASING.md).
- **Rollback to 4.1.0:** `config/scripts/rollback_installations.py` moves the
  installations back after an import in the order 4.1.0 needs (`forward`, then
  `identity-platform`, then the rest). It is a dry run unless `--apply` is given,
  keeps each installation's target and enabled flag, stops at the first refusal
  and is safe to run again (docs/UPGRADE.md, "Rolling Back After The Import").
  It is a script because the rolled-back Control is 4.1.0, which cannot carry new
  code.
- **Release tooling:** a manual `Commercial Packages` workflow
  (`.github/workflows/commercial-packages.yml`) builds the commercial packages (`order`,
  `payment`, `affiliate`) at a given release tag, signs them with the official key, verifies
  them against the configured root, uploads them as a workflow artifact and, with `attach`,
  adds them and `SHA256SUMS-commercial.txt` to that release. It gives the release owner the
  means; it does not sign anything by itself: the signed 4.2.0-rc.2 builds were attached to the
  v4.2.0-rc.2 release by running it, and rc.3 has none until it is run with the rc.3 tag
  (docs/UPGRADE.md).
- **Repository hygiene:** the 44 MB build output `control` (a `go build` of
  `packages/proxy-node/control`, committed by mistake with the rollback script) and
  `control-center/.golangci.bck.yml` are no longer tracked, and `.gitignore` covers them.
  The blob stays in the git history; purging it would rewrite `go_dev` and is the
  owner's call.

## 4.2.0-rc.2 - 2026-10-05

### Highlights since 4.2.0-rc.1

- **Upgrading from 4.1.0 straight to rc.2 is the recommended path.** rc.1
  leaves nobody able to sign in after the signing root changes (the
  identity-platform installation stays on a release bound to the retired
  root). rc.2 recovers it by itself on the first start with the new root
  (docs/UPGRADE.md, "Identity-Platform Recovers By Itself"); the rest of the
  rotation is unchanged: the other packages are imported signed with the new
  root, and the **commercial packages (order, payment, affiliate) need a build
  signed with the new key** by whoever builds them.
- **The v4.2 console APIs the admin UI was missing**, with the console wired to
  them: server-side sort, last online, bulk actions, group members, Agent
  certificate and connection type, per-node traffic, credential rotation,
  administrator API tokens, a Telegram test message, and certificate-expiry and
  stuck-phase alerts.
- **Prototype, off by default, not a supported feature:** the AnixOps relay
  transport libraries (`sdk/forward/relay`: frames and streams, TLS and trusted
  plaintext carriers, QUIC and native UDP) of the H22 design. Nothing in the
  planner or the Agent uses them yet.
- **Fixes:** a failed identity import records the real reason; the bot token no
  longer reaches error text; the NodeOps deadline sweep no longer hands an
  expired operation `context.Canceled`; menus, lists and Select inside
  dialogs stack and read correctly; the Agent's `uninstall` keeps `data/`
  without `--purge`.
- **CI:** the Agent is pinned to anix-agent `57c2dc5d` (4.2.0-rc.2), and the
  PostgreSQL package tests run on a database that does not flush.

### Added

- **Console: a "Send test message" button for the Telegram bot, and the
  kernel's alerts in the dashboard.** Notifications → Telegram has a **Test
  message** section: the button posts `{}` to
  `POST /api/v4/kernel/notifications/telegram/test` (the administrator's own
  bound chat) and shows the answer's class as a tone, success (`ok`), warning
  (`chat_not_found`, `bot_blocked`, `rate_limited`, `not_configured`) or danger
  (`invalid_token`, `network_error` with its reason, `unknown`), with the
  server's fixed sentence and what to do next. A `409 telegram_not_bound` says
  to link Telegram first (`/bind`), a `429` disables the button and counts down
  `Retry-After`, and the button is busy during the request. The page never
  reads, sends or logs the bot token (the request is `sensitive`). The
  dashboard's **Needs attention** list merges `GET /api/v4/kernel/alerts`:
  critical alerts as danger, the rest as warning, critical first, with text
  composed from `kind` and `detail` in both languages (Agent, forward link and
  module certificates, CAs, the node credential split, the identity import and
  cutover), dates through `useFormat`, node subjects linking to the node page,
  a count badge from `summary`, and an **Active / Resolved** toggle for the
  30-day history. The alerts load on their own: a failure is one item with
  **Try again** (a server without the route has none), and the browser-built
  alerts stay. Vitest, Playwright and axe cover both
  (`web/e2e/admin-wired-apis-4.spec.js`); `docs/reference/frontend-design.md`,
  `docs/guide/notifications-telegram.md` and `docs/reference/kernel-alerts.md`
  describe them.
- **AnixOps relay transport, A2: the QUIC carrier, native UDP and carrier
  selection (`sdk/forward/relay`, prototype).** The next library of the
  owner-approved H22 design (`docs/architecture/anixops-protocol.md` sections
  3.7, 4.11 and 5.6), on `quic-go` v0.59.1 (MIT; decision P2; promoted from an
  indirect requirement, one pinned version). `Carrier` and `Stream` are now
  interfaces with the frame multiplexer over a `net.Conn` and the new
  `QUICCarrier` as implementations. QUIC streams are native streams (OPEN and
  RESULT first, half-close is the FIN, resets carry the reason), a control stream
  carries SETTINGS and GOAWAY, liveness is QUIC's own keepalive and idle timeout,
  and a drained carrier closes only when both ends are quiet because QUIC drops
  what a peer has not read when a connection closes. The QUIC handshake is the
  TLS link's, on the same code: identity pinning of `peer_identity` and
  `ingress_peers`, source admission on the first Initial before any TLS state or
  signature, a bound and a hard deadline on handshakes in flight, QUIC Retry
  when the queue is over half full, QUIC version 1 only, no 0-RTT, no resumption,
  and a stateless reset key so a restarted listener ends its old carriers at
  once. UDP associations ride QUIC DATAGRAM frames carrying the stream id;
  datagrams larger than the connection's maximum, and the first datagrams
  before the listener has answered, go on the association's stream, and so does
  everything where either end lacks DATAGRAM support; `WriteDatagram` never
  blocks, and what is dropped is counted. A `Selector` makes the carriers of one
  link (`AUTO`, `TLS_TCP`, `QUIC`, `PLAIN`): `AUTO` tries QUIC with a 3 s probe,
  falls back to `TLS_TCP` (never to plaintext), stops trying QUIC after three
  failures in a row and retries every 5 minutes, and `ListenAuto` listens for
  both on one port number. Tested over loopback QUIC with raw peers for every
  violation (control stream, streams, datagrams, from either end), the same
  certificate cases as the TCP link, a randomized model of streams and endings,
  an injectable clock for the selection, and five more fuzz targets with seed
  corpora; QUIC needs `net.core.rmem_max` and `wmem_max` of at least 7500000
  (documented). Not a driver: nothing in the planner or the Agent uses it yet; the
  UDP association timeout, the carrier pool and the contract fields are later
  phases.
- **AnixOps relay transport, A1: frames and the stream multiplexer
  (`sdk/forward/relay`, prototype).** The first library of the owner-approved
  H22 design (`docs/architecture/anixops-protocol.md`): the 8-byte frame
  format (SETTINGS, OPEN, RESULT, DATA, WINDOW, RESET, PING, GOAWAY,
  DATAGRAM) and a `Carrier` that multiplexes streams over any `net.Conn`,
  speaking ALPN `anixops/0` (the wire format may change without notice).
  Only the dialling end opens streams, and OPEN carries no destination, so a
  listener can never be made to dial anything. Streams are credit flow
  controlled per stream and per carrier (a stalled stream stops only
  itself; a carrier buffers at most its window), keep half-close end to end
  and answer every OPEN (RESULT, or RESET for a carrier-level refusal);
  UDP associations ride DATAGRAM frames. Carriers ping after 10 s of
  silence, close after 30 s, retire themselves when OPENs go unanswered, and
  end on any rule the peer breaks with a GOAWAY naming it. Hard limits
  everywhere (frame size checked before the payload is read, stream, queue and
  credit bounds, rationed answers). Tested with a raw frame peer for every
  violation, a randomized model of streams (integrity, exact credit
  accounting, no hang), seven fuzz targets with seed corpora, and benchmark
  stubs. Not a driver: nothing in the planner or the Agent uses it yet.
- **AnixOps relay transport, A1: link connections with identity pinning
  (`sdk/forward/relay/link`, prototype).** The second library of the
  owner-approved H22 design (`docs/architecture/anixops-protocol.md`
  sections 3 and 5): TLS 1.3 connections between nodes with mutual
  authentication under the H28 link certificates, where a dialler accepts
  only the node its state names (`peer_identity` as the only URI name,
  `server_name` as the only DNS name) and a listener only the nodes it lists
  (`ingress_peers`), which gost cannot do. Standard library cryptography only:
  TLS 1.3 only, the ALPN protocol checked on both ends, no session tickets,
  no early data, no `InsecureSkipVerify`, no trust on first use. A listener
  checks the source address before reading a byte (`ingress_sources`), bounds
  its handshakes (64 in flight, 10 s) and reports every refusal under a
  bounded reason. Credentials, sources and peers change in place without
  re-creating anything, and `SetPeers` names the identities it revoked.
  The plaintext connection of a trusted link needs source admission and an
  explicit `TrustedLink` assertion. `sdk/forward/relay/relaytest` issues test
  link CAs (with the `spiffe://anixops` name constraint) and node
  certificates. Tests break one rule at a time and hammer reloads and peer
  changes concurrently; five fuzz targets with seed corpora.

- **AnixOps relay transport, A1: TLS and plaintext carriers (`sdk/forward/relay`).**
  `DialTLS`, `DialPlain`, `Listen` and `ListenPlain` join the two libraries
  above: a carrier runs on a verified link connection, and a listener owns
  the carriers it accepted, so none outlives it (closing it sends GOAWAY on
  all and closes them after their streams or a 5 s drain). Removing an
  identity from `ingress_peers` closes its carriers with `GOAWAY
  peer_not_allowed` at once, and a trust bundle change closes the carriers
  whose peer lost its CA, with no restart and no new counter epoch.
  Closing a carrier never waits for TLS's `close_notify` on a dead peer.
  End-to-end tests over real TLS and plaintext links complete phase A1 of the
  H22 design; the QUIC carrier (A2), the `anixops` driver and relay binary
  (A3), the contract additions (A4) and the benchmarks (A5) follow. Not
  used by the planner or the Agent yet.

- **Admin lists sort on the server: `sort` and `order` on the user, order and
  node lists.** The console sorted each list over the page it had loaded, so
  a column showed the order of 20 rows, not of the list. `GET
  /api/v2/admin/users` sorts by `id`, `email`, `created_at`, `expired_at`,
  `traffic` (used, `u + d`) or `transfer_enable`; `GET /api/v2/admin/orders`
  by `id`, `trade_no`, `status`, `type`, `total_amount`, `created_at` or
  `paid_at`; `GET /api/v2/admin/nodes` by `id`, `name`, `host`, `sort`,
  `created_at`, `last_check_at`, `cpu_usage` or `online_users`. `order` is
  `asc` (the default) or `desc`. Without `sort` every list answers exactly as
  before, and the envelopes are unchanged. Values that share a sorted value
  come by id (newest first) so pages neither repeat nor skip a row, and a
  `NULL` (no expiry, never paid, never checked in) sorts as the largest
  value on SQLite and PostgreSQL alike. Any other `sort` or `order` is
  refused in each list's own error shape (users, orders: HTTP 200, panel
  `code` -1; nodes: HTTP 400 `{"message"}`). The kernel's legacy handlers and
  the identity, order and proxy-node packages' native lists share one parser
  (`sdk/v2compat.ParseListSort`) and sort the same way: the parity suites
  (`identitycompat`, `ordercompat`, `proxynodecompat`) run the sort cases on
  SQLite and PostgreSQL. Not sortable, because the value is derived or from
  another table: a user's status and plan name, an order's buyer and plan, a
  node's shown status and protocol count. The admin ticket list is not
  paginated on the server and has no sortable columns, so it has no `sort`.
  Packages built before this change ignore the two parameters; they ship
  with Control, so a normal upgrade replaces them together. API reference:
  `docs/guide/api-reference.md`.
- **Admin API: rotate a node's Agent credentials.** `POST
  /api/v4/kernel/agents/rotate-credentials` (super administrators) revokes
  every Agent certificate, enrollment (unused enrollment tokens included) and
  forward link certificate of a proxy or forward node, optionally replaces a
  proxy node's API key (`rotate_api_key`, off by default: the old key keeps
  enrolling Agents until replaced, and replacing it breaks whatever still
  polls with it), and issues a fresh one-time `anixagt_` enrollment
  credential that the answer shows once. One transaction with the node row
  locked, the code paths of the enrollment token and `IssueCredential` (no
  new cryptography), nothing dials the node (an offline node works), a
  repeated call leaves only the last credential valid, and the operation log
  gets `agent_credentials_rotate` and `agent_enrollment_token_issue` entries
  without any secret. Reference: `docs/reference/node-credential-rotation.md`;
  operator steps: "Rotating A Node's Credentials" in
  `docs/guide/agent-onboarding.md`.

- **Last online per user: `GET /api/v4/admin/users/activity?ids=...`.**
  Administrators want to see when each user was last online. Control kept no
  durable value for it (`v2_user` has no `t` column and Control never wrote
  one, `last_login_at` is the sign-in, the online set is a five minute cache,
  the traffic log is purged by the operator), so a table of its own,
  `v4_kernel_user_activity` (`user_id`, `last_online_at`), is created at
  start-up (a new table; no existing table or column changes). The UniProxy
  `push` and `alive` reports, the gRPC node reports and the Agent Control
  traffic report write it after they committed, throttled to one write per
  user per minute in multi-row upserts that only move a time forward, and only
  for ids that are subscribers; a failed write is logged and never affects the
  report. The route answers an entry per id (at most 200), in the order asked,
  with `last_online_at` as a Unix time or `null` for a user never seen; there
  is no backfill (`docs/reference/traffic-stats-operations.md` has the SQL to
  seed it from the traffic log). It is a kernel route outside the `/api/v2`
  catalog because the user list and detail answers must stay byte-identical
  to the identity package's native handlers, which read the kernel API views
  and cannot see a new table. Deleting a user deletes their row.

- **Subscription group members: `GET
  /api/v4/admin/subscription-groups/:id/members`.** The subscription group
  page showed the member counts only ("the API has no member list"). The
  route pages the users granted the group directly
  (`v2_user_subscription_group`, the rows `user_count` and `enabled_users` of
  the group stats count), newest grant first, with each membership's expiry,
  quota override and renewal price and the user's e-mail, ban flag and plan,
  filtered by `q` (a substring of the e-mail) and `status` (`active` or
  `expired`) and paged with `page` and `page_size` (at most 100). Users the
  group reaches through their plan or primary group are not members here.
  No credential is returned. It is a kernel route under `/api/v4/admin`
  (administrators, outside the `/api/v2` package catalog): an unknown group is
  404 `not_found`, a bad id or status 400. `docs/guide/subscription-system.md`
  has the shape.

- **Bulk actions for the console's tables: `POST /api/v4/admin/users/bulk`
  and `POST /api/v4/admin/invite-codes/bulk`.** The console banned, unbanned
  and revoked a selection by calling the single-item route once per row (four
  at a time). One request now takes `{"action", "ids"}` (at most 200 ids):
  `ban`, `unban` and `reset_traffic` for users, `revoke` for invite codes. Each
  id is the single-item `/api/v2` request, run through the same package
  gateway, so it runs wherever the route's mode puts it (the identity
  package or the kernel's handler) and keeps one implementation. The answer is
  always HTTP 200 with `{id, ok, error{code, message}}` per id, in order
  (`not_found`, `conflict`, `forbidden_self`, `not_attempted`, a gateway code
  or `failed`); only an invalid request is 400. Items are independent, nothing
  is rolled back. `ban` and `unban` are idempotent, `reset_traffic` applies once
  per `Idempotency-Key` and user, and an administrator cannot ban themselves
  in a bulk request. The request is audited under the new `/api/v4/admin`
  prefix (`bulk_<action>`), and every item leaves the audit row of its
  single-item route, so a user is still found by path. Nodes, orders and
  tickets have no bulk action in the console, so they get no endpoint;
  deleting users and resetting subscription links are not bulk actions
  (`docs/guide/api-reference.md`).
- **Agent certificate and connection type in the transport inventory.**
  `GET /api/v4/kernel/agents/transports` (admin; the route the node pages
  already read) now also tells, per node, `certificate_state` (`valid`,
  `revoked`, `expired`, `none`), `last_certificate` (the newest certificate
  record in any state: `serial`, `issued_at`, `not_after`, `renew_after`
  (two thirds of the lifetime, derived from the record: no new column),
  `revoked_at`, `revoke_reason`) and `connection` (`type`: `mtls_stream`,
  `apikey_stream`, `legacy` for the REST paths, WebSocket and clean agent,
  `third_party` for UniProxy and v2board gRPC only, or `offline`; the
  `transport` it was read from and `last_seen_at`). A live Agent Control
  stream session of the process decides; otherwise the newest transport
  seen within five minutes. `certificate` still means the newest valid
  certificate, so `ready_for_required` is unchanged, and `issued_at` and
  `renew_after` are added to it. `?node=proxy-7` (repeatable or comma
  separated, at most 200) returns only the named nodes. All fields are
  additive; no v2 route, table or contract changes. `modulepki.RenewAfter` is
  now the one definition of the renewal instant. The UI joins the rows with
  `/api/v2/admin/nodes` by `proxy-<id>`.
- **A proxy node's traffic series for the admin charts.**
  `GET /api/v4/kernel/nodes/:id/traffic` (admin) answers one node's traffic
  as ascending buckets with the empty ones as zeros: `granularity=hour` (the
  default; UTC hours, the last 24 by default, at most 720) sums the node's
  rows of the raw traffic log `v2_server_log`, `granularity=day` (local
  calendar days, 30 by default, at most 366) reads the node's daily
  statistics `v2_stat_server`, which nothing read before. `since` and `until`
  are Unix milliseconds, rounded out to whole buckets; a longer window is
  `400 invalid_request`, an unknown node `404 not_found`. Bytes are the
  panel's metered bytes, as `/api/v2/admin/traffic/hourly` counts them (the
  node's traffic rate applied), up and down apart, over every protocol the
  node reported under. No table, no write on the report path and no job is
  added: the hourly query reads one node's rows and was measured at 40 to
  125 ms for 24 hours to 14 days on 8.4 million synthetic rows, against
  1.5 s for the existing all-node hourly query over 7 days
  (`docs/reference/traffic-stats-operations.md`); the hourly history ends
  where the operator's raw-log retention does. The forwarding side already
  has hourly series per route and per node
  (`GET /api/v4/forward/stats`, `/routes/{id}/stats`,
  `/observability/trend`); they are unchanged. No v2 route changes.

- **Admin console: last online, subscription group members and the Agent
  connection of the nodes.** Three screens use routes the kernel already
  serves. **用户** has a *Last online* column (and a row in the user detail)
  from `GET /api/v4/admin/users/activity`, asked for once per page, after the
  list is shown and for that page's ids only: a relative time with the exact
  time on hover, "Never" for a user no node has reported, a dash while it
  loads, "Unavailable" when it fails (the list is never held up, and a late
  answer to an earlier page is dropped). **订阅分组 → 成员** is a paged,
  searchable table of the users granted the group directly
  (`GET /api/v4/admin/subscription-groups/:id/members`: e-mail, membership
  state and end, quota override, renewal price, no credential), with a
  membership filter, loading, empty and error states, cards on a phone and a
  row action that finds the user in 用户; it replaces the page that said the
  API had no member list. **节点** lists each node's Agent *Connection* chip
  (mTLS stream, API key stream, legacy, third-party, offline) and *Certificate*
  (valid until a date, renewal overdue, expired, revoked, none), from one
  batched `GET /api/v4/kernel/agents/transports?node=proxy-<id>,…` per page,
  and the node page's overview has an *Agent connection* group with the
  transport, when it was last seen, the certificate's end and renewal time,
  when and why it was revoked, and a notice when a valid certificate is past
  `renew_after` (the Agent did not renew in time). Both calls follow the
  node data and fail alone. To make room at 1440 px, 注册时间 (users) and 版本
  and 负载 (nodes) start hidden: the table settings bring them back, and the
  registration time is in the user detail's description, the version and load
  in the node page. Vitest for the API wrappers, models, composables
  and pages; a Playwright spec records the requests; the screens' fixtures
  answer the new routes; the accessibility sweeps cover the members page.
- **Admin API tokens: personal access tokens for automation.** An
  administrator creates `anixadm_...` tokens (`POST /api/v4/kernel/api-tokens`)
  and calls the administrator APIs (`/api/v2/admin`, `/api/v3`, `/api/v4`) with
  `Authorization: Bearer <token>`, in the header only (a token in a URL is
  refused and audited). The token is shown once; only its SHA-256 is stored
  (new table `v4_kernel_admin_api_token`, no existing table changed). Scope
  `read` makes `GET` and `HEAD` requests and never the secret-revealing reads;
  `admin` does what the owner may do, except manage tokens. An expiry is
  optional, the last use is recorded (at most every 5 minutes), and tokens are
  listed (`GET`, never a secret) and revoked (`DELETE`; a super administrator
  can revoke anyone's). Creating needs a signed-in session and the same
  re-authentication as a user's own subscription reset (password, or an MFA
  code when MFA is on); the token endpoints refuse API tokens. The owner's
  rights are read on every use, so a banned, demoted or deleted administrator's
  tokens stop at once and stay revoked if the owner is restored. Refused tokens
  are one answer, rate limited per client address, and creation, revocation,
  writes and refusals are audited (`v2_operation_log`, module
  `admin_api_token`), never with the token. JWT verification (algorithm pinning,
  revocation) is unchanged, and user routes do not accept tokens. See
  `docs/reference/admin-api-tokens.md` and `docs/guide/admin-api-tokens.md`.
  For the UI: a Settings > API tokens page calls `POST`, `GET` and `DELETE
  /api/v4/kernel/api-tokens`, shows `data.token` once, and asks for the
  password (or the MFA code).

- **Admin console: Security → API tokens.** A third section of 安全
  (`/admin/security/api-tokens`, its own lazy chunk, also found by ⌘K) manages
  the administrator API tokens with `GET`, `POST` and `DELETE
  /api/v4/kernel/api-tokens`. A table lists the caller's active tokens: name and
  the last four characters (`anixadm_…k3Zq`) with the creation date, a scope
  badge (Read, Admin), a status badge (Active, Expires soon within a week,
  Expired, Revoked), the expiry as a relative time with the exact one under it
  (or "No expiry"; "Revoked 20 days ago" with the reason: by its owner, by a
  super administrator, or because its owner was banned, demoted or deleted), the
  last use as a relative time with the address, and a row menu with *Copy token
  ID* (the id the audit log carries) and a danger *Revoke token…*
  confirmation that names the token and says anything using it stops at once;
  a failure shows inside the confirmation. Chips add revoked and expired tokens
  (`include_inactive`) and, for a super administrator, everyone's (`all`, with
  an Owner column: the rows carry only the owner's id, so others read
  "Administrator #7"). The console does not know who is a super administrator,
  so the chip is offered to everyone and a `403 super_admin_required` turns it
  into a sentence. A line counts the caller's active tokens against the limit of
  25 and *Create token* is off, with the reason, at 25. Loading, empty (with a
  button to create one) and error (the route's message, Try again) states, cards
  on a phone, sorting by name, expiry and last use in the browser. *Create
  token* asks for a name, a scope with an explanation of each (Read: `GET` and
  `HEAD` on the administrator APIs, never a node's API key or the Telegram bot
  token, the two reads that still answer a secret in clear; Admin: what you may
  do, except manage tokens), an expiry (30, 90 (recommended), 180, 365 or 730
  days, a custom 1 to 730, or none, which warns) and the re-authentication the
  route needs, following the subscription reset: the password, or with
  two-step verification on (`/user/mfa/status`) the six-digit code with a switch
  to a recovery code. The route's refusals are said where they belong: a wrong
  credential on the field (`step_up_failed`), `step_up_required` by what its
  message asks (password, MFA code, or "sign in again within 10 minutes", the
  case after the identity cutover, with a *Sign in again* button),
  `409 too_many_tokens`, `429` with the wait from `Retry-After`, and
  `invalid_request`. The result dialog shows the token once, masked with a
  reveal toggle and a copy button (clipboard with the select-and-press-Ctrl+C
  fallback), a warning that it will not be shown again, its scope and expiry
  and a usage hint (`curl … -H "Authorization: Bearer $ANIXOPS_TOKEN"`, header
  only, never in a URL) that never contains the token. The token lives only in
  the dialog's state: Done, Esc, × or leaving the page clears it, the scrim does
  not close it, it is never written to storage, the URL, a log or an event (the
  page learns of the stored record, not the token), and an answer that arrives
  after that is dropped; the password and codes are cleared too. A request
  marked `sensitive` (this one) logs no body on failure, so a wrong password
  never reaches the console (the subscription reset still does, as before).
  `UiErrorState` now reads the message of the kernel's `{ error: { code,
  message } }` answers (it showed the object). Vitest for the API wrappers, the
  readers, the list and create state (including that the token is gone on every
  way out and that a late answer is dropped) and the page; a Playwright spec
  records the requests and checks that the token is in no URL, storage, log or
  later request; the accessibility sweeps cover the list (also with ended and
  everyone's tokens, empty and failed), the form and the token dialog in both
  themes at 1440 and 390 px; new visual baselines for them.

- **Admin console: a node's traffic over time and rotating its Agent
  credentials.** Two more screens use routes the kernel already serves.
  **节点 → 流量** (a new section of the node page, after 概览) draws the
  node's upload and download over a range with `GET
  /api/v4/kernel/nodes/:id/traffic`: 24 h, 7 d and 30 d by the hour (whole
  UTC hours, 24, 168 and 720 buckets, the most the route allows) and 90 d and
  1 y by the day (the Control host's calendar days; 90 and 365 buckets, one
  fewer than the 366 allowed, so a host midnight a day earlier than the
  browser's cannot make the window too long). It shows the range's upload,
  download and total as metric cards, two lines on one axis in the unit of the
  peak (`0 GB`, `2 GB`…), a tooltip with exact values, the data as a table
  behind 以表格查看 and for screen readers, a named plot with a summary
  sentence (range, totals, busiest hour or day), and a note on where the
  numbers come from (the hourly series ends where the traffic log was purged).
  It loads when the section opens, a late answer to an earlier range is
  dropped, and it has its own loading, empty ("no traffic in this range") and
  error states (the route's own message, 重试). A day is labelled by its noon, so
  the date is right in a browser up to twelve hours from the host. **流量与监控
  → 实时节点** had no history of a node, only its load now: a row (or its
  row menu, 查看流量) opens that node's traffic in a sheet with the same chart,
  and a link to the node page. **节点 → 凭据** has *Rotate Agent credentials*
  (`POST /api/v4/kernel/agents/rotate-credentials`, super administrators):
  a danger confirmation says what happens (every Agent certificate, enrollment
  and forward link certificate of the node is revoked, a running Agent loses its
  stream at its next heartbeat, an earlier unused credential stops working, an
  offline node is fine) and takes a reason (counted in bytes, as the server
  does: at most 200, so about 66 Chinese characters), the credential's lifetime
  (1 hour, 6 hours, 24 hours, 7 days) and, for proxy nodes, *also replace the
  node's API key*, which says that without it the old key keeps working (so
  whoever holds it can still enroll an Agent) and that with it every process
  that polls Control with the old key stops until it is given the new one. The
  result dialog shows the one-time `anixagt_` credential masked, with a
  copy button (clipboard with the select-and-press-Ctrl+C fallback), a warning
  not to share it, how long it is valid with a live countdown, what was revoked,
  whether the API key was replaced, and a link to the guide; it shows no
  install command, because the `--reset` variant does not exist yet. The
  credential lives only in the dialog's state: closing it (Done, Esc, ×) or
  leaving the page clears it, it is never written to storage, the URL, a log or
  an event, and a request that answers after that is dropped. The console does
  not know who is a super administrator: the action is offered to every
  administrator, a 403 shows its reason inside the confirmation and turns the
  button into a sentence, a disabled node's button is off and says why (the
  route answers 409 `node_disabled`), and the forwarding node page (an Agent
  node, not an Ansible machine or a proxy node) offers it too, hidden when the
  forward API reports `can_delete: false`, without the API key option (a
  forward node answers 400 for it). Vitest for the API wrappers, the
  window arithmetic, the chart, the rotation (including that the credential is
  cleared on every way out) and the pages; a Playwright spec records the
  requests; the accessibility sweeps cover the new screens (traffic with its
  empty and error states, the credentials section, both rotation dialogs and the
  monitor sheet) in both themes at 1440 and 390 px; new visual baselines for
  them and refreshed ones for the screens whose layout changed (the node page's
  tab bar, the live monitor's row menu column, the forwarding node's Agent card).
- **Telegram bot test: `POST /api/v4/kernel/notifications/telegram/test`.**
  An administrator sends one fixed test message through the configured bot
  and gets Telegram's answer as a class: `ok`, `invalid_token`,
  `chat_not_found`, `bot_blocked`, `rate_limited`, `not_configured`,
  `network_error` (with a reason: `timeout`, `dns`, `tls`, `connect`) or
  `unknown`. The message goes to the administrator's own bound chat, or to a
  `chat_id` that is one of the bot's `admin_ids`; any other chat is refused.
  The answer never carries the bot token, the Bot API URL or Telegram's
  text (Go's HTTP errors quote the URL, which contains the token, so the
  probe reduces them to the class). Redirects are not followed, a token that
  is not shaped like a bot token is never put in a URL, at most 5 tests a
  minute per administrator and 20 in ten minutes overall (429 with
  `Retry-After`), and every attempt is an operation log row (module
  `notification`, action `telegram_test`, class only). The `type: "telegram"`
  test of `/api/v2/admin/notification/test` is a stub that always succeeds
  and is left unchanged. See `docs/reference/telegram-test-endpoint.md` and
  `docs/guide/notifications-telegram.md`.

- **Alerts for certificates that were not renewed, CAs near their end and
  stuck rollouts.** A new monitor (`internal/kernelalerts`, on the
  singleton-worker lease) scans every 15 minutes, read-only, and keeps one
  row per alert in the new table `v4_kernel_alert` (no existing table
  changes). It raises `agent_certificate_expiring`,
  `link_certificate_expiring` and `module_certificate_expiring` when a
  holder missed its renewal: a leaf certificate alerts inside the smaller of
  `alerts.leaf_expiry_days` (14) and a sixth of its own lifetime (28 hours
  for the 7-day Agent and link certificates; a fixed 14 days would fire for
  every fresh one), critical in the last quarter of that window and after the
  end, for enabled nodes only. `ca_expiring` is raised for the current module
  and forward link CA within `alerts.ca_expiry_days` (60). The phase alerts
  `node_secrets_split_stalled`, `node_secrets_finalize_interrupted`,
  `identity_import_stalled` and `identity_cutover_not_finalized` fire when a
  node credential split table or the identity authority was left in a
  non-final phase for `alerts.phase_stuck_after` (72 hours; `0` turns them
  off). Route modes are not checked: they are operating modes, not phases.
  Each scan sends the administrators one digest (an in-app notification,
  e-mail when configured, Telegram when bound), once per alert, again after
  `alerts.renotify_interval` (24 hours; critical four times as often, phase
  alerts seven times as rarely), and at once when an alert turns critical;
  alerts resolve themselves when the cause is gone. New
  `GET /api/v4/kernel/alerts` (administrators; `status`, `kind`, `severity`,
  `limit`) lists them with a summary for the dashboard. Messages hold no
  secret. New `alerts.*` settings (`ANIX_CONTROL_ALERTS_*`); see
  `docs/reference/kernel-alerts.md` and `docs/guide/agent-onboarding.md`.

### Changed

- **Admin lists sort on the server and the bulk bars make one request.**
  The user, order and node tables send their sort header to the server
  (`sort` and `order` of `GET /api/v2/admin/users|orders|nodes`), so a header
  orders the whole list and not the 20 rows of the page; a change goes back to
  page 1 and `?sort=…&order=…` joins the other filters in the URL, so a
  reload, a shared link and 返回节点 keep it. Only the columns the API sorts
  by stay sortable (users: e-mail, used traffic, expiry, created, ID; orders:
  order number, status, amount, created; nodes: name, address, load, last
  heartbeat, ID); the derived status, the plan name, the buyer's e-mail, the
  protocol count and the node's total traffic are plain headers now, because
  sorting one page of a long list said nothing about the list. With no sort
  nothing changes. The users and invite-codes bulk bars call
  `POST /api/v4/admin/users/bulk` and `/api/v4/admin/invite-codes/bulk` once
  for the selection instead of once per row: the toast says how many were done
  and why the rest were not (a count of not found, already used, your own
  account, not attempted, failed), the ones that were not done stay selected,
  and 重试 asks again for those worth it (never a user that is gone, a used
  code or your own account). 封禁 / 解封 keep their 撤销, now one request for
  the users that changed. The users bar also has 重置流量, after one
  confirmation; every click sends one `Idempotency-Key` that the server
  derives each user's key from, so a failed request, the retry of the failed
  users and a second click on the confirmation never reset a counter twice.

- **Forwarding editor, DNS binding: Save says why it is disabled.** With
  the binding on and the form incomplete (typically the provider never
  chosen), Save stayed disabled with no message. A note under the switch
  now lists what is empty or invalid ("Save waits for the DNS binding: DNS
  provider. Complete it, or turn the binding off.") as a polite status, both
  Save buttons are described by it (`aria-describedby`), and the phone bar
  shows "DNS binding incomplete". The fields themselves still flag nothing
  until they were left once. The notes inside the picker use the primary
  label colour (the secondary one was 4.3:1 on the grouped background).

- **The live monitor's rows open a node's traffic.** 实时节点 rows are
  clickable now (Enter on a focused row too) and have a "…" menu with 查看流量
  and 打开节点页面, which adds a narrow actions column to the table. The node
  page has one more section, 流量, between 概览 and 协议; a link to
  `?section=traffic` works like the other sections.

### Fixed

- **Docs: the credential-rotation `reason` and the admin API token `name` limits
  are bytes, not characters.** `POST /api/v4/kernel/agents/rotate-credentials`
  rejects a `reason` longer than 200 UTF-8 bytes, and the admin API token `name`
  limit of 100 is also `len()` in bytes; the reference and guide pages, the
  Swagger annotations and the generated Swagger now say so. Wording only, no
  behavior changed.
- **The API tokens e2e no longer fails on a toast read twice.** A toast shows its
  text in the toast list and, 100 ms later, in the one polite live region that
  announces it, so `page.getByText('Revoked “deploy bot”.')` resolved to two
  elements and failed with a Playwright strict-mode violation when the
  announcement arrived first (seen once in CI, green on rerun). The specs now
  assert the toast once, scoped to its named "Notifications" region, and its
  announcement separately (`expectToast()` in `web/e2e/support/toasts.js`); the
  other wired-API specs that matched a toast with a bare `getByText` or
  `.first()` (forwarding settings, DNS providers) use it too. The 20-run proof
  also showed the page's axe sweep failing about one run in three under load (a
  filter chip still fading read as a contrast failure), so it now settles
  transitions and the hover left by the click first. The whole API tokens spec
  ran 20 times in a row, 500 tests, green.
- **The Telegram bot token no longer appears in error text.** The kernel's
  `TelegramBotService` (`SendMessage`, `SetWebhook`, `DeleteWebhook`,
  `Broadcast`) and the notification package's Bot API copy
  (`packages/notification/native/botapi.go`) returned Go's `*url.Error` text,
  which quotes the whole request URL including the token
  (`https://api.telegram.org/bot<TOKEN>/sendMessage`), to API answers, logs and
  `v2_notification_log.error`. A failed Bot API call now returns
  `telegram API request failed: <reason>` (`timeout`, `dns`, `tls`, `connect`,
  `canceled`, `other`), identical in both copies so the route-mode shadow
  comparison still matches, and neither client follows redirects. This changes
  error strings only; no response shape, status code or fixture changes.

- **`identity-platform` recovers by itself after the official signing root
  changed.** Found by the 4.1.0 to 4.2.0-rc.1 staging rehearsal: after the
  first start with the new root, `POST /api/v2/login` and every business route
  answered `404 package_route_not_found`, because the identity bootstrap
  registered the new `identity-platform` release but never moved an existing
  installation, which stayed on the 4.1.0 release bound to the retired root
  (`failed`, `verified artifact reference is unavailable`); only a session
  token issued before the restart reached the admin API. The bootstrap now
  moves that installation to the bootstrap release when (1) its desired
  release is bound to a root that is not the active one, (2) the package in
  `plugins.identity_bootstrap_package_dir` verifies under the active root
  through the first bootstrap's checks, (3) the installation is enabled and
  the bootstrap version is strictly newer. The move is an administrator's
  update (the same validation, previous version, pending state, lifecycle
  generation + 1 so the migration ledger runs a new generation), in one
  transaction with an operation-log entry (`bootstrap_installation_update`,
  actor `system/bootstrap`) and a `WARNING` naming both versions and roots;
  the lifecycle worker starts the host on the same boot. Unchanged: the same
  root (a bootstrap never upgrades a healthy installation), a package that
  does not verify (the start stops as before), a disabled installation, an
  older or not provably newer bootstrap version (logged, no change, the start
  goes on), and every other package (the operator imports them). Tests on
  SQLite and PostgreSQL plus a gateway test (login `404` before, `200` after).
  4.2.0-rc.1 does not have it: its fallback stays the saved-token procedure.
  `docs/UPGRADE.md` and `docs/guide/release-root-rotation.md` say what the
  other packages need and warn that the commercial packages (`order`,
  `payment`, `affiliate`) have no build signed with the new root. A rollback
  across the root is not repaired by this (it would be a downgrade) and stays
  as documented.

- **The 4.1.0 to 4.2.0-rc.1 upgrade documentation is corrected from a
  staging rehearsal** (Compose, PostgreSQL, synthetic data; the published
  4.1.0 and 4.2.0-rc.1 artifacts; `docs/UPGRADE.md`,
  `docs/guide/release-root-rotation.md`, `docs/guide/release-installation.md`,
  `docs/guide/agent-onboarding.md`, `docs/RELEASING.md`):
  - **The root change has no login.** After the first start with the new
    root, `POST /api/v2/login` and every business route answer `404
    package_route_not_found` (not `503 package_unavailable`): identity-platform
    is an old-root package too, the image registers its 4.2 release without
    moving the installation, and nothing but a session token issued before the
    restart (24 hours) reaches the admin API. The new "Upgrade Procedure"
    takes the token first, moves `identity-platform` first and imports the rest
    (96 seconds scripted, 34 of them the import).
  - **Rollback after the import** needs the installations pointed back at
    4.1.0 in order (`forward`, `identity-platform`, the rest; any other
    first is `409 release_invalid ... unknown kernel capability
    "kernel.forward.v1"`), with a pre-upgrade token, or the database backup.
    Before the import a plain redeploy was enough (33 seconds).
  - **Compose upgrade traps:** `up -d` fails while `secrets/module_ca_kek` is
    missing (run `init-secrets.sh`), and a `control.env` that still names the
    old root stops `migrate` with "plugin signature verification failed" and
    leaves `control` uncreated.
  - **Counts:** 151 (4.1) and 130 (4.2) native-by-default routes include the
    43 of the commercial packages the release does not ship; the published
    package set gives 108 and 87. The commercial packages (`order`, `payment`,
    `affiliate`) have no replacement signed with the new root.
  - **Forwarding archive on Compose:** the startup archive cannot be written
    on the read-only root file system (a warning); the section now says to
    run `forward legacy archive -o` and where to keep the file.
  - A 4.1 release has no `/install.sh` (404), `RELEASING.md` lists the
    `agent-install.sh` and `agent-install.sh.sig` assets, the forward v4 API's
    `v4_kernel_forward_*` tables are new in 4.2, and the Agent
    v4.2.0-rc.1 does accept the credential-only configuration (the
    onboarding note said it did not).
- **`anix-control forward legacy archive -o <dir>/` makes the directory.**
  A path ending in `/` that did not exist was taken for a file name, so
  the documented `-o /root/forward-legacy/` wrote a 0600 file called
  `forward-legacy` and the next run refused with "an archive never
  overwrites a file". The trailing separator now names a directory: it is
  created (0700) and the archive gets a timestamped name inside it.
  Without the separator the path is the file name, as before. Found in the
  4.1.0 to 4.2.0-rc.1 staging rehearsal.
- **Select and Combobox lists are inside a landmark and leave nothing
  hidden focusable.** An open list was axe "region" content (moderate), and
  an open Select made the page `aria-hidden` while it still held focusable
  controls (`aria-hidden-focus`, serious): Reka's Select hides everything
  else with no way to turn that off. Each list now portals into its own
  labelled `region` ("<field> options") that exists only while it is open
  (`useMenuLayer`), and the page behind an open Select is `inert`
  (`useInertBehind`) until it closes, so no hidden control can take focus.
  Keyboard behaviour is unchanged. The layer no longer stays on the page
  after a Select closes (a closed Reka Select leaves an empty placeholder in
  its portal).
- **A Select or Combobox list had no styling of its own.** The list's CSS
  was scoped to the component, so it never reached the portalled list
  element: no background, shadow or radius, and its `z-index` was lost, so a
  Select opened in a dialog (Add user, Edit user, ...) opened under the
  dialog's scrim, unseen and not clickable. The list's CSS is now global,
  with the intended material, and sits above dialogs. `e2e/a11y.spec.js`
  opens a Select in the Add user dialog and chooses with the pointer and the
  keyboard.
- **A menu opened from a sheet, a dialog or the phone navigation drawer
  opened under it.** `UiMenu` (the "…" menu of a table row or a toolbar) and
  the account menu used `--z-dropdown` (100), which is below a sheet (200),
  the phone navigation drawer (201) and a dialog (300): the row menu of a
  grant or quota policy in an access group's sheet, and the account menu
  opened from the navigation drawer on a phone, rendered beneath the scrim,
  unseen and not clickable. Menus and option lists now share one layer,
  `--z-popover` (just above `--z-modal`, under the toasts), defined in
  `styles/base.css` because AnixOps Design 1.0.2 has no such token, and
  `.ui-menu`, `.shell-menu` and `.ui-listbox` are `position: relative` so the
  z-index counts. stylelint now rejects a `z-index` that is not a `--z-*`
  token (or 0, 1, -1, auto). `e2e/layers.spec.js` asks the browser
  (`elementFromPoint`) what is at the centre of each layer, and
  `layerOrder.test.js` pins the scale. See "Layer order" in
  `docs/reference/frontend-design.md`.

- **A failed identity import records why it failed.** When the identity
  module ended the import stream with an error, the kernel's importer saw a
  bare `EOF` from `Send`, recorded `send account N: EOF` in the checkpoint's
  `LastError` and never read the real status that `CloseAndRecv` returns, so
  an operator could not tell a restart from a rejected account. The importer
  now reads it at each of its four send sites (`sendFailure`). This also removes
  a rare flake of `TestAnInterruptedImportResumesFromItsCheckpoint` (seen once
  on go_dev: `"send account 3: EOF" does not contain "identity restarted"`).

### Known issues

- A plugin operation created before a one-off Agent operation (a diagnostic, a
  reload, a ping) but sent after it can still be refused with "revision N is not
  newer than M" and stay `dispatching`; retry it (unchanged since rc.1).
- Rolling back from rc.2 to 4.1.0 after the packages were imported needs the
  installations moved back in order by hand (docs/UPGRADE.md, "Rollback"):
  4.1.0 does not know the `forward` package's `kernel.forward.v1`.
- The commercial packages (order, payment, affiliate) have no build signed with
  the new root, so a commercial installation loses them until they are rebuilt
  and signed with the new key (docs/UPGRADE.md, "Commercial Packages Have No
  New-Root Build").
- Creating an administrator API token after the identity cutover is finalized
  needs a sign-in at most ten minutes old, because the kernel then holds no
  password or MFA record to re-check; an identity-module step-up call would
  remove this.
- `x/crypto` stays at v0.55.0: the fixed releases need Go 1.26, which would raise
  the SDK and the Agent with it; the three findings are not reachable.

## 4.2.0-rc.1 - 2026-10-04

### Added

- **Proxy node: node, registration key and load balancer routes run
  natively (M3-2).** 11 of proxy-node's 14 bridged administrator routes are
  `native-flagged` (198 native-flagged, 66 bridged, 32 kernel-owned of 296):
  the node list, detail, deletion and raw configuration (read and update),
  the registration keys (list, issue, revoke, and the internal issue for
  automation), and a load balancer's statistics and health check. Byte
  parity on SQLite and PostgreSQL (`internal/tests/proxynodecompat`, through
  the real gateway, bridge and KernelNodeOps engine).
  - The node routes work on `v2_node`, which the manifest now adopts and the
    kernel grants only once the node credential split finalized it; a
    node's protocols are read through `kapi_node_protocol_public_v1`, the
    registration keys through `kapi_registration_key_v1`. Until the lease
    grants them they answer from the legacy handler (restart Control after
    `node-secrets finalize`). Deletion retires the node in the kernel
    (`RetireNode`); a raw configuration is stored by the kernel
    (`PutSecretDocument`), typed secrets as sealed handles; registration
    keys are issued and revoked through KernelNodeOps, a new key shown once
    as a handle the gateway expands (`kernel.nodeops.nodeconfig.v1`,
    `credentials.v1`, `diagnose.v1` in the manifest).
  - Stay in the kernel: node creation and update (bridged: creation also
    writes the default protocol into protocol-runtime's table, an update
    also records a group change in the subscriber change log; no contract
    call does either), configuration validation (now `kernel-owned`: its
    answer's size is that of the configuration with its secrets), and
    UniProxy (an open owner decision).
  - KernelNodeOps: `PutSecretDocument` validates a raw configuration with
    the secrets it stores (`VALIDATION_FAILED`, storing nothing) and drops
    the kernel's node cache.
  - Fixed: the load balancer health check marked unreachable forward nodes
    online and overwrote the latency its check recorded (it saved the row
    it had loaded before the check). It now records the forward node
    check's result, as `CheckEndpoints` does. The raw configuration update
    of a finalized `v2_node` resolves the stored secrets first, so a
    WireGuard configuration that keeps its private key validates again.
- **The v4.2 forwarding upgrade: archive, node cleanup check and an
  explicit drop of the v4.1 flux tables** (F5c, forward-sdk.md section 10,
  gate H15). **IRREVERSIBLE: `anix-control forward legacy drop` deletes
  the v4.1 forwarding data (twelve tables); after it, rolling back to 4.1
  needs the database backup taken before it.** The old data is not
  migrated; forwarding is reconfigured as v4 routes.
  - **Archive.** The first v4.2 start writes the flux forwarding data to
    one JSON file (`anixops.forward.legacy-archive.v1`, mode 0600) under
    the data directory's `forward-legacy/`; `anix-control forward legacy
    archive [-o <file|dir>]` writes another. Node tokens and other secrets
    are left out, in columns, in stored JSON and in free text. An archive
    never overwrites a file. Super administrators download the newest one
    from `GET /api/v4/forward/legacy/archive` (audited).
  - **Node check.** `forward legacy check` records each forward node as
    clean, dirty or unreachable (new table `v4_forward_legacy_node`):
    enrolled Agents are verified (their installer removed the old runtime),
    NodeX hosts are cleaned through NodeX's delete calls, Ansible hosts by
    the new playbook `forward_legacy_cleanup.yml`. `forward legacy status`
    shows the nodes and what the drop still needs; `forward legacy abandon
    <node> --reason` accepts an unreachable node.
  - **Drop.** Command line only (no UI button), never automatic, with
    Control stopped: `forward legacy drop --confirm "DROP v4.1 FORWARDING
    TABLES" [--backup-taken <path>]` refuses unless the newest archive is
    readable, unchanged and current, every forward node is clean or
    abandoned, no installed package release still adopts an old table, no
    Control holds the singleton lease and a database backup of
    the last 24 hours exists. It drops `v2_forward`, `v2_forward_tunnel`,
    `v2_forward_user_tunnel`, `v2_speed_limit`, `v2_forward_rule`,
    `v2_forward_runtime_job`, `v2_forward_port_binding`,
    `v2_forward_traffic_cursor`, `v2_forward_agent_bridge_task`,
    `v2_forward_route`, `v2_forward_log` and `v2_forward_stats` in one
    transaction and records it (`v4_forward_legacy_drop`); `v2_forward_node`
    and `v2_forward_clean_agent` are kept. Afterwards Control no longer
    creates those tables or starts the flux workers. Steps:
    `docs/UPGRADE.md`, "Forwarding: Archive, Clean The Nodes, Drop The Old
    Tables".

- **Entry high availability in the forwarding UI** (L2, D14). A fourth
  section, 转发 → **DNS** (`/admin/forward/dns`), lists the DNS providers
  and adds, edits and deletes them in a sheet built from
  `GET /dns/kinds`; credentials are write-only (a stored one shows as
  `********` and is not sent back unless replaced), and writes are gated
  on the super-administrator signal with the `403 super_admin_required`
  shown inline. The route editor's 入口域名 gets a binding picker
  (provider, zone, DDNS or CNAME with the CNAME target to copy, A/AAAA,
  TTL, paused) that writes the binding after the route, a change as the
  whole binding on `PUT`. The route page gets an 入口高可用 card from
  `GET /routes/{id}/dns`, polled every 30 s: state, published against
  desired records, each entry's reason, the last error and the next
  attempt, and 解除绑定 with purge. zh-CN and English, unit, e2e and
  visual tests ([`docs/guide/forward-entry-ha.md`](docs/guide/forward-entry-ha.md)).
- **Protocol runtime: node protocols and the agent routes run natively
  (M3-1).** All 11 bridged protocol-runtime routes are `native-flagged`
  (187 native-flagged, 78 bridged, 31 kernel-owned of 296); the six agent
  channel routes stay kernel-owned. Byte parity on SQLite and PostgreSQL
  (`internal/tests/protocolruntimecompat`, through the real gateway, bridge
  and KernelNodeOps engine, with scripted Agent Control and WebSocket
  agents).
  - A node's protocols, their creation, update and deletion work on
    `v2_node_protocol`, which the manifest now adopts and the kernel grants
    only once the node credential split finalized it; until then they answer
    from the legacy handler (restart Control after `node-secrets finalize`).
    Typed secrets reach the kernel only, as sealed handles
    (`PutSecretDocument`); a deletion retires the protocol's peers, links and
    secrets (`RetireProtocol`).
  - Node sync, Agent Control status and operations, the agent list and
    monitor, task creation and command execution go through KernelNodeOps
    (`kernel.nodeops.nodeconfig.v1`, `agents.v1` and `diagnose.v1` in the
    manifest).
  - KernelNodeOps, additive: an executor records the result so far at
    acceptance, so an ACCEPTED wait answers the agent's acknowledgement;
    `NodeSyncResult.snapshot`, `AgentOperationResult.deadline_unix_ms`,
    `AgentDiagnosticResult.ack_json` and `task_json`,
    `AgentSession.admin_json`, `GetAgentSessionResponse.connection_json` and
    `observed_state_json`, `GetAgentMonitorResponse.monitor_json` (the kernel
    renders what the legacy routes show), and `PutSecretDocument.protocol_json`
    (the kernel validates a protocol's settings with the typed secrets).
  - Legacy routes: the agent list, monitor, Agent Control status and
    diagnostic task answers are now scrubbed like KernelNodeOps results (a
    value an agent reported under a secret key reads `********`), and the
    agent list is sorted by node kind and id. The protocol update of a
    finalized `v2_node_protocol` resolves the stored secrets first, so a
    WireGuard update that keeps its private key validates again.
  - `v2compat.KeepNodeSecrets` (the kernel's placeholder rule, which
    `service.KeepNodeSecretsJSON` now calls); `packagecompat.RunKernelRead`,
    `RunKernelWrite`, `StartKernel` and `ForEachKernelDatabase` for parity
    tests on the kernel's path.
- **Subscription: a group's protocols and the protocol pool run natively
  (M3-3).** `GET /api/v2/admin/subscription/groups/:id/protocols` and
  `GET /api/v2/admin/subscription/protocols/available` are `native-flagged`
  (176 native-flagged, 89 bridged, 31 kernel-owned of 296). They read the
  node credential split's public views `kapi_node_protocol_public_v1` and
  `kapi_node_public_v1`, which the subscription manifest now declares and
  the kernel grants only once `v2_node_protocol` and `v2_node` are
  finalized; until the package's lease grants both they answer from the
  legacy handler in every mode, SQLite included (restart the package host
  after `node-secrets finalize`). Answers are byte for byte the legacy
  ones, secrets masked (`internal/tests/subscriptioncompat`, SQLite and
  PostgreSQL). The preview and the subscription link settings stay
  bridged. New SDK pieces: `packagestoresdk.Store.Leased` (whether the lease
  adopts a table or grants a view) and `v2compat.RedactNodeSecrets` /
  `IsNodeSecretKey` (the kernel's node secret rule, which
  `internal/nodesecrets` now calls). Not in `package-route-defaults.json`:
  the routes stay legacy by default until rehearsed.
- **Cross-repository end-to-end and chaos suite with the real Agent**
  (A2-7, `docs/architecture/node-ops-service.md` section 9;
  `internal/tests/agente2e`, opt-in with `ANIXOPS_AGENT_E2E=1`). The real
  Control binary and the real Agent, built from the pinned anix-agent
  commit, run against each other under `agent_control.mtls: required`, on
  PostgreSQL or SQLite. The Agent is the credential-only node Control's
  installer writes; it enrolls with a one-time `anixagt_` credential.
  - **Scenarios:** the configuration snapshot applied; a users delta; user
    traffic through the node's VLESS inbound counted once (`v2_user`, the
    report ledger); NodeStatus heartbeat and runtime health; the
    machine-telemetry package installed over AgentArtifacts (mTLS, signed
    with a test key by `build_package.py`); the systemd services
    PackageReport and the services panel route; maintenance events (a
    tampered plugin signature); the alive list; `agent.diagnostic` on the
    stream; forward.v1 state push and report with the pinned gost (the
    real nftables driver in the namespace lane), the route diagnosis from
    the node, and the link certificate.
  - **Chaos:** Control killed mid-stream (the spool replays, counted
    once); a partition with an Agent crash (it runs from its stored state,
    the spool survives); a graceful Agent restart (no re-enrollment, no
    report sent twice); a revoked certificate (`agent_cert_revoked`, then
    re-enrollment with a new credential); the #179 forward generation
    reset; clock-skew bounds checked on Control's side.
  - The suite found two Agent reload problems, since fixed in Agent 4.2.0-rc.1
    (anix-agent #16): a failed reload now restores the previous node, and a
    forwarding-only change no longer reloads the proxy inbound.
  - **CI:** the new job "Cross-Repo E2E" runs it in the full lane and
    nightly. The main lane runs on PostgreSQL; the forward lane runs as root
    in a throwaway network namespace. It uploads its logs on failure and is
    not a required check yet.
- **Fresh Control installs are ready for enrolled Agents** (owner decision
  2026-10-04). Every shipped install path generates the built-in CA's
  key-encryption key (`module_runtime.ca_kek`, 32 random bytes) on a fresh
  install, prints only its fingerprint and never replaces an existing one,
  and enables gRPC with TLS when it has a publicly trusted certificate.
  Agents verify Control's certificate against the node's system roots and
  accept no private CA, so no self-signed certificate is generated: the
  installers check a certificate the way an Agent does and refuse one that
  fails, and without one they print the steps.
  - `scripts/install.sh` (systemd): `config/secrets/module_ca_kek` (0600,
    passed as `ANIX_CONTROL_MODULE_RUNTIME_CA_KEK_FILE`; kept out of
    `config.yaml`); `--grpc-name`, `--grpc-tls-cert`, `--grpc-tls-key`
    (Let's Encrypt found by name), copied to `config/tls/`; new
    `enable-agents` command for existing installs, without a download.
    `config/deploy/grpc_tls/setup_certbot.sh`'s renewal hook copies the
    renewed certificate into `config/tls/` before restarting Control.
  - Compose: `config/deploy/compose/init-secrets.sh` creates
    `secrets/jwt_secret` and `secrets/module_ca_kek` and, with a
    certificate, `tls/` and the gRPC settings in `control.env`;
    `docker-compose.prod.yml` now passes `secrets/module_ca_kek` (it must
    exist before `up`) and mounts `tls/`.
  - Helm chart 0.3.0: `caKek` (a generated `<fullname>-ca-kek` Secret kept
    with `lookup`, `immutable` and `helm.sh/resource-policy: keep`, or
    `caKek.existingSecret`); `grpc.enabled` turns the listener on and
    `grpc.tls.secretName` mounts a TLS Secret (cert-manager example in the
    chart README); `helm install` notes say what Agents still lack.
  - Existing installs: `docs/UPGRADE.md`, "Fresh Installs Are Ready; Adding
    The CA Key And gRPC TLS". Install guides: `docs/guide/release-installation.md`
    ("Agent access"), `docs/DEPLOYMENT.md` 2.0.2. Fake-root tests:
    `scripts/tests/test_control_install_agent_access.sh`,
    `scripts/tests/test_compose_init_secrets.sh`.
- **Forward entry high availability through DNS** (L2, forward-sdk.md
  section 7.4; owner decision H21). Control keeps a route's
  `entry_hostname` on its healthy entry nodes' public addresses through a
  DNS provider.
  - Providers: Cloudflare (API token), Alibaba Cloud DNS (AccessKey,
    signature V3), DNSPod (Tencent Cloud API 3.0, TC3-HMAC-SHA256), Huawei
    Cloud DNS (AK/SK) and a generic HMAC-signed webhook
    (`internal/forwardddns`). Standard library only, with the request
    signing written by hand and pinned to the vendors' published examples.
    New values are added before old ones are deleted.
  - Modes: DDNS (Control writes `entry_hostname`'s A/AAAA records) and
    CNAME (Control writes a name it manages, and the operator points
    `entry_hostname` at it).
  - Health: a fresh forward report, an online Agent, no hop error and a
    live upstream on the entry hop. A node leaves rotation after 3 bad
    evaluations and rejoins after 3 good ones (every 10 s). An empty set is
    never published: the last records are kept and the binding is
    `degraded`. Provider calls are rate limited per provider, backed off
    after failures, repeated hourly against drift, audited as
    `system/forward-dns` and counted
    (`anixops_forward_dns_bindings{state}`,
    `anixops_forward_dns_updates_total`).
  - Credentials are sealed with AES-256-GCM under `module_runtime.ca_kek`
    in the new protected table `v4_kernel_forward_dns_provider`, and are
    never answered. Bindings and node streaks are in
    `v4_kernel_forward_dns_binding` and `v4_kernel_forward_dns_node`.
  - API: `/api/v4/forward/dns/kinds`, `/dns/providers` (writes need a super
    administrator), `/dns/bindings` and `GET /routes/{id}/dns`. Command line:
    `anix-control forward dns providers|bindings|status`.
  - Contract additions only: ten `ForwardControl` RPCs for providers,
    bindings and the route DNS status, with their messages and the enums
    `DnsProviderKind`, `DnsBindingMode` and `DnsRecordType`.
  - Setup and least-privilege credentials per provider:
    `docs/guide/forward-entry-ha.md`.

- **v4.2 forwarding admin UI** (F5b, H16 approved 2026-10-04 with D1–D15).
  New pages in the core app, lazy-loaded and shown only when the forward
  package serves the v4 API: 概览 (`/admin/forward/overview`), 路由
  (`/admin/forward/routes`, with the full-page editor and the route
  detail) and 节点 (`/admin/forward/inventory`). The flux-clone pages stay
  as 转发（旧版） and 转发节点（旧版） until F5d.
  - Route list with client-side status, engine, node and label filters,
    24-hour entry traffic from one `GET /stats`, bulk pause, resume and
    delete (per-route calls, four at a time, each with its own
    `Idempotency-Key`, retry and undo), and JSON import and export.
  - Route editor: hop chain builder (keyboard reordering, link and engine
    options explained, link fix actions), targets, policy, limits, labels,
    violations mapped to their fields, and a plan preview 1 s after typing
    stops (in-flight previews cancelled). One `Idempotency-Key` per save
    attempt is reused on retry; `409 revision_conflict` keeps the form and
    offers a diff and reapply.
  - Route detail: per-hop health, breakers and ports, a node dot scoped to
    the route, hourly traffic, node states, configuration, and 诊断, which
    shows `POST /routes/{id}/diagnose` by stage.
  - Node inventory and node page: health, hosted hops, engines, forwarding
    settings (`PUT /nodes/{ref}/settings`), the Agent install sheet,
    disable and delete. Proxy nodes show 「代理节点」, and the proxy node page
    offers 加入转发清单….
  - The anixops engine is offered only with the experimental flag, which
    Control does not serve yet (F6), so it stays hidden except on routes
    that use it.
  - Operator guide: `docs/guide/forwarding.md`. The dev-only mockups are
    removed; their data is the e2e fixture.
- **Forward v4 API: `can_delete` and quiet previews** (F5b D7, D13).
  `GET /api/v4/forward/routes`, `/nodes` and `/ansible-machines` answer
  `can_delete` (the super administrator rule, passed by the kernel as the
  principal's `super_admin`). `POST /routes/preview` is no longer written
  to the audit log. The extension catalog (`GET /api/v3/extensions`) lists a
  package's `control_routes` to actors who may call them.

- **Forward route diagnosis** (F3c, forward-sdk.md section 7.6).
  `ForwardControl.DiagnoseRoute` now answers instead of `UNIMPLEMENTED`;
  `POST /api/v4/forward/routes/{id}/diagnose` (administrators, audited as
  `forward/diagnose`) and `anix-control forward routes diagnose <id>` serve
  it.
  - Stages: Control's records (each node's desired against reported
    generation, applied, hop errors; upstream health and circuit breakers
    from the latest reports), then node probes through the
    `agent.diagnostic` operation on the Agent Control stream for nodes whose
    Agent advertises `agent.diagnostic` and `diag.v1` (`forward.listen`,
    `forward.port_conflict` including foreign nat-table rules,
    `forward.connect` to the next hop, delivery from the last hop to the
    targets, and `forward.udp_probe` for UDP routes, where no reply is
    inconclusive), then dials from Control to the entries and public
    targets for the nodes that cannot probe. Each step carries its stage,
    vantage, target, verdict (`OK`, `FAILED`, `INCONCLUSIVE`, `SKIPPED`) and
    a stable code.
  - Public targets only: Control never dials a private target, and a last
    hop is asked to dial a private target only on an administrator's
    `TARGET_POLICY_ALLOW_PRIVATE` route.
  - 15 s by default (`timeout_ms`, at most 25 s). A diagnosis of the same
    route from the last 10 seconds is answered again (`cached`), and at most
    4 run at once per Control process (`429 rate_limited`).
  - Contract additions only: `ProbeKind` `CONFIG`, `HEALTH`,
    `PORT_CONFLICT`; `ProbeStatus` and `DiagnoseVantage`;
    `ProbeResult.status` and `code`; `DiagnoseStep.vantage`, `target` and
    `protocol`; `DiagnoseRouteResponse.route_id`, times, `cached` and
    `nodes` (`DiagnoseNode`).
  - The forward checks are refused by the administrator diagnostic routes
    and the KernelNodeOps `agent.diagnostic` kind. The Agent side, which
    must run them, is described in `sdk/api/agent/v1/PROTOCOL.md`,
    "Forward diagnostic checks"; until an Agent advertises `diag.v1` its
    node steps are `SKIPPED` (`node_vantage_unavailable`).

- **Staged Agent upgrades from Control** (onboarding O4, owner decision H19;
  `docs/architecture/forward-sdk.md` section 9, `PROTOCOL.md` "Agent
  upgrades").
  - A campaign pushes a signed Agent release (from
    `agent_install.artifact_dir`, both signatures and `SHA256SUMS` verified
    with `plugins.official_public_key`) to every enabled node whose Agent was
    seen on the Agent Control stream, in batches of 5%, 25% and 100% of the
    nodes (canaries first, by node name hash), each lasting at least
    30 minutes. A batch in which more than 5% of the offered nodes fail —
    refused, failed to apply, or no reconnect with the new version in
    `Hello` within 10 minutes — is rolled back automatically: the campaign
    stops and the batch's upgraded nodes are told to reinstate their
    previous release. Nodes whose Agent cannot be upgraded, or that stay
    offline for their batch, are skipped and do not count.
  - New capability `upgrade.v1` (offered by the intersection rule to proxy
    and forward nodes) and the `agent.upgrade` operation with the payload
    `anixops.agent-upgrade/v1` (`sdk/agentcontrol.UpgradeRequest`), sent
    only on sessions that negotiated it and never by packages. No protobuf
    change.
  - `POST /api/v4/kernel/agents/upgrades` (super administrators, audited),
    `GET` and `GET /:id`, `POST /:id/pause`, `/:id/resume`, `/:id/abort`
    (`rollback`); `anix-control agent upgrade start|status|pause|resume|abort`;
    the campaign's batches on the Agent transports page.
  - New protected tables `v4_kernel_agent_upgrade_campaign` and
    `v4_kernel_agent_upgrade_node`.
  - `install.sh` writes the privileged updater
    (`anixops-agent-updater.path` and the root oneshot
    `anixops-agent-updater.service`, which runs the installed
    `anix-agent upgrade apply`) and removes it on uninstall. The Agent side
    (`upgrade.v1`, `upgrade apply`) follows in anix-agent.

- **Agent installer preflight, offline bundles and uninstall** (onboarding
  O2 and O3, `docs/guide/agent-onboarding.md`).
  - Preflight: before changing anything, `install.sh` checks systemd (240+),
    the kernel (5.10+) and nftables (0.9.7+) on forward nodes, `tc`,
    conntrack, polkit (0.106+), firewalld, ufw and a Docker `FORWARD DROP`
    policy, IPv6 SLAAC interfaces, an optional `--port-range`, free disk
    space, Control's https address and gRPC target with verified TLS, and the
    clock against Control's `Date` header (warns past 30 s, fails past
    5 minutes). Each failure prints a fix; `--skip-preflight` installs
    anyway. `--accept-ra` writes `accept_ra = 2` for SLAAC interfaces to
    the sysctl drop-in.
  - `--offline <bundle>` installs from a signed tar.gz without downloads.
    `anix-control agent offline-bundle -arch amd64|arm64 -o <file>` writes it
    from `agent_install.artifact_dir` (the Agent zip and `.sig`,
    `SHA256SUMS` and `SHA256SUMS.sig`, `agent.env`, `install.sh`); the script
    requires every signature.
  - `install.sh uninstall [--purge]` removes the Agent and gost units, the
    polkit rule and the binaries and keeps the identity; `--purge` also
    removes the state, configuration, sysctl drop-in, users, and the
    `inet anixops_fwd` table and `af00:` tc qdiscs only when they carry the
    drivers' marks.


- **AnixOps relay transport design (H22, approved 2026-10-04).**
  `docs/architecture/anixops-protocol.md` specifies the secure transport
  between forward nodes (TLS 1.3 mutual authentication with the H28 link
  certificates and identity pinning, framing and multiplexing, TLS, QUIC
  and trusted-link plaintext carriers, the `anixops` driver and its own
  unit, the v4.2 experimental flag `forward.anixops_experimental`), with
  questions P1–P10, all decided by the owner on 2026-10-04 (separate
  `anixops-relay.service`; plaintext only on administrator routes between
  `link=iepl|iplc` nodes; nftables RAW handover in v4.3). H23 is recorded
  as decided (the protocol in both editions). Section 8 stays reserved for
  the owner. Documentation only.
- **Forward v4 API and command line (F5a, owner decision H23).** The forward
  package serves `/api/v4/forward/*` on the kernel's `ForwardControl`
  (`kernel.forward.v1`), as its manifest control route
  `/api/v4/plugins/forward/*` (`packages/forward/v4api`). Reference:
  `docs/forwarding/v4-api.md`.
  - **Routes.** List, get, create, preview, update at a revision, delete,
    pause, resume, statistics and health. A refusal carries violations with
    the stable codes of `sdk/forward/validate`, and `Idempotency-Key` makes
    a retried write apply once.
  - **Nodes.** The node inventory with forwarding settings (port range,
    reserved ports, addresses, labels) and the node view (desired state,
    latest report, hop errors, health).
  - **The 19 v2 node management routes, rewritten.** Forward node and
    Ansible machine CRUD and toggle, and the observability targets,
    topology and trend.
  - **Statistics.** Traffic totals and hourly series from the ledger.
  - **Not served.** No answer carries a node credential. The v2 routes stay
    until F5d.
  - **Contract.** `ForwardControl` gains, additions only, `ListNodes`,
    `GetNode`, `SetNodeSettings`, `CreateForwardNode`, `UpdateForwardNode`,
    `DeleteForwardNode`, `GetTraffic` and `enforced` on route answers; the
    validate code `node_in_use` is new. The module listener forwards the
    new methods.
  - **Kernel checks.** Every `DELETE` needs a super administrator. Writes
    are audited as module `forward`.
  - **Editions.** `config/editions.json` `commercial_api_prefixes` reserves
    `/api/v4/forward/self/`, `/plans/` and `/multipliers/` for the
    commercial edition (v4.3). The community edition answers them as
    unknown routes.
  - **Command line.** `anix-control forward routes list|get|create -f|delete
    --yes|pause|resume`, `forward nodes list|set` and `forward stats` run
    beside `forward reset-node` and audit as `system/cli`.
- **Forward link certificates, Control side (owner decision H28).** A
  dedicated forward link CA issues each node whose Agent negotiated
  `forward.v1` the certificate its forward engines (gost) present to each
  other on encrypted links, so gost never holds the Agent's Control key.
  Additions only to `anix.agent.v1` (`agent_enrollment.proto`);
  `contracts/proto/descriptors.golden` only gains lines.
  - **CA.** A self-signed ECDSA P-256 root, separate from the module,
    kernel and Agent CA and name-constrained to `spiffe://anixops` URIs,
    created at startup wherever the built-in CA runs, its key sealed with
    `module_runtime.ca_kek` under additional data of its own. New table
    `v4_kernel_forward_link_ca`. Rotation mirrors the module CA's with the
    link lifetime as overlap: `anix-control agent link-ca rotate` adds the
    next CA to the link trust bundle at once, it signs 7 days later, and the
    retired CA stays trusted 7 more days (`agent link-ca list|bundle`).
  - **Issuance.** `AgentEnrollment.IssueLinkCertificate`
    (`IssueLinkCertificateRequest`: `csr_der = 1`;
    `IssueLinkCertificateResponse`: `certificate = 1`) and
    `GetLinkTrustBundle` (`GetLinkTrustBundleResponse.trust_bundle_der = 1`);
    `LinkCertificate`: `certificate_der = 1`, `trust_bundle_der = 2`,
    `spiffe_id = 3`, `node = 4`, `dns_name = 5`, `serial = 6`,
    `not_after_unix = 7`, `renew_after_unix = 8`. The certificate's CN and
    only DNS name are the node's identity name (`forward-7`, the planner's
    default `server_name`), its only URI the node's SPIFFE ID (the state's
    `peer_identity`), with serverAuth and clientAuth, for 7 days, renewed at
    two thirds by asking again with a new key. Only an Agent client
    certificate authenticates the call, only for an enabled node whose
    Agent negotiated `forward.v1`; the CSR may name only the node's DNS name
    and SPIFFE ID and must not reuse the Agent's key. New codes
    `link_cert_not_negotiated`, `link_cert_request_invalid`,
    `link_cert_unavailable` (`sdk/agentcontrol`).
  - **Records and revocation.** Every link certificate is recorded in the
    new table `v4_kernel_forward_link_certificate` (serial, node, the Agent
    certificate that asked, issuer, `not_after`, `revoked_at`) and revoked
    with the node's Agent credentials (disable, credential replacement,
    deletion, `RetireNode`); expired records are pruned with the Agent's.
  - **Agent contract.** `PROTOCOL.md` "Forward link certificates" specifies
    the Agent's side (F3b): a separate key, the files under
    `/var/lib/anixops-gost/tls` (group `anixops-gost`, 0640), keeping the
    bundle current and reloading gost. `docs/UPGRADE.md`, "Forward Link
    Certificates"; `docs/architecture/forward-sdk.md` sections 6.2, 14 and 16.
- **One-command node onboarding (O1, H18;
  `docs/guide/agent-onboarding.md`, `docs/architecture/forward-sdk.md`
  section 9).**
  - `POST /api/v4/kernel/agents/install-tokens` (super administrators):
    a single-use AgentPKI enrollment token (`anixagt_`, stored as SHA-256,
    audited) bound to a proxy or forward node, 1 hour by default and at most
    7 days, with the install command for each mirror (`control`, `cn`,
    `github`). Node-group tokens are not supported yet.
  - The node's 部署 section and the forward node page have
    **复制安装命令**: a sheet that issues the token and shows each command
    with a copy button.
  - `GET /install.sh` serves the Agent installer (public, rate limited),
    byte for byte the new release asset `agent-install.sh`, which the release
    job signs with the official package root (`agent-install.sh.sig`); the
    image serves the signature at `/install.sh.sig` when it verifies.
    `GET /install/agent.env` gives the script the Agent release, the gRPC
    target, the mirrors and, with `agent_install.artifact_dir`, the digests
    of the release Control serves at `/install/agent/<tag>/<asset>`.
  - The installer (`curl -fsSL https://<control>/install.sh | sudo bash -s --
    --control ... --node ... --token ...`) checks the platform (amd64/arm64,
    systemd), verifies the release's SHA-256 from Control or GitHub (and its
    signature when published), runs the Agent as the unprivileged
    `anixops-agent` with ambient `CAP_NET_ADMIN`/`CAP_NET_BIND_SERVICE` and a
    systemd sandbox, installs `anixops-gost.service` and its polkit rule,
    writes the token to a 0600 credential file the Agent removes, removes the
    legacy forward runtime (`inet v2b_forward`, `ip v2b_forward`,
    `ip anixops_forward`, the clean agent's `v2forward-agent`) and reports it,
    and waits until the Agent has enrolled. Re-running it upgrades in place
    and keeps the identity; `--reset` enrolls again. `--offline`, `--group`
    and `uninstall` are refused with a reason (later work).
  - New `agent_install` settings (`public_url`, `grpc_target`,
    `agent_version`, `artifact_dir`, `cn_mirror_url`, `signature_file`);
    `app.subscribe_path` may no longer be `install`, `install.sh` or start
    with `install/`.
  - CI runs shellcheck and fake-root tests of the installer
    (`scripts/tests/test_agent_install.sh`).
  - End to end it needs the next anix-agent release, which accepts the
    credential-only configuration the script writes (no node API key, no
    proxy cores, `forward-<id>` nodes); today's Agent starts and refuses it.

- **The last Agent contract gaps before `required` (owner approval of
  2026-10-04: additions only to `anix.agent.v1`).** Older Agents are
  unaffected; `contracts/proto/descriptors.golden` only gains lines.
  - **Alive list on the stream** (`alive.v1`, new capability).
    `ControlToAgent.alive_list = 17` (`AliveList`: `revision = 1`,
    `last_page = 2`, `entries = 3` of `UserAlive` {`user_id = 1`,
    `alive_count = 2`}, `computed_at_unix_ms = 4`) carries what UniProxy
    `alivelist` answers, each user's online device count across all nodes,
    after `HelloAck` and whenever it changes (checked once a minute; pages
    of at most 10 000 users). Proxy nodes only, offered only to an Agent that
    lists it.
  - **Plugin downloads by client certificate** (`artifacts.v1`, new
    capability). The new service `AgentArtifacts` (`artifacts.proto`:
    `GetPluginManifest`, `DownloadPluginArtifact` streaming 1 MiB
    `PluginArtifactChunk`s; `PluginReleaseAddress`, `PluginRelease`) serves
    an enrolled Agent the releases assigned to its node with the HTTP
    download's authorization, content addresses and verified bytes, so the
    Agent verifies them unchanged. Offered only on a certificate-
    authenticated proxy session; at most 2 downloads per node at once.
    The node API key download stays for Agents not yet enrolled.
  - **Codes in acknowledgements.** `ReportAck.error_code = 4` and
    `retry_after_ms = 5`, `MaintenanceEventResult.error_code = 4` and
    `retry_after_ms = 5`, `ConfigStatus.error_code = 5` (set by the Agent;
    kept as `v4_kernel_node_config_status.reported_error_code`). Every
    refusal carries its code (`report_*`, `maintenance_*`; the Agent's
    `config_*`), a maintenance event Control cannot store now carries
    `maintenance_unavailable` with a 30 s hint, and a report batch it cannot
    record now is answered with `report_unavailable` and a 15 s hint, only
    to an Agent that lists `reports.v1` with `transient_ack: "v1"` (others
    still get no answer, since they drop a batch on any `ReportAck`). A
    payload sent without its capability ends the stream with
    `agent_capability_not_negotiated` in the trailer. `sdk/agentcontrol`
    names every code.
  - **Legacy diagnostic routes reach stream Agents.** `POST
    /admin/agent/tasks` and `/admin/agent/execute` send the task as the
    `agent.diagnostic` operation on the stream when the node has no agent
    WebSocket and its Agent advertises the operation.

- **The `agent_control.mtls: required` prerequisites on Control (A2-6b).**
  An Agent that negotiates the data plane now needs no legacy HTTP or
  WebSocket path, so v4.2 can make `required` the default once the Agent
  release uses the stream (anix-agent AG-3 to AG-5). Additions only to
  `anix.agent.v1`; older Agents are unaffected.
  - **Maintenance events on the stream** (`maintenance.v1`, new
    capability). `AgentToControl.maintenance_events = 19`
    (`MaintenanceEvents`: `version`, `events_json`) carries the Agent's
    durable maintenance outbox (`anixops.maintenance/v1`, at most 50 events
    of 16 KiB), which until now went only to the agent WebSocket, where
    Control never answered it. Control stores each event once per node and
    event id as a node log entry of source `maintenance` and answers every
    batch with `ControlToAgent.maintenance_ack = 16` (`MaintenanceAck` of
    `MaintenanceEventResult`: `event_id`, `persisted`, `error`), one result
    per event in order: persisted, refused for good, or (database failure)
    neither, to be resent. Offered to proxy nodes. Metric
    `anixops_agent_maintenance_events_total{result}`. `sdk/agentcontrol`
    has the schema, its bounds and `ParseMaintenanceEvent`.
  - **Heartbeat and runtime health.** `NodeStatus` (`reports.v1`) is the
    stream equivalent of `POST /api/v2/node/heartbeat` and
    `/api/v2/node/runtime-health`, with their side effects together, and
    now also records the session's transport (`mtls-stream`) in the
    transport inventory as the legacy requests did. `PROTOCOL.md` maps every
    path `required` refuses to its stream equivalent.
  - **Certificate refusal codes.** Every refusal of an agent certificate
    carries `x-anix-error-code`, as `agent_mtls_required` did:
    `agent_cert_revoked`, `agent_cert_expired`, `agent_cert_invalid`,
    `agent_cert_wrong_cluster`, `agent_cert_wrong_node`, and
    `agent_enrollment_rejected` for `Enroll`; on the stream (at connection
    and at the heartbeat that ends a revoked or expired session),
    `Renew`, `GetTrustBundle` and the v2board services. Constants in
    `sdk/agentcontrol` (`ErrorCode*`).
  - **The capability offer is an intersection.**
    `HelloAck.server_capabilities` lists a data-plane capability only when
    the Agent's `Hello` lists it; Control used to list `users.v1` to every
    proxy node. No Agent behaves differently: a capability was in use only
    when both sides listed it.
  - **Session identity.** `AgentControlSnapshot`
    (`GET /admin/nodes/:id/agent-control`) and a new `session` per node in
    `GET /api/v4/kernel/agents/transports` show a live stream session's
    authentication (`mtls` or `api-key`), its certificate's serial, expiry
    and SAN, and its negotiated capabilities, and the Agent's own health
    metrics from its latest heartbeat (`agent_metrics`:
    `agent_control_*`, `agent_identity_*`, `agent_dataplane_*`), which
    Control used to drop.
  - `TestAgentStreamUnderRequiredNeedsNoLegacyPath` walks an Agent enrolled
    under `required` through configuration, users, heartbeats, status and
    runtime health, traffic, logs, maintenance events and a diagnostic task
    on the stream alone.

- **Package reports on the Agent Control stream** (systemd services panel
  1/7). The Agent contract gains `PackageReport` (`plugin_id`, `kind`,
  `version`, `payload_json`, `observed_at_unix_ms`) as
  `AgentToControl.package_report = 18`, sent with the new capability
  `package-reports.v1`, which Control offers to proxy nodes. Additions only:
  v4.0.0 Agents and hosts are unaffected. The latest report per node,
  plugin and kind wins; there is no acknowledgement or spool.
  - Control accepts a report only when the node's assigned release of the
    plugin is a signed official Agent release declaring the kind's
    capability (`systemd.services`: `telemetry.systemd.read`, which
    `machine-telemetry` will declare from 4.1), and stores the payload as the
    kind's sanitizer re-encodes it in the new table
    `v4_kernel_package_report_state` (latest only, no history; stale after
    25 minutes). Packages read their own rows through the kernel API view
    `kapi_package_report_v1` (on PostgreSQL a security-barrier view scoped
    to the reading package's role).
  - `sdk/telemetry/systemdreport` is the `systemd.services` schema and
    sanitizer the Agent and Control share. Per `.service` unit only the
    name, ActiveState, SubState, the 10-minute average and peak CPU and the
    current and peak memory; `Description` and `ExecStart` are refused,
    `user@*` and `run-*` units dropped, at most 512 units with names of at
    most 256 bytes (owner decision H24).
  - Metrics: `anixops_agent_package_reports_total{result}` and
    `anixops_agent_package_reports_refused_total{reason}`.
  - Design and privacy notes: `docs/architecture/package-reports.md`.
- **Read-only systemd services panel** (systemd services panel 5–6/7).
  - `machine-telemetry` declares `telemetry.systemd.read`, the permission
    `machine-telemetry.services.view` and the control route
    `GET /api/v3/plugins/machine-telemetry/nodes/:id/services` (admin only).
    The package answers it itself from `kapi_package_report_v1`: the node's
    units (name, ActiveState, SubState, 10-minute average and peak CPU,
    current and peak memory), a summary `{total, failed, active, inactive}`,
    `observed_at`, `window_seconds`, `supported` / `unsupported_reason`,
    `stale` (older than 25 minutes) and the node's `enabled` setting.
  - Collection is off on every node until enabled: the package configuration
    gains `systemd_services.nodes.<node_id>` with `enabled` and optional
    `include` / `exclude` globs (`path.Match` syntax). Control pushes the
    document to the package's nodes with `plugin.configure`; the Agent
    collector (anix-agent, panel 3–4/7) reads its own node's entry
    (`sdk/telemetry/systemdreport.ParseConfig`). Control validates the globs
    when the configuration of a release declaring `telemetry.systemd.read`
    is saved.
  - New kernel API view `kapi_plugin_configuration_v1`: each installation's
    configuration document with its package, target and desired version
    (on PostgreSQL scoped to the reading package's role), so a package can
    read its own settings.
  - Node page: a 服务 / Services section, shown when the node's
    machine-telemetry release declares the capability, with filters by name
    and state, sortable columns, the totals line
    “总计 N | 失败 N | 每 10 分钟更新一次”, a stale banner, the unsupported
    reason, and a per-node switch with the include / exclude patterns. No
    start, stop or restart. The Machine Telemetry WebUI links each node to it.

- Forward SDK F1c (`docs/architecture/forward-sdk.md` section 5):
  `sdk/forward/planner`, the pure, deterministic planner. `Plan` validates
  every route with `sdk/forward/validate` and renders them into one
  `NodeForwardState` per node; `PlanRoute` is the single-route plan of
  `ForwardControl.PlanRoute`; `Stamp` sets `state_hash` (SHA-256 of the
  deterministic encoding of the node's sorted hops) and bumps a node's
  `generation` only when that hash changes.
  - Ports: the entry's nodes share one port; previous allocations stick
    across re-plans while legal; explicit ports already held are refused;
    the rest get the lowest free port of the node's range outside reserved
    and taken ports (grace period). Connection marks 1..4095 per node,
    sticky too.
  - Wiring: next-hop nodes in `node_refs` order (their failover priority)
    at `dial_address` or the first address, with the link's server name
    and the pinned Agent identity on encrypted links; targets on the last
    hop; ingress sources and peers from the previous hop; limits on the
    entry only; `DIRECT_MODE_PREFERRED`; paused routes kept with `paused`
    set.
  - Contract (draft golden policy, `anixops.forward.v1` only):
    `PortAllocation.mark = 5`, so stored allocations carry the sticky mark
    (`planner.AllocationsFromProto` reads them back); the `NodeHop.mark`
    comment says it is per route, hop and node, unique on the node,
    1..4095 within the driver's mask; `Route.paused` and `NodeHop.paused`
    say a paused route stays rendered (ports, marks, counters, quota kept)
    with its traffic dropped.
  - New violation codes, listed with validate's: `port_in_use`,
    `port_exhausted`, `no_port_range`, `mark_exhausted`, `no_address`. Any
    violation refuses the whole plan.
  - The two F1a plan fixtures in `contracts/forward/v1` are now produced by
    the planner byte for byte (canonical, re-indented protojson; zero
    values such as `"priority": 0` are omitted, and the single-hop fixture
    gains a warning that its node's IPv6 clients have no upstream), with
    `-update` to regenerate. New goldens: UDP over WSS to IPv6 targets,
    two entry nodes behind an entry hostname with failover, a sticky
    re-plan after adding a target, port exhaustion, and a multi-route plan
    with generations. Property tests cover idempotent re-plans, collision
    free and in-range allocations, freed ports and generation bumps.
- Forward SDK F1b (`docs/architecture/forward-sdk.md`): `sdk/forward/model`,
  Go domain types for the draft `anixops.forward.v1` contract (routes, hops,
  targets, policy, limits, counters, node inventory) with lossless
  conversion to and from the protobuf messages and the defaults in one place
  (health checks every 5 s with a 2 s timeout, circuit breaker after 3
  failures for 30 s: proposed, owner decision H21 still open); and
  `sdk/forward/validate`, the route rules Control, the planner and the Agent
  share, answering violations with a field path, a stable code and a
  message. The draft contract's `Violation` gains `code` (field 3) so the
  code reaches UIs and API clients. The draft fixtures in `contracts/forward/v1` now run through it:
  the two plans validate and the five negative routes fail at the documented
  fields (the last negative case's entry port moved into its node's range so
  it breaks only the rule it documents). Nothing serves forwarding with them
  yet.

- Forward SDK F2a (`docs/architecture/forward-sdk.md` sections 6.0 and 13):
  `sdk/forward/driver`, the interface every forwarding engine driver
  implements (`Engine`, `Capabilities`, `Render`, `Apply`, `Observe`,
  `SetUpstreams` for failover without a full apply, `Remove`), its shared
  types (`Artifact` with a SHA-256 digest that excludes the generation,
  `ApplyResult`, `Observation`, `HopError`/`RenderError`), typed errors
  (`ErrUnsupported`, `ErrConflict`, `ErrNotOwned`, `ErrStaleGeneration`,
  ...) and a `Registry` keyed by engine that splits a node state by engine;
  `sdk/forward/driver/fake`, an in-memory driver with a simulated host,
  traffic, health and fault injection; and
  `sdk/forward/driver/conformance`, the suite (`conformance.Run(t,
  factory)`) the nftables and gost drivers will have to pass: data-driven
  state cases gated on capabilities and 33 scenarios covering determinism,
  idempotency, generations, restart and repair, ownership of foreign
  objects, counter epochs, failover, removal, contexts and concurrency. The
  fake passes it; mutant drivers prove the suite catches each violation.
  Nothing uses the drivers yet.

- Forward SDK F2b (`docs/architecture/forward-sdk.md` section 6.1):
  `sdk/forward/driver/nftables`, the nftables driver's `Render`. It turns a
  node's nftables hops into one deterministic `nft -f` transaction that
  touches only `table inet anixops_fwd` (owned through its comment):
  objects declared, rules and balancing elements flushed and re-added, so
  counters, quotas and connection counts keep their values. Covered: DNAT
  for TCP, UDP or both over IPv4, IPv6 and dual stack with masquerade;
  round robin, random, IP hash, least connections (weighted random until
  re-weighting) and failover through fixed-size slot maps that failover can
  rewrite without touching rules; named counters per hop and direction,
  named quotas, `ct count` limits, the hop's connection mark inside a
  configurable mask (default `0x0fff0000`), packet marks for tc, MSS
  clamping, admission of relay and exit sources, and paused hops (kept,
  traffic dropped). Hops it cannot run are rejected one by one with the
  others still rendered; names are derived only from checked route ids and
  every address is a checked literal. Goldens with their input states are
  in `contracts/forward/v1/nft` (`-update` rewrites them), including every
  nftables node state of the planner goldens and a planned paused route, checked with
  `nft -c` where nft is available (CI installs it), and `FuzzRender` keeps
  any input inside the script grammar. `Capabilities` is static until host
  probing, and `Apply`, `Observe`, `SetUpstreams` and `Remove` answer
  `ErrUnsupported` until F2c. The conformance suite's generated hops now
  use the planner's mark semantics (an index the driver shifts into its
  mask). Nothing uses the driver yet.

- Forward SDK F2c (`docs/architecture/forward-sdk.md` section 6.1): the
  nftables driver runs on a host. `nftables.Probe` checks nft, the
  `CAP_NET_ADMIN` the Agent needs and every kernel feature (with `nft -c`
  inside the driver's own table name, never committed), fills the
  configuration (`Capabilities` reports it, unavailable with a reason) and
  warns about another table's forward chain that drops by default
  (Docker). `Apply` refuses a foreign `inet anixops_fwd` table before
  anything runs (`ErrNotOwned`), checks generations, compares the host with
  the artifact (recorded digest, a fingerprint seal of the table, the tc
  objects), so applying what runs changes nothing and a damaged table is
  repaired, refuses foreign DNAT rules on its listen ports (`ErrConflict`)
  and runs one `nft -f` transaction that also deletes the objects of
  removed hops (their last counters go to a hook) and records the state in
  a set of the driver's own table, so a restarted Agent observes it.
  `Observe` reads counters per direction with a counter epoch that ends
  only when a counter is re-created, `SetUpstreams` rewrites the balancing
  map elements for failover and weights and keeps the rotation on the host,
  and `Remove` deletes only what the driver owns. Bandwidth limits are tc
  HTB classes per hop and direction on the configured egress interfaces
  under a driver-owned root qdisc (`af00:`), added before the nft
  transaction and removed again when it fails; a foreign root qdisc is
  `ErrConflict`. Render adds a manifest of comment lines to the script
  (goldens rewritten). The whole conformance suite passes on a real kernel
  in throwaway network namespaces, with traffic, damage, faults, conflicts
  and impostors; CI runs it with the tc, quota and probe tests under sudo
  in Backend Tests shard 1, and replay tests check the exact command
  sequences without privileges. Minimum nft 0.9.7 and Linux 5.10; tested
  with nft 1.0.9 and 1.1.3. Nothing uses the driver yet.

- Forward SDK F2d (`docs/architecture/forward-sdk.md` section 13): the
  multi-namespace end-to-end suite, `sdk/forward/e2e`. Each test builds
  client, entry, relay, exit and target network namespaces joined by veth
  pairs (IPv4 and IPv6, forwarding on inside the node namespaces only) and
  drives them as Control and the Agents will: model routes, validation
  against an inventory of the namespace nodes with their probed
  capabilities, the planner and its generations, then Render and Apply by
  each node's nftables driver in its namespace. Echo servers (the test
  binary re-executed in the target namespaces) answer real TCP and UDP
  traffic: one hop over IPv4 and IPv6 with counters matching the bytes
  moved per direction (UDP exactly), two and three hops with every hop
  counting and admitting only the previous node, each balance strategy
  over three targets (round robin in turn and by weight, random and least
  connections in proportion, IP hash stable per client address), failover
  through `SetUpstreams` driven by a simulated health loop when the primary
  dies, quota exhaustion, the connection limit, a tc HTB bandwidth limit
  within 0.5 to 1.5 times the rate, pause and unpause with counters kept,
  an Agent restart observing the same state with a no-op re-apply, and
  Remove leaving foreign tables and qdiscs alone. A failed test writes the
  namespaces' state to `ANIXOPS_FORWARD_E2E_LOGDIR`; leftovers of a dead
  run are removed before the next. It needs root and
  `ANIXOPS_FORWARD_E2E=1`. CI: the new "Forward Netns E2E" job runs it
  under sudo on the hosted runner (H14) on pull requests in the `forward`
  change class, which now also covers `sdk/forward`, `sdk/api/forward` and
  `contracts/forward`, nightly and on manual runs; it is not a required
  check until it has been green for two weeks. The SDK module now requires
  `golang.org/x/sys` directly (it was indirect), for `setns`.

- Forward F3a (`docs/architecture/forward-sdk.md` section 8): Control serves
  `anixops.forward.v1`. The contract is binding from here on: additions
  only (`Violation.route_id = 4` added, so a refusal names the route it
  belongs to), and the new gate `config/scripts/check_proto_golden.py`
  (Documentation Sync Check job) fails a pull request whose
  `contracts/proto/descriptors.golden` loses or rewrites a line of the base
  revision; no package is in the draft policy any more.
  - **Kernel forwarding state** (`internal/kernelforward`), in nine new
    protected tables (`v4_kernel_forward_route`, `_allocation`, `_node`,
    `_node_state`, `_node_report`, `_counter`, `_traffic`, `_request`,
    `_plan`): routes, their sticky port and mark allocations, the node
    inventory (proxy and forward nodes whose Agent negotiated `forward.v1`
    or that have forwarding settings; default port range 30000-39999, SSH
    and the node's own ports reserved), `planner.Plan` on every change under
    one lock row, and per-node generations (`planner.Stamp`). Any violation
    refuses the whole plan: a route write is refused, an inventory change
    keeps every node's state and records why (`PlanStatus`, the
    `anixops_forward_plan_refused` gauge). A deleted route's ports stay held
    for 10 minutes.
  - **`ForwardControl`** for official packages declaring the new kernel
    capability `kernel.forward.v1`, on local bridge sessions and the module
    listener, authorized on every call: route writes with request ids and
    revisions, refusals as `INVALID_ARGUMENT` or `FAILED_PRECONDITION` with
    the response and its violations in the status details, `PlanRoute`,
    `GetRouteStats` and `GetRouteHealth`. `DiagnoseRoute` answers
    `UNIMPLEMENTED` until F3c.
  - **Agent Control stream.** An Agent lists `forward.v1` with its
    `NodeCapabilities` in the attribute `node_capabilities`
    (`sdk/forward/wire` encodes and checks it); Control serves it with
    `config.v1` to proxy and forward nodes. Such a node's configuration is
    `anixops.nodeconfig/v2`, the v1 document plus `forward`, its
    `NodeForwardState`, and every generation change pushes it at once;
    Agents without `forward.v1` keep v1 and get no forwarding. Forward nodes
    are offered `package-reports.v1` with it and asked for a 60-second
    heartbeat (decided by default, section 8.4).
  - **Reports and the traffic ledger.** The `NodeForwardReport` arrives as
    a `PackageReport` (`forward`, `forward.report`, `v1`), accepted only on a
    `forward.v1` session (else refused `unnegotiated`), checked for the
    stream's node, kept as the node's latest, and its counters metered:
    per route, hop, node and counter epoch the largest values reported, and
    their raw growth per hour and direction. A reset or re-created hop adds
    its new epoch in full, a decrease adds nothing, an older report is
    dropped; no multiplier is applied. Gauges for nodes behind their
    desired generation, the largest lag and hop errors.
  - **Control-authoritative limits** (section 5.3, decided by default): a
    route whose entry traffic reaches `quota_bytes`, or whose expiry passed,
    is planned paused without changing the stored route; raising the quota
    lifts it. Rendering each entry's local remainder is deferred.
  - H21 is decided: health checks every 5 s with a 2 s timeout, the breaker
    opens after 3 failures for 30 s, least-connections re-weights every 10 s
    (`sdk/forward/model/defaults.go`).

- Forward SDK F4a (`docs/architecture/forward-sdk.md` section 6.2): the
  gost driver, `sdk/forward/driver/gost`, renders and runs a node's gost
  hops with the gost v3 release the Agent pins (3.2.6, MIT, owner decision
  H20; the SDK does not import gost). Render writes one JSON configuration:
  a service per listener (RAW `tcp`/`udp` forwarding; `relay` over `tls`,
  `mtls`, `wss`, `mwss`, `quic`, `grpc` or `mtcp` for the other links, with
  mutual TLS from the node's link certificate), forwarder nodes or a relay
  chain to the upstreams with the balance strategy as gost's selector
  (weighted round robin and IP hash by entry repetition) and the circuit
  breaker as its fail filter, an admission whitelist of the ingress sources
  (deny-all for a paused hop), traffic and connection limiters, and metrics
  on a unix socket under a path that names the configuration; a top-level
  manifest gost ignores carries what Apply needs. Unsupported hops (a byte
  quota, target names, `ANIXOPS` links, a hop mixing RAW and relayed
  upstreams) are rejected alone. `Apply` writes the configuration
  atomically to the driver's directory with its state file (ownership mark,
  generation, digest), refuses ports that foreign sockets hold
  (`ErrConflict`, read with `ss`) and foreign directories or units
  (`ErrNotOwned`), reloads gost with SIGHUP or starts it and waits until
  gost serves the new configuration, else restores the previous one; an
  established TCP connection and the counter epoch survive the reload.
  gost runs as `anixops-gost.service` (`gost.UnitFile`: its own user with
  `CAP_NET_BIND_SERVICE` only and a systemd sandbox) managed with
  systemctl, or as a child process (`ProcessSupervisor`). `Observe` reports
  the applied identity and rotation with counters at 0 and `SetUpstreams`
  answers `ErrUnsupported` until F4b. Goldens in `contracts/forward/v1/gost`
  (planner outputs over TLS, WSS, QUIC, gRPC and mux, UDP, failover, and the
  unit file). The conformance suite passes on a simulated host and, under
  sudo in Backend Tests shard 1, against the pinned gost (downloaded and
  checked by SHA-256 in CI) in network namespaces, with every golden loaded
  and TCP and UDP through a mutual-TLS relay. Owner decisions recorded: H20
  (the pinned gost and its unit) and H28 (forward link certificates from a
  dedicated forward link CA, built later in Control and F3b; until then
  encrypted gost links cannot be set up on real nodes). Nothing uses the
  driver yet.

- Forward SDK F4b and L1 (`docs/architecture/forward-sdk.md` sections 6.2
  and 7.1): the gost driver talks to gost's web API, on `api.sock` in its
  runtime directory without authentication (the socket's 0770
  `anixops-gost` owner and group permissions, from the unit's `UMask` and
  `RuntimeDirectoryMode`, are its only key). Render now gives every gost hop
  a top-level gost hop with its upstreams (named by the service's forwarder
  or its chain), an admission on every hop and statistics on every service,
  and names the metrics path after the configuration's structure only;
  goldens regenerated. `Apply` takes changes of these hot objects
  (upstreams, weights, strategy, sources, pause, limits' values, quota)
  through the API without re-creating any service, so listeners,
  established connections, UDP sessions, mux carriers and counters stay; a
  structural change still reloads gost (every hop then starts a new counter
  epoch), and a refused API change restores the previous configuration.
  `SetUpstreams` replaces the running hop with the selection and records it
  in the hop's metadata, so failover and re-weighting need no apply and
  survive an Agent restart; a changing apply restores every upstream.
  `Observe` reads every service's connections and bytes from `GET /config`
  (bounded, never per client as gost's Prometheus labels are), packets 0,
  with a counter epoch that ends exactly when gost re-creates the service.
  The soft quota (`Config.SoftQuota`, on by default, so the gost driver now
  reports the `quota` capability and validation accepts a byte quota on a
  gost entry): `EnforceQuotas`, the new optional `driver.QuotaEnforcer` the
  Agent calls after every Observe and Apply, closes a hop's admission once
  its current-epoch bytes reach `quota_bytes` and opens it when the quota is
  raised. A paused or quota-closed gost hop refuses new connections while
  established ones run until they close (gost cannot close accepted
  connections). L1, `sdk/forward/leastconn`: `Reweighter` sets each
  `LEAST_CONN` hop's weights to its rendered weight divided by live
  connections plus one, every 10 s, over the upstreams the health loop
  keeps; sources are the gost driver's `ActiveConns` (established sockets
  per upstream) and the fake driver; nftables needs a conntrack source from
  the Agent (F3b). The conformance suite now passes against gost 3.2.6 in
  network namespaces with no scenario skipped and traffic through the hops,
  and the Forward Netns E2E job runs a gost entry (exact payload counters,
  failover) with the pinned gost.

- Forward SDK F4c (`docs/architecture/forward-sdk.md` sections 6.2 and
  13): the gost driver's `Apply` makes structural changes through gost's
  web API, object by object (`POST`/`DELETE /config/services|chains|...`,
  `PUT` for hot objects): adding, changing or removing a route creates,
  re-creates or deletes only that route's services, chains, admissions and
  limiters, so every other route's listeners, established connections, UDP
  sessions, mux carriers and statistics stay (before, any route change
  reloaded gost and re-created every service on the node). A reload remains
  the fallback when the web API does not answer, gost does not run the
  recorded configuration or the log, API or metrics address change. A call
  gost refuses is rolled back through the web API, restarting gost only
  when that fails too. Counter epochs end per hop: a sequence number in
  `state.json` per hop whose services were deleted or created, and
  `WithRetiredCounters` gets exactly those hops' last counters; the state
  file also records the metrics path gost loaded last. gost's relay handler
  and connector now run with `nodelay`, so protocols whose server speaks
  first (SSH, SMTP, databases) work over encrypted and multiplexed links
  (they hung before; gost goldens regenerated); a client's TCP half-close
  arrives as a full close over such links. Conformance: new scenario
  `apply-leaves-unrelated-hops` (gost, nftables and the fake pass; a fake
  mutant proves it). The Forward Netns E2E job runs mixed-engine chains:
  an nftables entry, a gost relay and two gost exits over RAW and
  mutual-TLS mux links (TCP, UDP, per-hop counters, failover at the gost
  relay, and another route added and removed on the relay without
  disturbing a held connection or UDP session), and a gost entry before an
  nftables exit.

- **`Signing Key Check` workflow** (`.github/workflows/signing-key-check.yml`,
  manual only). It signs a random message with the organization secret
  `ANIXOPS_PLUGIN_SIGNING_PRIVATE_KEY`, verifies it with the public root and
  compares that root with `plugins.official_public_key` in
  `config/config.prod.yaml`, printing only the public key id. Run it after
  rotating the release key and before pushing a release tag.

### Changed

- **`/admin/forward` opens the forwarding overview** (F5d). The removed
  flux-clone paths (`/admin/forward/{setup,tunnel,limit,nodes,ansible-machines,local,nodex,agents,observability}`
  and their old aliases) and `/admin/monitor/forward` open it too; without
  the forward package's v4 API the forwarding area leads to 插件中心, and
  the sidebar shows no forwarding entry.
- **The forward package adopts no table and serves no v2 route natively**
  (F5d). Its manifest declares only `kernel.forward.v1` (the v4 API): the
  `kernel.storage.adopt:` capabilities on the flux tables, the kernel views
  and `kernel.subscriber.traffic.v1` are gone, with `packages/forward/native`
  and `internal/tests/forwardcompat`. Its 21 formerly native routes (the
  forward and tunnel lists, tunnel create/delete, permission assign/list,
  speed limits, multi-ingress, statistics, the user's rules and
  `POST /api/v2/user/reset`) are `kernel-owned` and left
  `config/package-route-defaults.json` (151 → 130 routes of 14 packages);
  a stored native mode for them relays to the kernel. **F5c's drop requires
  this forward package release to be installed first**: a 4.1 forward
  package's storage lease fails when an adopted table is missing.
- **AGENTS.md: the forwarding rules are rewritten for the v4.2 model** (F5d,
  H17): routes of hops with per-hop engines, SDK-first, everything through
  Control, the `forward.v1` contract freeze, H13 privileges, H28 link
  certificates and the H23 editions replace the Flux-panel clone guardrails
  and the dual-mode runtime rules.
- **WARNING: `agent_control.mtls` now defaults to `required` (v4.2, owner
  decision H5). Legacy API-key Agents are refused on the AnixOps Agent
  channels unless you set `agent_control.mtls: preferred`.** Before
  upgrading, run `anix-control agents transports --check-required`; it must
  exit 0 ([UPGRADE](docs/UPGRADE.md#agent-transports-v42-requires-enrolled-agents)).
  - An empty `agent_control.mtls` (`ANIX_CONTROL_AGENT_CONTROL_MTLS`) is
    `required`; `defaults.yaml`, `config.yaml.example` and
    `config.prod.yaml` leave it empty. A config file that sets
    `mtls: "preferred"`, as the 4.1 template did, keeps `preferred`.
    `preferred`, `optional` and `off` stay selectable.
  - `required` refuses the API key on the Agent Control stream and the API
    key bootstrap of `Enroll`, `/api/v2/agent/*`, `/api/v2/node/*`,
    `/api/v2/forward/agent/rules` and the clean agent endpoints (403 /
    `Unauthenticated`, code `agent_mtls_required`). UniProxy, the v2board
    gRPC services and the plugin release download stay open.
  - Startup: an explicit `required` still refuses to start without the gRPC
    listener, its TLS and the built-in CA. The default `required` starts
    without them and logs `WARNING: Agent transports: ...`: no Agent can
    connect until they are set.
  - Readiness: `GET /api/v4/kernel/agents/transports` adds
    `summary.ready_for_required`, `summary.required_reasons` and
    `summary.required_blockers` (enabled nodes on a legacy channel, and
    enabled nodes that never enrolled). `anix-control agents transports
    --check-required [--json]` lists them and exits with status 3 while
    there is one (0 when none, 2 on errors). Under `required` the startup
    log warns with the counts (legacy nodes, those seen within the last 7
    days, never enrolled) and up to ten node names, and starts anyway.
  - The staging rehearsal runs the new default (`STAGING_AGENT_CONTROL_MTLS`
    selects another mode); the v2 package router tests that drive legacy
    agent paths set `preferred` explicitly.
- CI builds the Agent from anix-agent `1b155dee` (was `c459383`), which
  accepts the machine-telemetry `systemd_services` setting and collects the
  systemd services report (anix-agent #5). Older Agents refuse that setting,
  so the services panel needs this Agent.
- CI builds the Agent from anix-agent `60d5749f` (was `1b155dee`): the
  Agent line AG-1 to AG-5b, forwarding (F3b), the O1 installer layout
  (#13), diagnostics (#14), staged upgrades (#15), the reload fixes (#16:
  a failed reload restores the previous node; a forwarding-only change no
  longer reloads the proxy inbound), the alive-list race and the
  `uninstall` that follows the O1 layout (#18), the 4.2.0-rc.1 version
  surfaces (#17, #19), three flaky-test fixes (#20, #21) and the new
  official signing root (#22).
  `config/scripts/check_release_workflow.sh` checks the new pin.
- **Release branches and the v4.2 upgrade order** (owner decisions of
  2026-10-04; documentation and CI triggers only).
  - A release may now be cut from a maintenance branch `release/vX.Y` started
    at an earlier release's tag or commit: the version bump PR targets the
    branch, the tag goes on the branch's commit, and a follow-up PR merges
    the bump and CHANGELOG section back to `go_dev`. Patch releases of that
    line use the same branch (`docs/RELEASING.md`). `ci.yml` now runs on pull
    requests to and pushes on `release/**`, with the same required checks;
    the intended `release/**` ruleset is in `.github/BRANCH_PROTECTION.md`.
    v4.1.0 is to be cut this way, from the v4.1.0-rc.6 commit.
  - The v4.2 forward upgrade order (`docs/architecture/forward-sdk.md`
    section 10, `docs/UPGRADE.md`): first the new Agent, which removes the
    legacy forward runtime locally on install; then every forward node
    switches to it; then Control v4.2 with `agent_control.mtls: required`.
    The upgrade (F5c) then verifies the nodes are clean, cleans NodeX hosts
    through NodeX's API and Ansible hosts over SSH, and drops the tables
    after H15. Of the 53 bridged forward routes, F5d deletes the 30 flux
    routes, F5a rewrites the 19 node management routes as
    `/api/v4/forward/*`, and the 4 clean agent routes retire with the switch.
  - M3-4 and M3-5 are cancelled (`docs/architecture/node-ops-service.md`
    section 7), and anix-agent releases follow Control's version numbers,
    with Control's CI pinning the same Agent commit (H25).

- **The plugin drawer's install targets are real tabs.** The hand-built
  tablist became `UiTabs` (segmented), so it follows the WAI-ARIA tabs
  pattern: Left/Right move and select, Home/End jump to the first and last
  tab, and the row is one Tab stop that lands on the selected tab (roving
  tabindex). A plugin without targets no longer renders an empty tablist.

- **The PostgreSQL package tests run on a database that does not flush to
  disk.** "Package Storage PostgreSQL (n/4)" started its PostgreSQL service
  with the default durability settings, and the compatibility harnesses
  commit once per statement (`ordercompat` alone about 25 000 times: every
  seed row, kernel API view, sequence reset and emptied table), so on a slow
  runner disk the commits were most of the run: `ordercompat` and
  `paymentcompat` took 45 to 63 s in some CI runs and 22 to 28 s in others.
  The job now sets `fsync`, `synchronous_commit` and `full_page_writes` off
  before the tests (the database is thrown away with the job and no test
  crashes it; the SQL behaviour is the same). Locally, on a disk that
  flushes in 1.5 ms (four paired rounds): `ordercompat` 30.6 -> 10.0 s and
  `paymentcompat` 26.1 -> 10.1 s. On CI's fast runners the gain is smaller
  (`ordercompat` 22.9 and 24.2 s, `paymentcompat` 21.5 and 22.5 s in the two
  first runs, against means of 27.5 and 24.9 s over the 11 before) and
  the slow-disk runs of 51 and 44 s should go away. Nothing else changes:
  the migrated database a test shares between its cases
  (`internal/tests/packagecompat/shared.go`) already costs one migration per
  test.
  - The four shards are re-planned from measured times: the weights in
    `plan_test_shards.py` dated from before the compatibility harnesses got
    faster (`plancompat` 48 s, `nodesecrets` 41 s and `gostmeshcompat` 34 s
    were weighted, 5 to 12 s are measured), so the old plan ran 118 s of
    tests in shard 3 and 72 s in shard 4 (CI run 37229103569), the new one
    85 to 102 s per shard (run 37229598173). A shard's job is dominated by
    a 55 to 92 s compile before its first test, which this does not change.

- **The official release signing key is replaced (4.2.0-rc.1).** The previous
  key could not be recovered, so 4.2.0 is signed with a new Ed25519 key:
  public root `jW26nr2tbthASoeq6RmIpx8Ah+uhPNIv9V1ewRVb1VE=` (SHA-256 of the
  raw key `83fe4c1bed0bb2ed1b9f31ba873b799ead676835b6086a8c2bc2d272a96ae5de`).
  `plugins.official_public_key` in the templates and defaults, the
  `OFFICIAL_PUBLIC_KEY` and the verification commands of the Agent installer
  (`install.sh`, the release asset `agent-install.sh`) and the documentation
  use it. **Upgrading is a root rotation:** a Control that starts with the new
  root retires the old one, and package releases signed with the old root stop
  verifying until the 4.2 packages are imported (a maintenance window); the
  Agents are upgraded first with the 4.2 `agent-install.sh`, not with the
  `/install.sh` of a 4.1 Control, which pins the old root. See docs/UPGRADE.md,
  "The Official Signing Root Changes (v4.2)".

### Removed

- **BREAKING: the flux v2 forwarding API and the flux-clone pages are
  removed (v4.2, F5d; owner decision: no flux compatibility in v4.2). The
  53 `bridged` forward routes answer 404; use `/api/v4/forward/*`. Old
  forwarding data is not migrated (F5c archives it)**
  ([UPGRADE](docs/UPGRADE.md#flux-forwarding-api-removed-v42)).
  - 30 flux routes: forward create, update, delete, force-delete, pause,
    resume and diagnose for users and administrators (14), legacy rules
    (6) and `POST /api/v2/user/forward/rules`, `sync-backend`, the runtime
    job list, tunnel diagnose and update, permission remove and update for
    users and administrators (4) and the speed limit update.
  - 19 node management routes that F5a rewrote as `/api/v4/forward/*`:
    forward nodes (8), Ansible machines (8) and the observability targets,
    trend and topology (3).
  - 4 clean agent routes: the agent list, token creation and revocation, and
    `GET /api/v2/forward-agent/install.sh`.
  - Their handlers, the service methods only they reached and their tests;
    the catalog rows (`config/package-extraction.json` 296 → 243 routes,
    `config/v2-package-route-catalog.json`, the forward package's
    compatibility list and bridged map, `config/node-secret-fields.json`,
    the moved speed limit update) and the committed swagger paths. The GORM
    models and tables stay for F5c's archive.
  - Pages: 转发（旧版） (the forward list), 转发节点（旧版） (forward nodes,
    Ansible machines and their detail pages, the local and NodeX runtimes),
    the forward setup wizard, tunnels, speed limits and the forward suite
    navigation; 流量与监控's 节点延迟 and 转发 sections (they read the
    removed observability API); the tunnel grant dialog on 用户; the
    runtime job list on 系统设置 → 转发运行时. Their messages, tests, e2e
    fixtures and visual baselines go with them.
  - Docs: `docs/guide/flux-panel-clone.md`, `docs/guide/flux-forward-contract.md`,
    `docs/forwarding/api.md` and `docs/forwarding/compatibility.md` are
    archived under `docs/archive/`.

### Fixed

- `TestAgentListenerEnrollsWithEachBootstrapAndStreamsByCertificate` and
  the required-mTLS end-to-end test no longer flake: the server sends the
  HelloAck before it registers the connection, so the tests now wait for
  the registration instead of reading it right after the ack.

- **Plugin operations are no longer refused after stream operations on the
  same node.** The one-off stream operations (`agent.diagnostic`, the
  forward checks, `node.reload`, `agent.ping`, `users.reload`) took their
  revisions from the session's in-memory counter, while durable plugin
  operations took the next revision of the node's cursor
  (`v3_kernel_node_operation_revision`). Once a stream operation had used a
  revision at or above the next stored one, the durable operation was
  refused ("revision 4 is not newer than 8") and stayed `dispatching`. Proxy
  node operations of both kinds now allocate from that cursor (one per
  node, a locked read-and-update on SQLite and PostgreSQL), and an Agent's
  Hello raises the cursor to the revision it reports, which after a
  Control restart can be above the stored one. The manager's in-memory
  check stays as a guard; forward nodes, whose ids overlap proxy node ids,
  keep the in-memory counter. No schema change. Found by the A2-7 suite,
  whose scenario now asserts it.
  - Still open: a durable operation created before a stream operation but
    dispatched after it (a later step of a plugin lifecycle chain waiting
    for the step before it) is still refused.

- `TestForwardCommandDiagnose` no longer flakes: the fake dialer recorded
  addresses from parallel probes without a lock, so one was sometimes lost.

- `TestLifecycleOperationsCancelPendingRestart` no longer flakes: the
  "newer generation" case wrote its replacement artifact after the host had
  crashed, and on a slow runner the 150 ms watchdog restart fired first. The
  artifact is now written up front and the delay is 300 ms.
- **Machine telemetry is stored on PostgreSQL again.** The upserts of
  `v3_kernel_plugin_telemetry_state` and
  `v3_kernel_node_plugin_observed_state` compared a bare `observed_at`,
  which PostgreSQL refuses as ambiguous with `excluded.observed_at`
  (SQLSTATE 42702): every machine-telemetry sample and plugin observation
  was dropped with a warning. The condition now names the table. Found by
  the A2-7 suite.
- **gost link certificate renewals start a new counter epoch.** A
  supervisor reload of gost after the Agent renewed the link certificate
  (H28) re-created every service without the driver recording it, so
  Control saw the counters fall within one `counter_epoch`, lost that
  observation interval, and the last counters went unreported. The gost
  driver has a new entry point, `(*gost.Driver).ReloadCredentials(ctx)`,
  which the Agent calls after every renewal instead (`PROTOCOL.md`
  "Forward link certificates", step 5). gost 3.2.6 has no certificate
  hot-reload: it reads a certificate when it creates the service or hop
  that uses it. So, serialised with Apply, the driver checks that the
  files load, re-creates through gost's web API only the services with an
  encrypted listener (TLS, WSS, gRPC) and replaces the hops with encrypted
  dialers (keeping a `SetUpstreams` selection), waits until every listener
  is back, records the re-created services' hops in `state.json` so their
  epoch advances (the F4c per-hop sequence), and hands their last counters
  to `WithRetiredCounters`. Other hops keep their epochs; established
  connections run on with the old certificate. A node with a mux (mtls,
  mwss) or QUIC listener restarts gost instead (measured: a re-created mux
  listener strands its peers' carriers, so new connections through them
  hang; a QUIC listener keeps its port while its connections live): every
  hop starts a new epoch and hands its counters over. A real-gost test
  (`TestNetnsReloadCredentials`) covers each link type.
- **gost no longer strands mux and QUIC carriers on structural changes.**
  Deleting a gost mux (`mtcp`, `mtls`, `mwss`) service through the web API,
  or reloading gost with SIGHUP, closed only its listening socket: the
  carriers it had accepted stayed up, the relay kept opening streams on
  them that nothing accepted, and new connections through the relay hung
  until the carrier closed (over 40 s, without end, measured); a QUIC
  listener could not be created again while its connections held the port.
  This hit an Apply that changed or removed such an exit hop and the reload
  fallback on any node with a mux listener. Apply now restarts gost
  instead whenever it would delete or re-create a running mux or QUIC
  service (adding one still goes through the web API), and its fallback
  restarts rather than reloads a gost whose loaded configuration has a mux
  or QUIC listener: the restart closes every carrier and peers dial new
  ones (over mux new connections pass within about 0.1 s; over QUIC at the
  peer's 30 s idle timeout), at the cost of that node's established
  connections and counter epochs (`Loads` counted, every hop's counters
  retired). `ReloadCredentials` shares the rule's predicate (unchanged
  behaviour: `mtcp` holds no certificate, so it never touches one). A
  running gost with no recorded configuration is restarted rather than
  reloaded, since what it runs is unknown. Both ends of mux and QUIC links now render their
  keepalives explicitly (10 s interval, 30 s timeout; gost's defaults), so
  a carrier whose peer vanished without a close is dropped; the `links`
  and planner goldens in `contracts/forward/v1/gost` change accordingly. A
  real-gost test (`TestNetnsMuxRestart`, about 6 s of CI) covers the web
  API path and the fallback.
- **Forwarding recovers after a Control database reset or restore.** Per-node
  forward generations restarted below the ones the Agents held, and Agents
  ignore an older generation forever (the drivers answer
  `ErrStaleGeneration`). A node's `NodeForwardReport` carries the generation
  and `state_hash` its Agent holds: when that is ahead of the stored state
  (higher, or equal with another hash), Control moves the node's generation
  to the reported one (same hash) or one above it, keeping its hops, pushes
  the node, and every later plan stamps above it. Recoveries are logged and
  counted (`anixops_forward_generation_recoveries_total{reason}`). The new
  operator command `anix-control forward reset-node <node_ref>` forces a
  generation above both (audit log `system/cli`). Agents need no change
  (`forward-sdk.md` section 8.2, PROTOCOL.md "Forwarding").
- The Agent installer turns on IP forwarding on forward nodes (and on proxy
  nodes with `--forward`): it writes `/etc/sysctl.d/90-anixops-forward.conf`
  (`net.ipv4.ip_forward = 1`, `net.ipv6.conf.all.forwarding = 1`), applies
  it with `sysctl -e -p` and reports it in its summary. Without it nftables
  forwarding dropped every packet on a host that did not forward already.
  The drop-in comes from `anix-agent forward sysctl-dropin` when the Agent
  has it (anix-agent #13).
- The Agent unit the installer writes has `RuntimeDirectory=anixops-agent`
  (0750): plugin sockets live in `/run/anixops-agent`, which
  `ProtectSystem=strict` otherwise keeps read-only. A host switching from
  anix-agent's root install (its unit without `User=anixops-agent`, or
  `/var/lib/anix-agent` or `/var/lib/anixops/plugins`) now runs
  `anix-agent migrate-paths --chown anixops-agent` before the new unit
  starts, so the sandboxed Agent keeps its identity and state; a failed
  copy stops the installer before the Agent starts.
- UniProxy `alivelist` answered an empty list with the built-in memory
  cache (its key pattern matched nothing there), so device limits counted
  only each node's own connections. It now counts the online sets of every
  node, through the reader `alive.v1` shares.

- Two flaky Go tests no longer fail under CPU load or by chance.
  - **NodeOps deadline sweep (Control).** An operation the sweep ended
    TIMED_OUT could hand its executor `context.Canceled` instead of
    `context.DeadlineExceeded` (`TestDeadlinesEndStartedOperationsTimedOut`
    failed in about 5 of 90 loaded runs): in the same tick,
    `passCancellations` stopped every running operation whose ledger state
    was no longer started, including the one just timed out, and could win
    the race against the context's own deadline timer. A timed-out operation
    without a cancel request now goes through `stopExpired`, as in the sweep
    itself. The ledger state was right either way; only the evidence of an
    expired operation's late outcome could read "cancelled" instead of a
    deadline.
  - `TestAgentSessionRPCs` and the other `internal/tests/nodeopsagent` tests
    drew each fixture's node id at random from 65 536 values, and the Agent
    Control managers they run against are the process's, so two fixtures
    that drew the same id saw each other's observed operations (one run in
    about fifty with PostgreSQL, CI run 37193575692). The ids are now
    counted.

- **Forwarding editor, DNS binding (#196 follow-ups).** A fresh binding no
  longer opens with "Required" under every empty field: the provider, zone
  and managed-name errors wait until the field has been left once, and
  turning the binding off and on starts clean again. The zone is guessed
  again when the entry hostname changes (also while the binding is off, so
  switching it on later does not bring back the first hostname's zone),
  and a zone the user typed is kept. A bound route's zone stays fixed.
- **Open menus are inside a landmark.** An open row action menu or the
  account menu was axe "region" content (moderate) because Reka portals it
  to `<body>`. Each now portals into its own labelled `region` that exists
  only while the menu is open (`useMenuLayer`), so there is no empty
  landmark and a menu inside a dialog is not hidden from screen readers.
  `e2e/a11y.spec.js` checks both menus for any axe finding.
- **Topology workspace text fields use `UiTextField` / `UiTextarea`.**
  The name, description, rollout group, revision message and graph JSON
  were native inputs with a hand-made label; they are now labelled design
  system fields, and the graph JSON help is the field's description
  (`aria-describedby`). The phone 16 px rule comes from the component.

### Known issues

- A plugin operation created before a one-off Agent operation (a diagnostic,
  a reload, a ping) but sent after it can still be refused with "revision N
  is not newer than M" and stay `dispatching`. The likely case is a later step
  of a plugin install, configure and enable chain that waits on the step
  before it while someone runs a diagnostic. Retry the plugin operation.
- Plugin lifecycle operations on a node can take up to about 40 seconds to be
  dispatched in the cross-repository end-to-end suite (a latency, not a loss).

## 4.1.0 - 2026-10-04

### Highlights since 4.0.0

This is the first stable 4.1 release. It rolls up 4.1.0-rc.1 to rc.6 (CHANGELOG.md
has a section for each with every change) plus the additions listed after
this summary. Read docs/UPGRADE.md before upgrading.

- **Modular Control.** Core domains run as signed, separately versioned
  packages behind contracts. 174 of 296 v2 routes have native package
  implementations with byte-level parity tests; 151 rehearsed routes in 15
  packages default to `native` (kill switch `package_routes.default_mode:
  legacy`; per-package rollback `anix-control routes rollback`).
- **Route-mode tooling.** Admin API, CLI and page to switch routes between
  `legacy`, `shadow` and `native`, with audit, revisions, sanitized shadow
  mismatch samples and a local staging rehearsal kit.
- **Identity module.** Login, registration and MFA in their own module;
  Ed25519 tokens, JWKS and token-version revocation.
- **Node operations and Agent control.** KernelNodeOps typed node
  operations, split node secrets, built-in Agent PKI (enrollment, renewal,
  mTLS stream), config/users/reports over the stream; `agent_control.mtls`
  defaults to `preferred`, with a transport inventory and deprecation
  signals ahead of v4.2.
- **New admin and user UI** on AnixOps Design v1.0.2: component library,
  accessible light/dark themes, mobile layouts, visual regression and
  bundle budgets.
- **Community edition** by default; commercial packages build separately.
- **Security fixes** across payments, withdrawals, forwarding, agent routes,
  audit redaction and forwarded-header trust (see the rc sections).


### Added

- `anix-control agents transports --check-required [--json]`, the v4.2
  readiness gate, backported from v4.2 so operators can run it on 4.1
  before upgrading (v4.2 makes `agent_control.mtls` default to `required`).
  It lists every enabled node `required` would refuse — `legacy` (its newest
  AnixOps Agent channel is legacy; seen within 7 days counts as recent) or
  `never_enrolled` (never seen, no valid agent certificate) — and exits 0
  when there is none, 3 when there is one and 2 on any other error. The
  transport inventory API adds `summary.ready_for_required`,
  `required_reasons` and `required_blockers` (additive). The 4.1 default
  stays `preferred`. See docs/UPGRADE.md, "Before Upgrading To v4.2".

### Fixed

- The live Control WebUI E2E gate defaults to ports 24175 and 28080 instead
  of 34175 and 38080. The old ports sat in Linux's ephemeral range, so an
  outgoing connection left open by an earlier CI step could hold one and fail
  the gate with `EADDRINUSE` (seen twice on go_dev).

## 4.1.0-rc.6 - 2026-10-03

### Changed

- The `go_dev` ruleset now also requires the `Frontend Visual Regression`
  check (26 green runs since it was added; owner decision H9). It skips on
  changes that cannot affect the UI, which counts as passing.

- **Behaviour change: the rehearsed packages default to native routes**
  (decision H8). The 151 v2 routes of the 15 packages that passed the
  staging rehearsal (H7: `knowledge`, `ticket`, `notification`, `platform`,
  `machine-telemetry`, `protocol-runtime`, `plan`, `order`, `payment`,
  `affiliate`, `subscription`, `forward`, `proxy-node`, `gost-mesh`,
  `wireguard`) run their packages' native handlers when the installation
  stores no mode for them and the installed package is at least
  `4.1.0-rc.5`, the rehearsed release; older packages (signed 4.0.0 ones
  included) stay `legacy`. The set is explicit data,
  `config/package-route-defaults.json`, with a gate test against the R5
  record: a route that becomes native-flagged later does not default to
  native until a release adds it. A stored mode always wins. **Kill switch:**
  `package_routes.default_mode: legacy`
  (`ANIX_CONTROL_PACKAGE_ROUTES_DEFAULT_MODE`, default `rehearsed`) keeps
  every unstored route legacy, exactly the 4.0 behaviour; the startup log
  states the policy and how many routes default to native. **Rollback:**
  `anix-control routes rollback --package <id>` and `routes set --mode
  legacy` now act on the effective mode: defaulted routes get an explicit
  stored `legacy` with revision rows and an audit entry, and whole-package
  `set` compares against the effective mode. Package hosts receive the
  resolved modes through GetPackageConfig. `routes list` has a `SOURCE`
  column, the route-mode API returns `source` per route (`stored`,
  `default`, `kill-switch`, `package-too-old`, `identity-authority`,
  `unset`) and `defaults` per package, and the admin page shows
  “原生（默认）” / “Native (default)”. See `docs/UPGRADE.md`, "Upgrading To
  4.1.0: Packages Now Default To Native Routes".

- CI's frontend dependency audit (`npm run audit:check`,
  `web/scripts/check-npm-audit.mjs`) still fails on any advisory of moderate
  severity or above in production dependencies. In development dependencies
  it accepts only advisories listed in `web/audit-allowlist.json`, each with
  a reason and an expiry date; an expired or stale entry fails the check.
  The first entry is GHSA-vfj7-8cjw-p6xm (braces, no fixed version, reached
  only through histoire and stylelint), waived until 2026-11-02 with the
  owner's approval.

- `agent_control.mtls` defaults to `preferred` instead of `optional`
  (decision H5): legacy API-key agents keep working and now get the
  deprecation signals. `preferred` no longer needs gRPC TLS and the
  built-in CA to start (only `required` does, together with
  `grpc.enabled`); without them agents cannot enroll, which the startup log
  says. Set `optional` to keep the release candidates' silent behaviour.

- The admin console's first visit downloads less: the admin messages are
  split into `admin` (shell, navigation, ⌘K, dashboard) and `adminPages`
  (every other admin page and the forward suite), which the router loads
  before the first of those pages opens, or when the browser is idle. The
  admin dashboard's first visit went from 239.8 KB to 210.2 KB gzip
  (258.0 KB to 228.4 KB with axios), against unchanged budgets of 250 KB
  and 269 KB.
- The package parity tests (`internal/tests/*compat`, harness
  `internal/tests/packagecompat`) run about twice as fast on PostgreSQL:
  the cases of one test share a migrated database per side instead of
  creating, migrating and dropping two schemas per case. Each case still
  starts empty: what the previous case added is dropped, rows are deleted
  and id sequences restart, a dropped foreign key is added back, and any
  other schema change gets a newly migrated database. Locally,
  `ordercompat` went from 27.1 s to 14.7 s and `paymentcompat` from
  29.6 s to 13.9 s with PostgreSQL (in CI's PostgreSQL shards 48.9 s to
  24.1 s and 52.6 s to 22.7 s; their shard weights are updated); every
  compat package passes unchanged.
- The CSS classes plugin WebUI bundles render (`.btn`, `.btn-secondary`,
  `.table-container`, `.data-table`, `.empty-state`) are documented as a
  stable contract ("WebUI CSS Classes" in
  `docs/architecture/plugin-kernel-contract.md`): Control must not remove
  or rename them. A web test fails when one loses its rule in
  `web/src/style.css`.

### Added

- **Staging rehearsal of route cutovers** (`scripts/staging/`, runbook
  `docs/guide/staging-rehearsal.md`), for the batch sign-offs of v4.1.0
  (H6, H7). Synthetic data only (H4); nothing reads a backup or a production
  database, and the containers run on an internal network with no route out.
  - `scripts/staging/rehearse.sh up` builds Control and every package
    (commercial edition, signed with a throwaway key) from the checkout,
    starts PostgreSQL and Control with Compose (no image is built), installs
    and enables the packages through `/api/v3`, seeds a deterministic data
    set (`STAGING_SEED`: administrators, staff, members with plans, banned,
    expired and empty members, orders in every status, payments, coupons,
    invitations and commissions, tickets, multi-language knowledge articles,
    notifications, audit logs, nodes, subscription groups, forwards, traffic;
    TEST-NET addresses and example.com only) and keeps it as a template.
  - `rehearse.sh --batch N` switches the batch's `native-flagged` read routes
    to `shadow` as the super administrator, replays read traffic as members,
    administrators and anonymous callers (pagination, filters, empty
    results, not found, invalid input, permission errors) until every route
    has `--min-requests` (200) compared requests and `--min-shadow-duration`
    (2h) in shadow, runs the batch's packagecompat suites, replays the write
    routes on two throwaway twins started from copies of the seeded
    database (one legacy, one native) and compares their answers and tables
    row by row (ignored columns listed per table), and writes
    `reports/batch-N/report.md` and `report.json` with one PASS or FAIL.
    `--smoke` lowers the thresholds to 20 requests and 2 minutes. It never
    switches the rehearsal instance to native: the report prints the
    `rehearse.sh routes set … --mode native` commands for after the sign-off;
    `--rollback` returns the batch to legacy.
  - Batches: 1 knowledge + ticket; 2 notification + platform +
    machine-telemetry + protocol-runtime; 3 plan + order + payment +
    affiliate; 4 subscription + forward + proxy-node + gost-mesh + wireguard.
    identity-platform has its own cutover.
  - CI: the job "Staging Rehearsal Smoke" runs batch 1 with `--smoke` in the
    full lane only; it is not a required check.
- Route modes have their own tooling. Until now a package's routes moved
  between `legacy`, `shadow` and `native` only by editing the reserved
  `routes` key of the package configuration. Now:
  - the admin API `GET /api/v4/kernel/route-modes` lists every v2 Control
    package route with its configured and effective mode, the modes it may
    switch to (from `config/package-extraction.json`) and the running
    host's native and shadow counters; `POST /api/v4/kernel/route-modes`
    switches named routes or a whole package, `POST
    /api/v4/kernel/route-modes/rollback` returns a whole package to legacy
    in one change, and `GET /api/v4/kernel/route-modes/revisions` lists the
    history;
  - the CLI `anix-control routes list|set|rollback|history` does the same
    from the server;
  - the admin page 插件中心 → 路由模式 (`/admin/plugins/route-modes`).

  Only a super administrator may switch: an administrator who is not staff
  and not banned, checked against the database on each request. Switching
  anything to `native` needs an explicit confirmation and a reason
  (`confirm: true` and `reason`, or `--yes` and `--reason`); a rollback
  needs neither. The existing rules still hold: `shadow` only for GET
  routes, `native` only for `native-flagged` routes, `kernel-owned` and
  WebSocket routes do not switch, and identity group A moves only with the
  identity cutover and rollback. Every switch writes an audit log entry and
  one row per route to the new table `v4_kernel_route_mode_revision`, in the
  same transaction as the configuration revision; package hosts apply it at
  their next configuration poll, as before. See "Switching Route Modes" in
  `docs/UPGRADE.md`.
- **Design: Forward SDK for v4.2** (`docs/architecture/forward-sdk.md`),
  with a draft contract `sdk/api/forward/v1` (`anixops.forward.v1`) and
  draft planner fixtures in `contracts/forward/v1`, approved by the owner
  (H11 to H14). Nothing changes in behaviour: nothing serves the contract and no
  planner or driver exists yet.
  - **Model.** A route is a chain of hops (entry, relays, exit) to one or
    more targets; each hop picks its engine: nftables for trusted links,
    gost v3 for the public internet, the AnixOps protocol in v4.3. A pure
    planner turns routes into one desired state per node, allocates ports,
    wires the chain and puts bandwidth, quota, connection and expiry limits
    on the entry.
  - **Drivers.** The Agent applies the state through drivers that own their
    objects: an `inet anixops_fwd` table with per-direction counters,
    numgen/jhash maps, named quotas, `ct count` and tc HTB; an Agent-managed
    gost that replaces NodeX; Ansible only as a fallback for hosts without
    an Agent.
  - **Failover.** Round robin, random, IP hash, least connections and
    failover at the exit and target levels, a circuit breaker, entry HA via
    DDNS, per-hop latency probes and end-to-end diagnosis, all running on
    the nodes while Control is down.
  - **Also covered:** the Control and Agent transport (`config.v1` and
    `PackageReport`), one-command node onboarding, the v4.2
    upgrade (archive the flux forwarding data, clean the nodes, drop the
    tables; irreversible, H15), metering, editions, testing, security, the
    PR plan, and the open questions H11 to H14 and H18 to H23 with
    recommendations.
  - The draft contract joins the CI generated-code check and the proto
    golden file under the draft golden policy (its own lines may change
    until the first change that serves it), and `internal/tests/protocompat`
    checks the fixtures parse as the draft contract and are consistent.

- The agent transport transition (A2-6, `docs/architecture/node-ops-service.md`
  section 5.6):
  - `agent_control.mtls` takes four modes: `off` (new: no client
    certificates are requested or accepted, a rollback switch), `optional`,
    `preferred` and `required`. `required` now also refuses the legacy
    AnixOps-agent HTTP and WebSocket paths (`/api/v2/agent/*`,
    `/api/v2/node/*`, `/api/v2/forward/agent/rules`, the clean agent
    endpoints) with HTTP 403 `{"code":"agent_mtls_required"}`, and the
    stream and `Enroll` add the trailer `x-anix-error-code:
    agent_mtls_required`. UniProxy and the v2board gRPC services stay open
    to third-party node software in every mode.
  - Deprecation signals in `preferred`: `Deprecation: true`, a `Link` to the
    upgrade guide and, with the new `agent_control.legacy_sunset`, `Sunset`
    on the legacy agent paths (and the WebSocket handshake);
    `x-anix-auth-deprecation-link` and `x-anix-auth-sunset` next to
    `x-anix-auth-deprecated` on the control stream, in its header and
    trailer.
  - Metrics `anixops_agent_legacy_requests_total{path}`,
    `anixops_agent_legacy_refused_total{path}` and
    `anixops_agent_mtls_mode{mode}`, and a startup log line with the
    effective mode and whether agents can enroll.
  - The transport inventory: `GET /api/v4/kernel/agents/transports`
    (admin), `anix-control agents transports [--json] [--legacy-only]` and
    the admin page NodeX Agents → Agent 连接方式 (`/admin/agent/transports`)
    list each proxy and forward node with the transport it was last seen on
    (`mtls-stream`, `apikey-stream`, `http-legacy`, `websocket`,
    `clean-agent`, `uniproxy`, `v2board-grpc`), its agent version, its
    newest valid certificate and when it was last seen, with a warning on
    legacy nodes. Sightings are kept in memory and in the new table
    `v4_kernel_agent_transport`, written at most once a minute per node and
    transport.

- Shadow mismatches can be investigated. Until now a shadow run that answered
  differently from legacy only incremented
  `anixops_package_shadow_mismatches_total`. Package hosts built with this
  SDK now keep a sanitized sample of each mismatch (route, method, path
  template, legacy and native status, request id, and a structural diff of
  the two JSON answers) and report the latest ones in their Health details;
  the kernel sanitizes them again and stores them in the new table
  `v4_kernel_shadow_mismatch_sample`, for 7 days and at most 100 per route.
  `GET /api/v4/kernel/route-modes/mismatches` lists them, the route-mode
  list adds each route's mismatch rate, last mismatch and stored samples,
  and the admin page 路由模式 shows the rate and opens the samples of a
  route. Any administrator may read them. Secrets are masked before a
  sample leaves the host and again in the kernel: tokens, passwords,
  hashes, keys, UUIDs, signatures, cookies, subscription URLs, JWTs and long
  hex or base64 strings become `***`, e-mail addresses keep their first
  character and domain, IPv4 addresses two octets and IPv6 addresses two
  hextets; request bodies are never stored. Hosts built with the 4.0.0 SDK
  keep working and report no samples. See "Reading Shadow Mismatches" in
  `docs/UPGRADE.md`.

### Deprecated

- Legacy AnixOps Agent authentication: the node API key on the Agent
  Control stream, the agent and node WebSocket, `/api/v2/agent/*`,
  `/api/v2/node/*`, `/api/v2/forward/agent/rules` and the clean agent
  endpoints. **v4.2 makes `agent_control.mtls: required` the default:
  before upgrading to v4.2, every node must run an Agent that has enrolled
  (mTLS); legacy API-key agents will be refused.** Third-party node
  software on UniProxy or the v2board gRPC services is not affected. Run
  `anix-control agents transports --legacy-only` as the checklist; see
  "Agent Transports: Preparing For v4.2" in `docs/UPGRADE.md`.

### Fixed

- SQLite deployments no longer fail writes with "database is locked" under
  concurrent load. A transaction that read before it wrote could not
  upgrade to a writer once another connection had committed after its read
  began, and SQLite failed it at once instead of waiting out
  `busy_timeout`. Control and package storage now open SQLite with
  `_txlock=immediate`, so every transaction waits for the write lock at
  `BEGIN`.
- On PostgreSQL, Agents and subscriber watchers no longer miss subscriber
  changes. Change log ids are taken at insert but become visible at commit,
  so a later id could commit first; a consumer then moved its cursor past
  the earlier row and never read it. Writers of the change log now take a
  transaction-scoped advisory lock, so they commit in id order.
- Moving a node to another group now records subscriber changes. A node's
  users follow its group, but nothing was written to the change log, so an
  Agent kept serving the old group's users and only picked up the new
  group's one by one as they changed, or at its next resync. Updating a
  node's `group_id` now records a change for each active user of the old
  and the new group (every active user when either is "all").
- KernelNodeOps: an executor whose operation passes its deadline now
  always sees `context.DeadlineExceeded`. The dispatcher's deadline sweep
  could cancel the executor's context just before the context's own
  deadline fired, handing it `context.Canceled` instead. The dispatcher's
  own statements now also finish when it stops instead of being
  interrupted, which avoided a data race in the SQLite driver.
- Flaky tests made deterministic: `internal/kernelnodeops`
  (`TestDeadlinesEndStartedOperationsTimedOut`, and the TARGET_GONE steps
  of `TestDiagnoseForwardDialsPublicTargetsOnly` and `TestDiagnoseTunnel`,
  which could run the diagnosis before the target was deleted) and
  `internal/tests/nodeopsagent` (the scripted agent announced an operation
  before acknowledging it, so a test's terminal report could overtake the
  acknowledgement and Control closed the stream).
- The 流量转发管理 page header reads fully in Chinese: its description,
  runtime badge and runtime summary no longer mix in English ("runtime",
  "tunnel", "Port Forward", "Local Runtime"); product names such as NodeX,
  gost, nftables and Ansible stay as they are. English is unchanged.

## 4.1.0-rc.5 - 2026-10-02

4.1.0-rc.5 is the fifth 4.1.0 release candidate and completes the UI
redesign: the page bodies that 4.1.0-rc.4 left as they were now use the
AnixOps Design templates (sign-in, the user pages, every admin list, the node
and forward pages, settings, the dashboard, 流量与监控 and 部署编排), the sign-in
page downloads less than half as much as before (278 → 115 KB gzip), axe finds
no serious or critical issue on the key screens in either theme, and a visual
regression baseline guards them. It also makes the nftables forward path
count traffic correctly and carry IPv6, lets users reset their own
subscription link, and repairs four garbled API error messages.
`docs/UPGRADE.md`, "Upgrading From 4.1.0-rc.4 To 4.1.0-rc.5", has the
checklist.

**For users:** a new sign-in card with six code boxes for two-step
verification; new 概览, 订阅, 帮助中心, 工单 and 账户 pages; the subscription link
has a scannable QR code and one-click import for the common clients, and
users can **reset their own link** (订阅 → 重置链接…, with their password or a
two-step code; the old `/s/<token>` link stops working, the proxy UUID is
kept). "备用码" are now "恢复码" (recovery codes).

**For admins:** every list is one table (search, filters and page kept in the
URL, bulk actions, cards on phones); nodes, NodeX forward nodes and Ansible
machines get their own pages (`/admin/nodes/:id`,
`/admin/forward/nodes/:id`, `/admin/forward/ansible-machines/:id`); the
forward suite's lists use the same table, with 上移 / 下移 next to the drag
handle. Several pages merged into sectioned pages: 系统设置
(`/admin/system/:section`), 安全 (`/admin/security/:section`), 通知
(`/admin/notifications/:channel`) and 流量与监控 (`/admin/monitor/:section`).
The old paths `/admin/mfa`, `/admin/access-groups`, `/admin/telegram`,
`/admin/traffic-hourly` and `/admin/forward/observability` redirect, so
bookmarks keep working. Settings pages ask before leaving with unsaved
changes, and a node's API key is read only when 凭据 asks for it. Users no
longer file a ticket to have their link reset.

**For operators:** move the `identity-platform` installation to 4.1.0-rc.5:
it serves the new reset route (identity group A; installations already cut
over serve it natively with no further action). On the `nftables_ansible`
forward path the table becomes `inet v2b_forward` (was `ip v2b_forward`) as
each forward is next applied, relays need Linux 5.2+ and nft 0.9.1+, IPv6
forwarding is turned on only where a forward has an IPv6 target, a tunnel's
listen address is now honoured, and **traffic numbers jump to correct
values**, so quotas are used up faster than before. The frontend is split
into new chunks and per-language message files, so a proxy or CDN that caches
`index.html` must be purged. The four repaired error messages (`缺少 API Key`,
`API Key 无效`, `节点已被禁用`, `权限不足`) change text; anything that matched the
garbled strings must match the readable ones. CI got faster without dropping
a test or renaming a required check.

**What did not change:** the database schema (no migration), configuration
keys and environment variables, `config/editions.json`, the existing API
routes and their answers (one route is new; the v2 catalog has 296 routes),
the Agent contract, the gost / NodeX and clean-agent forward paths, and the
forward suite's flows and Flux-compatible API.

### Added

- **Users reset their own subscription link** (owner decision 2026-10-02):
  `POST /api/v2/user/subscription/reset`
  (`identity.user.subscription.reset.post`), in every edition.
  - Rotates exactly what the administrator's reset rotates: a new
    subscription token, the proxy UUID kept, recorded in the subscriber
    request ledger (`identity.user_reset_subscribe:<user>:<digest>`), so a
    retry with the same `Idempotency-Key` applies once. The answer is the
    new token in the v2 panel envelope.
  - Re-authenticated, rate-limited and audited (see Security).
  - identity-platform owns it as a group A route (it checks credentials,
    which identity owns once authoritative): native handler, identity
    bridge handler, parity tests on SQLite and PostgreSQL. Catalog: 296
    routes (174 native-flagged, 91 bridged, 31 kernel-owned).
  - 订阅 page: 「重置链接…」 opens a dialog for the password, or the code
    boxes / a recovery code, then shows the new link and its QR code and
    reloads the page (toast 订阅链接已重置，请在所有设备重新导入). The
    reset-request ticket is gone. A profile request still in flight can no
    longer put the old link back on the page after a reset
    (`web/src/stores/user.js`); the user-portal e2e test holds the profile
    answer until the reset is done, so it covers that race on every run.
  - While identity is authoritative, a group A route the stored route
    modes do not name resolves to native (`service.ResolvePackageRouteModes`,
    for the host's configuration and the group A check), so installations
    cut over before this route joined group A serve it natively with no
    operator action; before the cutover a missing route stays legacy.

### Changed

- **Sign-in and user pages redesigned (UI redesign phase U5)**
  (`web/src/views/Login.vue`, `views/user/*`, `views/Account.vue`;
  `docs/reference/frontend-design.md` "Sign-in and user pages"). Same
  endpoints and routes; page state (search, category, article, ticket, new
  ticket) lives in the query.
  - 登录: one centred card on a brand-tinted backdrop, the decorative stats
    gone. Two-factor authentication is a second step with six code boxes
    (paste, autofill, auto-advance, Backspace) that submits on the sixth
    digit; 使用恢复码 appears only when the account has recovery codes. An
    account the administrator requires to use two-factor authentication but
    that has none gets steps to follow instead of a bare error. No
    "忘记密码" link (there is no reset endpoint); registration and the invite
    code follow the public config.
  - 概览: greeting, a hero card with the remaining traffic in a brand-gradient
    ring, status, expiry and usage, 复制订阅链接 and 导入到客户端, the first help
    articles and the latest tickets; plans and orders in the commercial
    edition.
  - 订阅: the link with a real, scannable QR code, one-click import for
    Clash Verge, Shadowrocket, sing-box, Stash, Surge, Quantumult X and Loon
    (v2rayN copies its link), every other format with copy and preview, and
    a danger zone that resets the link (see Added).
  - 帮助中心: search (`/`), category cards, articles at reading width with a
    table of contents and previous / next instead of a dialog; Markdown-style
    bodies render as elements, never HTML.
  - 工单: list and conversation side by side, full width on phones; new
    tickets in a Sheet. 套餐 / 订单: store-style plan cards with a period
    switch and checkout, orders with a details Sheet.
  - 账户: two-factor setup with a QR code and the code boxes; "备用码" are
    now "恢复码" / recovery codes, with a download. The admin MFA policy
    page says 恢复码 / recovery codes too.
  - Every page has a skeleton after 300 ms, an empty state, and an error
    state with 重试 and 复制错误详情. Page titles follow the navigation
    (概览, 订阅, 帮助中心, 工单, 套餐, 订单).
  - New components `UiOtpField` and `UiQrCode` (the `uqr` 0.1.3 encoder, MIT,
    3.8 KB gzip in its own chunk, loaded on first use). Badges and unselected
    segmented-control items now reach 4.5:1 on every background they sit on.
  - Bundle: the login page grows by about 12 KB gzip (form and code fields,
    new strings), the user pages by 10–18 KB.

- **Admin list pages on one template (UI redesign phase U6)**
  (`web/src/ui/UiDataTable.vue`, `views/admin/*`;
  `docs/reference/frontend-design.md` "List pages"). Same endpoints,
  request fields, permission and edition checks.
  - New `UiDataTable`: column definitions; sorting and pagination on the
    client or the server (`UiPagination`); hidden columns and row height
    remembered per table; row selection with a bulk bar that floats up from
    the bottom; a "…" row menu (`UiMenu`); rows that open with a click or
    Enter (↑/↓ move); error with 重试 / 复制错误详情, skeleton rows after
    300 ms, empty and "no results" states; a header that sticks under the
    top bar; one card per row on phones instead of sideways scrolling. Also
    `UiSearchField` (`/` focuses it), `UiFilterChips`, `UiErrorState` (the
    user pages' `LoadError` now wraps it) and `UiUsageBar`.
  - Migrated: 用户 (status chips with counts, 流量用尽 for the loaded page,
    usage bars, a detail Sheet, bulk 封禁 / 解封 with 撤销), 工单 (an inbox:
    queue and ticket side by side, quick replies), 帮助中心内容 (Markdown
    editor with a live preview that renders elements, never HTML), 插件中心
    (card grid and details Sheet), NodeX Agents, Ansible 机器 (visuals only),
    邀请码 (bulk copy and revoke), 访问组 (the group in a Sheet), and in the
    commercial edition 订单, 优惠券, 套餐, 支付 and 邀请返佣. Page titles
    follow the navigation (用户, 工单, 插件中心, 支付, 邀请返佣…).
  - Bulk actions without a bulk endpoint (ban users, revoke invite codes)
    call the existing per-item endpoint for each selected row.
  - `web/scripts/data-table-pages.mjs` lists the migrated pages; ESLint
    (`vue/no-restricted-html-elements`) and
    `src/__tests__/dataTableGuard.test.js` reject a bare `<table>` in them.
  - Library buttons, checkboxes, switches and chips no longer grow to 40 px
    on phones through the legacy global `button` rule; selected rows, the
    segmented tabs and the operation timeline badges reach 4.5:1.
  - Bundle: `UiDataTable` and its parts are a shared chunk of about 10 KB
    gzip; each migrated page changes by −0.6 to +1.4 KB gzip; the locale
    files grow by about 2 KB each.

- **Nodes: a list and a node page (UI redesign phase U7)**
  (`web/src/views/admin/Nodes.vue`, `NodeDetail.vue`, `views/admin/nodes/`;
  `docs/reference/frontend-design.md` "Node pages"). Same endpoints, request
  bodies, permission and edition checks; one new read of an existing route,
  `GET /admin/nodes/:id` (`getNode`), for the node page.
  - 节点 list on the list template: name and tags, address, protocol count,
    status (with runtime health and 本月超限), Agent version, load (CPU and
    memory of the last report, online nodes only), last heartbeat as a
    relative time; ID, parent, total traffic and monthly quota in the column
    settings. Server search and status chips (在线 / 离线 / 已停用 / 待激活,
    the API's `status`) and the page are in the URL. Headers and dates no
    longer wrap at 1440 px; phones get cards with status and heartbeat.
  - A row opens the new node page `/admin/nodes/:id` (`?section=`): back
    link, name, status, 编辑 and 同步并重载, then 概览 (health, traffic,
    settings) / 协议 / 凭据 / 部署 / 日志 / 危险区.
  - The seven dialogs became sheets and sections: add / edit node and the
    protocol editor are sheets (inline field errors); the protocol list and
    the logs are sections with `UiDataTable`; the registration key and the
    parent-node Ansible helper are sheets on the list and part of 部署; the
    template picker stays a small dialog.
  - 凭据 reads the node's API key only when asked (each read is audited as a
    reveal) and shows it masked with reveal and copy; the shared secret is
    still never shown. 危险区 disables or enables a node (the edit body with
    status 3 / 0) and deletes it after the name is typed.
  - The 3,272-line page is now 21 files, none over 480 lines; `admin.nodes`
    strings moved to `locales/modules/*/adminNodes.js`.

- **转发节点 on the list and detail templates (UI redesign phase U7)**
  (`web/src/views/admin/ForwardNodes.vue`, `AnsibleMachines.vue`,
  `NodeX.vue`, `LocalRuntime.vue`, `views/admin/forward-nodes/`;
  `docs/guide/flux-panel-clone.md`). Same endpoints, inventory scopes,
  system config keys, request fields and confirmations. Execution plane
  only: the Flux control plane (转发, 隧道, 限速) is untouched.
  - The four pages behind the sidebar item 转发节点 stay separate (NodeX and
    local Ansible are separate runtime paths with separate endpoints, see
    AGENTS.md) but share the header 转发节点 and a run-mode switch: NodeX
    拓扑 · Ansible 机器 · 本地运行时 · NodeX 运行时, and a link to NodeX
    Agents. The forward suite navigation (a control-plane control) no longer
    shows above these pages; the sidebar item 转发 leads back.
  - NodeX 拓扑: the node cards became a `UiDataTable` with server pages,
    type and reachability chips, the stats as a summary row and the
    actions in the row menu; the legacy rules are a second table with the
    user ID filter. Node, rule and connection-test forms use the Ui fields.
  - New detail pages `/admin/forward/nodes/:id` and
    `/admin/forward/ansible-machines/:id` (a row opens them): 概览 (status,
    traffic, last check result, sync, connection test), 配置 (the stored
    fields, the token only as 已设置) and 危险操作 (enable / disable, delete
    after typing the name); the section is kept in `?tab=`.
  - NodeX 运行时 and 本地运行时: grouped settings with a switch and Ui
    fields, the probes as grouped lists, copyable troubleshooting commands,
    the Doctor output and the latest jobs as a table.
  - `ForwardNodesI18n.vue` is gone: since the i18n change of April 2026
    `ForwardNodes.vue` only wrapped it; the page now lives in
    `ForwardNodes.vue` again. The NodeX node form no longer keeps the
    metrics port of the node edited before when it adds a new one.
  - Bundle (JS and CSS a route loads beyond the shell, gzip): NodeX 拓扑
    37.1 → 30.6 KB (no longer pulls the whole `@/ui` barrel), Ansible 机器
    17.3 → 20.8 KB, 本地运行时 7.5 → 28.1 KB and NodeX 运行时 5.8 → 23.9 KB
    (they now load the shared `UiDataTable`, section, switch and state
    chunks); the detail pages load 15.4 KB (node) and 11.1 KB (machine).

- **Forward suite redesigned (UI redesign phase U7, forward part)**
  (`web/src/views/admin/Forward.vue` + `views/admin/forward/`, `Tunnel.vue`,
  `LimitI18n.vue`, `ForwardWizard.vue`, `components/admin/ForwardSuiteNav.vue`;
  `docs/guide/flux-panel-clone.md`, `docs/reference/frontend-design.md`
  "Forward suite and the wizard template"). Flux-panel clone: visuals and
  interaction components only. Same endpoints, request bodies (including the
  order payload), fields, permission checks and flows; no runtime backend
  selector, runtime job table, installer or inventory control.
  - Sub-navigation: 流量转发 / 隧道 / 限速 are a segmented control, with
    快速配置向导 before it and NodeX 拓扑 / 更多 after it (same links and
    routes).
  - 流量转发: the direct view is a `UiDataTable` (search, tunnel filter,
    status chips, selection with a bulk bar for 恢复 / 暂停 / 导出 / 删除, the
    service switch in the row); the grouped view (user → tunnel) stays,
    behind a 直连 / 分组 switch. 编辑 / 诊断 / 删除 and the new 上移 / 下移 (the
    keyboard and touch alternative to the drag handle, same
    `forward/update-order` payload) are in the row menu; 导入 / 导出 in the
    page's "…" menu. The editor is a Sheet; the diagnosis is a timeline in
    a Sheet built from the existing `results[]`; a failed first load shows
    重试. `Forward.vue` went from 3 425 to about 1 900 lines (page-local
    table, grouped view, dialogs, and the pure helpers in `forwardModel.js`).
  - 隧道 and 限速: `UiDataTable` lists with editor Sheets (the tunnel
    diagnosis as a timeline), error states with 重试.
  - 快速配置向导: the wizard template, steps on the left, the form on the
    right, 上一步 / 下一步 at the bottom; the five steps, fields and API calls
    are unchanged; a generated node token is a copy field.
  - New `components/admin/forward/DiagnosisTimeline.vue`. Forward, Tunnel and
    LimitI18n join the `UiDataTable` guard list.
  - The rules table's 状态 column is one line: the service switch and one
    badge with the worst state (异常 / 同步失败 > 执行中 / 待下发 > 暂停 >
    已应用 > 正常); the other state and the runtime message are a tooltip on
    the badge (also in its accessible name) and a truncated second line on
    phone cards. Rows are 52–60 px again.
  - `UiDataTable`: the bulk bar stays under the overlays' layer and fades out
    while a modal Dialog or Sheet is open (`ui/composables/useModalOpen.js`).
  - `UiRadioGroup`: the radio no longer stretches to 40 / 44 px on phones
    through the legacy global `button` rule.

- **Settings, subscription groups, notifications and security (UI redesign
  phase U7)** (`web/src/views/admin/{System,Subscriptions,SubscriptionGroup,Notifications,Security,MFA}.vue`
  and their folders; `docs/reference/frontend-design.md` "Settings pages").
  Same endpoints, request fields, permission and edition checks.
  - 系统设置 on the settings template: a section list on the left (a list,
    then the section with a back link, on phones) and the section in the
    path, `/admin/system/:section` (通用, 转发运行时, 备份, 负载均衡,
    审计日志, 关于; `/admin/system` shows 通用). Each section loads its own
    data. Forms validate as you type; a 保存 / 放弃 bar floats up while
    they have unsaved changes, and leaving the section or the page asks
    first (`useUnsavedChanges`). The audit log (filters and page in the
    query), configuration keys, backups, load balancers and runtime jobs are
    `UiDataTable`s; load failures are error states with 重试 instead of empty
    lists. 关于 lists the same version and build rows as the account menu's
    关于 (`aboutRows` in `utils/systemInfo.js`). The runtime workbench (backend
    status, doctor, jobs, operator commands) stays here, not on the forward
    pages.
  - 订阅分组: the groups in a `UiDataTable` with their usage; a group page,
    `/admin/subscriptions/:id/:section`, with segmented tabs for 概览, 节点模板, 节点协议 (picker
    dialog), 成员 (counts: the API has no member list) and 订阅输出 (server
    preview in the new `UiCodeBlock`, copy and download).
  - 通知: e-mail (SMTP settings with the save bar and 测试发送), Telegram (bot
    with the save bar, webhook, send to one user or everyone, linked users,
    commands), templates and the send log in one page with segmented tabs,
    `/admin/notifications/:channel`. `/admin/telegram` redirects.
  - 安全: the MFA policy (now switches, ranges and the save bar) and the
    access groups as sections, `/admin/security/:section`; `/admin/mfa` and
    `/admin/access-groups` redirect. There is no third section because the
    API has no administrator tokens.
  - The sidebar's 系统 group is 系统设置, 安全, 通知; the command palette
    lists every section under its page, so 访问组 or 审计日志 are still
    found by name. The breadcrumb no longer repeats a group named like the
    page (用户 › 用户) and names the section (系统 › 系统设置 › 备份).
  - `UiGroupedListRow`: a row with only a control, and stacked fields on
    phones, take the full width.
  - `UiDataTable` columns take `nowrap`, `truncate` (ellipsis, full text in
    the cell's title), `minWidth` and `maxWidth`. The audit log keeps short
    columns on one line, labels known actions, modules and results
    (更新, 删除, 成功…), truncates the operator and clamps 内容 to two lines.
  - The subscription group page's section tabs are segmented, like the other
    detail pages.

- **Dashboard, 流量与监控 and 部署编排 (UI redesign phase U8)**
  (`web/src/ui/UiChart.vue`, `UiMetricCard.vue`,
  `web/src/views/admin/Dashboard.vue`, `Monitor.vue`, `Deployments.vue`,
  `views/admin/{dashboard,monitor,deployments}/`;
  `docs/reference/frontend-design.md` "Charts" and "Dashboards and
  monitoring (U8)"). Same endpoints, request bodies, permission and edition
  checks; no backend change.
  - `UiChart`: the one ECharts wrapper. Tree-shaken (`echarts/core` with
    line and bar series, grid, tooltip, legend, canvas), loaded on first
    use into the `echarts` chunk (about 180 KB gzip, was 374 KB), never in
    the entry chunk. The AnixOps Design theme comes from the tokens and
    follows light / dark (pure black) live; it resizes with its box; it has
    loading (delayed chart skeleton), empty and error (重试) states; the plot
    is `role="img"` with a summary, and 以表格查看 shows the data as a table
    that screen readers always read. `UiMetricCard`: label, big number,
    trend with a word, detail line and an optional token-coloured sparkline.
    Histoire stories and unit tests for both; `UiSkeleton` gains `chart`.
  - 仪表盘 on the dashboard template (plan §7.4): 用户 / 在线节点 / 今日流量 /
    待处理工单 cards (each opens its page), the 24-hour traffic chart, then
    需要处理 (offline nodes, tickets waiting for a reply, stalled traffic
    reports; pending orders in the commercial edition) and 最近操作 (the
    audit log). Each block loads, fails and retries on its own; 刷新 asks
    the dashboard API for fresh numbers.
  - 流量与监控 (`/admin/monitor/:section`) merges 实时监控, 小时流量 and
    转发可观测性: 实时节点 (the monitor WebSocket, now a `UiDataTable`), 用户流量
    (all users or one), 节点延迟 (the prober's node targets) and 转发
    (topology graph, ingress comparison, runtime jobs). The section is in
    the path and the time range (1 小时 / 24 小时 / 7 天 / 30 天) in `?range=`
    for the sections whose API takes one. `/admin/traffic-hourly` and
    `/admin/forward/observability` redirect; the menu has one 流量与监控
    entry and ⌘K lists its sections.
  - 部署编排: the page is split into page-local panels and
    `useDeploymentCenter.js`; topologies and node roles on `UiDataTable`;
    the node-role editor (`AssignmentDrawer`) is a `UiSheet`; the G6
    topology (`TopologyGraph.vue`, shared with 流量与监控) follows the theme
    live; the operation timeline shared with 插件中心 is a timeline list
    with state words instead of a bare table.

- **Performance budget and legacy CSS cleanup (UI redesign phase U9)**
  (`web/vite.config.js`, `web/src/i18n.js`, `web/src/locales/`,
  `web/src/utils/request.js`, `web/src/style.css`,
  `web/scripts/check-bundle-budget.mjs`, `web/bundle-budget.json`;
  `docs/reference/frontend-design.md` "Bundle" and "Styles"). No API,
  permission or edition change.
  - First-visit gzip size (JS and CSS, zh-CN): sign-in 278 → 115 KB, user
    home 289 → 168 KB, admin dashboard 307 → 237 KB (with its messages);
    axios (18 KB) now loads with the first request.
  - Locale messages are split into a core group and an admin group per
    language. Only the active language loads (en no longer fetches zh-CN
    as a fallback; `localeParity.test.js` keeps the keys equal); the admin
    group loads when an administrator is signed in.
  - The single `api` chunk is gone: API modules go with the routes that use
    them; Vue's `@vue/*` packages join `vue-vendor`; Reka UI is shared per
    route instead of one 52 KB `ui-vendor` chunk; the extension runtime
    loads with the first admin page; vue-i18n drops its legacy API.
  - `npm run bundle:budget` sums what the first visit to the sign-in page,
    the user home and the admin dashboard downloads, and checks every lazy
    chunk, against `web/bundle-budget.json` (sign-in 120 KB, the plan §13
    budget; admin shell and dashboard 250 KB; route chunks 80 KB). CI runs
    it after the build, and now runs ESLint and stylelint too.
  - `style.css` loses the pre-redesign variable aliases (`--primary-color`,
    `--text-color`, ...), the unused utility and page classes (`.card`,
    `.tabs`, `.grid-*`, `.page-toolbar`, ...), the phone rule that set every
    button to 40 / 44 px and the 14 px phone root size. What remains is the
    element baseline and the classes signed plugin WebUI bundles render
    (`.btn`, `.data-table`, `.empty-state`, ...). The stylelint rules are
    errors now and reject the removed variables.

- **Mobile polish, accessibility to zero, visual regression baseline and
  page follow-ups (UI redesign phase U9, polish)** (`web/src/ui/`,
  `web/src/views/`, `web/src/components/`, `web/e2e/`,
  `web/playwright.visual.config.js`, `.github/workflows/ci.yml` job
  `frontend-visual`, `.github/workflows/frontend-visual-baselines.yml`;
  `docs/reference/frontend-design.md` "Accessibility and visual regression
  tests (U9)"). Same endpoints, request bodies, permission and edition
  checks; no backend change.
  - Every admin and user route swept at 390 and 360 px with touch
    emulation, light and dark: no horizontal scroll; every control is a
    44 px touch target on coarse pointers (an `::after` hit area where the
    look stays: buttons, close buttons, switches, segmented tabs and
    controls, locale options, data-table card titles, back links, suite
    and mode navs, dashboard and help links); medium fields are 44 px tall
    there; tab rows that do not fit fade on the clipped edge and keep the
    active tab in view (subscription group tabs at 390); the forward
    wizard footer clears the home indicator.
  - Accessibility: axe finds no serious or critical issue on 23 admin and
    user screens in both themes at 1440 and 390 px, and the moderate ones
    found are fixed (the admin sidebar is a labelled complementary
    landmark; search fields, table pagination and the traffic summary
    carry their own names; heading levels on the forward node page). Charts
    and topology graphs turn their animation off under
    `prefers-reduced-motion`. `web/e2e/a11y.spec.js` (`@axe-core/playwright`,
    a dev dependency) runs in the Frontend Build job and also checks the
    skip link, landmarks, one `h1` and focus return after a dialog.
  - Visual regression: 28 full-page screenshots of 12 key screens with the
    API mocked, a fixed clock, UTC, English and no animation, compared in
    the official Playwright image by the new Frontend Visual Regression job;
    `npm run test:visual` / `test:visual:update` run the same image locally
    with docker, and the Frontend Visual Baselines workflow regenerates them
    without docker.
  - Admin lists keep search, filter chips and page in the URL query (plan
    §9): users, orders, tickets, plugins, agents, coupons and invite codes,
    as nodes already did (`useListQuery`).
  - 部署编排 is the page title in both locale layers; its tab bar is a
    segmented `UiTabs`; the topology workspace's pickers are `UiSelect`; the
    node config and deploy previews use `UiCodeBlock` (new `copyLabel`,
    `copyDisabled`); the NodeX and local runtime pages use the settings
    save / discard bar with the leave prompt.
  - 转发 says when the runtime is nftables / Ansible that Primary / Backup
    and Hash use only the first target and speed limits are not enforced.
  - Safe areas: `viewport-fit=cover`, and the admin top bar and drawer, the
    user bar and tab bar, sheets, the wizard footer and `body` (landscape)
    pad themselves with `env(safe-area-inset-*)`; checked on an emulated
    iPhone 13 with a notch. The skip link is a 44 px target.
  - Known follow-ups: an open action menu sits outside the landmarks (axe
    "region", moderate); the plugin drawer's target tabs move to `UiTabs`;
    the topology workspace's text inputs move to `UiTextField`.

- **CI: shorter critical path** (`.github/workflows/ci.yml`,
  `config/scripts/classify_changes.py`, `config/scripts/plan_test_shards.py`;
  AGENTS.md "Job graph"). Not user-facing. No test is dropped and the
  required check names are unchanged.
  - The Go tests run once, in "Backend Tests (1/3)" to "(3/3)", balanced by
    measured time (`-p=4`; `internal/kernelnodeops` runs alone afterwards);
    "Backend Tests" stays the required check, fails unless every package
    ran exactly once, and merges the coverage. "Go Quality Gates" keeps only
    the static gates. The PostgreSQL package tests run in four shards, each
    with its own PostgreSQL.
  - "Build Smoke Images" builds the Control and identity-platform images
    once (buildx GitHub Actions cache) for "Docker Build Smoke" and
    "Kubernetes Smoke", which no longer rebuild or wait for each other or
    for the Go jobs (a 24-minute serial chain before). "Smoke Tests" and
    "E2E Tests" start at once. The edge publish keeps its gates, now named
    explicitly.
  - The Go race detector (about 28 minutes) runs only nightly and on manual
    runs, with a 40-minute timeout, and no release job waits for it
    (`check_release_workflow.sh` updated).
  - A pull request that changes `ci.yml` only inside class-gated jobs runs
    those classes instead of the full lane; other `.github/` files no
    longer force the full lane, `.github/actions/` still does.

### Fixed

- **CI: the live Control WebUI E2E login retries on 429** (`web/e2e/support/live-control-machine-telemetry.mjs`). The public route limiter is per IP and shared with the browser under test, so a burst of page requests could fail the login; it now waits for `Retry-After` and retries within its deadline. Not user-facing.

- **nftables forwards count traffic in both directions, support IPv6, and
  move to an `inet` table** (`nftables_ansible` backend;
  `config/deploy/ansible/playbooks/forward_*_nftables.yml`, new
  `playbooks/files/v2b_forward_nft.sh`, `internal/service/forward_nftables_plan.go`,
  `forward_ansible_stats_worker.go`; upgrade notes in `docs/UPGRADE.md`).
  **Upgrade-impacting:** traffic numbers, and with them quota use, rise to
  the real values.
  - Traffic was counted on the NAT chain, which sees only the first packet
    of each connection, and download was always 0. A `forward` hook chain
    now counts every packet into two named counters per forward and
    protocol: conntrack original direction as upload, reply direction as
    download (the gost path's `u`/`d`, with the same ratio and one-way /
    two-way billing). The counters survive re-apply and pause; the stats
    playbook prints both, and the worker keeps them on their own traffic
    cursor (`nftables_ansible:ct`) so the switch from the old counter is not
    read as a reset.
  - The table is `inet v2b_forward` (was `ip v2b_forward`). IPv6 targets
    (`[v6]:port`) and IPv6 listen addresses work, with IPv6 masquerade;
    target lists with both families are balanced per family. IPv6
    forwarding is enabled only when a forward has an IPv6 target. A forward's
    first apply after the upgrade removes it from the old table in the same
    nft transaction; the old table goes with its last forward. Pause and
    delete clean both tables.
  - Each apply is one atomic `nft -f` transaction, and the panel renders the
    ruleset (validated targets and interface names). `round`/`rand` over
    several targets did not load before (a `vmap` cannot hold `dnat`); they
    now jump to one chain per target. Changing a tunnel's protocol or a
    forward's targets no longer leaves the old protocol's or targets' rules
    behind.
  - The stats playbook printed its lines only as task stdout, which the
    default Ansible callback does not show; a debug task prints them now,
    and the worker reads both forms.
  - Documented: `fifo` (主备) and `hash` use only the first target on this
    path, and speed limits are not enforced on it
    (`docs/guide/forward-tunnel-runtime-ops.md`).
- GBK mojibake (UTF-8 once decoded as GBK and saved again) is repaired in
  `internal/handler/{agent,invite,telegram}.go`, `internal/middleware`,
  `internal/database` and `internal/service/service_test.go`, with the line
  breaks and separators the lost bytes had swallowed. Four API error
  messages read correctly again (`缺少 API Key`, `API Key 无效`,
  `节点已被禁用`, `权限不足`). Regenerated Swagger: Chinese summaries and
  tags are readable, and the agent heartbeat and WebSocket, admin execute and
  Telegram user-notify operations get the tags their merged annotations had
  lost. `docs/DEPLOYMENT.md` loses its BOM. A new gate,
  `config/scripts/check_mojibake.py` (CI "Documentation Sync
  Check", so it runs on every pull request) rejects GBK mojibake runs,
  `U+FFFD`, private-use characters, BOMs and non-UTF-8 text in tracked files.
- Flux clone docs (`docs/guide/flux-forward-contract.md`,
  `docs/guide/flux-panel-clone.md`) no longer say forward create, update,
  delete, pause and resume are "mainly DB-layer": each runs
  `syncForwardRuntime` on the selected backend.
- The legacy literal translator (`web/src/utils/legacyI18n.js`) wrote the
  first text it saw back over later updates, so labels that change in place
  (a copy button turning into "已复制", a form switching to registration)
  snapped back. It now treats any value it did not write as the new source.
- Vue Router no longer warns about the unnamed empty-path child of the
  `admin` route (now `admin-index`).

### Security

- **Self-service subscription reset re-authenticates.**
  `POST /api/v2/user/subscription/reset` asks for the current password, or
  with two-step verification on, a TOTP or recovery code. Three attempts
  that check a credential per user and hour, then `Retry-After`. It is
  audited like the administrator's reset, as `user` / `reset_subscribe`,
  without the request body (it holds the credential).

## 4.1.0-rc.4 - 2026-10-02

4.1.0-rc.4 is the fourth 4.1.0 release candidate and the **UI redesign
preview**: the web app adopts AnixOps Design v1.0.2 (new colours, type, brand
mark, favicon and app icons, a pure-black dark mode), gets new admin and user
shells (frosted sidebar regrouped by object, a `⌘K` / `Ctrl+K` command
palette, an account page, 404 and 无权限 pages), and replaces every browser
`alert`/`confirm`/`prompt` with in-app toasts and dialogs. **For users:**
language and theme (now with "跟随系统") live in the account menu, and the user
bar becomes a bottom tab bar on phones. **For admins:** the sidebar groups are
概览, 用户, 网络, 扩展, 系统 (and 商业 in the commercial edition); the version
line moved to 账户菜单 → 关于; reversible actions (ban, gateway on/off, removing
a group or member) happen at once with 撤销 for 5 s instead of an "are you
sure?"; deleting a node, NodeX forward node or Ansible machine asks you to type
its name; a Telegram broadcast now asks first. Administrators can also
**generate and revoke invite codes in every edition** (用户 → 邀请码); the new
routes are served by `identity-platform`, so **install this release's
`identity-platform` package** with Control. **What did not change:** page
bodies (the fields, tables and flows inside each page), the existing API
and page routes (only the three invite-code routes are new), the database
schema, the forward suite's flows and `config/editions.json`. The new
assets have new hashed names, so a proxy or CDN that caches `index.html`
aggressively must be purged. `docs/UPGRADE.md`, "Upgrading From 4.1.0-rc.3 To
4.1.0-rc.4", has the checklist.

### Changed

- **The web UI adopts AnixOps Design v1.0.2** (UI redesign phase U1,
  `docs/reference/frontend-design.md`). Colours, type, radii, shadows,
  favicon and app icons change.
  - **Vendored design system.** `web/src/design/` holds `tokens.css`, the
    mark, wordmarks, favicon and PWA icons, and self-hosted Inter (Latin
    subset, `font-display: swap`), copied unmodified from
    `AnixOps/AnixOps-design` at `v1.0.2`. `npm run design:sync -- --tag
    <tag>` updates them; `npm run design:check` (Frontend Build CI job,
    offline) compares them with the SHA-256 manifest. The mark and wordmark
    are not MIT: all rights reserved, AnixOps products only
    (`web/src/design/LICENSE-BRAND.md`).
  - **Theme.** Light by default, follows `prefers-color-scheme` until the
    user picks a theme, and `data-theme` overrides it; dark is pure black
    with `#1C1C1E` cards. The accent moves from `#0064FA` to `#4F5BE8`
    (dark `#818CF8`, filled buttons `#5B63E6`).
  - **Legacy bridge.** Every pre-redesign variable (`--primary-color`,
    `--surface-color`, `--text-*`, the admin sidebar set, ...) is now an
    alias of a token, and the global `.btn`, `.card`, `.data-table`,
    `.tabs` and form classes are restyled through tokens: pill buttons,
    10/14/20 px radii, hairline separators.
  - **Brand.** The admin sidebar, user header and login page show the
    AnixOps mark lockup ("AnixOps" + "Control") instead of the text and
    icon placeholders. The browser tab, home-screen icon and web app
    manifest use the AnixOps icons; `theme-color` follows the theme.
  - **Charts.** The hourly traffic and observability charts and the
    topology graph take their colours from the chart tokens and re-theme
    when the theme changes.
- **New navigation: admin and user shells rebuilt** (UI redesign phase U3,
  `docs/reference/frontend-design.md` "App shell").
  - **Admin sidebar** regrouped by object: 概览, 用户, 网络 (节点, 转发,
    转发节点, NodeX Agents), 扩展, 系统, and 商业 in the commercial edition
    only. Light frosted material (dark in dark mode), the selected page a
    rounded fill with an accent icon, ↑/↓ between links, and a toggle that
    collapses it to an icon rail (remembered). Below 834 px it is a modal
    drawer. Everything it shows comes from one menu config
    (`web/src/navigation/menu.js`) that merges the built-in items, the
    edition, permissions and plugin menus (`services` and `operations` under
    扩展, `system` under 系统).
  - **Top bar**: breadcrumb, and a search button that opens the new command
    palette (`⌘K` / `Ctrl+K`): jump to any page the admin can see, open the
    existing create flows (添加节点, 添加用户, 转发快速向导), switch appearance
    or language, and find users by email. The ticking clock and the fixed
    subtitle are gone; admin content keeps to 1280 px (1440 px for wide
    table pages).
  - **Where things moved.** Language and theme are in the account menu
    (avatar at the bottom of the sidebar; in the top bar on phones), with a
    new "跟随系统" (system) choice; the sidebar's second language switcher and
    the header theme toggle are gone. The version and build line moved from
    the sidebar to 账户菜单 → 关于.
  - **Forward suite**: its sub-navigation (快速配置向导, 流量转发, 隧道, 限速,
    NodeX 拓扑, 更多) now appears once, as a segmented strip at the top of
    every `/admin/forward*` page, instead of both in the sidebar and inside
    four pages. Routes and the seven legacy redirects are unchanged.
  - **User shell**: a 48 px frosted bar with centred links (概览, 订阅, 帮助中心,
    工单, 账户) and the account menu; below 834 px a bottom tab bar with
    safe-area padding replaces the side drawer and the text icons.
  - **New pages**: 账户 (`/user/account`, `/admin/account`: profile,
    two-factor authentication on the existing `/user/mfa/*` endpoints,
    language, appearance), 404 for unknown paths, and 无权限 when a signed-in
    user who is not an administrator opens an admin page (it used to
    redirect silently to the user dashboard). `/admin` and `/user` open
    their dashboards.
  - Pages fade in (240 ms, 8 px rise; fade only under reduced motion); going
    back restores the list's scroll position. The shells load after sign-in,
    so the login page stays at 112 KB gzip.
- **Browser pop-ups replaced by in-app toasts and dialogs** (UI redesign
  phase U4, `docs/reference/frontend-design.md` "Feedback and dialogs in
  pages"). No admin or user page opens the browser's `alert`, `confirm` or
  `prompt` any more, and every hand-rolled pop-up window is the shared
  dialog or side sheet: same fields, buttons and API calls.
  - **Results** appear as a toast at the bottom (success disappears after
    3 s; errors stay until closed). Errors in a form stay in the open
    dialog, next to the field or above its buttons, instead of a pop-up
    that closed the form's context.
  - **Undo instead of "are you sure?"** where the action has a real
    inverse: banning or unbanning a user, enabling or disabling a payment
    gateway, deleting the Telegram webhook, removing a group from a plan,
    removing a member or plan from an access group. The action happens at
    once and the toast offers 撤销 for 5 s.
  - **Confirmations** for irreversible actions name the object and say what
    happens, with a red button named after the action (「删除节点」, not
    「确定」); a failure is shown inside the confirmation. Deleting a node, a
    NodeX forward node or an Ansible machine now asks you to type its name.
    Sending a Telegram broadcast now asks first.
  - **Dialogs** trap focus, close with Esc and return focus to the button
    that opened them, are named for screen readers, follow dark mode, and
    form dialogs fill the screen on phones. Details open as a side sheet (a
    bottom sheet on phones): a user's 30-day traffic, order and
    payment-record details, tickets, a node's protocols, plugin details and
    deployment assignments.
  - **Forward suite** (转发, 隧道, 限速, NodeX 转发节点, Ansible 机器): visual
    change only; flows, including the second confirmation before a forward
    force delete, are unchanged. Their result banners became toasts, so a
    message is no longer hidden behind an open dialog.
- **Administrators manage invite codes in every edition** (owner decision
  2026-10-01; `internal/handler/invite_codes.go`,
  `internal/service/invite_code_admin.go`, `docs/UPGRADE.md`). Invite codes
  are registration control, so the community edition keeps them; the
  commission, withdrawals, invite statistics and configuration stay with
  the commercial `affiliate` package. Install this release's
  `identity-platform` package: it serves the new routes.
  - **Codes made here belong to no user**: they admit a registration and
    attribute no referral, and do not count toward a user's `code_count`
    limit. The user's own generation (affiliate), its limit and its
    advisory lock are unchanged.
  - **Bridged.** The identity-platform host relays the new routes to the
    kernel's handler (`bridgedRoutes`), like every route whose table only
    Control reads: `v2_invite_code` is consumed by registration inside
    Control. The v2 catalog grows to 295 routes (91 bridged, 173
    native-flagged, 31 kernel-owned); `config/editions.json` is unchanged.
- **Frontend lint.** `no-alert` and the legacy `.modal*` classes are ESLint
  errors, and `npm test` fails on a native dialog or `.modal-overlay`; the
  global `.modal*` CSS and `useModalFocus` are removed. `npm run
  lint:styles` (stylelint) still only warns about colour literals and font
  sizes or radii off the token scale.

### Added

- **Admin invite-code routes and page**, owned by `identity-platform`
  (which owns registration and ships in every release):
  - `GET /api/v2/admin/invite/codes` (every code, newest first, `status` =
    `unused`, `used` or `expired`, paged), `POST /api/v2/admin/invite/codes`
    (`count` 1-50, optional `expire_days`: empty uses the configured
    `code_expire_days`, `0` never expires) and
    `DELETE /api/v2/admin/invite/codes/:id` (revokes an unused code; a used
    code is kept as the record of who registered with it). Panel envelope;
    errors are `code: -1` answers.
  - A "邀请码 / Invite codes" admin page (`/admin/invite-codes`, under 用户
    in both editions) generates, lists, filters, copies and revokes codes
    and says whether registration requires one; in commercial it links the
    Invite Rewards page, which is unchanged.
- **Web component library** (UI redesign phase U2, `web/src/ui/`,
  `docs/reference/frontend-design.md` "Components"), used by the new shells
  and dialogs; page bodies migrate to it in later phases.
  - Built on Reka UI 2.10.5 (headless; pinned) with our own scoped CSS on
    AnixOps Design tokens only: Button, IconButton, Field, TextField,
    Textarea, PasswordField, NumberField, Select, Combobox, Switch,
    Checkbox, RadioGroup, SegmentedControl, Tabs, Dialog, ConfirmDialog
    (typed-name variant for destructive actions), Sheet (right drawer,
    bottom sheet below 834 px), Toast, Badge and StatusDot (one status
    map), EmptyState, Skeleton, CopyField, PageHeader, Card, Section and
    GroupedList. Keyboard operable, announced correctly, token focus
    ring, reduced motion, light and dark, 390 px.
  - Composables: `useToast()` (success 3 s, errors persistent, undo 5 s,
    one live region, F8), `useConfirm()` (a promise instead of
    `confirm()`), `useFormat()` (bytes, rates, durations, money, numbers,
    dates, relative times on Intl and the current locale; `formatBytes`
    matches the page copies, `{ precision: 1 }` for hero numbers),
    `useDelayedLoading()` (the 300 ms rule).
  - Built-in strings in `zh-CN` and `en` under `ui.*`.
  - Histoire 1.0.0-beta.1 documents every component (`npm run story:dev`,
    `npm run story:build`), with the vendored tokens and a dark-mode
    toggle. `package.json` overrides Histoire's `vite` peer range (^7) to
    the project's Vite 8.
  - `reka-ui` and its helpers build into their own `ui-vendor` chunk.

### Fixed

- Web app, found while moving pages to the shared dialogs (U4): the forward
  import hint and the notification template hint lost text to i18n
  placeholders; the payment gateway config example logged errors;
  Subscriptions' protocol-pool checkboxes did nothing and its icon buttons
  had no names; a failed subscription cache refresh reported success; the
  plan group picker could not be used from the keyboard; several dialog
  labels were not tied to their fields.
- Component library: a dialog stays within the screen width on phones; a
  scrolling dialog body with read-only content can be scrolled from the
  keyboard; the select placeholder and the `danger-soft` button meet 4.5:1
  contrast.
- The affiliate invite-code parity test no longer fails when a 30-day expiry
  crosses a daylight-saving change in the machine's local zone: it compares
  expiries with the same calendar arithmetic as the handlers
  (`time.Now().AddDate`). Test code only.

## 4.1.0-rc.3 - 2026-10-01

4.1.0-rc.3 is the third 4.1.0 release candidate. **Two changes need action
before upgrading.** Control now runs as the **community edition** by
default: an install that uses payments, orders, coupons, plan purchase or
the invite commission must set `app.edition: commercial`
(`ANIX_CONTROL_APP_EDITION=commercial`) first, or those routes, including
payment callbacks, answer `404`; the release no longer ships the
`affiliate`, `order` and `payment` packages, so a commercial install keeps
the versions it has or builds them with
`packages/shared/build_package.py --all --edition commercial` until a
commercial channel exists. And forwarding headers are now trusted only
from `server.trusted_proxies` (default loopback only): list every reverse
proxy that is not on the same host, or links come out as `http://` or an
internal address and logs show the proxy's IP. The release page shrinks
from 104 assets to 18, with the packages in one signed archive;
`scripts/install.sh` is unaffected. Phase P3 of the node credential split
(finalize and unsplit) ships, off by default: upgrading changes no table's
phase. `docs/UPGRADE.md`, "Upgrading From 4.1.0-rc.2 To 4.1.0-rc.3", has
the checklist.

### Security

- **Forwarding headers are trusted only from configured reverse proxies**
  (`internal/requestorigin`, `docs/UPGRADE.md`, `docs/DEPLOYMENT.md`
  section 6.1). Control took the request's scheme and host from
  `X-Forwarded-Proto`/`X-Forwarded-Host` sent by any client, and built links
  from them.
  - **Affected.** Every deployment a client can reach directly, not only
    through its proxy: a published port, a LoadBalancer or NodePort
    Service, a peer in the same network. Up to 4.1.0-rc.2.
  - **What an attacker could do.** Make Control emit links to a host of
    their choosing: the clean agent install script's panel URL (when
    `forward_runtime.clean_agent.public_url` is unset), subscription links
    (when no subscription domain is set), the default Telegram webhook URL,
    and the `request_scheme`/`request_host` package hosts receive. A shared
    cache or a victim's request carrying the header then hands out a script
    that downloads from the attacker's panel. HSTS could also be forced on a
    plain-HTTP origin. The client IP behind rate limits, login throttling and
    audit logs could be set with `X-Forwarded-For` from any private address
    (the old default list), and from any client on routes bridged to legacy
    handlers, whose engine trusted every proxy.
  - **Now.** `X-Forwarded-Proto`, `X-Forwarded-Host`, `X-Forwarded-For` and
    `X-Real-IP` count only when the TCP peer is in `server.trusted_proxies`
    (`ANIX_CONTROL_SERVER_TRUSTED_PROXIES`), for the links and for gin's
    `ClientIP()` alike. Otherwise the connection decides: https over TLS,
    the `Host` header, the peer address. The forwarded host must be a valid
    `host[:port]` and the scheme `http` or `https`; the last value (the
    nearest proxy's) is used. A configured public address still wins:
    `forward_runtime.clean_agent.public_url`, `app.subscribe_domains`, a
    webhook `url`. The kernel resolves the origin once and passes no
    forwarding header to package hosts or bridged handlers; the notification
    package no longer reads `X-Forwarded-Proto`. The UI server's `/api` proxy
    replaces a client's forwarding headers with what it resolved, and sends
    the public host as `Host`.
  - **Supersedes** two 4.1.0-rc.2 entries (Added, the native
    notification and forward-agent routes): the native
    `POST /api/v2/admin/telegram/webhook` no longer honours
    `X-Forwarded-Proto` itself, and `GET /api/v2/forward-agent/install.sh`
    falls back to the origin resolved as above, not to any request's
    scheme and host.
  - **Default** `127.0.0.1/32,::1/128` (was `127.0.0.1` plus `10.0.0.0/8`,
    `172.16.0.0/12` and `192.168.0.0/16`); an empty list trusts none; an
    invalid entry stops startup. The Compose example keeps the Docker bridge
    range for a proxy on the host; the Helm chart keeps the private ranges
    for the ingress controller, to be narrowed to its pod CIDR.
  - **Operators must** add a reverse proxy that is not on the same host (or
    container) to `server.trusted_proxies` before upgrading, keeping
    loopback; otherwise links come out as `http://` or an internal address
    and logs show the proxy's IP. Also set the public addresses above.

### Changed

- **Community edition by default (`app.edition`,
  `ANIX_CONTROL_APP_EDITION`). BREAKING for installs that sell plans.**
  Control now ships as the `community` edition; `commercial` restores every
  commercial feature exactly as in 4.1.0-rc.2. **An install that uses
  payments, orders, coupons or the invite commission must set
  `app.edition: commercial` before upgrading** (`docs/UPGRADE.md`).
  - **Hidden in community.** Every `/api/v2` route of the `order`,
    `payment` (all gateways, x402, Stripe, PayPal, epay, USDT, and their
    callbacks and webhooks) and `affiliate` packages, plus the user's plan
    list (`GET /api/v2/user/plan`), answers `404`
    `{"error":{"code":"package_route_not_found",...}}`, the same body as an
    `/api/v2` path that does not exist. One table lists them
    (`config/editions.json`), and one filter in the router applies it
    (`internal/router/edition.go`, `internal/edition`).
  - **Plans become free subscription templates (订阅模板).** Administrators
    still create, edit and assign them, and they keep mapping users to
    subscription groups; the admin page hides prices and calls them
    subscription templates (the administrator's user list too: its plan
    column reads "Subscription template"), and a stored price is sent back
    unchanged.
  - **Web app.** The user menu drops Plans and Orders; the admin menu drops
    Orders, Coupons, Invite and Payment, the user balance field, the
    revenue and order cards on the dashboard, and the extension menus of
    the hidden packages; their routes redirect to the dashboard. One
    composable decides (`web/src/composables/useEdition.js`), fed by the
    new public `GET /api/v4/public/config` (edition, hidden packages,
    registration settings). Registration shows the invite-code field only
    when `auth.registration.require_invite` is on.
  - **Release packages.** `packages/shared/build_package.py --all` builds
    the community set by default (15 packages, without `affiliate`,
    `order` and `payment`); `--edition commercial` builds all 18. The
    release builds the community set, so the packages archive below holds
    15 packages and **commercial packages are no longer published**: build
    them with `--edition commercial` until a commercial channel exists.
  - **x402 is never enabled by default.** `GET /api/v2/payment/methods`
    reported x402 as enabled when no payment method was configured; it is
    now enabled only by an enabled x402 payment configuration, in either
    edition, and `POST /api/v2/payment/x402/create` refuses with
    `gateway is disabled` (the disabled-gateway answer) without one.
- **The release page ships 18 assets instead of 104**
  (`.github/workflows/ci.yml`, `packages/shared/build_package.py`,
  `docs/RELEASING.md`, `docs/UPGRADE.md`).
  - **Packages: one signed archive.** `anix-control-packages-<version>.tar.gz`
    holds every released package's `.anxp`, `.manifest.json`,
    `.manifest.sig` and `.sbom.spdx.json` (the community set, see above),
    plus one `official-public-key.pem`.
    `anix-control-packages-<version>.tar.gz.sig` is the Base64 Ed25519
    signature of the archive, made with the package signing key by the same
    `openssl` step as each manifest signature. `RELEASE_MANIFEST.json` lists
    every package under `packages` (id, version, `.anxp` size and SHA-256,
    manifest SHA-256), and `SHA256SUMS.txt` covers the archive and its
    signature. The release job verifies the signature and every package in
    the archive (`build_package.py --verify-release-archive`).
  - **Getting a package now:** download the archive, its `.sig`,
    `official-public-key.raw` and `SHA256SUMS.txt`, check the signature
    against the pinned root with `openssl pkeyutl -verify -rawin`, then
    `tar -xzf anix-control-packages-<version>.tar.gz --strip-components=1
    --wildcards '*/<plugin-id>-<version>.*'`. The exact commands are in
    `docs/UPGRADE.md`, "Getting A Package From The Release".
  - **Removed assets:** the 18 per-package `.public-key.pem` files (all the
    same official key), the per-package `.anxp`, manifest, signature and SBOM
    assets, and `anix-control-frontend.zip` (nothing consumed it;
    `anix-control-frontend.tar.gz` stays).
  - **Kept:** the six binaries, `anix-control-frontend.tar.gz`,
    `SHA256SUMS.txt`, `RELEASE_MANIFEST.json`, `RELEASE_NOTES.md`,
    `docker-image.txt`, `official-public-key.raw`, the source SBOM, and the
    `identity-platform-<version>` `.anxp`, `.manifest.json` and
    `.manifest.sig`: the frozen `scripts/install.sh` downloads that trio by
    name, so it keeps working unchanged.

### Added

- **Node credential split, phase P3: finalize and unsplit (NO-9)**
  (`internal/nodesecrets`, `docs/architecture/node-ops-service.md`
  section 4.3, `docs/UPGRADE.md`). It completes phases P1 (dual-write and
  backfill) and P2 (dual-read) of 4.1.0-rc.2. Off by default: nothing runs
  finalize, and every table stays in its phase after the upgrade.
  Production finalize needs the owner's approval and a staging rehearsal
  (D6).
  - **`anix-control node-secrets finalize -confirm <table|all>`** needs
    phase `dual_read` and a matching `verify` at most an hour old. It
    rewrites the legacy secret columns in batches, one transaction each:
    `!moved:<row id>` in every credential column (unique per row, so no
    unique index collides; a row already holding another row's tombstone
    stops the batch), an empty key hash, and the masked document in every
    JSON column. It resumes when run again, and is audited.
  - **After finalize** the readers read the new tables only and never fall
    back; the writers' `Sync` writes tombstones; `verify` compares by
    presence. A binary reading the legacy columns fails closed.
  - **`unsplit -confirm`** writes every secret back byte for byte (the
    original JSON documents are kept for it), returns the table to
    `dual_read`, drops the views that wait for finalize, and verifies. It
    refuses a table a package adopted unless `-adopted-ok`.
  - **Conditional adoption and views.** A manifest may declare
    `kernel.storage.adopt:` for `v2_node`, `v2_node_protocol` and
    `v2_forward_node`; the lease honours it only once the table is
    finalized. The views `kapi_node_public_v1`,
    `kapi_node_protocol_public_v1`, `kapi_node_credential_status_v1`,
    `kapi_registration_key_v1`, `kapi_forward_clean_agent_v1` and
    `kapi_wireguard_peer_v1` are created only after finalize and show no
    moved column. `GetCapabilities.tables` answers each table's phase.
  - **The last readers moved.** The forward node inventory asks whether a
    node has a token through the split (a live credential row since
    `dual_read`); the default registration key from the environment, the
    diagnosis scrubber and the forward node update's token-change check
    read through it too.
  - **Static gate** `config/scripts/check_moved_columns.sh` (CI): no kernel
    read of a moved credential column outside `internal/nodesecrets`, but
    for reasoned exceptions.

### Fixed

- Tests: the node gRPC listener's binding tests read a refused stream's status from `Recv` when `Send` returns `io.EOF`, instead of failing intermittently with `Unknown`.
- Tests: the bridge contract tests' SQLite databases use `_txlock=immediate` and are closed, waiting for every connection, before their temporary directory is removed, instead of failing intermittently with "directory not empty". Both had stopped the 4.1.0-rc.2 release run.

## 4.1.0-rc.2 - 2026-10-01

4.1.0-rc.2 is the second 4.1.0 release candidate. It brings thirteen
security fixes, mostly in how nodes and agents authenticate and in what
administrator answers reveal, and lands the kernel side of node
operations: the binding KernelNodeOps contract with its executors (NO-1 to
NO-8), the node credential split (phases P1 and P2), sealed secret handles
at the v2 gateway, Agent PKI, and configuration, users and reports on the
Agent Control stream (A2-1 to A2-5). The new features are opt-in and
additive on the wire; new tables are created at start and no existing
table is altered. Before upgrading, give every caller of the node gRPC
listener a node key or `grpc.api_token`, update API clients of the
administrator's user and order lists and of masked secrets, and review
users' legacy forward rules, forward targets and clean agent bindings, and
paid payments with a pending order. After upgrading, disable again any node
an agent had re-enabled, set the API port of forward nodes without one,
then run `anix-control node-secrets backfill` and `verify`.
`docs/UPGRADE.md`, "Upgrading From 4.1.0-rc.1 To 4.1.0-rc.2", has the
checklist. Upgrade the forward package before plan, and affiliate before
identity-platform.

### Security

- The node gRPC listener no longer lets in callers without a node key when
  `grpc.api_token` is empty, the default. It accepted any `authorization`
  header, so anyone who reached port 50051 could read every node's
  configuration and protocol keys (`NodeService.GetConfig`), every user's
  UUID (`UserService.GetUsers`), and report traffic, status, online users and
  logs for any node. See `docs/UPGRADE.md`.
  - **Affected.** Every build up to 4.1.0-rc.1 that ran the node gRPC
    listener (`grpc.enabled`: on, bound to 127.0.0.1, in
    `config.yaml.example`; off in `config.prod.yaml` and the Helm chart)
    where untrusted callers could reach port 50051. With `grpc.api_token`
    empty, the default, any caller was let in; whatever the token, any node
    key acted for every node and a disabled node's key still worked. Every
    transport's heartbeat re-enabled a disabled node in every deployment.
  - Without credentials only `HealthService` and `NodeService/Register`
    answer. A node authenticates with its API key (`x-api-key` and
    `x-node-id`); `grpc.api_token`, when set, is the administrator's token.
  - A node key now acts only for its node. `GetConfig`, `ReportStatus`,
    `StatusStream`, `ReportLogs`, `GetUsers`, `ReportTraffic`,
    `ReportOnline`, `TrafficStream` and `OnlineStream` compare the request's
    `node_id` with the authenticated node and answer `PermissionDenied` (a
    stream ends) when they differ; one node's key read another node's
    configuration and users. The interceptors record the authenticated node
    in the call's context for the handlers. `grpc.api_token` acts for any
    node.
  - The listener's JWT path accepts only an administrator's JWT. The server
    never configures its secret, so it is unused; a user's login JWT would
    have read node configurations.
  - A disabled node's key is refused (`PermissionDenied`), as the HTTP node
    API and the Agent control stream refuse it; a status stream open when
    the node is disabled ends at its next report.
  - Heartbeats no longer re-enable a disabled node. gRPC config fetches and
    reports, UniProxy polling, the agent WebSocket and the agent HTTP routes
    set the node online, which undid an administrator's disable while its
    agent ran. They still record `last_check_at` and set a pending or offline
    node online, and the administrator's node list shows a disabled node as
    disabled.
- UniProxy over HTTP refuses a disabled node. A node an administrator
  disabled kept polling its configuration and users over
  `/api/v1/server/UniProxy/*` (and the `/api/v2` alias), so disabling a
  node did not stop it serving. `NodeAuth` now answers 403
  (`{"error":"node disabled"}`) before the heartbeat, as the HTTP node API
  and the gRPC listener do.
  - **Affected.** Every build up to 4.1.0-rc.1 with nodes that poll UniProxy
    (V2bX, XrayR): a disabled node kept its configuration and users.
- SQL logs no longer contain the values bound to statements. With
  `database.log_level: info`, the example configuration's level, GORM logged
  every statement with its values: node API keys and secrets, tokens,
  password hashes and subscription UUIDs. Failed statements (and, at
  `warn`, slow ones) were logged with their values at the other levels too.
  Statements are now logged with their placeholders
  (`ParameterizedQueries`).
  - **Affected.** Every build up to 4.1.0-rc.1 whose `database.log_level` was
    `info` (as in `config.yaml.example`) or `warn`; at `error`, the
    `config.prod.yaml` level, failed statements were still logged with
    their values. Logs kept from those builds may hold these secrets.
- The x402 callback marks a payment paid only when it pays the payment's
  token and at least its amount. `POST /api/v2/payment/x402/callback`
  verified the confirmation service's signature but never compared the
  signed `amount` and `token` with the payment, so a confirmed transfer of
  any amount in any token paid the order.
  - **Affected.** Every build up to 4.1.0-rc.1 with an x402 gateway enabled,
    on the kernel's callback and, from #96, the payment package's native one.
  - The amount is compared in the unit `POST /api/v2/payment/x402/create`
    asks for: whole tokens (not base units such as wei), the record's
    `actual_amount`, shown with eight decimals. More is accepted.
  - The token must be the payment's (the record's `currency`, any case) and,
    when the x402 gateway sets `accept_tokens`, one of those.
  - The check runs in the transaction that marks the payment paid. A refused
    callback changes nothing and is answered `200`
    `{"status":"ok","message":"payment not applied: ..."}`, like the other
    callbacks that change nothing, so it is not redelivered.
  - Known gaps: a payment created without a `token` is stored with the
    column default currency `CNY` while its amount is a token amount, so no
    callback pays it; and the token amount is still the create route's
    placeholder conversion (order total in cents / 10^8), not an exchange
    rate.
- **Invite codes are capped.** A user holds at most `code_count` unused
  invite codes, as v2board limits them (`invite_gen_limit`).
  `POST /api/v2/user/invite/generate` created codes without limit, and the
  invite configuration's `code_count` was stored but unused.
  - **Affected.** Every build up to 4.1.0-rc.1: any user could create codes
    without limit.
  - The limit is read from the stored configuration on each request; a
    missing configuration or a `code_count` of `0` means 5, v2board's
    default.
  - Used codes, expired codes, other users' codes and public codes are not
    counted. Concurrent requests of one user are counted one after another.
  - At the limit the answer is v2board's: `500`
    `{"error":"The maximum number of creations has been reached"}`, and no
    code is created.
  - No other path creates a user's codes; an administrator's generation,
    if one is added, is not limited (`InviteService.GenerateInviteCode`).
- Only administrators create or change legacy forward rules.
  `POST /api/v2/user/forward/rules` let any user create a rule on any relay
  and exit node, to any target, with speed, traffic and expiry limits of
  their own choosing. A user now gets the panel error "only administrators
  can create or change legacy forward rules; forward through your tunnels
  instead", and nothing is stored. A legacy rule names its nodes, and no user
  entitlement covers them: a tunnel permission (`v2_forward_user_tunnel`)
  grants a tunnel, and a rule is neither counted in the permission's quotas
  nor paused when the permission ends. Users forward through the tunnels they
  are granted (`POST /api/v2/forward/create`);
  `GET /api/v2/user/forward/rules` still lists their rules, read-only. The
  administrator's `/api/v2/admin/forward/rules` routes are unchanged. See
  `docs/UPGRADE.md`.
  - **Affected.** Every build up to 4.1.0-rc.1 with forward nodes: any
    logged-in user could create such a rule.
- A user's forward targets must be public. `POST /api/v2/forward/create`
  and `POST /api/v2/forward/update` let a user point a forward at any
  target, and the tunnel's node connects to it: the node's loopback
  services, the private network behind it or its cloud metadata service.
  For a user, every target must now be a public address, or a name every
  address of which is public, with the classification the user's diagnosis
  already used: loopback, private (RFC 1918 and ULA), link-local,
  unspecified, multicast, carrier-grade NAT and other special-purpose
  addresses are refused, and so are `localhost` and its aliases, numeric
  IPv4 forms such as `127.1`, and names that do not resolve. The answer is
  the panel error `不能转发到内网或本机地址: <target>` (or
  `无法解析目标地址: <target>`), and nothing changes. Names are resolved on
  Control when the forward is written; DNS can answer differently later, on
  the node, so this is not complete protection against DNS rebinding.
  Administrators' forwards are not checked, and tunnels are administrator
  routes. A user's diagnosis now also refuses the loopback names and numeric
  forms without asking DNS. See `docs/UPGRADE.md`.
  - **Affected.** Every build up to 4.1.0-rc.1 whose users hold tunnel
    permissions.
- A clean agent's token is bound to its node.
  `POST /api/v2/forward-agent/register` set the agent's node to the body's
  `nodeId`, so the token of any clean agent could register under any node id
  and then claim that node's pending runtime jobs on its heartbeat, whose
  payloads carry the node's API token. A token is now bound to the node it
  was issued for or, for a token issued without one, to the node of its
  first registration that names one. A registration naming another node is
  `403` (`agent is bound to another node`) and changes nothing; one without
  `nodeId` keeps the binding. The binding uses the existing `node_id`
  column, so there is no migration. See `docs/UPGRADE.md`.
  - **Affected.** Every build up to 4.1.0-rc.1 with clean agents
    (`forward_runtime.backend: clean_agent`): the holder of any clean agent
    token could take another node's jobs and its API token.
  - Issuing a token now names its node. `POST /api/v2/admin/forward/agents`
    without a `nodeId`, with `0` or with an id that is not a forward node is
    refused with the panel error `nodeId is required: a clean agent token is
    issued for one forward node` or `forward node not found`, and issues
    nothing; the token is bound to the node at issue. Tokens issued earlier
    without a node keep working and bind on their first registration.
- **Node secrets are masked in administrator answers.** They no longer
  show in clear; they read `********`, the placeholder of system
  configuration and payment gateway secrets.
  - **Affected.** Every build up to 4.1.0-rc.1: administrator answers carried
    these secrets in clear, so anything that stored or relayed an answer
    held them.
  - **Node protocols.** The node list and detail,
    `GET /api/v2/admin/nodes/:id/protocols`, the answer of
    `POST /api/v2/admin/nodes/:id/protocols`, and a subscription group's
    protocols and the protocol pool
    (`GET /api/v2/admin/subscription/groups/:id/protocols`,
    `GET /api/v2/admin/subscription/protocols/available`) showed whole
    `v2_node_protocol` rows: Reality and TLS private keys, WireGuard server
    private keys, Shadowsocks server keys, Hysteria2 obfuscation and auth
    passwords, and tokens in a custom configuration. A setting whose name
    marks a secret (`*_key` except public keys and key file paths,
    `password`, `psk`, `auth`, `token`, `secret`, `credential`, `seed`) now
    reads `********` in `settings`, `tls_settings`, `transport_settings`,
    `reality_settings` and `custom_config`. Public keys and Reality's
    `short_id` are still shown. A node's raw configuration (`raw_config` in
    the node answers and `GET /api/v2/admin/nodes/:id/raw-config`) is masked
    the same way.
  - **Saving back.** A protocol update, a raw configuration update and a
    node update that send `********` keep the stored secret, and a new value
    replaces it, so the protocol editor keeps working. A new protocol has
    nothing stored, so `********` in it is stored empty.
  - **Registration keys.** `GET /api/v2/admin/auth-keys` showed every node
    registration key. Keys now read `********`. `POST /api/v2/admin/auth-keys`
    still answers the new key, once, and the node page's Auth Key dialog can
    now generate one.
  - **Forward node tokens.** `GET /api/v2/admin/forward/nodes[/:id]`, the
    answer of `PUT /api/v2/admin/forward/nodes/:id`, and the relay and exit
    nodes in the admin forward rule answers showed every node's `api_token`,
    which authenticates the node's agent. It now reads `********`.
    `POST /api/v2/admin/forward/nodes` answers it once, and the forward node
    page and the setup wizard show a generated token after creating the
    node. An update that sends an empty token or `********` keeps the stored
    token.
  - **Proxy node credentials.** A proxy node's `api_key` and `secret` were
    already left out of the node answers.
    `GET /api/v2/admin/nodes/:id/credentials` still answers them, for the
    deployment helper and Ansible, and the audit log now records every read
    of it, as action `reveal`.

  Nodes and agents are not affected: UniProxy, the gRPC node service and
  the forward agent routes read the stored values. None of these routes has
  a native package handler. See `docs/UPGRADE.md`.
- The SMTP password is no longer answered in clear to administrators.
  `GET /api/v2/admin/notification/email/config` (legacy and native) answered
  it as stored, and the system configuration list, single-key read and
  update answer showed it inside the `notification.email.config` value: the
  key's name does not mark it secret. The password now reads `********` when
  one is set (`""` when none is) in all of these answers; the rest of the
  value is shown as stored.
  - **Affected.** Every build up to 4.1.0-rc.1 with an SMTP password stored.
  - Saving keeps it: an e-mail configuration update with the placeholder (or,
    as before, a blank password) and a system configuration update whose
    value carries `"password":"********"` keep the stored password, and a
    new value replaces it. KernelSettings applies the same rule to a
    `mail` namespace write, and the notification package sends the
    placeholder when an update keeps the password.
  - The test e-mail still uses the stored password: the notification package
    keeps `kernel.settings.mail.secrets.v1`; only answers to administrators
    are masked.
  - The e-mail settings page starts the password field empty with
    "Password stored; leave blank to keep it". See `docs/UPGRADE.md`.
- The single-key system configuration answer no longer returns secrets.
  `GET /api/v2/admin/system/configs/:key` answered a sensitive value in
  clear, such as the NodeX token (`forward.runtime.nodex.token`), the SMTP
  password, or any key whose name marks a token, secret, password or key.
  It now masks it as the list already did: `value` and `display_value` read
  `********` when a value is stored (`""` when none is), with `sensitive`
  and `has_value`. `PUT /api/v2/admin/system/configs/:key` answers masked
  too, as before.
  - **Affected.** Every build up to 4.1.0-rc.1 with a sensitive system
    configuration value stored.
  - Saving `********` back keeps the stored value, as before; a new value
    replaces it. Saving `********` for a secret that is not stored is now
    refused (`value is required`) instead of storing the placeholder.
  - The NodeX page and the runtime workbench keep a stored token: the field
    shows `********`, saving keeps it, and the commands they show use
    `<FORWARD_API_TOKEN>` instead of the token. The forward setup wizard
    works as before. The routes stay bridged to the kernel; there is no
    native handler. See `docs/UPGRADE.md`.
- **The gost API connection test runs in the kernel.**
  `POST /api/v2/admin/forward/test-connection` (gost-mesh, native-flagged)
  dialled the gost API from the package host with the token the
  administrator typed. The route is now listed in
  `config/node-secret-fields.json` (target kind `dial`): the gateway seals
  the token into a handle, the package's native handler submits
  `TestForwardBackend` (`diagnose.forward_backend`, capability
  `kernel.nodeops.diagnose.v1`) with its request binding, and the kernel
  dials with its own gost client. The package never sees the token, the
  ledger holds neither token nor handle, and the answer is byte for byte
  the legacy one (`gostmeshcompat`, through the real gateway, sealer,
  bridge session and router). A request that is not an administrator's
  dials public addresses only; a shadow run submits nothing; a host
  without KernelNodeOps keeps the route legacy.
  - **Affected.** Every build up to 4.1.0-rc.1: the gost-mesh package host
    received the token in the request body, and in `native` mode dialled
    with it.
- **Forward runtime job payloads and NodeX requests carry no stored
  token.** See the NO-7 entry under Added: new job rows hold no node token,
  old rows are scrubbed at start, readers scrub meanwhile, and a forward
  node's token is presented only at its pinned endpoint.
  - **Affected.** Every build up to 4.1.0-rc.1 with the gost (NodeX)
    backend or a job backend (local Ansible, clean agent): the job table, the
    administrator's job list and a clean agent's claim carried the ingress
    node's API token.

### Changed

- **Extraction map at 4.1.0-rc.2.** Of the 292 `/api/v2` routes, 173 are
  `native-flagged`, 88 `bridged` and 31 `kernel-owned`
  (`config/package-extraction.json`). The counts quoted in the entries
  below are those at each change.
- **Extraction map: `kernel-owned` routes.** `config/package-extraction.json`
  has a fourth mode, `kernel-owned`, for routes that stay in the kernel by
  design; `bridged` now means only "not yet". Each `kernel-owned` row
  carries a one-line `reason`. Nothing changes at runtime: these routes are
  registered and relayed as before. 16 routes are `kernel-owned`, 112
  `bridged` and 164 `native-flagged`:
  - platform: the generic system configuration routes (no package gets a
    settings grant over every namespace) and backup creation, deletion and
    restore (archives on the kernel's disk);
  - machine-telemetry: the system information and the monitoring WebSocket;
  - protocol-runtime: the agent channel (registration, heartbeat, task poll,
    result, monitor and the WebSocket);
  - proxy-node: the node agent WebSocket.

  `check_plugin_only_routes.py` accepts a `reason` only on `kernel-owned`
  rows and now checks the package hosts too: a `bridged` or `kernel-owned`
  route must be in its host's `bridgedRoutes` and named nowhere else in its
  package, so it has no native handler, and a `native-flagged` or `native`
  route must not be in `bridgedRoutes`.
  `docs/architecture/package-extraction.md` has a refreshed status: route
  counts per package and mode, what unblocks each group of `bridged`
  routes, the kernel contracts (KernelIdentity, KernelSubscriber,
  KernelSettings, KernelOrder), the protected tables and the `kapi_*`
  views. Text that earlier merges duplicated in its section 3.4 is removed.
- **Extraction map: 15 node routes are `kernel-owned`.** The owner accepted
  decisions D3 and D4 of `docs/architecture/node-ops-service.md`, and the
  routes its section 6 keeps in the kernel are now `kernel-owned` in
  `config/package-extraction.json`, each with its reason. Nothing changes
  at runtime: they are registered and relayed as before. 31 routes are
  `kernel-owned`, 88 `bridged` and 173 `native-flagged`.
  - forward (11): the runtime status and doctor (the kernel's own
    executors, until the runtime moves to agents, A5); flow upload, report
    and snapshot (one kernel transaction, as the callers send no batch id);
    clean agent registration, heartbeat and report, and the agents' rule
    list (the agent channel, removed in 5.0).
  - proxy-node (4): the node credentials display (no contract call reveals
    a stored secret); node registration, heartbeat and runtime health (the
    node channel, removed in 5.0).

  The package hosts list them in `bridgedRoutes` as before, now commented as
  kernel-owned. `docs/architecture/package-extraction.md` updates its counts
  and drops the open-decision row from its section 3.2 blockers; 76 routes
  wait on KernelNodeOps.
- **The speed-limit routes moved to forward; four run natively.** The five
  `/api/v2/speed-limit/*` routes are Flux forward limits, whose rows name
  forward tunnels; they move from plan to forward (`forward.speed_limit.*`)
  with the same paths and answers.
  - Creation, the list, the deletion of a limit no permission names and
    the tunnels a limit may name have native handlers on forward's adopted
    `v2_speed_limit`, `v2_forward_tunnel` and `v2_forward_user_tunnel` and
    `kapi_forward_runtime_settings_v1`. A limit runs nothing until a
    permission names it, so none of them reaches a node.
  - The update stays bridged: it re-applies the forwards of every
    permission that names the limit on their nodes, which waits for
    KernelNodeOps.
  - `internal/tests/forwardcompat` proves byte parity and the same rows on
    SQLite and PostgreSQL (43 cases each).
  - **Transition.** Old plan releases still declare the routes under their
    `plan.speed_limit.*` ids. The kernel keeps those ids callable from plan
    (the moved-route operations now cover every previous owner, not only
    identity-platform) and prefers forward while both declare a route.
    Upgrade forward before plan. plan now has 7 routes, all native-flagged.
  - Extraction map: 170 `native-flagged`, 106 `bridged`, 16 `kernel-owned`.
- **The user's invite codes moved to affiliate and run natively.**
  `GET /api/v2/user/invite` and `POST /api/v2/user/invite/generate` move
  from identity-platform to the affiliate package
  (`affiliate.user.invite.get`, `affiliate.user.invite.generate.post`);
  paths and answers are unchanged.
  - affiliate adopts `v2_invite_code` (not a protected table: a code holds
    no credential of an existing account) and reads the new grant
    `kapi_order_billing_v1` for the paying users a user invited. The
    statistics, the commission total and the commission balance come from
    the tables and views the package already had.
  - **Generation lock.** For the cap under Security, the kernel counted a
    user's unused codes under a row lock on the user's `v2_user` row, which
    no package may take. The
    kernel and the package now both count and create under a PostgreSQL
    advisory lock keyed by the user (`pg_advisory_xact_lock`, class
    `0x696e7663`, the user id masked to 31 bits); advisory locks need no
    grant. SQLite still runs one writer at a time, and a generation that
    read before another's write is retried, on both sides.
  - `internal/tests/affiliatecompat` proves byte parity and the same codes
    and configuration on SQLite and PostgreSQL (19 cases each), and that
    the kernel's and the package's generations, run concurrently on one
    database, never pass the limit. A leased package role waits for the
    kernel's lock.
  - **Transition.** The kernel keeps the old `identity.*` ids callable
    (`internal/compat/v2/moved_routes.go`) and prefers affiliate while both
    packages declare the routes. Upgrade affiliate before identity-platform.
    identity-platform now has 22 routes, all native-flagged.
  - Extraction map: 166 `native-flagged`, 110 `bridged`, 16 `kernel-owned`.
- The Agent contract (`anix.agent.v1`) now lives in Control's SDK module,
  `github.com/AnixOps/anix-control/sdk` (plan step A0). Control no longer
  requires `github.com/AnixOps/anix-agent/sdk`, which is frozen at v1.1.0.
  - **Moved as of v1.1.0.** The proto, generated code and `PROTOCOL.md` are
    in `sdk/api/agent/v1` (Go package `agentv1pb`, generated by
    `sdk/api/agent/gen.sh`). The helpers are `sdk/agentcontrol` and
    `sdk/plugincontrol`.
  - **Wire compatible.** Only `option go_package` changed; the registered file
    name stays `api/grpc/agent/v1/agent.proto`. `agent_descriptor_test.go`
    compares the serialized descriptor, with `go_package` cleared, against
    v1.1.0's. The contract is in the protobuf compatibility golden and the
    generated-code drift check.
  - **Gates.** `check_agent_sdk_dependency.sh` now rejects any anix-agent
    module in Control or the SDK.
  - **SDK Sync.** The workflow reads anix-agent's `go.mod`. While anix-agent
    requires its own SDK, the workflow checks that SDK's descriptor against
    Control's. Once anix-agent requires `anix-control/sdk`, it builds and
    tests anix-agent against this checkout's SDK through a `go.work` replace.
  - **License.** The moved files were MPL-2.0 in anix-agent; their sole
    author relicensed them under this repository's MIT license.
- **Breaking for v2 API clients: the administrator's user list no longer
  shows subscription tokens.** `GET /api/v2/admin/users` answered every
  listed user's whole `v2_user` row, subscription token and proxy UUID
  included, with the plan's whole row. Each user in `data.list` now
  carries only the account, the subscription summary and its plan as
  `{id, name}`, as the order answers do.
  - **Removed fields:** `token`, `uuid`, `invite_user_id`, `telegram_id`,
    `discount`, `commission_type`, `commission_rate`, `remark_content`,
    `last_login_at` and `updated_at`.
  - **Slimmed:** `plan` is `{id, name}`; the rest of the plan row is gone.
    A user without a plan, or whose plan no longer exists, has no `plan`,
    as before.
  - **Kept:** `id`, `email`, `balance`, `commission_balance`,
    `device_limit`, `speed_limit`, `flowResetTime`, `transfer_enable`, `u`,
    `d`, `plan_id`, `group_id`, `expired_at`, `banned`, `is_admin`,
    `is_staff` and `created_at`.
  - `GET /api/v2/admin/users/:id` still answers one user's whole row, token
    included. The administrator's page now reads the token from it to copy
    a subscription link and fills the edit form from it (the remark is no
    longer in the list). `docs/UPGRADE.md` lists the change.
  - Users created in the same second keep a stable order
    (`created_at DESC, id DESC`); pages could repeat or skip them.
- **Breaking for v2 API clients: the order list and detail answers no
  longer embed the buyer's and the plan's rows.**
  `GET /api/v2/admin/orders`, `GET /api/v2/admin/orders/:id`,
  `GET /api/v2/user/order` and `GET /api/v2/user/order/:id` embedded the
  buyer's whole `v2_user` row, with its subscription token and proxy UUID,
  and the whole `v2_plan` row. Each order now carries its own fields, `plan`
  as `{id, name}` and, for administrators only, `user` as `{id, email}`; a
  plan or buyer that no longer exists is left out, as before.
  - The bundled frontend reads only those fields (`plan.name`, and
    `user.email` on the administrator's page) and needs no change; its order
    page tests now use the slim answers, an order without a plan or buyer
    included. `docs/UPGRADE.md` lists every field that disappears and where
    to read it instead.
  - The user's order list clamps `page_size` as the administrator's does
    (1 to 100, default 20 for 0 or less): a negative size listed every order
    and 0 none.
  - A user's order detail looks the order up by id and owner, and a request
    without a user names no one; another user's order stays "not found".
- The kernel's legacy subscription membership routes go through the same
  engine functions (`internal/subscriber`) as the contract:
  - `POST /api/v2/admin/subscription/users/:user_id/groups`;
  - `DELETE /api/v2/admin/subscription/users/:user_id/groups/:group_id`;
  - `DELETE /api/v2/admin/subscription/groups/:id`.

  They now append change-log rows, which they never did before. They also
  record their request ids (`subscription.grant:`, `subscription.revoke:`,
  `subscription.delete_group:`, derived from the request's
  `Idempotency-Key`, else its request id). A retry therefore applies once
  whichever side serves it, and a retried removal answers success rather
  than "用户订阅分组不存在".
- The kernel's backup and invite services reload the configuration they
  keep in memory when it changes in another handler instance or through
  KernelSettings. Before, a copy loaded once stayed until restart: for
  example, invite code expiry kept using the configuration it first read.
- The platform package reads the backup configuration through
  KernelSettings and no longer adopts `v2_backup_config`. It could read the
  S3 access and secret keys from the adopted row and write the row
  directly. `GET /api/v2/admin/system/backup/config` and the answer of its
  `PUT` now read namespace `backup` without its secrets, so the S3 keys
  reach the package masked, exactly as the kernel's handler shows them; the
  package's grants are `kernel.storage.adopt:v2_backup_record`,
  `kernel.view:kapi_system_audit_log_v1` and
  `kernel.settings.backup.read.v1`/`write.v1`, and on PostgreSQL its role
  loses its privileges on `v2_backup_config`. A backup read through
  KernelSettings now creates the default row when there is none, as the
  kernel's handler does, and answers the row's `id`, `created_at` and
  `updated_at` as read-only keys. A host without the contract keeps both
  routes legacy.
- A paid payment callback marks its order paid and completes it only while
  the order is pending. A payment for an order that was cancelled,
  completed, or paid by another payment is recorded, and the order is left
  unchanged; before, it was marked paid and completed again (its plan was
  already granted once per order). The kernel's callbacks now complete
  orders through `service.CompleteOrderPaymentTx`, which records each paid
  payment's outcome in `v4_kernel_subscriber_request` under
  `payment:<trade_no>`, and a repeat of a paid payment applies it to its
  order again, changing nothing unless the order was left pending. See
  `docs/UPGRADE.md`.

### Added

- **Design: node operations, the node credential split and Agent A2**
  (`docs/architecture/node-ops-service.md`), with a draft contract
  `sdk/api/kernelnodeops/v1` (`anixops.kernelnodeops.v1`). When it merged
  (#101) nothing changed in behaviour; the entries below implement it, and
  NO-1 made the contract binding.
  - **KernelNodeOps.** Packages would request typed, idempotent node
    operations: apply a forward, sync a node, check endpoints, run an agent
    diagnostic, issue a credential. The kernel holds the credentials and
    agent connections and answers receipts and results. The design covers
    the request-id ledger, polling and a watch stream, a capability per
    operation family, generation fencing, and sealed secret handles, so a
    package never sees a token or private key.
  - **Node credential split.** Credentials and secrets would move out of
    `v2_node`, `v2_authorized_key`, `v2_forward_node`,
    `v2_forward_clean_agent`, `v2_node_protocol` and `v2_wireguard_peer`
    into new protected tables, in the phases dual-write, backfill,
    dual-read and finalize, without altering any existing table.
    proxy-node, protocol-runtime and forward could then adopt the
    credential-free tables.
  - **Agent A2.** One mTLS Agent Control stream for configuration, users,
    traffic and logs, with agent certificates from the module PKI
    (`spiffe://anixops/<cluster>/agent/<node>`). The REST, WebSocket and
    v2board gRPC transports would stay for one major version.
  - **Route plan.** The 83 routes waiting on node operations and the 7
    waiting on the agent channel decision: 75 to go native and 15 to be
    marked kernel-owned. The document also gives the PR sequence (Control
    and anix-agent), the risks, the test strategy, and the decisions the
    owner must make.
  - **The draft contract.** It was unreleased and could change until the
    first kernel change that serves it (NO-1, next). It is in the proto
    golden file and in the CI generated-code check.
- **KernelNodeOps contract engine (NO-1)** (`internal/kernelnodeops`,
  `docs/architecture/node-ops-service.md` section 3). The kernel now serves
  `anixops.kernelnodeops.v1` on local bridge sessions and the mTLS module
  listener, and accepts its five capabilities
  `kernel.nodeops.{forward,nodeconfig,diagnose,agents,credentials}.v1`
  (official packages only, checked on every call against the host's
  generation). **The contract is binding**: it is no longer a draft and
  changes by additions only.
  - **Executors.** NO-1 executed no kind; NO-5 to NO-8 below add the
    executors. A kind without one answers `UNIMPLEMENTED` to
    `SubmitOperation` and records nothing, so a retry after an upgrade
    applies. `GetCapabilities` lists the kinds a kernel executes.
  - **The ledger.** `v4_kernel_node_operation` (unique `request_id`), its
    targets `v4_kernel_node_operation_target` and the event log
    `v4_kernel_node_operation_event`. These are new protected tables; no
    existing table changes. A repeat of a request id answers the first
    receipt; the same id with another operation, or from another package,
    is `FAILED_PRECONDITION`. A missing target is `NOT_FOUND` and records
    nothing.
  - **States.** Operations move pending, dispatching, running, then
    succeeded, failed, cancelled, timed out or superseded, and a terminal
    state never changes. A result that arrives after the deadline is kept as
    evidence. Operations are polled (`GetOperation`, `ListOperations`) or
    watched from a cursor (`WatchOperations`, `RESYNC` for a cursor the
    7-day log no longer holds). `CancelOperation` stops pending and running
    operations.
  - **Fencing and quotas.** A fenced generation is refused. The kernel runs
    one operation per resource at a time, and a newer level-triggered
    operation supersedes a pending one. Each kind takes only its node kinds.
    A package may have 256 operations that have not ended, and a node 32.
    Fan-outs count their children.
  - **No secrets.** Results, errors and evidence are scrubbed before they
    are stored: every credential the operation used, and every value at an
    `IsNodeSecretKey` key. Sealed handles are not part of the digest. A
    secret document with a secret in clear is refused.
  - **Administrators** list the ledger read-only at
    `GET /api/v4/kernel/node-operations` (filters, cursor paging).
  - Ended operations are kept 90 days and events 7 days; the kernel's
    singleton worker runs the dispatcher and prunes hourly.
  - Contract tests on SQLite and PostgreSQL, and SDK bridge contract tests
    over the local bridge and the module listener.
- **Node credential split, phase P1: dual-write** (the KernelNodeOps design,
  `docs/architecture/node-ops-service.md`, section 4; NO-2). Node
  credentials and protocol secrets are now also kept in new protected
  tables, as the first step towards packages adopting the credential-free
  node tables. No existing table is altered, and nothing reads the new
  tables until an operator moves a table to `dual_read` (phase P2, below).
  - New tables, created at start: `v4_kernel_node_credential` (node API
    keys and shared secrets, registration keys, forward node tokens with the
    `host:api_port` they are pinned to, clean agent tokens; one current
    version per credential, replaced versions retired with their value
    cleared), `v4_kernel_protocol_secret` (the secrets inside protocol
    settings and raw configurations by JSON pointer, WireGuard peer keys)
    and `v4_kernel_node_secret_split` (each table's phase, `dual_write`, and
    the backfill and verify outcomes). Values are in clear, like the legacy
    columns (decision D5). The tables are protected: `service.protectedTables`
    names them, so no manifest can adopt them.
  - `internal/nodesecrets` is their one writer. Every kernel writer of a
    moved column calls it in the transaction of its legacy write, and it
    derives the new rows from the legacy rows just written, so a failure
    leaves neither: node creation, update (raw configuration) and deletion,
    registration, registration key creation, use, deletion and the
    `NODE_DEFAULT_AUTH_KEY` seed, forward node creation, update and
    deletion, clean agent tokens and revocation, protocol creation, update
    and deletion, WireGuard peer creation, rotation (`wgrotate`) and
    deletion (with their protocol, node or user), and the XBoard import
    (`cmd/migrate`).
  - New commands `anix-control node-secrets backfill` (idempotent, in
    batches by id, resumable), `verify` (compares SHA-256 digests over every
    secret of both forms in one snapshot; exits 3 on a difference and names
    the differing secrets by subject or JSON pointer, never by value) and
    `status`. The phase stays `dual_write` until `phase` moves it; see
    `docs/UPGRADE.md`.
  - `service.IsNodeSecretKey` is now `nodesecrets.IsSecretKey`, so the
    administrator's masks and the split place secrets by one rule; a test
    proves the stored positions restore every masked document.
  - Tests on SQLite and PostgreSQL (`internal/nodesecrets`,
    `internal/tests/nodesecretsplit`, both on the CI PostgreSQL line):
    backfill then verify with equal digests, detected mismatches,
    dual-write from each writer, a failed split write rolling back the
    legacy write, tombstones against the unique indexes, idempotent
    re-runs, and the legacy readers authenticating every node afterwards.
- **Node credential split, phase P2: dual-read** (the KernelNodeOps
  design, `docs/architecture/node-ops-service.md`, section 4.3; NO-3).
  Every kernel reader of a moved column now reads through
  `internal/nodesecrets`, in its table's phase. Nothing changes until an
  operator moves a table, and the way back is one command.
  - **The readers.**
    - Node API key checks: `NodeAuth`, `NodeAPIKeyAuth`,
      `NodeAPIKeyHeaderAuth`, the gRPC interceptor, the Agent Control
      stream, and the agent WebSocket and HTTP routes.
    - The `SignatureAuth` shared secret, registration keys, forward node
      tokens (agent checks, the gost manager, NodeX payloads) and clean agent
      tokens.
    - Protocol secrets in `BuildNodeProtocolConfig` and the subscription
      renderer, raw configurations in UniProxy, WireGuard peer keys, and
      `GET /admin/nodes/:id/credentials`.
    - The agent enrollment bootstrap (a node API key or a forward token) and
      the forward node update's token-change check.
  - **Phases.** In `dual_write` the readers read the legacy columns as
    before and never the new tables. In `dual_read` they read the new
    tables.
    - A missing or differing row falls back to the legacy column. It counts
      `anixops_node_secrets_fallback_total{table,kind,reason}` on `/metrics`
      and logs once per subject, never a value.
    - JSON columns are rewritten only where the legacy document holds the
      placeholder, so answers stay byte for byte while both forms agree.
    - Each process caches the phases for 5 seconds.
  - **New command `anix-control node-secrets phase [-by <name>] <table|all>
    dual_read|dual_write`.**
    - `dual_read` needs the table's latest `verify` to have matched, with no
      mismatch and within the last hour; `dual_write` (rollback) is always
      allowed.
    - `all` moves every table or none.
    - Each change writes a `v2_operation_log` entry (module `node_secrets`)
      in the same transaction.
  - **Validate on build, report-only (decision D7).** Before a node's
    configuration is built from a protocol or a raw configuration, its
    secrets are checked: no placeholder or tombstone, a valid WireGuard
    server key pair, a 32-byte Reality private key, a Shadowsocks 2022
    server key of its cipher's length.
    - A failing row counts `anixops_node_secrets_invalid_total{table,type,
      reason}` and logs the node, protocol and field. It is still built.
    - New command `anix-control node-secrets validate` scans every row and
      exits 3 on a finding.
  - **Tombstone guard.** No reader accepts a tombstone (`!moved:<id>`) or
    the placeholder (`********`) as a node key, registration key, forward
    node token or clean agent token, in any phase. That includes the
    plain-key fallback for node rows without a hash, which would have
    accepted a finalized row's tombstone. A request signed with a
    placeholder secret is refused.
  - **Tests on SQLite and PostgreSQL.**
    - Every reader in each phase, through the real middleware, handlers and
      services. With only the new tables holding the secrets, every reader
      still works in `dual_read` and none in `dual_write`.
    - Fallback when a row is missing or differs, with the metric and one log
      line.
    - The phase gate, rollback and audit; validation reporting without
      excluding; the tombstone guard.
    - An older binary's legacy-only reads still authenticate every node
      after `dual_read`.
    - An agent enrolls in `dual_read` with a key whose legacy column is a
      tombstone; a missing new row falls back and counts.
- **Sealed secret handles (NO-4)** (`internal/sealedsecrets`,
  `docs/architecture/node-ops-service.md` section 3.7). A package host no
  longer reads a node secret an administrator types, or one shown once in
  an answer, on the routes that carry one.
  - **The field list.** New kernel-owned table
    `config/node-secret-fields.json`, embedded in the kernel binary. It
    lists 11 routes with their request and answer fields: node creation and
    update, raw configuration and its validation, protocol creation and
    update, forward node creation and update, registration keys and clean
    agents. The route gate checks every route id against
    `config/package-extraction.json`.
  - **Requests.** The v2 gateway replaces every secret in a listed route's
    body with an opaque handle (`anix-sealed:v1:` and 43 random base64url
    characters) before the host reads it:
    - each listed field;
    - every value under a key `IsNodeSecretKey` marks, inside listed
      documents, inline or as JSON strings, and anywhere else in the body.

    Member names match whatever their case or underscores. The placeholder
    `********` and empty values pass, so keep-on-save works. Every other
    byte stays as sent. The bridge capability keeps the original body, so
    the legacy handler, in every route mode, reads the request as sent.
  - **Handles.** Each handle is bound to its request (the package
    generation, request id and route), its target (the path parameter's
    resource, or the one the request creates, bound at first use) and its
    field. A handle is single-use and lives in kernel memory only until its
    request ends. Handles never appear in logs, metric labels, the
    KernelNodeOps ledger or error texts.
  - **KernelNodeOps request bindings are verified.** NO-1 accepted them
    unchecked. `SubmitOperation` now checks a binding on the session the
    call arrived on, against a live, unconsumed dispatch to the calling
    host; any other is `PERMISSION_DENIED`, and nothing is recorded.
    - Executors resolve handles with `Submission.Unseal`, and mint the
      handles of secrets they generate with `Run.Reveal`.
    - The ledger stores results without handles, and refuses a request id,
      reason or operation that holds one. Handles are answered only to the
      submitting call.
  - **Answers.** The gateway expands a handle only at a listed answer field,
    under its name, in the answer to the request it was minted for, once.
    Any other handle of a request in flight in an answer or its headers is
    refused (502 `sealed_secret_refused`).
  - **Fail closed.** A request that cannot be sealed is served by the
    kernel's legacy handler without the package host
    (`Supervisor.DispatchLegacy`), or refused with 503
    `sealed_secret_unavailable` when the route has none. That covers a body
    that is not JSON, a secret field that is not a string, a target that is
    not an id, a sealed body over the limit, or a missing field list. New
    metric `anixops_v2_gateway_sealed_secrets_total`.
  - **Shadow mode.** The SDK router gives native handlers the request
    binding (`NativeRequest.Binding`) and shadow runs none. The shadow and
    parity comparisons (`v2compat.EqualForCompare`, `packagecompat`) mask
    handles on both sides.
  - No route changes mode, and answers are byte-identical. Tests cover:
    - every listed route and field, the placeholder and empty values;
    - refusals of another request's, route's, target's or field's handle;
    - expansion in the bound answer only, the legacy fallback and the
      shadow comparison;
    - a walk of `IsNodeSecretKey` keys through every listed route, end to
      end over a real bridge session (`internal/tests/sealedhandles`).
- **Credential, secret and retirement operations (NO-5)**
  (`internal/kernelnodeops`, `docs/architecture/node-ops-service.md`
  section 3.11). The kernel executes the credentials family
  (`IssueCredential`, `RevokeCredential`, `IssueRegistrationKey`,
  `RevokeRegistrationKey`, `IssueCleanAgent`), the nodeconfig family's
  `RetireNode`, `RetireProtocol` and `PutSecretDocument`, and the
  `ValidateNodeConfig` RPC; `GetCapabilities` lists the eight kinds.
  - **Secrets in, secrets out.** A secret an administrator types reaches an
    executor as a sealed handle, resolved for the bound request only and
    kept in kernel memory until the request ends. A secret shown once (a
    node's key and secret, a forward node token, a registration key, a
    clean agent token, an `anixagt_` enrollment credential) is minted as a
    handle inside the transaction that stores it: when the answer cannot
    show it, nothing is issued. Issuing outside an administrator's request
    is refused. Results and the ledger never hold a value or a handle.
  - **One implementation.** The legacy node, protocol, raw configuration,
    registration key, clean agent and forward node deletion routes run the
    same functions (`internal/service/node_credential_ops.go`), with every
    `nodesecrets.Sync` and every agent certificate revocation in the same
    transaction as before. Their answers are pinned byte for byte
    (`TestNodeCredentialAnswers`) and unchanged.
  - **Cascades (D11).** `RetireNode` deletes a node's protocols with their
    WireGuard peers, subscription group links and secrets, its credentials
    and raw configuration secrets, and revokes its agent certificates, in
    one transaction, as the legacy deletion does; `RetireProtocol` likewise.
    A retirement of what is gone succeeds with nothing counted; a failure
    rolls the cascade back. The node or protocol row stays the package's.
  - **Validation.** `ValidateNodeConfig` runs the routes' validators; a
    handle or the placeholder at a secret position counts as present.
  - **Not revoked in place.** `RevokeCredential` revokes a clean agent's
    token or a node's agent enrollments; a node's key, secret or token is
    rotated (`replace`) or retired with the node.
  - `nodesecrets.Retire` removes the split rows of legacy rows their owner
    is about to delete; `nodesecrets.ReplacePositions` is exported.
- KernelNodeOps executes the node configuration and agent kinds
  (`docs/architecture/node-ops-service.md` sections 3.11 and 5.5, NO-6):
  - `SyncNode` (`node.sync`) rebuilds a node's desired configuration from
    its rows into the new protected table `v4_kernel_node_desired_config`
    (one row per node kind and id: a monotonic revision, the SHA-256 of
    the canonical document, the document), drops the kernel's node cache,
    and pushes `node.reload` to an agent on the Agent Control stream when
    the configuration changed or the sync is forced (a `config.v1` agent gets
    a `ConfigSnapshot` instead, A2-3 below); a node on the legacy
    transports keeps the stored configuration for its next pull
    (`LEGACY_PULL`). `NodeSyncResult` gains `config_revision` (field 8).
  - `AgentControlOperation` (`agent.operation`) sends `agent.ping`,
    `node.reload` or `users.reload` on the stream and ends with the agent's
    terminal state; `RunAgentDiagnostic` (`agent.diagnostic`) sends a
    whitelisted diagnostic task as an `agent.diagnostic` operation to an
    agent that advertises it, else on the node's WebSocket with the legacy
    fallback, and completes the task row from the agent's report.
  - `ListAgentSessions`, `GetAgentSession` and `GetAgentMonitor` answer
    the live sessions of both transports and both node kinds with the
    identity each authenticated by (SPIFFE ID or `api-key`), never a
    credential; what an agent reported is scrubbed.
  - `GetCapabilities` lists the three kinds. The dispatcher takes node
    kinds: `internal/grpc.AgentStreams` routes proxy and forward nodes to
    their own Agent Control managers (`internal/agentstreams`).
  - The legacy routes `POST /admin/nodes/:id/sync`,
    `POST /admin/nodes/:id/agent-control/operations`,
    `POST /admin/agent/tasks` and `POST /admin/agent/execute` run on the
    same functions and answer the same bytes; the sync route now writes
    the desired configuration row too.
  - `internal/tests/fakeagent`: a scripted Agent Control client against
    the real listener (Hello, acknowledgements, observed states, refusals,
    replays, a replaced session), and `internal/tests/nodeopsagent`, the
    executors' tests on SQLite and PostgreSQL.
- **KernelNodeOps forward operations (NO-7)** (`internal/kernelnodeops`,
  `docs/architecture/node-ops-service.md` sections 3.8, 3.11 and 6.1). The
  kernel executes the forward family's `ApplyForward`, `ApplyTunnel`,
  `SyncForwardBackend` and `ApplyLegacyRule`, and `GetCapabilities` lists
  them. No forward route switches to native; M3-4 and M3-5 do that.
  - **One implementation.** The executors run the legacy routes' code over
    the executors the kernel has: NodeX for the gost backend and the legacy
    rules, the local Ansible job executor and the clean agent job queue.
    The legacy routes call the same functions
    (`PanelForwardService.ApplyForwardRuntime`,
    `ForwardRuleService.ApplyRuntime`), and their answers and what they
    send NodeX are unchanged byte for byte (`TestForwardOperationsAnswers`,
    written before the move).
  - **Operations name resources.** `forward.apply` reads the forward and
    its tunnel when it runs, applies the action through the backend in
    force for the forward and records the forward's runtime columns; the
    status column stays the package's. On the gost backend NodeX answers
    in the operation; on a job backend the operation is accepted when the
    job is queued (its id in the receipt) and ends with the job.
    `FORCE_DELETE` succeeds whatever the node answered; a forward gone
    since the submission is `TARGET_GONE`.
  - **Fan-outs.** `forward.tunnel` creates one `forward.apply UPDATE` per
    active forward of the tunnel. `forward.sync_backend` takes its target
    from the new `SyncForwardBackend.backend` field (the backend in force
    when empty), records the target on each forward and creates one
    `forward.apply SYNC` per forward.
  - **Legacy rules.** `forward.legacy_rule` pushes the row through NodeX
    with both nodes' tokens resolved at send time.
  - **Job payloads without tokens.** A `v2_forward_runtime_job` payload no
    longer holds the ingress node's token: the kernel resolves it when it
    sends a request to NodeX. A start-up pass in the singleton worker
    process scrubs the rows written before this release, and every reader
    (a clean agent's claim, the administrator's job list) serves old rows
    scrubbed meanwhile. See `docs/UPGRADE.md`.
  - **Endpoint pinning (D12).** A forward node's token is presented only at
    the endpoint it is pinned to, `host:api_port` as the kernel's own
    forward node writers recorded it; any other address, and a node
    without an API port, is `ENDPOINT_UNCONFIRMED`, with nothing sent. The
    administrator's forward node update moves the pin. A node not yet
    backfilled is unpinned and counted in
    `anixops_node_secrets_pin_total{reason}`. `node-secrets status` now
    prints its tables under `tables` and, under
    `forward_nodes_without_api_port`, the forward nodes whose token is
    pinned to no endpoint, by id and name with their count.
  - **Contract additions.** `SyncForwardBackend.backend`,
    `TestForwardBackend` (operation 35) and `ForwardBackendTestResult`
    (result 34). The proto golden file grows by 9 elements.
  - Tests on SQLite and PostgreSQL: each executor against a fake NodeX, a
    fake `ansible-playbook`, and a clean agent claiming and reporting jobs
    (success, failure, timeout, cancellation, a fenced generation,
    supersession on one forward), the fan-outs, the pin rule, the payload
    scrub, a secret walk and a bridge contract round trip.
- **KernelNodeOps diagnoses (NO-8)** (`internal/kernelnodeops`,
  `docs/architecture/node-ops-service.md` section 6). The kernel executes the
  diagnose family's `CheckEndpoints`, `CollectNodeStats`, `DiagnoseForward`
  and `DiagnoseTunnel`, and `GetCapabilities` lists them. No route switches
  to native; M3 does that.
  - **One implementation.** The executors run the legacy routes' code from
    Control (`internal/service/forward_diagnosis.go`): the forward node and
    Ansible machine checks, the node statistics (a gost node's metrics, an
    Ansible machine's counters), and the forward and tunnel diagnoses. The
    routes' answers are unchanged byte for byte
    (`TestForwardDiagnosisAnswers`, written before the move). The legacy
    forward and tunnel diagnoses now probe their targets concurrently, at
    most 8 at a time, and stop when the request ends.
  - **Results.** Typed and scrubbed: the nodes' tokens and every value at a
    secret key are masked. Failed probes are part of the result, not a
    failed operation. A node, forward or tunnel deleted since the submission
    is `TARGET_GONE`. Deadlines and cancellation stop the dials, and a
    stopped endpoint check records nothing.
  - **No private targets for a package.** `DiagnoseForward` checks every
    target as a user's: public addresses only, as the #84 guard does. When
    NO-8 merged the kernel could not tell an administrator's request from a
    user's; NO-4 now verifies request bindings, but `DiagnoseForward` still
    checks every target as a user's. The forward connection test (under
    Security) is the operation that tells an administrator's request apart.
  - **Vantage (D10).** Control by default, the node when the agent of every
    node concerned advertises `diag.v1`. A2-5 records `diag.v1` but no
    diagnostic is sent to agents yet, so the kernel still dials from Control
    and says so in the result.
  - **Contract additions.** `VantageReport` (in `EndpointCheck` and
    `DiagnosisResult`), `ServiceTraffic`, and `NodeStatsResult.services` and
    `current_connections`. The proto golden file grows by 11 elements.
  - Tests on SQLite and PostgreSQL: each executor against a fake network and
    a fake gost metrics endpoint (success, partial failure, timeout,
    cancellation, the private-target refusals, a secret walk), and a bridge
    contract round trip.
- **Agent stream data-plane contract** (`sdk/api/agent/v1/PROTOCOL.md`, "Data
  plane"). `anix.agent.v1` gains the payloads that will carry each node's
  configuration, users and reports on the Agent Control stream instead of
  UniProxy, the v2board gRPC services and the WebSocket. This entry is the
  contract (A2-2); the kernel sends and accepts the payloads from A2-3,
  A2-4 and A2-5, below.
  - Control → Agent: `ControlToAgent.config` (`ConfigSnapshot`), `users`
    (`UserDelta` of `NodeUser`) and `report_ack` (`ReportAck`), fields 13 to
    15. Agent → Control: `AgentToControl.config_status` (`ConfigStatus`),
    `traffic` (`TrafficReport` of `UserTraffic` and `OnlineUser`), `logs`
    (`LogBatch` of `LogEntry`) and `status` (`NodeStatus`), fields 14 to 17.
    `Hello` gains `config_revision` (6) and `users_cursor` (7), and
    `HelloAck` gains `server_capabilities` (5).
  - Negotiation: each side sends a payload only when the other advertised
    its capability, `config.v1`, `users.v1` or `reports.v1` (name `config`,
    `users` or `reports`, version `v1`). `sdk/agentcontrol` names them and
    adds `Negotiated`.
  - At A2-2 the kernel advertised no `server_capabilities`; A2-3 to A2-5
    advertise `config.v1`, `users.v1` and `reports.v1`. An Agent that sends
    `config_status`, `traffic`, `logs` or `status` without the capability
    negotiated gets `InvalidArgument`, naming the capability, and the stream
    ends, as with a kernel built before these payloads existed. Agents built
    against the v1.1.0 SDK see no change.
  - Additive only: `agent_descriptor_test.go` now requires the descriptor to
    be a superset of v1.1.0's (every message, field, enum value and method
    unchanged) instead of equal to it apart from `go_package`, and tests
    that a removed, renamed or renumbered field fails. The proto golden file
    grows by 55 elements. The manual SDK Sync workflow runs the renamed
    `TestDescriptorExtendsExternalAgentSDK`.
- **Agent PKI: mTLS client certificates for AnixOps Agents (A2-1)**
  (`docs/architecture/module-runtime.md`, "Agent PKI"). The module CA now
  also signs agent certificates whose one URI SAN names the node,
  `spiffe://anixops/<cluster>/agent/proxy-<id>` or `.../forward-<id>`. They
  last 7 days and renew at two thirds; the kernel ignores the CSR's subject.
  - New service **`anix.agent.v1.AgentEnrollment`** (`Enroll`, `Renew`,
    `GetTrustBundle`) in its own file, `agent_enrollment.proto`, so
    `agent.proto`'s descriptor stays the v1.1.0 one. It is served on the
    agent listener (port 50051). SDK helpers for agent identities and the
    metadata keys are in `sdk/agentcontrol`.
  - Bootstraps: the node credential an agent already has (`x-node-id` with
    `x-api-key`, or a forward node's token with `x-node-kind: forward`), a
    node bound by a registration key the same way, or a one-time
    `anixagt_...` enrollment credential (at most 7 days, stored hashed) from
    `POST /api/v4/kernel/agents/enrollment-tokens` or
    `anix-control agent token create -node proxy-12`. Each credential issue
    and each enrollment is written to the operation log.
  - The listener verifies a client certificate when one is presented and
    takes the node from it, for proxy and forward nodes; forward nodes can
    now open the control stream. Envelope `node_id`s and v2board request
    `node_id`s must name the certificate's node.
  - New key `agent_control.mtls`: `optional` (default; legacy agents work
    unchanged), `preferred` (a legacy control stream is answered with
    `x-anix-auth-deprecated`) or `required` (certificates only on the Agent
    services).
  - Agent enrollment needs only the built-in CA: `module_runtime.ca_kek`
    with `pki: builtin`. `module_runtime.enabled` and the `:7443` module
    listener are not needed; the kernel now creates the CA, and runs its
    rotation maintenance, whenever `ca_kek` is set. With `pki: external`
    agent enrollment is off. See `docs/UPGRADE.md`.
  - New tables `v4_kernel_agent_enrollment` and
    `v4_kernel_agent_certificate`, protected from package adoption.
    The streams these certificates open carry the data plane of A2-3 to A2-5,
    below.
    Disabling or deleting a node and replacing a forward node's token revoke
    its certificates; the listener refuses revoked serials through a cache
    of at most 30 s, and an open stream ends at its next heartbeat.
- **Configuration push on the Agent Control stream (A2-3, `config.v1`)**
  (`sdk/api/agent/v1/PROTOCOL.md`, "Data plane";
  `docs/architecture/node-ops-service.md` section 5.5). When an agent's
  `Hello` lists `config.v1`, the kernel lists it in
  `HelloAck.server_capabilities`, for proxy and forward nodes, and sends the
  node's desired configuration (`v4_kernel_node_desired_config`) as a
  `ConfigSnapshot`: after the `HelloAck` when `Hello.config_revision` is not
  the desired revision (none, older, or from another database); when
  `node.sync` stores or forces a configuration, in place of `node.reload`;
  and when a rebuild from the node's rows, once a minute per session, moves
  the revision. A session is never sent a revision older than one it was
  sent. Agents without `config.v1`, and every agent in the field, get
  nothing new and keep receiving `node.reload`.
  - `ConfigStatus` from the agent is accepted once `config.v1` is
    negotiated (before, and without it, it is still `InvalidArgument`) and
    recorded in the new protected table `v4_kernel_node_config_status`: the
    last report with the kernel's verdict (`applied`, `failed`, `stale` for
    an older revision, `mismatch` for another hash), and the applied
    revision and hash, which only a status naming the desired revision and
    hash moves.
  - `node.sync` on a `config.v1` agent ends on the agent's `ConfigStatus`
    for the pushed revision and hash: `SUCCEEDED` when applied, `FAILED`
    (`BACKEND_FAILED`) with the agent's error otherwise; a stale or
    mismatched status does not end it. The operation runs at the
    configuration revision (`node_revision`), and the result's `ack` is the
    status. An agent that reconnects meanwhile is sent the snapshot again
    and its answer on the new session ends the operation. A sync that is not
    forced also pushes when the agent has not applied the stored
    configuration. `POST /admin/nodes/:id/sync` answers such an agent with
    the snapshot's `config_revision` and `config_hash`.
  - The snapshot carries what the legacy pulls give the node and no other
    secret. The proxy document gains `legacy_pull`: the UniProxy answer
    for no node type and for each type the node serves, built by
    `service.BuildUniProxyNodeConfig`, which the UniProxy handler now calls;
    each protocol's `config` is the v2board `GetConfig` source. The
    document's `raw_config` is read through the node credential split, as
    UniProxy reads it. The new revision lands once, at the next rebuild.
  - `/metrics` adds `anixops_agent_config_snapshots_sent_total{trigger}`
    (`hello`, `sync`, `refresh`),
    `anixops_agent_config_statuses_total{result}` and
    `anixops_agent_config_lagging_nodes`.
  - Tests: `internal/tests/nodeopsagent` on SQLite and PostgreSQL
    (negotiation, the `Hello` reconcile, `node.sync` ending on
    `ConfigStatus`, a reconnect mid-operation, parity with UniProxy and
    v2board `GetConfig`, a walk of every secret-named key), and the listener
    in `internal/grpc`.
- User deltas on the Agent Control stream (A2-4, `users.v1`). Control now
  lists `users.v1` in `HelloAck.server_capabilities` for proxy nodes and,
  to an Agent whose `Hello` lists it too, sends `UserDelta` payloads from
  the subscriber change log (`v4_kernel_subscriber_change`): on connect the
  changes after `Hello.users_cursor`, or a paged full resync when the
  cursor is 0, ahead of the log or older than its 7-day retention (also
  when rows are pruned mid-session); then a delta per batch of changes as
  the log advances, bounded to 500 users or changes a message. A node gets
  the same users as from the legacy pulls (UniProxy `user`, v2board
  `GetUsers`): the three now share `service.ActiveUsersForNodeQuery`. A
  `NodeUser` carries the id, uuid, limits and WireGuard peer fields only,
  never the e-mail, password hash or subscription token. Agents without
  `users.v1` get nothing new. `/metrics` adds
  `anixops_agent_user_deltas_sent_total{kind}`,
  `anixops_agent_user_resyncs_total{reason}`,
  `anixops_agent_users_sessions` and `anixops_agent_users_cursor_lag`.
  See `sdk/api/agent/v1/PROTOCOL.md`, "Data plane".
- **Reports on the Agent Control stream (A2-5)** (`sdk/api/agent/v1/PROTOCOL.md`,
  "Reports"). When an agent's `Hello` lists `reports.v1`, the kernel
  advertises it back in `HelloAck.server_capabilities` and accepts
  `TrafficReport`, `LogBatch` and `NodeStatus` on the stream, for the
  stream's node (a proxy node; forward-node reports join with A5). Agents
  without `reports.v1`, and every agent in the field, keep the legacy paths
  and today's `InvalidArgument` for the payloads.
  - Traffic is counted through the transaction the legacy `ReportTraffic`
    and the UniProxy push use (`v2_server_log`, the node's counters, the
    server stats and the subscriber ledger), with the node's rate, so a byte
    counts once whichever path carried it. Online IPs replace the node's
    alive set, the one `ReportOnline` feeds, and `online_users`. Logs go
    into `v2_node_log` as `ReportLogs` records them, with the runtime health
    a WireGuard entry carries. A `NodeStatus` writes the heartbeat, system
    and runtime-health columns `ReportStatus` writes.
  - A `TrafficReport` or `LogBatch` is applied at most once per node and
    batch id. The new table `v4_kernel_agent_report_batch` (protected from
    package adoption, pruned after 7 days) is claimed in the transaction that
    applies the batch. `ReportAck` answers each: `applied: true` when this
    delivery recorded it; `applied: false` without an error for a batch a
    committed delivery recorded before, which is not counted again;
    `applied: false` with an error for a batch refused for good (no batch
    id, or one over 128 bytes; a missing `user_id`; bytes beyond the
    counter range; `fields_json` that is not JSON; a node that no longer
    exists). A batch the kernel cannot record for now (the database failed)
    gets no acknowledgement and the stream stays open, so the agent's spool
    resends it. `NodeStatus` is never acknowledged.
  - `diag.v1` in the `Hello` is recorded on the session
    (`AgentControlSnapshot.diagnostics`, with `server_capabilities`), for the
    diagnosis vantage of NO-8. No diagnostic is sent yet.
- **KernelSettings contract** (`sdk/api/kernelsettings/v1`,
  `docs/architecture/settings-service.md`). Official packages read and write
  system settings per namespace instead of the protected `v2_system_config`
  and the backup configuration row. It is served on local bridge sessions
  and the module listener.
  - The kernel maps each key to at most one namespace: `mail`
    (`notification.email.*`), `invite` (`invite.*`), `nodex`
    (`forward.runtime.nodex.*`), `forward-runtime` (the runtime backend and
    Ansible keys) and `backup` (the backup configuration fields). No call
    reaches any other key.
  - Each namespace has `kernel.settings.<namespace>.read.v1`, `.write.v1`
    and `.secrets.v1` capabilities, for official packages only. Without
    `secrets`, a secret reads as `********`. The `notification.email.config`
    value holds the SMTP password, so it counts as a secret. A write that
    sends the placeholder, or asks to keep a value, keeps the stored secret.
  - Writes run in the kernel, in one transaction with the same audit
    entries the legacy handlers record and with the new request ledger
    `v4_kernel_settings_request` (a new table, kept 90 days). Before the
    call returns, the kernel reloads the backup and invite configuration it
    keeps in memory.
- **Seven more routes native** (151 of 292 now `native-flagged`), over
  KernelSettings. Byte parity holds on SQLite and PostgreSQL against the
  real server in process; the tests also compare the settings rows, the
  audit rows and the kernel's in-memory copies:
  - notification: the e-mail configuration GET and PUT, and the test send
    (15 cases against a test SMTP server). The GET answered the SMTP
    password, as before; the masking under Security now reads it as
    `********` on both sides.
  - affiliate: the invite configuration update (33 cases). All 8 affiliate
    routes are now native.
  - gost-mesh: the NodeX runtime status and diagnosis (21 cases each,
    against test NodeX servers). All 3 gost-mesh routes are now native. The
    NodeX probe now leaves from the package host.
  - platform: the backup configuration update (14 cases).

  The generic system configuration routes (list, get, put and delete) stay
  bridged. They reach every key, and a grant over every key would hold
  every secret. See `settings-service.md`.
- **Subscription group membership in `KernelSubscriber`.** The contract
  gains `GrantSubscriptionGroup`, `RevokeSubscriptionGroup` and
  `RemoveSubscriptionGroupMembers`, under the new capability
  `kernel.subscriber.groups.v1`
  (`docs/architecture/subscriber-service.md`). Only calls and messages are
  added, so v4.0.0 hosts are unaffected; the proto golden file grows.
  - A grant creates a user's `v2_user_subscription_group` row, or sets the
    given expiry, traffic and renewal price of an existing one. A
    revocation deletes one row, and `RemoveSubscriptionGroupMembers` every
    row of a group.
  - Every call is idempotent by request id through
    `v4_kernel_subscriber_request`. A missing subscriber, group or
    membership is `NotFound` and records nothing.
  - A change that alters which groups an active subscriber holds, or until
    when, appends a change-log row, so `WatchSubscriberChanges` streams the
    new `subscription_group_ids`. A change to an inactive subscriber, or to
    a membership's traffic or renewal price only, appends nothing.
- **Subscription module: membership routes.** `packages/subscription` now
  serves 20 of its 25 routes natively and declares
  `kernel.subscriber.groups.v1`. Through `KernelSubscriber`, it:
  - grants a user a group;
  - takes it away;
  - deletes a group: its members first, then its templates, plan links and
    node protocol links with the group.

  `internal/tests/subscriptioncompat` runs the real `KernelSubscriber`
  server in process. It proves byte parity, the same memberships, request
  ledger and change log on SQLite and PostgreSQL (173 cases each). 147 of
  292 routes are now `native-flagged`.
- **Order completion contract `KernelOrder`.** A new service,
  `KernelOrder.CompleteOrderPayment`, under the new capability
  `kernel.order.complete.v1` (`docs/architecture/order-service.md`). Only a
  new proto package (`anixops.kernelorder.v1`) is added, so v4.0.0 hosts
  are unaffected; the proto golden file grows.
  - The caller names a paid payment record. In one transaction the kernel
    re-checks that it pays its order (the record's user, a pending order,
    the amount covering its total), marks the order paid and completes it
    with request id `order:<id>`, the payment callbacks' id.
  - It is idempotent per trade number (`payment:<trade_no>` in the request
    ledger). A record that is not paid or names another order is refused
    and nothing is recorded.
  - It is served on local package bridge sessions and the module listener,
    to official packages only, authorized on every call.
- **Payment module: the provider callbacks.** `packages/payment` now serves
  all 20 of its routes natively and declares `kernel.order.complete.v1`:
  `POST /api/v2/payment/callback/:type` (EPay), the x402 callback, and the
  Stripe and PayPal webhooks. Without a bridge connection they stay legacy.
  - The provider signature checks are ported as is, with the gateways'
    secrets from the adopted `v2_payment_gateway`. The PayPal webhook calls
    PayPal's API from the payment host.
  - A paid callback records the payment and the gateway statistics in the
    module's tables, commits, then asks `KernelOrder` to complete the
    order. A repeat of a paid payment asks again, so a failure between the
    steps converges on the provider's next delivery, and no order is paid
    without a paid payment. If the kernel cannot be reached the callback
    fails with 502, so the provider delivers it again.
  - `internal/tests/paymentcompat` runs the real `KernelOrder` server in
    process. It proves byte parity and the same payment records, gateway
    statistics, orders, subscribers, request ledger and change log on SQLite
    and PostgreSQL (78 callback cases each), with PayPal's API faked on
    both sides. 151 of 292 routes are now `native-flagged`.
- **Order module: native order lists and details.** `packages/order` now
  serves all 13 of its routes natively (148 of 292 v2 routes are
  `native-flagged`). The administrator's and user's order lists and details
  (`order.admin.orders.get`, `order.admin.orders.id.get`,
  `order.user.order.get`, `order.user.order.id.get`) were bridged because
  their answers embedded the buyer's `v2_user` row; with the slim answers
  they read only kernel views.
  - The new kernel view `kapi_plan_name_v1` shows a plan's `id` and `name`
    and nothing else of `v2_plan`; the package declares
    `kernel.view:kapi_plan_name_v1`. The buyer's e-mail comes from
    `kapi_user_directory_v1`.
  - A user's list and detail are the caller's own orders, with the owner in
    the query.
  - `internal/tests/ordercompat` proves byte parity on SQLite and PostgreSQL
    for 55 more cases per backend: every list filter and paging edge, other
    users' orders, deleted plans and buyers, and invalid ids. A mutation
    check (owner filter, page clamp, ordering, e-mail match, plan and buyer
    names) fails the parity tests. The seeded payment time is now taken once,
    so both sides of a case see the same answer.
- **Identity module: the administrator's user directory.** identity-platform
  serves the user list and statistics natively (`identity.admin.users.get`,
  `identity.admin.users.stats.get`; 153 of 292 routes are now
  `native-flagged`).
  - One query on the package's own storage joins identity's accounts with
    Control's views `kapi_user_directory_v1`,
    `kapi_subscriber_entitlement_v1` and `kapi_plan_name_v1`
    (`native.UserDirectory`). It filters by e-mail, plan and status,
    orders, pages and counts; "active" is not banned in identity and not
    expired in Control. The total and the page are read in one
    repeatable-read transaction. The package now declares
    `kernel.view:kapi_subscriber_entitlement_v1` and
    `kernel.view:kapi_plan_name_v1`.
  - Both routes read identity's accounts, so they join
    `service.IdentityAccountReadRoutes`: they leave legacy mode only while
    identity is authoritative, and a rollback returns them to legacy.
  - `internal/tests/identitycompat` proves byte parity on SQLite and
    PostgreSQL (47 more cases per backend, 164 in all), and that the
    answers follow identity's account rather than Control's projection. A
    PostgreSQL test runs the search as the package's own role. A mutation
    check of the native search (filters, statuses, ordering, paging, page
    sizes, account source, plan names, counts) fails the tests.
  - The design and the rejected alternatives (a kernel-side search over the
    projection, a two-phase query) are in
    `docs/architecture/identity-service.md`.
- **The administrator dashboard and the user's subscription summary run
  natively, from the kernel's caches** (`docs/architecture/kernel-caches.md`).
  The kernel answers both routes from a cache in its memory, with the time
  it built the answer (`cached_at`), so they had stayed bridged. The kernel
  now keeps both caches and modules read them through typed contract
  methods, so legacy and native answers are the same entry. No invalidation
  event is needed, because no module holds a copy.
  - New contract **KernelTelemetry** (`sdk/api/kerneltelemetry/v1`,
    `anixops.kerneltelemetry.v1`). `GetDashboard` answers the dashboard
    snapshot the kernel caches for 60 seconds; `refresh` rebuilds it. The
    online users cross only as a count. Capability
    `kernel.telemetry.dashboard.v1`, held by machine-telemetry.
  - New method **`KernelSubscriber.GetSubscriptionSummary`**, family
    `kernel.subscriber.summary.v1`, held by subscription. It answers one
    subscriber's summary, which the kernel caches for 30 seconds, with the
    subscription link settings, and no token or UUID.
  - Both are served on local bridge sessions and on the module listener,
    for official packages only, and authorized on every call. They add only
    new methods, messages and fields: the proto golden file grows, and
    `kerneltelemetry` joins the CI generated-code check.
  - `GET /api/v2/admin/dashboard` (machine-telemetry) and
    `GET /api/v2/user/subscription` (subscription) are `native-flagged`,
    which makes 166 of 292. A host without a bridge connection keeps them
    legacy.
  - Parity runs on SQLite and PostgreSQL against the real kernel servers:
    15 dashboard cases and 21 summary cases. They compare the answers byte
    for byte, including a cached entry's `cached_at`, and the cache entry
    each side leaves.
- **Package hosts receive the request's scheme and host; the Telegram
  webhook is set natively.**
  - The kernel sends the original request's scheme (`https` when the
    connection was TLS, else `http`) and host (the `Host` header, only when
    it is a plain `host[:port]`) to package hosts as the new
    `DispatchRequest` and `WebSocketOpen` fields `request_scheme` and
    `request_host`; the SDK shows them as `RequestMetadata.Scheme` and
    `Host`. These are the values the kernel's bridge already gave the legacy
    handlers; no forwarding header is trusted beyond what those handlers
    read. They are protobuf fields, not request metadata JSON keys: hosts
    built with the v4.0.0 SDK decode that JSON strictly and skip unknown
    protobuf fields, so they keep working and no metadata version is needed.
    The SDK refuses a scheme other than `http` or `https` and a host that is
    not an authority.
  - `pluginhostsdk.ErrNativeUnavailable`: a native handler that cannot
    answer a request as the legacy handler would (for example, an older
    kernel sent no request address) returns it, and the router answers from
    the legacy handler; in shadow mode the comparison is skipped.
  - `POST /api/v2/admin/telegram/webhook` runs natively in the notification
    package: without a `url` it points the webhook at the request's
    `/api/v2/telegram/webhook`, with `X-Forwarded-Proto` honoured as the
    kernel's handler does. `internal/tests/notificationcompat` proves byte
    parity, the same bot row and the same Bot API calls on SQLite and
    PostgreSQL (16 cases each). The parity harness sends each case's host
    and TLS state to both sides.
  - `GET /api/v2/forward-agent/install.sh` stays bridged: its panel URL is
    Control's `forward_runtime.clean_agent.public_url` when set, process
    configuration no package can read, and only otherwise the request's
    scheme and host.
  - Extraction map: 171 `native-flagged`, 105 `bridged`, 16 `kernel-owned`.

### Fixed

- The Windows server binaries build again (#119). The sealed secret handles
  (#112) used `pluginhost.ErrLegacyUnavailable`, which only the Unix build
  defined; the non-Unix stub now defines it too.
- The legacy user dashboard no longer shows the subscription link settings.
  `GET /api/v2/user/subscription` wrote `subscribe_path` and
  `subscribe_domains` into the user's cached summary, and
  `GET /api/v2/user/dashboard` answers that same entry. For up to 30
  seconds after a summary read, the dashboard therefore showed them, and
  concurrent requests wrote the entry while others encoded it. The summary
  now answers a copy. identity's native dashboard never showed them.
- Network modules can change subscription group memberships. The module
  listener did not forward `KernelSubscriber.GrantSubscriptionGroup`,
  `RevokeSubscriptionGroup` or `RemoveSubscriptionGroupMembers`. A
  subscription module running as a network module got `Unimplemented` for
  the native membership routes, where a local host was served. A test now
  checks that the listener forwards every method of every contract.
- E-mail and invite configuration writes record an audit entry. `PUT
  /api/v2/admin/notification/email/config` and `PUT
  /api/v2/admin/invite/config` (legacy and native) wrote
  `v2_system_config` without a `v2_operation_log` entry, unlike every other
  system write. They now record the system configuration entry for the key
  they write (`notification.email.config`, `invite.frontend.config`):
  module `system`, `create` or `update`, target `system_config`, and
  content naming the key, its group and type, whether it has a value and
  whether the stored SMTP password was kept, and, for the e-mail
  configuration, `"masked_fields":["password"]` with
  `masked_fields_with_value` saying whether a password is set; never a
  value. The legacy handlers and KernelSettings (namespaces `mail` and
  `invite`) build it with the same function, so both write the same row.
- Audit entries written through the package bridge name the user. A legacy
  system handler the bridge relays to gets the actor's id only, so its
  `v2_operation_log` rows (system and backup configuration, backups, and
  now the e-mail and invite configuration) and the KernelSettings rows had
  an empty username. Both now record the user's e-mail, looked up by id.
- The administrator's order list filtered by `email` always failed: the
  joined `v2_user` made `created_at` ambiguous in the ordering. The filter is
  now a subquery, and orders created in the same second keep a stable order
  (`created_at DESC, id DESC`).
- **A paid payment no longer leaves its order pending.** The payment module
  records a paid callback, then asks `KernelOrder` to complete the order. If
  that second step failed and the provider never delivered the callback
  again, the payment stayed paid and the order pending until an
  administrator stepped in. A kernel worker now runs the same step
  (`CompleteOrderPaymentTx`, request id `payment:<trade_no>`) for such
  records (`docs/architecture/order-service.md`).
  - It runs at start and every five minutes in every Control process. It
    reads paid records whose order is pending and which have no outcome yet,
    paid more than two minutes ago (so it does not race the live callback)
    and within the request ledger's 90 days, in batches of 100 and at most
    10 batches a run.
  - The checks are the callback's: the record's user, a pending order, the
    amount covering its total. A record that fails them is refused, logged
    and recorded, and the order is left unchanged; it is not read again.
  - A payment applies once: a second run, a callback's repeat, or two
    processes at once change nothing more. See `docs/UPGRADE.md`.

## 4.1.0-rc.1 - 2026-10-01

### Security

- The agent HTTP routes authenticate the node. `POST /api/v2/agent/heartbeat`,
  `GET /api/v2/agent/tasks`, `POST /api/v2/agent/result` and
  `POST /api/v2/agent/monitor` took a node id from the body or query and
  checked nothing, so anyone could:
  - mark any proxy or forward node online;
  - take a node's queued diagnostic and forward bridge tasks, which the real
    agent then never received;
  - complete any task with a forged result: a forward runtime job and its
    forward's runtime state, or a diagnostic result shown to administrators
    (and create such results for any task id);
  - store monitoring data for any node id in the kernel's memory.

  They now require the credentials the agent WebSocket takes (`X-Node-ID` and
  `X-API-Key`, or the `node_id` and `api_key` or `token` query), checked in
  the kernel before the package gateway (`AgentHandler.RequireAgentNode`); the
  credentials never reach the package host, which gets the verified node.
  A node reports and polls only for itself: a body naming another node is
  `403`, and a result for another node's task is `404` and changes nothing.
  A heartbeat or monitoring report marks the node online in the table that
  authenticated it; without a live connection a proxy node's report used to
  mark the forward node with the same id online. See `docs/UPGRADE.md`.
- An administrator's agent task goes out only as a diagnostic task.
  `POST /api/v2/admin/agent/tasks` checked the action and params against the
  diagnostic whitelist but sent the body's `type` to the agent as given;
  `POST /api/v2/admin/agent/execute` already fixed it to `diagnostic`. Any
  other type is now refused with `400`.
- Node and node protocol writes save only their own columns.
  - **Nested objects.** `POST /api/v2/admin/nodes` and
    `POST /api/v2/admin/nodes/:id/protocols` bound the body to the kernel
    model, and GORM saved the associations nested in it.
    - A node's `protocols` moved other nodes' protocols to the new node.
    - A protocol's `node` created a node without an API key and moved the
      protocol to it.
    - `subscription_groups` created groups and linked them.

    These nested objects are now ignored, the answer no longer echoes
    them, and a body's `id` no longer picks the new row's id.
  - **Spellings.** `PUT /api/v2/admin/nodes/:id` refused `id`, `api_key`,
    `api_key_hash` and `secret`, and
    `PUT /api/v2/admin/nodes/:id/protocols/:protocol_id` refused `id` and
    `node_id`. GORM also accepts the field names (`APIKey`, `NodeID`), and
    SQLite any case (`API_KEY`). An administrator's body could replace or
    empty a node's credentials, renumber a node or protocol, or move a
    protocol to another node. Every spelling is now refused.
  - **Checks.** The check of a node's parent ran only for `parent_id` with
    a number, so `ParentID` or `"parent_id": "<id>"` could make a node its
    own parent or a cycle. A protocol update was checked with the value of
    `type` while `Type` was written, so an invalid WireGuard protocol could
    be stored. Both checks now apply to every spelling. A parent that is not
    a whole number, or two keys for one column, now fail the update.
- Forward routes no longer give users node credentials, rules or a view of
  Control's network.
  - **Node tokens.** `GET /api/v2/user/forward/rules` showed the caller's
    rules with their relay and exit nodes, API tokens included. A forward
    node's token authenticates its agent, and any user can create a rule on
    any node (`POST /api/v2/user/forward/rules`), so any user could act as
    any forward node. The answer now shows the nodes with an empty
    `api_token`. Give the nodes new tokens; see `docs/UPGRADE.md`.
  - **Agent rules.** `GET /api/v2/forward/agent/rules` is a public route
    and answered anyone with the rules of any node: every user's listen
    ports and targets. It now answers only the forward node it names, with
    that node's token (`X-API-Key`, `api_key` or `token`); a proxy node's
    key is refused.
  - **Diagnosis.** `POST /api/v2/forward/diagnose` connects from Control to
    the forward's targets, which the user chooses, so a user could probe
    Control's loopback, private and metadata addresses and read which ports
    were open. For a user, every address a target resolves to must now be
    public, and the probe connects to the address it checked; an
    administrator's diagnosis is unchanged.
- An empty token no longer authenticates an agent. The agent WebSocket and
  REST authentication (`verifyForwardNodeToken`) accepted an empty token for
  a node whose API key and hash were empty, and for a forward node without a
  token, so anyone could act as such a node: fetch its users and report
  traffic. Tokens are now compared in constant time, and an empty token is
  refused. A node without a key must be given one; see `docs/UPGRADE.md`.
- Subscription group and template writes save only their own columns.
  `POST` and `PUT /api/v2/admin/subscription/groups[/:id]` and
  `POST /api/v2/admin/subscription/groups/:id/templates` bound the body to
  the kernel model, and GORM saved the associations nested in it.
  - A group's `protocols` upserted `v2_node_protocol` rows, and the nodes
    nested in them into `v2_node`, without the node routes' checks and with
    an empty API key, and linked them to the group. Linking protocols has
    its own route, `POST .../groups/:id/protocols`.
  - A group's `templates` created templates or moved existing ones from
    other groups.
  - A template's `group` created a group, or moved the new template into
    another group than the one in the path.

  These nested objects are now ignored, and the answer no longer echoes
  them. `PUT /api/v2/admin/subscription/templates/:id` dropped `id`,
  `created_at` and `updated_at` from the update, but GORM also accepts the
  field names (`ID`, `CreatedAt`) and SQLite any case (`Id`), which changed
  a template's id or creation time; every spelling is now dropped.
- Kernel API views that filter rows are PostgreSQL security barriers.
  `kapi_system_audit_log_v1` shows only the `system` rows of
  `v2_operation_log`, but a package could define a cheap function, which the
  planner may run before the view's filter, and see every module's audit
  rows. Such views are now created `WITH (security_barrier)`, and an existing
  one is altered to be a barrier at startup.
- The PayPal webhook marks a payment paid only for a completed capture of
  the record's amount and currency. It treated `CHECKOUT.ORDER.APPROVED`
  as paid, although an approved checkout has collected nothing until it is
  captured, and it did not compare the captured amount.
  `CHECKOUT.ORDER.COMPLETED` is acknowledged without effect; its captures
  arrive as `PAYMENT.CAPTURE.COMPLETED`.
- Commission withdrawals can no longer overdraw or be refunded twice.
  - **Overdraw.** `POST /api/v2/user/invite/withdraw` checked the commission
    balance before its transaction and then subtracted the amount
    unconditionally, so concurrent requests could take the balance below
    zero. The withdrawal and its debit are now one transaction, and the debit
    is taken under the subscriber's row lock and refused below zero
    (`subscriber.AdjustBalanceTx`, ledger id `affiliate.withdraw:<id>`).
  - **Fractions.** The commission balance is a whole number of cents, but a
    withdrawal took any amount from 1. On PostgreSQL the driver truncated the
    amount bound to `commission_balance - ?`, so a withdrawal of 1.99 debited
    1 and its approval paid out 1.99; SQLite stored a fraction in the
    integer column. A fractional amount is now
    `amount must be a whole number`.
  - **Double processing.** `POST /api/v2/admin/invite/withdrawals/:id/process`
    read the withdrawal, then saved the decision unconditionally, so two
    concurrent decisions both applied and a rejection refunded twice. A
    decision now applies only while the withdrawal is pending; the other is
    `withdrawal already processed`.
  - **Refunds.** A rejection's refund was a separate write whose failure was
    only logged, leaving the withdrawal rejected and the amount lost. The
    refund is now part of the decision (ledger id
    `affiliate.withdraw.refund:<id>`): if it fails, the answer is
    `failed to process withdrawal` and the withdrawal stays pending. A
    pending withdrawal stored with a fraction is refunded its whole part,
    which is what PostgreSQL debited; one whose user no longer exists is
    rejected without a refund, as before.
  - **Upgrade note.** Pending withdrawals with a fractional `amount` were
    debited only their whole part on PostgreSQL. Review them
    (`GET /api/v2/admin/invite/withdrawals?status=pending`) before approving
    them.
  - **Minimum.** The handler serving users kept the configuration it first
    read, so an administrator's new minimum withdrawal applied only after a
    restart. Each withdrawal now reads it.
- A payment can no longer activate an order it does not pay.
  `POST /api/v2/user/payment/create` took any `order_id` with any amount the
  gateway allowed, and a paid callback marked that order paid and assigned
  its plan: a user could pay the gateway minimum for any plan, or attach
  another user's order.
  - **Creation.** With an `order_id`, the order must be the caller's, still
    pending, and the amount its total to the cent. Otherwise the answer is
    `订单不存在`, `订单已支付或已取消` or `支付金额与订单金额不符`.
    `/api/v2/payment/x402/create` and `/api/v2/payment/fiat/create` also
    answer `订单不存在` for another user's order; their amounts already
    came from the order.
  - **Callbacks.** A paid callback for a record created before this fix that
    names another user's order, or pays less than its total, records the
    payment but leaves the order unpaid and its plan unassigned. Such a
    payment is logged for an administrator.
- Users see only their own payment records. `GET /api/v2/payment/x402/check/:id`
  (by trade number or numeric id) and `GET /api/v2/user/payment/status/:trade_no`
  answered any user's record; another user's record is now `支付记录不存在`.
  The public `GET /api/v2/payment/status/:trade_no` is unchanged.
- Administrators' payment gateway responses no longer carry secrets. The
  gateway list, create and update answers showed the whole `config`, with
  EPay's `key`, Stripe's `secret_key` and `webhook_secret`, PayPal's
  `client_secret` and similar values. These now read `********`.
  - A configuration saved back with `********` keeps the stored secret, so
    the admin page's edit form works unchanged.
  - A configuration that is not a JSON object is shown as `********` whole.
- The administrator audit trail no longer records credentials. The audit
  middleware stored the raw body of every administrator write request in
  `v2_audit_log.request_body` (up to 4 KiB) and logged its first 512 bytes.
  That included user passwords, payment gateway keys (also inside the
  gateway's JSON `config` string), SMTP and S3 credentials, and bot tokens.
  - **Redaction.** Bodies are now redacted before they are logged or stored.
    Any field whose name contains `password`, `secret`, `token`, `key`,
    `private`, `credential` or `uuid` becomes `[REDACTED]`, except public
    names such as `public_key` and `key_id`. So does the `value` of a
    sensitive system setting, sent as `{"key","value"}` or to
    `PUT /admin/system/configs/:key`.
  - **Non-JSON bodies.** A body that is not JSON, or is larger than 64 KiB, is
    recorded only by its size.
  - **Old rows.** Existing rows are not rewritten; `docs/UPGRADE.md` shows how
    to clear them.
- User access tokens are verified in one place, `internal/authn`, and can be
  revoked (N8). It covers the HTTP middleware, the admin monitor WebSocket
  and the gRPC interceptor.
  - **Pinning.** The algorithm is pinned to HS256, which closes the
    algorithm-confusion gap. `iss`, `exp` and `iat` are required.
  - **Session id.** New tokens carry a session id (`sid`); the login
    response is unchanged.
  - **Revocation tables.** New tables `v4_kernel_identity_revocation`
    (per user: `not_before`, `token_version`) and
    `v4_kernel_identity_session_revocation` (session denylist). They are
    cached in memory and reloaded every 5 s.
  - **Triggers.** Banning or deleting a user, or changing their password,
    email, admin flag or ban flag, revokes that user's existing tokens at
    once. Before, a banned user's token kept working until it expired (24 h
    by default). Updates that resend unchanged values revoke nothing.
  - `utils.ParseToken` is removed; use `authn.Default().Verify`.
- Administrator routes no longer run a path id as SQL. The notification
  template update and delete and the withdrawal processing passed the raw
  `:id` to GORM, which runs a non-numeric id as an inline condition (for
  example `0 OR 1=1`, which matches every row). They now parse the id:
  - an invalid template id answers "template not found" on update and
    "invalid template id" on delete, where delete used to leak the database
    error;
  - an invalid withdrawal id answers 404 "withdrawal not found", as before.

### Removed

- The legacy source/Docker Compose installer in the root `install.sh`
  (`ANIX_CONTROL_LEGACY_SOURCE_INSTALL=1`). It built images on the target
  host against the release policy. `install.sh` now only forwards to the
  frozen systemd release installer and no longer carries version fields
  (`check_release_version.py` and AGENTS.md updated).
- Removed the legacy V2bX/Xray proxy-node test tooling, which was never part of
  a release build: `cmd/integration-test`, `cmd/configgen`, `cmd/report`,
  `cmd/verify`, `cmd/subtest`, the `internal/tests/integration` harness packages
  (`binary`, `clients`, `config`, `runner`, `echo`, `e2e`, `local`, `mock`), the
  `integration-test.yml` workflow, the `make test-integration` target,
  `config/examples/`, `tools/mock_gost_api.py`, and the unused
  `config/scripts/{setup_integration.go,generate-grpc.sh,coverage.sh,test-all.sh}`
  and `api/grpc/gen.ps1` helpers (use `api/grpc/gen.sh`). The package rollout
  tests in `internal/tests/integration` are kept.
- Removed Go code that no binary reaches: the unused `internal/websocket`
  subscription hub, the in-memory agent task store, the never-registered gRPC
  `ConfigSyncService` implementation (the `.proto` and generated code are
  unchanged), the in-process Control plugin executor registry and its
  GOST mesh / NAT egress / nftables forward executors (the production kernel
  never installed it), the `gost.Manager` rule-sync methods, and unused helpers
  in the cache, compat v2, gRPC, middleware, parser, utils and service layers.
  Unwired but implemented notification, invite commission, load balancer,
  backup cleanup and Telegram bot features are intentionally kept. Test-only
  helpers moved into test files, and backup tests now write to temporary
  directories instead of the source tree.
- `golang.org/x/net` is now an indirect dependency.

- Removed dead frontend code from `web/`: the unreferenced
  `views/admin/forward/ForwardCard.vue`; the System page's hidden runtime
  config editor state and save handler (`saveForwardRuntimeConfig`,
  `runtimeConfigPreview`, `applyDefaultRuntimeAnsibleConfig`,
  `runtimeSaving`, `runtimeValidationError`), which the template never
  rendered (runtime settings stay editable on the Local Runtime and NodeX
  Runtime pages); 21 API client helpers that only tests called (17 in
  `api/admin.js`, `getDashboard` and `getKnowledgeDetail` in `api/user.js`,
  `getKernelPluginReleaseArtifact` and the `diagnoseKernelTopology`
  compatibility wrapper in `api/kernel.js`); unused `menuRegistry`
  re-exports and admin extension exports from `extensions/runtime.js`; and
  the unused `PRODUCT_NAME` and repository URL constants.
- Removed 95 unused i18n keys from both `en` and `zh-CN`, plus the legacy
  literal-translation entries whose source strings no longer appear in the
  frontend, backend, packages, or agent (23 in `en`, 30 in `zh-CN`).
- Stripped UTF-8 byte order marks from nine frontend source files.

- Removed obsolete and personal repository files: the Windows-era `.claude/`
  directory (personal settings, memory, and `v2board.exe` build commands),
  `.superpowers/`, the agent plans/specs under `docs/superpowers/`, the
  2026-04 agent work plans (`docs/guide/forward-runtime-work-plan.md`,
  `docs/guide/flux-panel-workstream.md`), the retired 3.1-to-4.0 planning docs
  (`docs/FEATURE_ROADMAP.md`, `docs/architecture/upgrade-program.md`,
  `docs/architecture/plugin-platform-roadmap.md`), stale V2bX-era and one-off
  docs (`docs/V2BX_LOCAL_NODE_SETUP.md`, `docs/ANSIBLE_INTEGRATION_GUIDE.md`,
  `docs/arco-design-vue-setup.md`, `docs/guide/test-release-v2.0.2-test.1.md`,
  `docs/audit/admin-workbench-verification-2026-07-18.md`,
  `docs/coverage/grpc-coverage.html`), the personal-domain Nginx configs in
  `config/deploy/nginx/`, the unused `config/deploy/gost/` bundle, and the
  V2bX-era `scripts/check-health.sh` and `scripts/setup.sh` (which carried a
  hard-coded token). `docs/FEATURE_ROADMAP.md` is no longer accepted as
  documentation evidence by `config/scripts/check_docs_updated.sh`.

### Changed

- CI has a fast lane for pull requests and a full lane for everything else
  (`config/scripts/classify_changes.py`).
  - **Fast lane.** The required checks, plus the heavy jobs whose paths
    changed.
    - Docker and Kubernetes smokes, the PostgreSQL jobs, and the forward,
      Agent and package jobs each run only for their areas.
    - The race detector and benchmarks run only in the full lane.
    - Backend tests no longer wait for the quality gates.
    - Documentation-only PRs skip the Go jobs.
  - **Full lane.** Runs on `go_dev` pushes, tags, a nightly schedule, manual
    runs, the `ci:full` label, and workflow or Go dependency changes.

- Releases follow an individual-developer flow (`docs/RELEASING.md`).
  - **Cutting a release.** `config/scripts/prepare_release.py <version>`
    sets every declared version and dates the CHANGELOG. Merge that through
    a pull request, then push the `vX.Y.Z` tag.
  - **Package set.** The tag pipeline signs every package under `packages/`
    at the tag version: 18 today, including `platform` and `affiliate`. The
    old per-stage package list pinned releases to 4.0 and 16 packages;
    v4.1.0 can now ship.
  - **Release body.** The GitHub Release body is the tag's CHANGELOG
    section. Suffixed tags are prereleases and never become the latest
    release.
  - **Removed gates.** The release-stage contract, the public rehearsal, the
    signed evidence bundle, and the canary and support approvals are gone,
    together with their scripts. So are the `OPERATOR_DEPLOYMENT.md`,
    migration dry-run and legacy signature-verifier release assets.
    `v4.0.0` keeps its evidence bundle, and its guides still describe it.
  - **Kept.** Package signing with the protected root (checked against the
    shipped trust root), the cosign-signed multi-architecture image with SBOM
    and provenance, the source SBOM, checksums, the release manifest and the
    full test suite before release.
  - **Policy check.** `check_release_workflow.sh` shrinks from 997 to about
    380 lines of essentials. Its self-test now mutates the real workflow.
- **A successful payment now activates the plan at once.** The payment
  callback completes the paid order through the entitlement engine; before,
  an administrator had to complete paid orders.
  - If the activation fails (for example, the plan was deleted), the payment
    stays recorded, the order stays paid for an administrator, and the
    failure is logged.

- 21 v2 routes moved out of identity-platform (N7). Paths and responses are
  unchanged; the routes stay bridged to the same kernel handlers.
  - **New packages.** `platform` takes system configuration, audit logs and
    backup (12 routes, `platform.admin.system.*`). `affiliate` takes
    commissions, withdrawals and invite statistics and configuration (8
    routes, `affiliate.*.invite.*`).
  - **forward.** `POST /api/v2/user/reset` (Flux reset flow) moves to
    `forward` as `forward.user.reset.post`.
  - identity-platform keeps 24 routes: login, register, profile, dashboard,
    user administration, MFA, and invite codes. The builder, route catalog,
    extraction map and route gates know the two new package ids.
  - **Transition.** Old identity-platform releases keep working: the kernel
    still accepts their old route ids for the moved routes and runs the new
    owner's handler. While both packages declare a route, the new owner
    serves it (`internal/compat/v2/moved_routes.go`). Install `platform` and
    `affiliate`, and upgrade `forward`, before upgrading identity-platform.
- `anix-control module ...` commands log to stderr, so their JSON output on
  stdout can be piped (for example into `jq`).
- The AnixOps contracts and SDKs are now their own Go module,
  `github.com/AnixOps/anix-control/sdk`, in `sdk/`.
  - **Moves.** `api/{pluginhost,packagebridge,modulepki,identity,kernelidentity}`
    moved to `sdk/api/...`, and `pkg/{moduletls,pluginhostsdk,packagebridgesdk,modulesdk,packagestoresdk,v2compat}`
    moved to `sdk/...`. Import paths change accordingly; the wire formats do
    not.
  - **Consumers.** Other AnixOps services can depend on the contracts and
    SDKs, versioned by `sdk/vX.Y.Z` tags, without pulling in the kernel. The
    kernel uses the module through a local `replace`.
  - **Boundary gate.** `check_package_boundaries.sh` now fails when the SDK
    module depends on the kernel module. The SDK contract tests that use the
    kernel's real bridge moved to `internal/tests/bridgecontract`.
  - **CI and tooling.** CI builds, vets, tests (including race), lints,
    tidies and scans the SDK module. The Dockerfile copies `sdk/go.mod`
    before downloading modules.

- The generic Control package host and the identity-platform host now run
  on `pluginhostsdk.Router`. They have no native routes, so every request
  still passes through the bridge to its legacy handler.
- Package migration indexes are materialized per release.
  - Source `packages/*/migrations/index.json` files use the
    `__ANIXOPS_PACKAGE_VERSION__` token.
  - `build_package.py` writes the build version and a SHA-256 for every step
    script into the packaged index. It also rejects unknown index fields,
    source-provided digests and malformed step ids.
  - Packages built for any tag other than `v4.0.0` previously failed: the
    source index was pinned to `4.0.0` and had to equal the build version.
- The kernel now parses and verifies the migration index when it materializes
  a Control artifact. It checks the index digest, the package and version,
  every step id and path, and every step digest. The verified steps are
  exposed on the artifact reference so package migrations can be run through
  the ledger. v4.0.0 indexes without step digests stay valid.
- Manifest `capabilities` are validated by Control.
  - Names are lowercase and unique.
  - In the `kernel.` namespace only the listed forms are accepted:
    `kernel.observed-state`, `kernel.storage.v1`,
    `kernel.storage.adopt:<table>` and `kernel.view:kapi_<name>_v<N>`.
  - Kernel and identity tables cannot be adopted.
  - See `docs/architecture/plugin-kernel-contract.md`.

- Documentation now treats containers as the primary deployment.
  - README, `docs/README.md`, `docs/control-boundary.md`,
    `docs/features.md`, AGENTS.md and the UPGRADE alpha section point to the
    Compose and Helm paths first. The systemd installer is marked frozen in
    the release installation guide, and `scripts/install.sh` prints a notice.
  - New `docs/reference/environment-variables.md` lists all `ANIX_CONTROL_*`
    variables. It is generated from the configuration structure and kept
    current by `TestEnvironmentVariableReferenceIsCurrent`.
  - `TODO.md` now aims the production upgrade at containers and tracks the
    multi-replica (HA) work.

- Rewrote `docker-compose.prod.yml` for container-first production.
  - It runs only Control against an external PostgreSQL: a one-shot
    `migrate` service, then `control`.
  - The image is pinned by digest (`ANIX_CONTROL_IMAGE`), with no local
    build.
  - Settings come from `control.env` (`config/deploy/compose/control.env.example`).
    The JWT secret and database password come from `secrets/` files
    passed as `ANIX_CONTROL_*_FILE`.
  - Hardening: read-only root filesystem with an exec `/tmp` tmpfs,
    `cap_drop: ALL`, `no-new-privileges`.
  - Operations: `/readyz` healthcheck, 90 s stop grace period, rotated JSON
    logs; ports published on `127.0.0.1` by default.
  - Removed the bundled Redis (unused by the code), Postgres, Prometheus,
    Grafana and nginx services and their mounts of files that did not
    exist.
- `docker-compose.yml` is now a development stack: it builds the `source`
  target with a throwaway PostgreSQL and no longer bind-mounts `web/public`
  over the built frontend.
- The nginx and Prometheus configs moved to `config/deploy/examples/` as
  host-side examples for the published ports (`config/docker/` is gone).
- `.env.example` now documents the Compose variables (`ANIX_CONTROL_IMAGE`,
  bind addresses, ports) instead of settings the server never read.
- `docker-smoke` also runs the production Compose file against a separate
  PostgreSQL: `migrate` completes, `control` becomes healthy, stops cleanly.

- The container image was rebuilt for container-first deployments.
  - **Targets:** `source` (default) builds from the checkout. `release`, used
    only by CI, copies the exact release binary, frontend and signed
    `identity-platform` bootstrap package. A fresh database therefore
    bootstraps without extra files
    (`ANIX_CONTROL_PLUGINS_IDENTITY_BOOTSTRAP_PACKAGE_DIR` is preset).
  - **Base images:** pinned by digest. The Go and frontend stages
    cross-compile on the build platform.
  - **Runtime:** runs as uid 10001 (`anixops`, previously uid 1000
    `v2board`) under `tini`, with no config file, and works on a read-only
    root filesystem with a writable `/tmp`. `HEALTHCHECK` uses `/readyz`.
    Ansible state goes to `/tmp/.ansible`.
  - **Contents:** only the ansible playbooks and `ansible.cfg` are copied.
    `.dockerignore` keeps `config/deploy/ssh`, inventories, keys, `.env`
    files and `config/tls` out of the build context. The legacy `/app/v2board`
    symlink is gone.
- Release images are published to `ghcr.io/anixops/anix-control` instead of
  Docker Hub.
  - Platforms: `linux/amd64` and `linux/arm64`.
  - Tags: `X.Y.Z`, `X.Y` (stable only) and `sha-<commit>`.
  - SBOM and provenance attestations are attached, and the digest is signed
    with cosign keyless signing.
  - `docker-image.txt` records the digest, platforms and signature.
  - `check_release_workflow.sh` enforces these properties.
  - Pushes to `go_dev` publish `:edge` and `:sha-<commit>` images for
    pre-release testing.
- `Docker Build Smoke` now runs the image instead of only building it:
  `migrate` against PostgreSQL; a read-only, non-root container configured
  only by environment; `/readyz`, `/livez` and an unauthenticated `/api/v3`
  401; then a graceful `docker stop` that must exit 0.

- Recorded the production baseline and the local upgrade rehearsal from
  `v4.0.0-alpha.7` to `go_dev` on a copy of the 2026-09-29 production database
  (`docs/architecture/release-line-status.md`, `docs/RC-EVIDENCE-4.0.x.md`).
  Subscriptions (360/360) and UniProxy (45/45) were byte-identical, and all
  82 `/api/v2` GET routes returned the same status. `docs/UPGRADE.md` gains an
  alpha-to-4.0.x upgrade section: build identification, the five added kernel
  tables, the package install window, and network isolation for rehearsals.
  It also documents the empty-password DSN fix. `TODO.md` tracks the
  production upgrade, the random order of forward observability targets, and
  the missing switch for outbound background workers.

- `/api/v2` route resolution no longer re-reads and re-hashes every installed
  package artifact on each request. Successfully verified route declarations
  are cached per signed release (keyed by release id, artifact SHA-256, stored
  trust-root fingerprint and configured trust-root fingerprint; LRU-bounded to
  256 releases; failures are never cached), shared by the HTTP and WebSocket
  gateways. Installations, the official plugin row and trust-root activity are
  still read on every request (four small queries in total), so disabling a
  package, bumping its generation, or retiring its trust root takes effect on
  the next request. With 16 installed ~10 MiB packages on SQLite a resolution
  drops from about 197 ms to about 0.22 ms. `internal/compat/v2` joins the
  benchmark smoke CI job.

- The required "Go Quality Gates" CI job now runs the plugin-only `/api/v2`
  route gate (`check_plugin_only_routes.py`, which includes the route catalog
  check), the `config/scripts` Python unit tests, and generated-code drift
  checks for `api/pluginhost` and `api/packagebridge` on every pull request.
  Previously the route gate ran only on release tags and the Python tests never
  ran in CI.

- Made the `go_dev` CI pipeline green again. Go moves to `1.26.8` (go.mod
  toolchain, CI, SDK sync workflow, and a `golang:1.26-alpine` Docker builder),
  and `google.golang.org/grpc` moves to `v1.83.2` (with `golang.org/x/net`
  `v0.58.0`, `x/text` `v0.41.0`, `x/crypto` `v0.55.0`), which clears every
  govulncheck finding that reaches our code while keeping `go 1.25.0` as the
  module minimum. The web lockfile picks up fixed `postcss`, `nanoid` and
  `brace-expansion`, and Vitest moves to `^4.1.11`, so `npm audit` is clean.
- CI scanners are pinned (`golangci-lint` `v2.14.0`, `govulncheck` `v1.8.0`,
  `gosec` `v2.29.0`) so new upstream rules no longer turn `go_dev` red without a
  code change. The root pipeline drops the nonexistent `production` branch
  trigger, runs on every pull request again (its jobs become the required
  checks for `go_dev`), and cancels superseded pull-request runs.

- Rewrote the repository entry points: `AGENTS.md` is now a concise English
  rules file for the v4 kernel and package bridge, branch/PR workflow and
  required checks, build/test commands, the documentation sync gate, version
  bump surfaces, release policy, Flux-clone and runtime guardrails, the
  Control Center, and credential rules. The dated Flux clone status moved into
  `docs/guide/flux-panel-clone.md`. `ROADMAP.md` now points at the maintained
  roadmap documents, and `TODO.md` keeps only open items plus a new
  "Implemented but not wired" list and deployment hygiene gaps.
- `docs/reference/repository-layout.md` is the single repository layout
  document (the README copy was removed); `docs/intro/README.md` gained a
  "v4 architecture at a glance" section; `docs/README.md` and
  `docs/guide/README.md` index every current guide; docs no longer link to
  gitignored local files, deleted docs, `config/examples/`, or Windows paths.
- `.github/BRANCH_PROTECTION.md` documents the `go_dev` ruleset, and
  `.github/CODEOWNERS` is a single valid UTF-8 default rule.
- Repaired GBK-mojibake comments in `Makefile`, `config/config.prod.yaml`, and
  `docker-compose.prod.yml` (which also lost its UTF-8 BOM); the repaired
  `make help` text no longer has unterminated quotes. No configuration values
  changed.
- `.gitignore` now ignores agent-local state (`.claude/settings.local.json`,
  `.claude/projects/`, `.superpowers/`).
- Corrected documentation made stale by PR #7 and PR #8: `TODO.md` (removed
  the deleted `test-all.sh`/`coverage.sh` item; gost-mesh/nftables-forward
  Control validation must now be rebuilt; gost-mesh is QUIC/WSS with TUIC out
  of v1 scope; new "Later" section), the release-workflow row in
  `docs/features.md` (`v4.0.0` was published), the audit registers (current
  toolchain, commands, packages, workflows; removed `internal/websocket` hub),
  the RC roadmap/evidence notes, and the trust-root paragraph in
  `docs/architecture/plugin-kernel-contract.md` (Control keeps one active
  root and retires the others at startup).

- Imported the Control Center into `control-center/` as a single snapshot of the
  archived `AnixOps/Anixops-control-center` repository (`master` merged with
  `production`, without committed release binaries or assistant notes). It stays
  a separate Go module, `github.com/AnixOps/anix-control/control-center`, and
  its CI and release pipelines moved to `.github/workflows/control-center.yml`
  and `control-center-release.yml` (tags `control-center-v*`, never marked as
  the latest release). The Center web and Flutter clients dropped the AI, Web3
  and unrouted observability mock pages whose Workers endpoints are being
  removed. `go_dev` is now the only long-lived branch.
- The root CI pipeline now ignores changes limited to `control-center/**`, and
  its gosec and swag steps, the Makefile `swagger` target and the Docker build
  context exclude `control-center/`.
- Imported the Control Center Cloudflare Workers API into
  `control-center/workers/` as a single snapshot of the archived
  `AnixOps/Anixops-control-center-worker` repository, trimmed to the routes the
  Control Center clients use (platform probes, auth/MFA, users, nodes,
  node-groups, playbooks, tasks, schedules, notifications, dashboard, audit
  logs, SSH, plugins, agents, logs, backups, batch, SSE/WebSocket). Incidents,
  governance, webhooks, Kubernetes/load-balancer/mesh/autoscaling, AI/vector,
  Web3/IPFS and developer-mode routes were removed, and the unused `AI` binding
  was dropped. D1 migrations are unchanged. CI runs from
  `.github/workflows/control-center-workers.yml`; deployment stays on Cloudflare
  Workers Builds (root `control-center/workers`, branch `go_dev`).

### Added

- **Subscriber contract (F2).** `KernelSubscriber`
  (`sdk/api/kernelsubscriber/v1`, design in
  `docs/architecture/subscriber-service.md`) is the kernel's contract for
  shared subscriber state: entitlements, traffic counters, subscription
  credentials, balances, and a directory with a change feed for node user
  lists.
  - Domain modules will call it instead of writing `v2_user`, per capability
    family (`kernel.subscriber.{entitlements,traffic,credentials,balance,directory}.v1`).
  - Writes are idempotent by request id.
  - The contract is registered in the proto compatibility and drift checks.
  - **Entitlement engine (F2a).** `internal/subscriber.ApplyEntitlementTx` is
    now the one writer of plan activations, with the request ledger
    `v4_kernel_subscriber_request`. Order completion and administrator plan
    assignment use it; their results are unchanged.
  - **Traffic ledger (F2b).** `RecordTrafficTx` and `ResetTrafficTx` are now
    the only writers of subscriber traffic counters: node reports, the traffic
    service, forward flow and manual resets.
    - Updates run in user-id order, which removes a deadlock risk between
      concurrent node reports.
    - A batch id makes a report apply once.
  - **Subscriber directory and change log (F2c).**
    - `subscriber.Active` defines the subscribers a node serves; UniProxy and
      v2board gRPC user lists use it.
    - `v4_kernel_subscriber_change` records every change that can alter a
      node's user list: entitlements, ban, uuid, traffic exhaustion or reset,
      creation and deletion. It is pruned after 7 days.
    - New kernel view `kapi_subscriber_entitlement_v1` exposes entitlements
      and counters, without token or uuid.
  - **Contract served (F2d).** `KernelSubscriber` is served on local package
    bridge sessions and on the mTLS module listener to official packages.
    Each method family is authorized by its own signed capability:
    `kernel.subscriber.{entitlements,traffic,credentials,balance,directory}.v1`.
    - Writes are idempotent by request id.
    - Directory reads carry no token.
    - `WatchSubscriberChanges` streams each change with the subscriber's
      current state, and answers `RESYNC` for pruned cursors.
- **Knowledge pilot: the first domain module on an adopted table.**
  - `packages/knowledge` now has its own host with native handlers for all 6
    routes, on the kernel's `v2_knowledge` table adopted in place
    (`kernel.storage.v1`, `kernel.storage.adopt:v2_knowledge`).
  - `internal/tests/knowledgecompat` proves byte parity with the legacy
    handlers on SQLite and PostgreSQL. The PostgreSQL run is part of the
    `package-storage-postgres` job.
  - Legacy and native share the table, so each route's mode switches freely
    through the installation's `routes` configuration.
  - `config/package-extraction.json` now marks the knowledge routes and
    identity's 15 group A routes `native-flagged`.
- **Ticket module on adopted tables.** `packages/ticket` serves its 8
  routes natively on `v2_ticket` and `v2_ticket_message`, adopted in place.
  `internal/tests/ticketcompat` proves byte parity on SQLite and PostgreSQL,
  and the PostgreSQL run is part of CI.
- **Notification module on adopted tables.** `packages/notification` serves
  19 of its 24 routes natively on the `v2_notification_template`,
  `v2_notification_log`, `v2_telegram_bot` and `v2_telegram_user` tables,
  adopted in place, and reads members' e-mail addresses through
  `kapi_user_directory_v1`. The Telegram Bot API calls those routes make are
  ported into the package. `internal/tests/notificationcompat` proves byte
  parity on SQLite and PostgreSQL, and the PostgreSQL run is part of CI. The
  e-mail configuration and test send, setting the webhook, and the public
  Telegram webhook stay bridged.
- **Platform module on adopted tables.** `packages/platform` serves 4 of its
  12 routes natively: the backup configuration, list and statistics on
  `v2_backup_config` and `v2_backup_record`, adopted in place, and the system
  audit log through the new kernel view `kapi_system_audit_log_v1` (the
  `v2_operation_log` rows of module `system`; read-only).
  `internal/tests/platformcompat` proves byte parity on SQLite and
  PostgreSQL, and the PostgreSQL run is part of CI. The system configuration
  routes, updating the backup configuration, and creating, deleting and
  restoring backups stay bridged. `EnsureKernelAPIViews` now leaves out a
  view whose source table does not exist yet.
- **Plan module, the first on KernelSubscriber.** `packages/plan` has its own
  host and serves 7 of its 12 routes natively: the admin plan CRUD, the
  assignment and the user plan list.
  - It runs on `v2_plan` and `v2_event`, adopted in place.
  - An administrator's assignment calls `KernelSubscriber.ApplyEntitlement`
    over the bridge connection (`kernel.subscriber.entitlements.v1`). The
    package never writes `v2_user`.
  - Assignments are now idempotent on the legacy and native paths alike. The
    request id is `plan.assign:<plan>:<user>:<digest>`, a digest of the
    request's `Idempotency-Key` (else its request id) and the expiry, and it
    is recorded in `v4_kernel_subscriber_request`. A retried request applies
    once, and a new request is a new grant, as before.
  - `internal/tests/plancompat` proves byte parity on SQLite and PostgreSQL,
    and the same `v2_user` rows, request ledger and change log, against the
    real KernelSubscriber server. The PostgreSQL run is part of CI.
  - The five `/api/v2/speed-limit/*` routes stay bridged: they are forward
    limits on forward tunnels and join the forward package later.
  - The parity harness can send request headers (`Case.RequestHeaders`).
- **Order module.** `packages/order` has its own host and serves 9 of its 13
  routes natively: the coupon routes, order statistics, status changes,
  cancellation, "mark paid" and the user's order creation.
  - It runs on `v2_order` and `v2_coupon`, adopted in place. Plans are read
    through the new kernel views `kapi_plan_catalog_v1` and
    `kapi_plan_subscription_group_v1`, the buyer's current plan through
    `kapi_user_directory_v1`.
  - "Mark paid" completes the order through
    `KernelSubscriber.ApplyEntitlement` (`kernel.subscriber.entitlements.v1`)
    with the kernel's request id `order:<order id>`, so a plan is granted once
    whichever side completes the order. The package never writes `v2_user`.
    Completion pays no commission and sends no notification, as in the
    kernel.
  - The four order list and detail routes stay bridged: their answers embed
    the buyer's `v2_user` row with its subscription token and UUID.
  - `internal/tests/ordercompat` proves byte parity on SQLite and
    PostgreSQL, and the same orders, coupons, subscribers, request ledger and
    change log, against the real KernelSubscriber server. The PostgreSQL run
    is part of CI, and a change under `packages/*/native` now runs the
    PostgreSQL jobs in the pull request lane.
  - `EnsureKernelAPIViews` leaves out a view whose source table does not
    exist.
- **Payment module.** `packages/payment` has its own host and serves 16 of
  its 20 routes natively: gateway administration, payment records and
  statistics, the user's channels, payments and their status, the method
  list, and x402 and fiat payment creation.
  - It runs on `v2_payment_gateway`, `v2_payment_record` and `v2_payment`,
    adopted in place. As the gateways' owner it holds their secrets; its
    administrator answers redact them as the kernel's do.
  - Orders are read through the new kernel view `kapi_order_billing_v1`
    (buyer, total, status) only. No native route changes an order or a
    subscriber, and none calls a payment provider: the fiat routes are
    stubs, as in the kernel.
  - The four callback routes stay bridged. A paid callback marks the payment,
    the gateway statistics and the order paid and completes the order in one
    kernel transaction, with no contract yet for the order's part.
  - `internal/tests/paymentcompat` proves byte parity on SQLite and
    PostgreSQL, and the same payment records, gateways and orders. The
    PostgreSQL run is part of CI.
- **Affiliate module.** `packages/affiliate` has its own host and serves 7
  of its 8 routes natively: the user's commissions, withdrawals and
  withdrawal request, and the administrator's withdrawal list and
  decisions, invite statistics and configuration.
  - It runs on `v2_commission_record`, `v2_commission_withdraw` and
    `v2_invite_config`, adopted in place.
  - Other domains are read through kernel views: the new
    `kapi_user_referral_v1` (who invited whom),
    `kapi_subscriber_entitlement_v1` (the commission balance) and the new
    `kapi_affiliate_settings_v1`, which shows the one non-sensitive
    `v2_system_config` row holding the frontend settings
    (`invite.frontend.config`). A view that filters rows is a
    `security_barrier` view on PostgreSQL, so a package's own functions
    cannot see the rows it hides.
  - Withdrawals debit and rejections refund the commission balance through
    `KernelSubscriber.AdjustBalance` (`kernel.subscriber.balance.v1`), with
    the ledger ids the kernel's handlers use, so a balance changes once
    whichever side serves the request. The package never writes `v2_user`.
    The contract already covered the commission balance and is unchanged.
  - A native withdrawal is recorded as a reservation (status `-1`) until its
    debit applies, and a rejection claims the withdrawal before refunding
    it, so no failure pays out or refunds an undebited amount.
  - Updating the configuration stays bridged: it writes `v2_system_config`,
    which no package may adopt and no contract writes.
  - `internal/tests/affiliatecompat` proves byte parity on SQLite and
    PostgreSQL (80 cases each), and the same withdrawals, balances, request
    ledger and configuration, against the real KernelSubscriber server. The
    PostgreSQL run is part of CI. The parity harness now tells a path its
    route does not match from a 404 the handler answers.
- **Forward module.** `packages/forward` has its own host and serves 17 of
  its 80 routes natively: the forward lists and display order, the tunnel
  list, creation and the deletion of an unused tunnel, the tunnels a
  forward may use, granting and listing tunnel permissions, a forward's
  ingress latencies, the node statistics, the user's legacy rules and the
  administrator's `POST /api/v2/user/reset`.
  - It runs on `v2_forward`, `v2_forward_tunnel`, `v2_forward_user_tunnel`,
    `v2_speed_limit`, `v2_forward_rule` and `v2_forward_latency_bucket`,
    adopted in place. None of its native routes changes what a node runs.
  - Forward nodes are read through the new `kapi_forward_node_v1` (every
    column but `api_token`), the runtime backend through the new
    `kapi_forward_runtime_settings_v1` (three keys of `v2_system_config`, a
    `security_barrier` view), users through `kapi_user_directory_v1` and
    their speed limit through `kapi_subscriber_entitlement_v1`.
  - `v2_forward_node`, `v2_forward_clean_agent` and `v2_forward_runtime_job`
    are now protected kernel tables that no package may adopt: they hold
    the forward nodes' API tokens, the clean agents' tokens, and clean agent
    jobs whose payloads carry a node's token.
  - The subscriber traffic reset (`POST /api/v2/user/reset`, type 1) goes
    through `KernelSubscriber.ResetTraffic` (`kernel.subscriber.traffic.v1`).
    Its request id is `forward.reset_traffic:<user>:<digest>`, a digest of
    the request's `Idempotency-Key` (else its request id); the legacy
    handler now derives and records the same id, so a retry applies once
    whichever side serves it.
  - The other 63 routes stay bridged, with the reason in the host's route
    map: forward nodes and Ansible machines (node tokens, the kernel's gost
    client cache, probes), every change that applies forwards or legacy
    rules on nodes, diagnoses, runtime status and jobs, the observability
    routes that read `v2_node`, clean agents, and flow accounting.
  - `internal/tests/forwardcompat` proves byte parity on SQLite and
    PostgreSQL (167 cases each) and the same forwards, tunnels,
    permissions, counters, request ledger and change log, against the real
    KernelSubscriber server. The PostgreSQL run is part of CI.
- **Identity routes outside group A.** identity-platform serves 5 of the 9
  natively: the user's profile and dashboard, and the administrator's user
  detail, traffic reset and subscription reset.
  - **Account reads.** The profile, dashboard and user detail take the
    account (email, administrator, staff and ban flags) from identity's
    store. Identity's store is current only while identity is
    authoritative, so Control lets them leave legacy mode (shadow or native)
    only then; the identity rollback returns them to legacy with group A.
    They switch on their own: group A's rule and the cutover are unchanged.
  - **Subscriber fields.** Plan, traffic and expiry, and the subscription
    token and proxy uuid that the profile and the detail show, come from
    `KernelIdentity.GetSubscriber` for that one user, never from a view.
    `GetSubscriber` now includes the subscriber's plan, as the v2 detail
    does. The native dashboard is computed on every request; the kernel's
    was cached for 30 seconds.
  - **Resets.** The traffic and subscription resets go through
    `KernelSubscriber.ResetTraffic` and `ResetCredentials`; identity-platform
    now declares `kernel.subscriber.traffic.v1` and
    `kernel.subscriber.credentials.v1`. They change only the subscriber, so
    they switch at any time.
  - **Idempotent resets.** A reset's request id is
    `identity.reset_traffic:<user>:<digest>` or
    `identity.reset_subscribe:<user>:<digest>`, a digest of the request's
    `Idempotency-Key` (else its request id). The kernel's legacy handlers
    derive the same id and record it in the subscriber request ledger, so a
    retry applies once whichever side serves it; a retried subscription
    reset answers the token the first one issued.
  - **Contract.** `KernelSubscriber.ResetCredentials` and
    `AdjustEntitlement` answer `NotFound` for a subscriber that does not
    exist, instead of recording an empty change.
  - **Still bridged.** The administrator's user list and statistics: their
    one query mixes identity's ban flag with the subscriber's expiry, and
    the list shows every user's subscription token. The user's invite code
    list and generation: affiliate data that Control keeps.
  - `internal/tests/identitycompat` proves byte parity and the same Control
    state (counters, tokens, request ledger, change log, revocations) on
    SQLite and PostgreSQL, and that the reads answer identity's account
    rather than Control's projection.
- **Subscription module.** `packages/subscription` has its own host and
  serves 17 of its 25 routes natively: subscription groups and templates,
  a group's node protocol links, a plan's groups, a user's groups, the
  group statistics and the format and protocol lists.
  - It runs on `v2_subscription_group`, `v2_subscription_template`,
    `v2_plan_subscription_group` and `v2_subscription_group_node_protocols`,
    adopted in place. The kernel's subscription renderer and order
    completion keep reading them; the module's writes leave the same rows.
  - Other domains are read through kernel views: `kapi_plan_catalog_v1`,
    `kapi_subscriber_entitlement_v1` and the new
    `kapi_user_subscription_group_v1` (a subscriber's groups and their
    expiry), `kapi_node_protocol_v1` (a protocol's node) and
    `kapi_node_heartbeat_v1` (a node's last report). None shows a token,
    UUID, e-mail address, key or protocol settings.
  - Eight routes stay bridged: deleting a group and granting or removing a
    user's group write `v2_user_subscription_group`, which only the kernel
    writes and `KernelSubscriber` cannot edit yet (an extension is proposed
    in `docs/architecture/subscriber-service.md`); a group's protocols and
    the protocol pool answer node rows with keys; the preview renders a
    user's subscription; the link settings read process configuration; the
    user's summary comes from the kernel's cache.
  - `internal/tests/subscriptioncompat` proves byte parity on SQLite and
    PostgreSQL (104 cases each) and the same groups, templates and links,
    and that the bound types mirror the kernel model. The PostgreSQL run is
    part of CI.
- **Proxy node module.** `packages/proxy-node` has its own host and serves
  7 of its 31 routes natively: the load balancer list, detail, creation,
  update and deletion, the node statistics and a node's runtime logs.
  - It runs on `v2_load_balancer` and `v2_node_log`, adopted in place. The
    node statistics, and whether a node exists, come from the new kernel
    view `kapi_node_status_v1` (each node's id, status, last check and
    traffic counters, no credentials).
  - `v2_node` and `v2_authorized_key` are now protected kernel tables that
    no package may adopt. `v2_node` holds each node's API key, key hash and
    secret, which the kernel's node authentication checks, and
    `v2_authorized_key` the registration keys that mint them; a package
    that could read or write them could act as any node and read every
    subscriber's proxy credentials from UniProxy.
  - The other 24 routes stay bridged, with the reason in the host's route
    map: node CRUD, credentials and raw configuration (node credentials,
    and protocols with Reality private keys in the answers), configuration
    validation (the kernel's WireGuard validator), authorization keys,
    registration, heartbeat and runtime health, the agent WebSocket,
    UniProxy, and the load balancer statistics and health check (forward
    nodes).
  - `internal/tests/proxynodecompat` proves byte parity on SQLite and
    PostgreSQL (56 cases each) and the same load balancer rows. The
    PostgreSQL run is part of CI.
- **Protocol runtime module.** `packages/protocol-runtime` has its own host
  and serves 3 of its 20 routes natively: the protocol templates and the
  administrator's diagnostic task history and detail.
  - It runs on `v2_agent_diagnostic_task`, adopted in place. The agents'
    HTTP poll now checks a pending task against the diagnostic whitelist
    again before handing it out, so a task written outside the kernel's
    checks fails instead.
  - `v2_node_protocol` (Reality and WireGuard server private keys, custom
    configurations, the rows the kernel builds node configurations from
    without validating them again) and `v2_wireguard_peer` (users' WireGuard
    keys) are now protected kernel tables that no package may adopt. The
    protocol routes stay bridged.
  - The other 17 routes stay bridged, with the reason in the host's route
    map: node protocols, Agent Control (the kernel's gRPC control streams),
    the administrator's agent list, monitoring and tasks (the agents' live
    connections in the kernel's memory), and the agent routes (node
    credentials, node status, forward bridge tasks).
  - `internal/tests/protocolruntimecompat` proves byte parity on SQLite and
    PostgreSQL (22 cases each). The PostgreSQL run is part of CI.
- **Machine telemetry module.** `packages/machine-telemetry` has its own host
  and serves 2 of its 5 routes natively: the administrator's hourly traffic
  series and user traffic ranking.
  - It adopts no table: the traffic log comes from the new kernel view
    `kapi_traffic_log_v1` (`user_id`, `u`, `d`, `rate` and `log_at` of
    `v2_server_log`), e-mail addresses from `kapi_user_directory_v1`.
  - The dashboard (users, orders and the online set in the kernel's cache,
    cached itself), the system information (the kernel binary's build
    metadata) and the monitoring WebSocket stay bridged.
  - `internal/tests/machinetelemetrycompat` proves byte parity on SQLite and
    PostgreSQL (42 cases each). The PostgreSQL run is part of CI.
- **Gost mesh module.** `packages/gost-mesh` has its own host and serves 1
  of its 3 routes natively: the administrator's gost API connection test,
  which reads no table. The NodeX runtime status and diagnosis stay bridged:
  they use the NodeX token in the protected `v2_system_config`.
  `internal/tests/gostmeshcompat` proves byte parity (23 cases) against test
  gost APIs that answer, refuse, fail, answer what the client cannot decode,
  or do not listen. The PostgreSQL run is part of CI.
- **WireGuard module.** `packages/wireguard` has its own host and serves its
  one route natively: the administrator's WireGuard server keypair, which
  reads and stores nothing. `internal/tests/wireguardcompat` proves the same
  answer with the random keys masked, and that both sides answer a fresh
  X25519 pair. The PostgreSQL run is part of CI.

- The kernel side of the identity module, `KernelIdentity` (N9). It is served
  on the local package bridge and on the module listener.
  - **Capability.** A new `kernel.identity.v1` capability. Only the current
    generation of an official package whose signed release declares it may
    call, checked on every call; identity-platform declares it.
  - **Subscribers.** `CreateSubscriber` is idempotent on the account UUID and
    allocates the `v2_user` row, whose password never matches.
    `UpdateSubscriber` takes the v2 admin entitlement fields, and a new plan
    fills group, traffic and limits as the admin API does. `DeleteSubscriber`
    also revokes the user's tokens.
  - **Projection.** `ApplyAccountProjection` is versioned and monotonic. A
    ban or demotion revokes at once. Password and TOTP are mirrored back
    until finalize.
  - **Other calls.** `PublishRevocation` feeds the revocation store.
    `ResolveActorAccess` returns the v2 permission fields.
    `GetIdentitySettings` returns the registration policy, rate limits, admin
    MFA configuration, token lifetime and authority state.
  - **Tables.** New tables `v4_kernel_identity_account` (account links and
    projection versions) and `v4_kernel_identity_authority` (authority state
    and import checkpoint).
  - **SDK.** `packagebridgesdk.Client.Conn()` lets a host call further kernel
    contracts over its bridge connection.
  - The v2 admin user update now shares its entitlement logic
    (`service.SubscriberEntitlements`) with `UpdateSubscriber`.
- Deployment of network modules (N6).
  - **`Dockerfile.module`.** One image per package, built from the
    package's own host or the generic host. Distroless, uid 65532, about
    15 MB, remote mode by default.
    - `go_dev` publishes `ghcr.io/anixops/anix-module-identity-platform:edge`
      and `:sha-<commit>` for amd64 and arm64, signed with cosign.
  - **Compose.** The `docker-compose.modules.yml` overlay runs
    identity-platform as its own container next to Control; the guide is
    `config/deploy/compose/modules.md`.
  - **Helm (chart 0.2.0).**
    - `moduleRuntime` turns on Control's mTLS module listener: port 7443 on
      the Deployment and Service, and the CA key from the Secret.
    - `modules.<id>` adds one Deployment per module, with an optional
      NetworkPolicy.
    - Rendering fails without a CA key or with modules but no module
      runtime.
  - **CLI.** `anix-control module runtime list|set` selects a package's
    runtime (`local` or `remote`).
  - **CI smoke tests.** Both build the module image and log in through
    identity-platform running as a separate service:
    `modules_compose_smoke.sh` (production Compose files) and
    `modules_kind_smoke.sh` (the chart on kind, two replicas, NetworkPolicy
    on, pod replacement).
- Identity token contract and identity core module (N10a).
  - **`sdk/identitytoken`.** Verifies identity access tokens for any AnixOps
    service.
    - It checks the EdDSA signature against a published, unrevoked `kid`,
      and requires the issuer, audience and the required claims (`sub` equal
      to `user_id`, `sid`, `tv`, `jti`), with 60 s of leeway.
    - It includes the JWKS types.
    - Tests run the `contracts/identity/v1` golden and negative fixtures.
  - **`identity/`.** A new Go module, `github.com/AnixOps/anix-control/identity`:
    the product-neutral identity core, which depends only on the SDK
    (boundary gate).
    - **Signing keys:** Ed25519 keys sealed under a KEK, with a
      NEXT → ACTIVE → RETIRED rotation policy and revocation.
    - **Tokens:** per-audience token issuing and a JWKS rendering.
    - **Discovery:** the OpenID discovery document.
  - CI and the local gates tidy, vet, test, race-test, lint, scan and
    vulnerability-check the new module.
- Identity tokens are revoked by token version.
  - **What changed.** A session-ending change identity projects (ban,
    demotion, password or email change) now carries the account's new token
    version (`ApplyAccountProjectionRequest.token_version`, new). The kernel
    ends identity tokens with a lower `tv` claim. Before, it ended every token
    issued up to that second, so a user who logged in again within the same
    second got a dead token.
  - **Kernel tokens.** HS256 tokens carry no `tv` and are still ended by time.
    A token-version revocation no longer ends every future HS256 token of the
    user, which mattered after a rollback.
  - **Guard.** A version that did not rise above the last one projected falls
    back to time, so a revocation cannot be missed.
  - **Schema.** New columns `v4_kernel_identity_revocation.identity_not_before`
    and `v4_kernel_identity_account.token_version`.
  - **Acceptance.** The identity acceptance logs a demoted administrator in
    again at once.
- Identity acceptance on Compose and kind (N13).
  - **Shared flow.** The cutover acceptance is now
    `config/scripts/identity_cutover_acceptance.sh`: import, cutover, native
    login, ban and demotion revoking within 5 seconds, logout, rollback,
    second cutover and finalize.
  - **Kind.** The kind modules smoke runs it against two identity replicas.
  - **Compose.** The Compose modules smoke runs it, then stops the identity
    module: new logins fail while issued identity tokens still verify from
    the keys Control persisted.
- Identity cutover, rollback and finalize (N12b, `internal/identitycutover`).
  Each is recorded in the new table `v4_kernel_identity_cutover`.
  - **Cutover.** `POST /api/v4/kernel/identity/cutover` runs in the
    background (`GET /api/v4/kernel/identity` follows it).
    - It catches identity up with a delta import, then pauses group A: the
      v2 gateway answers 503 with `Retry-After` and lets dispatched requests
      finish.
    - It imports the last changes, then switches the authority to
      `identity` and group A to native in one transaction.
    - It waits until the identity host serves group A natively, and
      switches both back if the host does not within 30 seconds.
  - **Rollback.** `POST /api/v4/kernel/identity/rollback` returns group A to
    the legacy handlers until finalize.
  - **Finalize.** `POST /api/v4/kernel/identity/finalize`, a day after the
    cutover or with `{"force": true}`:
    - makes legacy passwords unusable and empties `v2_user_mfa`;
    - stops the mirror;
    - makes Control refuse HS256 tokens, also after restarts.
  - **Consistency.** Configuration writes that would make group A partly
    native, native before the cutover, or legacy while identity is
    authoritative are refused.
  - **Complete deltas.** Delta imports now also carry legacy MFA changes
    (disabling MFA touches the user). Every import deletes the identity
    accounts of deleted subscribers (new
    `ImportAccountsRequest.deleted_user_id`).
  - **Bootstrap.** No default administrator is created once identity is
    authoritative.
  - **Acceptance.** The Compose modules smoke now drives the whole move
    against the remote identity module:
    - import, cutover and an EdDSA login;
    - a ban that revokes within 5 seconds, and a logout that ends one
      session;
    - a rollback, after which a natively created user logs in through the
      legacy handler;
    - a second cutover and finalize, after which HS256 tokens are refused.
  - **Runbook.** `docs/UPGRADE.md` gains "Moving Logins To The Identity
    Module" (prerequisites, cutover, rollback window, finalize).
  - **Package migrations** gain the `__PKG_NAME_PREFIX__` token everywhere
    identity's migrations are applied in tests.
- Rollback-safe native identity routes, and logout (N12a).
  - **Legacy mirror.** Until finalize, every native change the legacy routes
    read is mirrored into `v2_user` and `v2_user_mfa`, so switching group A
    back to legacy keeps logins working:
    - the password hash of new registrations and admin-created users, through
      the new `CreateSubscriber.legacy_mirror` field (applied with the
      subscriber, revoking nothing);
    - TOTP setup, enable and disable.
  - **Rollback test.** `internal/tests/identitycompat` registers and enables
    MFA natively, then logs in through the legacy handler.
  - **Logout.** `POST /api/v4/identity/logout` ends the calling session (its
    `sid`) at once and until the token would have expired. Other sessions of
    the user continue. HS256 and EdDSA tokens alike.
- Native user administration in identity-platform (N11c): create, update,
  ban, unban and delete, serving once their mode is native.
  - **Projection.** Identity changes the account and projects email, admin,
    staff and ban flags to Control, which revokes sessions exactly as v2
    does.
  - **Password changes** also mirror the hash and MFA state to the legacy
    columns.
  - **Entitlements** go through `UpdateSubscriber`.
  - **Contract.** New `KernelIdentity.GetSubscriber` returns the v2 user
    object for admin answers. `CreateSubscriber` gains `is_admin` and
    `is_staff`. Control keeps emails as identity sends them: registration
    lowercases, v2 administration stores them as given.
  - **Parity.** `internal/tests/identitycompat` compares 27 more cases on
    SQLite and PostgreSQL, the responses and Control's resulting
    subscribers, revocations and MFA rows. Generated uuid, token and times
    are masked.
- Native MFA routes in identity-platform (N11b): the six user MFA routes
  (status, TOTP setup and enable, disable, verify, backup code regeneration)
  and the admin MFA configuration. Like login, they serve once their mode is
  native.
  - **Storage.** TOTP secrets are sealed and backup codes kept as keyed
    hashes in identity (`identity/account` MFA operations).
  - **Admin configuration.** It lives in identity's settings document with
    the v2 defaults, value coercions and normalization; login applies it too.
  - **Parity.** `internal/tests/identitycompat` compares 26 more cases with
    the v2 handlers on SQLite and PostgreSQL. Masked: generated secrets and
    codes, and `last_used`, which identity keeps to the second.
- Native login and registration in identity-platform (N11a). They serve once
  their route mode is native, which the identity cutover sets; until then
  both routes stay legacy.
  - **Parity.** Responses equal the v2 handlers byte for byte, except the
    token: messages, key order, `Retry-After`, the MFA challenge and
    enrollment answers, and the permission fields.
    `internal/tests/identitycompat` checks 31 cases on SQLite and
    PostgreSQL, the latter in the CI PostgreSQL job.
  - **Login.** Identity checks accounts, bcrypt passwords, bans and MFA
    (TOTP with one step of skew; backup codes consumed on use). Expiry is
    read from `kapi_user_directory_v1`. The token is EdDSA for
    `aud=anix-control`.
  - **Registration.** It creates the subscriber through `CreateSubscriber`.
    Its new `invite_code` field is validated and consumed with the
    subscriber in one kernel transaction, with the v2 messages.
  - **Identity core.** It gains `identity/throttle` (attempt limits shared by
    replicas) and `identity/settings`. The account store gains lookup,
    creation, MFA verification and login attempts (migration `004_login`).
  - identity-platform also declares `kernel.view:kapi_user_directory_v1`.
  - **Harness.** `internal/tests/packagecompat` can mask values that differ
    by design, require headers, send warm-up requests, and passes the client
    IP and user agent to native routes.
- Kernel-led account import into the identity module (N10c).
  - **Identity side.** The core gains `identity/account`, which stores
    accounts, MFA and import runs in identity's own tables (migration
    `003_accounts`).
    - TOTP seeds are sealed and backup codes kept as KEK-keyed hashes
      (`identity/secretbox`).
    - Versions rise only on real changes, so a repeated batch changes
      nothing.
    - identity-platform serves `ImportAccounts`, `BatchGetAccounts` and
      `ExportAccounts` when a KEK is configured.
  - **Kernel side.** `internal/identityimport` copies the `v2_user` identity
    columns and `v2_user_mfa` in checkpointed batches.
    - An interrupted import resumes. A delta re-sends what changed since the
      previous import started.
    - Legacy users are linked in `v4_kernel_identity_account` under
      deterministic account UUIDs.
    - The authority state becomes `importing`. Imports are refused once
      identity is authoritative.
    - Invite codes stay with Control.
  - **Admin API.** `GET /api/v4/kernel/identity` (state and progress) and
    `POST /api/v4/kernel/identity/import` (`{"delta": bool}`, one at a time).
  - **Contract.** New, additive fields: `ImportedMFA.last_used_unix` and
    `last_method`.
  - **Package migrations.** New `__PKG_NAME_PREFIX__` token (and
    `Store.NamePrefix`, `Store.ExpandScript` in `packagestoresdk`) for index
    and constraint names, which PostgreSQL cannot schema-qualify. It expands
    to nothing on PostgreSQL and to the table prefix on SQLite. A PostgreSQL
    test applies identity-platform's migrations in a real package schema.
- Control verifies identity tokens (N10b, kernel side).
  - **Key refresh.** `internal/identitykeys` pulls the identity module's
    token keys with `IdentityService.GetTokenKeys`. It refreshes every 5
    minutes, and at once (rate limited) when a token names an unknown `kid`.
    - Keys are persisted in the new table `v4_kernel_identity_token_key`, so
      tokens keep verifying while identity is down.
    - Refused: keys with another issuer or audience, and malformed keys.
    - Keys identity no longer lists are dropped; revoked keys are kept so
      their tokens fail.
  - **Verification.** `internal/authn` accepts EdDSA tokens (issuer
    `anixops-identity`, audience `anix-control`) beside the kernel's HS256
    tokens, for the HTTP middleware, the monitor WebSocket and the gRPC
    interceptor. The same revocation store checks both kinds (token version,
    session, not-before).
  - **JWKS.** `GET /api/v4/identity/jwks.json` (public, cached 5 minutes)
    publishes the accepted keys.
  - **Host connection.** `pluginhost.Supervisor.PackageConn` reaches a
    running package host, local or remote, for contracts it serves beside
    the host protocol.
- Identity signing keys in the identity module (N10b, host side).
  - **Storage.** identity-platform now declares `kernel.storage.v1`. Its
    embedded migration index adds `002_signing_keys`, which the kernel ledger
    runs when the host starts.
  - **Keys.** The host keeps its Ed25519 signing keys in its own storage
    (`identity/keystore`).
    - They are sealed under `ANIX_IDENTITY_KEK` or `ANIX_IDENTITY_KEK_FILE`.
    - Rotation runs in the host every minute. It takes a PostgreSQL advisory
      lock, so replicas never race.
    - Without a KEK the host publishes no keys and signs nothing.
  - **Service.** The host serves `IdentityService.GetTokenKeys` next to the
    host protocol: live keys with their states and ends, issuer
    `anixops-identity`, audience `anix-control`. `modulesdk` gains a
    `ServiceRegistrant` hook for this.
  - **Local hosts.** A new `identity.kek` setting (`ANIX_CONTROL_IDENTITY_KEK`,
    secret) is passed only to the local identity-platform host, through the
    supervisor's per-package environment.
  - **Deployment.**
    - Compose: `docker-compose.modules.yml` requires a new `identity_kek`
      secret.
    - Helm: `modules.<id>.extraEnv` (chart 0.2.1) carries it, for example
      from a Secret.
    - Both module smokes set it.
  - The kernel module now requires the identity module (`replace => ./identity`).
  - **Upgrade note:** from this version identity-platform needs package
    storage. On PostgreSQL the kernel's database role must be allowed to
    create the package role (`CREATEROLE`, as for other storage packages);
    without it the identity host fails to start after the upgrade.
- Module SDK for network modules (N5).
  - **`pkg/modulesdk.Run`.** Runs a host as the kernel's local child process
    or, with `ANIX_MODULE_MODE=remote`, as a network module.
    - Enrolls from a credential file, or uses externally issued
      certificates.
    - Stores and renews its certificate (0600 files) and reuses it after a
      restart.
    - Serves the host protocol over mTLS, accepting only the kernel.
    - Binds, heartbeats and rebinds.
    - Answers `/livez` and `/readyz`.
    - Drains gracefully on SIGTERM.
    - The official generic and identity-platform hosts, and the storage test
      fixture, now start through it; local behaviour is unchanged.
  - **`packagebridgesdk.NetworkClient`.** The remote package bridge.
    - Session tokens travel on every call.
    - A call rejected for an unknown session binds again and retries once.
    - Concurrent rebinds collapse into one.
  - **`Resume`.** `pluginhostsdk.ResumablePackage` and `Router.Resume` let a
    drained network module serve again after it binds to a new generation.
  - **`packagestoresdk`.** PostgreSQL pools fetch the current storage lease
    before every new connection, so rotated role passwords heal without
    `28P01` failures.
  - **Trust bundle.** The kernel exports the module CA bundle for
    deployments: `GET /api/v4/kernel/modules/trust-bundle` and
    `anix-control module ca bundle`.

- Remote runtime for Control packages (N4).
  - **Selecting the runtime.** A package can run from network module
    instances instead of a local child process.
    - Set it with `PUT /api/v4/kernel/modules/runtimes/:plugin_id`
      (table `v4_kernel_plugin_runtime`).
    - Remote requires `module_runtime.enabled` and PostgreSQL.
    - A change applies at the package's next lifecycle operation.
  - **Instance pool.** Remote hosts live in the same host supervisor as
    local ones.
    - Calls go round-robin over the instances bound to the generation.
    - An instance that fails at the transport is ejected.
    - Health is cached for 2s, so per-frame WebSocket checks stay local.
    - Dispatch, WebSocket relays, ledger migrations and fencing use the same
      code as local hosts.
  - **Starting a remote generation.** It waits
    (`module_runtime.bind_timeout`, default 2m) for a bound, healthy
    instance.
    - A new version keeps the old generation serving until then.
    - The same version fences the old generation first so its instances
      rebind.
  - **Storage.** Replicas of one generation share one storage lease instead
    of rotating each other's password. `module_runtime.database_host` sets
    the database address in remote leases. Remote packages cannot lease
    SQLite storage.
  - **Startup order.** The module listener and remote runtime start before
    restart reconciliation, so remote packages never start locally by
    mistake.

- Kernel module listener and remote bridge sessions (N3).
  - **Listener.** With `module_runtime.enabled`, the kernel serves `ModulePKI`
    and the package bridge on an mTLS listener (`module_runtime.listen`,
    default `:7443`).
    - TLS 1.3 only.
    - Every RPC except `Enroll` needs a verified, unrevoked module
      certificate.
    - Revocations made by the kernel take effect on the next call.
  - **Bind and sessions.** Remote instances call `Bind` and get a session
    token for their package's current generation.
    - Later calls must carry the token from the same module identity.
    - Heartbeats keep a session for 15 s and report fencing and draining.
  - **Generation sessions.** Capabilities now live in a per-generation
    `GenerationSession`, so any instance of a generation can redeem them,
    once.
    - Local hosts keep their private socketpair on top of the same state.
    - Remote installations are admitted once the remote runtime manager
      lands; until then `Bind` answers `FailedPrecondition`.
  - **Maintenance.** The kernel promotes rotated module CAs and prunes expired
    certificate records every hour.

- Built-in module PKI for network modules (N2).
  - **CA.** `internal/modulepki` is an ECDSA P-256 CA.
    - Its key is sealed under `module_runtime.ca_kek`.
    - A name constraint limits it to `spiffe://anixops/...` identities.
    - It is created at startup when `module_runtime.enabled` is set.
    - Rotation keeps the next and retired CAs trusted while their
      certificates are valid.
  - **Certificates.** Short-lived, 24h by default, with exactly one SPIFFE
    URI SAN; requested subjects and SANs are ignored. Renewal runs over mTLS.
  - **Enrollment credentials.** Hashed, one-time or reusable, consumed
    atomically. Revoking one revokes the certificates issued through it.
  - **Administration.** `POST/GET/DELETE /api/v4/kernel/modules/enrollment-tokens`,
    `POST /api/v4/kernel/modules/ca/rotate`, and the CLI
    `anix-control module token|ca ...`.
  - **External CA.** `module_runtime.pki: external` loads a trust bundle and
    kernel certificate (for example from cert-manager) and reloads them on
    change.
  - **`pkg/moduletls`** holds the SPIFFE identity rules and TLS 1.3
    configurations shared by the kernel and modules. Peers are verified by
    identity on every handshake, including resumed ones.
  - **New tables:** `v4_kernel_service_ca`, `v4_kernel_module_enrollment`,
    `v4_kernel_module_certificate`.
  - **New settings:** `module_runtime.*` (`ANIX_CONTROL_MODULE_RUNTIME_*`),
    off by default.

- Contracts for network modules and the identity service (N1).
  - **New protocols.**
    - `api/modulepki/v1` `ModulePKI`: `Enroll`, `Renew`, `GetTrustBundle`.
    - `api/identity/v1` `IdentityService`: `GetTokenKeys`,
      `BatchGetAccounts`, `ImportAccounts`, `ExportAccounts`.
    - `api/kernelidentity/v1` `KernelIdentity`: subscriber allocation,
      account projection, revocation, actor access, settings.
  - **New RPCs on existing protocols.** `Bind` and `Heartbeat` on
    `KernelPackageBridge`, and `Resume` on `ControlPackageHost`. Existing
    hosts answer them with `Unimplemented`, so v4.0.0 packages are
    unaffected.
  - **Compatibility gate.** `internal/tests/protocompat` checks every
    AnixOps protobuf contract against `contracts/proto/descriptors.golden`.
    Removing or renumbering a method, field or enum value fails; additions
    need an explicit `-update`.
  - **Token contract.** `contracts/identity/v1` fixes the EdDSA access-token
    claims and the tokens the kernel must reject.
  - **CI.** The protobuf drift check covers the new generators.
  - **Design documents.** `docs/architecture/module-runtime.md` and
    `docs/architecture/identity-service.md`. `package-extraction.md` no
    longer keeps identity in the kernel: login and credentials become the
    first network module.

- Extraction gates and a legacy/native comparison harness (M3).
  - **Extraction map.** `config/package-extraction.json` records every
    `/api/v2` route's extraction mode (`bridged`, `native-flagged`,
    `native`) and where its legacy handler lives. All 292 routes are
    `bridged`.
  - **Route gate.** `check_plugin_only_routes.py` enforces the map:
    - a `native` route binds the bare gateway and has no legacy handler left;
    - `native-flagged` and `native` routes need a package host that
      implements them;
    - the identity-platform exception, formerly hardcoded, is now the map's
      `identity-bridge` source, checked against `internal/identitybridge`.
  - **Inventory.** The route inventory reports each route's
    `legacy_handler`.
  - **Worker gate.** `check_plugin_only_workers.py` fails when `cmd/server`
    starts a new business worker and keeps the list of the seven legacy
    domain workers shrink-only.
  - **Boundary gate.** `check_package_boundaries.sh` fails when
    `packages/...` or `pkg/...` depend on `internal/`. Test imports need a
    reasoned allowlist entry.
  - **CI.** All three gates and their tests run in the required Go Quality
    Gates job.
  - **Harness.** `internal/tests/packagecompat` (`RunRead`, `RunWrite`) runs
    a route's legacy handler and its native implementation on identically
    seeded databases. It compares status codes, bodies normalized with
    `v2compat`, and, for writes, the database state. It uses SQLite, and
    also PostgreSQL schemas when `ANIX_TEST_POSTGRES_DSN` is set.

- Package migrations run through the migration ledger when a storage
  package's host starts (M3).
  - **Scope.** Applies to releases that declare `kernel.storage.v1`. After
    `plugin.install`, `enable`, `update` or `rollback` starts the host, the
    dispatcher runs the release's migration index before the operation
    succeeds.
  - **Ledger.** There is one run per lifecycle generation, with id
    `index.<index digest>`. Upgrades record an `operator-managed:` backup
    reference.
  - **Host side.** The host applies its embedded index through
    `packagestoresdk.IndexMigrator`, the new
    `pluginhostsdk.RouterConfig.IndexMigration` hook, and reports
    `packagestoresdk.StepsDigest`.
  - **Check.** The kernel requires that digest to match the verified index
    of the artifact.
  - **Failures and restarts.** A failed migration stops the host and fails
    the operation. A Control restart confirms the recorded run instead of
    migrating again.
  - **Other packages.** Packages without the capability, including all
    v4.0.0 packages and identity-platform, are unaffected.
  - **Test fixture.** `internal/tests/packagefixture/storagehost` is a real
    host binary used by the end-to-end tests on SQLite and PostgreSQL.

- Per-package database storage and the `LeaseStorage` bridge RPC (M3).
  - **Roles.** On PostgreSQL, `internal/packagestore` gives every package a
    login role `anix_pkg_<id>` (NOINHERIT, 4 connections, member of the
    privilege-less group `anix_packages`) and a kernel-owned schema
    `pkg_<id>` in which the role creates its own tables.
  - **Grants.** Grants come only from the signed manifest:
    `kernel.storage.adopt:<table>` grants DML on the table and its sequences,
    and `kernel.view:<view>` grants `SELECT`. Each lease replaces the
    previous grants, so a dropped capability is revoked.
  - **Leases.** Hosts call the new session-scoped RPC `LeaseStorage`.
    - It is fenced like `GetPackageConfig`.
    - It returns a connection string for the package role only. Each lease
      rotates the password through a SCRAM verifier computed by the kernel.
    - The kernel's database role needs `CREATEROLE`; without it leases fail
      with an explicit error.
    - SQLite shares the kernel's file with a `pkg_<id>_` table prefix and
      provides no isolation.
  - **Ledger.** The new kernel table `v4_kernel_package_storage` records each
    package's role, schema, grants and lease generation.
  - **View.** The kernel API view `kapi_user_directory_v1` exposes
    non-secret `v2_user` columns. It is created at startup; a failure is
    logged and does not stop Control.
  - **SDK.** `packagebridgesdk.Client.LeaseStorage` and
    `pkg/packagestoresdk` (`Open`, `SharedOpener`, `Store.Table`,
    `RunEmbeddedMigrations` with per-step digests and a `schema_migrations`
    state table).
  - **CI.** The new job `package-storage-postgres` runs the grant tests as a
    non-superuser `CREATEROLE` role. It also runs the PostgreSQL package
    rollout tests, which no job ran before.

- A per-route package router in the host SDK (M3).
  - **Router.** `pkg/pluginhostsdk.Router` polls `GetPackageConfig` every
    5 s and serves each route in `legacy`, `shadow` or `native` mode.
    - A failed poll keeps the last modes.
    - Routes without a native handler stay `legacy` and are reported as
      `mode_unsupported`.
    - `shadow` returns the legacy response, then compares the native one in
      the background with a timeout and a concurrency limit.
    - WebSocket routes always relay through the bridge.
  - **v2compat.** `pkg/v2compat` holds the v2 panel envelope
    (`PanelSuccess`, `PanelError`) and `NormalizeForCompare`. The kernel's
    panel helpers now use it, and their output is byte-identical.
  - **Health and metrics.** The supervisor calls `Health` on running hosts
    every 30 s and keeps the returned details. `/metrics` exports them as
    `anixops_package_config_status`, `anixops_package_route_mode` and the
    `anixops_package_native_*` and `anixops_package_shadow_*` counters.

- Package route modes and the `GetPackageConfig` package bridge RPC (M3).
  - **Route modes.** Control package configuration documents reserve a
    top-level `routes` key that maps v2 route ids to `legacy`, `shadow` or
    `native`.
  - **Validation.** The kernel checks the modes against the release's
    verified compatibility routes: `shadow` only on GET routes, and WebSocket
    routes stay `legacy`. It then removes the key before applying the
    package's own schema.
  - **Reading the config.** Hosts read their configuration with the new
    session-scoped bridge RPC `GetPackageConfig`.
    - It needs no per-request capability: it is authorized by the session's
      package id, version and lifecycle generation.
    - Disabled packages and stale versions or generations are fenced.
  - **SDK.** `packagebridgesdk.Client.GetPackageConfig` reports an older
    kernel as `ErrSessionOperationUnsupported`, which means every route stays
    `legacy`.

- A Helm chart for Kubernetes (`config/deploy/helm/anix-control`), single
  replica with an external PostgreSQL.
  - `Recreate` strategy. `replicaCount` other than 1 is rejected until
    multi-replica support lands.
  - A `migrate` init container. It is used instead of a Helm hook so it
    always sees the release's Secret and ConfigMap.
  - Probes: startup and liveness on `/livez`, readiness on `/readyz`.
  - Settings come from a ConfigMap of `ANIX_CONTROL_*` variables. Secrets,
    chart-created or `existingSecret`, are mounted as `_FILE` files. Config
    and secret checksums roll the pod.
  - Security: non-root uid 10001, read-only root filesystem, all
    capabilities dropped, `RuntimeDefault` seccomp, exec `emptyDir` `/tmp`.
  - Optional: gRPC Service for nodes, Ingress, `ServiceMonitor`, and an
    ansible inventory/SSH Secret.
  - CI: `Helm Chart Checks` (strict lint, kubeconform on several value sets,
    guard failures) and `Kubernetes Smoke`.
  - `.gitignore` now ignores only the root `/anix-control` binary. The bare
    `anix-control` pattern also matched any directory of that name, including
    the chart. The smoke installs the freshly
    built image into kind with an in-cluster PostgreSQL, probes it, upgrades
    it and uninstalls it.
- Database leases (`internal/lease`, table `v4_kernel_lease`) keep single-instance
  background work in one Control process per database. The following run only
  in the process holding the `control.singleton-workers` lease:
  - the forward runtime job executor and forward agent bridge worker;
  - the flow and monthly resets;
  - the gost and ansible stats workers;
  - the latency prober.

  The lease lasts 30 s and is renewed every 10 s. A leader that cannot renew
  stops its workers after 20 s, and a leader that shuts down releases the
  lease, so a rolling update or an accidental second process no longer
  double-runs jobs, resets or traffic accounting. `/metrics` reports
  `anixops_lease_leader`. `docs/architecture/container-deployment.md` records
  the container design and the remaining multi-replica blockers.

- `anix-control migrate` prepares the database, then exits: schema, `Ensure*`
  helpers, plugin trust root, identity package bootstrap, and default seeds.
  Use it as a one-shot Compose service or Kubernetes Job.
- Database preparation now runs under a PostgreSQL advisory lock, in both the
  server and `migrate`. Several processes starting at once run it one at a
  time instead of racing on DDL and seed rows.
- Production databases get their tables without `env: development`.
  - An empty database gets the full schema.
  - An existing database only gets the tables it lacks; existing tables,
    columns and indexes are never altered.
  - Previously production mode skipped table creation entirely, so a fresh
    production install needed `env: development` for its first start.
  - Verified on a copy of the production database: only the five
    `v4_kernel_package_*` tables were added.
- A configured `plugins.control_host_artifact_dir` is cleared of package
  copies left by earlier processes at startup.

- Container probes on both the API and UI servers:
  - `/livez`: the process answers.
  - `/readyz`: startup finished, not draining, and the database answers a
    ping.
  - `/health` keeps its response shape. The API server's copy now also
    returns `503 {"status":"draining"}` during shutdown, like the UI
    server's.
- `server.shutdown_drain_delay`: time to keep serving after readiness starts
  failing on shutdown, so load balancers and Kubernetes endpoints stop routing
  first. The default is 0; the built-in container defaults use `5s`.
- `log.format: json`: one JSON object per line on stdout for standard log
  lines, slog records, HTTP access logs (path without query string) and GORM.
  `log.level` filters structured records; standard log lines are always
  written. `text` (the default) keeps the historical output.
- When the frontend directory is missing and cannot be created (for example on
  a read-only root filesystem), the server now logs a warning instead of
  failing to start.

- Configuration can now come from the environment, for container deployments.
  - Every scalar or list key has an `ANIX_CONTROL_<PATH>` variable, for
    example `ANIX_CONTROL_DATABASE_PASSWORD` or `ANIX_CONTROL_JWT_SECRET`.
  - Each variable also has a `_FILE` variant that reads the value from a
    mounted secret file.
  - Variables are applied on top of the config file.
  - Unknown `ANIX_CONTROL_*` names are logged.
  - `anix-control -print-env` lists every variable with its default.
- The server can start without a config file.
  - When neither `-config` nor `ANIX_CONTROL_CONFIG` is given and
    `config/config.yaml` does not exist, the server uses built-in,
    production-shaped defaults (`internal/config/defaults.yaml`).
  - A config file named explicitly must still exist.
  - In production, startup refuses an empty or template `jwt.secret`.
- New PostgreSQL connection settings:
  - `database.sslmode` (default `disable`) and `database.timezone` (default
    `Asia/Shanghai`), so managed databases that require TLS can be used;
  - `database.dsn`, a full connection string that is used verbatim.
- `env: production` now defaults `server.mode` to `release`; gin previously
  fell back to debug mode.

- Added `plugins.control_host_max_request_bytes` and
  `plugins.control_host_max_response_bytes` (default 1 MiB, maximum 64 MiB)
  to configure the package request and response body limits; see
  `docs/reference/configuration.md`. Hosts receive the response limit as
  `ANIX_CONTROL_HOST_MAX_RESPONSE_BYTES` (`pluginhostsdk.MaxResponseBytesFromEnvironment`),
  and gRPC message sizes on the kernel, bridge and host follow the limits.
  `pluginhostsdk.HostServerOptions()` is the new recommended host server
  option set.
- Added v2 gateway metrics to `/metrics`:
  `anixops_v2_gateway_requests_total{package,route,code_class}`,
  `anixops_v2_gateway_errors_total{package,route,code}` and the
  `anixops_v2_gateway_request_duration_seconds{package}` histogram, labelled by
  the declared package route id (never the raw path), plus the package host
  supervision counters from `Supervisor.Stats()`:
  `anixops_plugin_host_{starts,unexpected_exits,restarts,failures}_total{package}`
  and the `anixops_plugin_host_state{package,state}` gauge.
- Added `docs/architecture/package-extraction.md`, the design of record for
  moving business domains into packages: the current routing-only reality,
  the definition of done, the planned storage-lease / per-route-mode / typed
  kernel operation mechanism, the preserved constraints, invariants, domain
  data contracts, rollout and gate designs from the retired
  `docs/superpowers/` plans, the platform gaps, and milestones M0-M4 with a
  `knowledge` pilot. `ROADMAP.md`, `AGENTS.md`, `TODO.md`, and
  `docs/features.md` point to it.
- Added the operator runbook `docs/guide/release-root-rotation.md`, extracted
  from the retired root-rotation plan and checked against the current code
  (single active root, retired-root releases stop verifying, re-signed
  packages need a new version).

- Exposed `X-AnixOps-Operation-Chain` consistently for Control plugin
  installation upserts, configuration writes, and lifecycle actions, including
  dependency apply plans while excluding rollback operations.
- Added the compatible Control Center `/plugins` lifecycle slice: a direct
  authenticated `/api/v3` client, official catalog and release discovery,
  Control/Agent installation state, revisioned configuration editing,
  idempotent lifecycle actions, operation-chain display, health/failure
  summaries, and focused store/view/browser coverage. Its Control administrator
  session uses `/api/v2/login` and a separate token; the legacy Workers
  `/api/v1` client and login remain independent. The Center web build now
  processes Tailwind styles and exposes mobile navigation for the plugin page;
  transient lifecycle retries reuse their idempotency key, and unverified
  catalog entries cannot be installed from the UI. A dedicated Control Center
  browser gate now drives a temporary real Control process through Control
  login and authenticated catalog/installation reads.
- Merged the Center plugin operation-history experience into the canonical
  Control administrator plugin page. It now shows recent plugin operations,
  supports cancellation, and reuses lifecycle idempotency keys after transient
  Control failures.
- Established the formal product-stage contract from `3.1` through `4.0`,
  separate from the Go module `/v4` import path. The earlier `v3.1.0-alpha.2`
  candidate remains historical planning context; the active worktree follows
  the `4.0.x` RC roadmap and its signed package scope is tracked separately.
- Added an operational `/admin/access-groups` surface, server-side
  effective-access preview, and an identity-only group detail response.
- Added a real Control-to-Chromium signed WebUI E2E gate that proves package
  registration, artifact upload, enable, catalog/asset/menu/route loading, and
  durable disable revocation.
- Added a default-off Agent Supervisor canary to the node deployment flow,
  including secure gRPC endpoint checks, canonical Ed25519 public-key checks,
  and Ansible group-variable/template propagation.

### Fixed

- Moving a forward to another tunnel now moves it.
  `POST /api/v2/forward/update` and `POST /api/v2/admin/forward/update`
  saved the forward with the tunnel it was loaded with, and GORM set
  `tunnel_id` back to that tunnel. The answer and the row kept the old
  tunnel, and the forward was applied there again, while its port bindings
  moved to the new tunnel's node; the old node's port was then free for
  another forward. The forward is now saved without its associations.
- Deleting a node protocol, or a node, removes the protocols' subscription
  group links. On PostgreSQL deleting a linked protocol or its node failed on
  the foreign key; on SQLite the links were left behind.
- Deleting a subscription group removes its node protocol links. On
  PostgreSQL deleting a group with links failed on the foreign key; on SQLite
  the links were left behind.
- `kapi_subscriber_entitlement_v1` is created again. It named no source
  table, so the check that skips a view whose source table does not exist
  left it out. A test now requires every view to name its source.
- The subscriber request ledger (`v4_kernel_subscriber_request`) is now pruned
  after 90 days, as the subscriber contract documents, by the same hourly
  worker as the change log. Before, it was never pruned.
- CI's fast lane runs the PostgreSQL parity tests when a legacy handler
  (`internal/handler`), a package's native code (`packages/*/native`),
  `internal/kernelsubscriber` or `sdk/v2compat` changes. Before, those
  changes ran the parity tests on SQLite only.
- Network modules no longer crash-loop when they start while Control is
  unreachable (for example during a rollout restart). `modulesdk` retries
  enrollment with backoff while the kernel is unavailable; a refused
  credential still fails at once.
- The module smoke scripts no longer fail with SIGPIPE (exit 141) when a log
  check matches early: `grep -q` now reads captured output instead of a pipe.
- The web frontend depends on axios 1.20.0. axios up to 1.19.0 is affected
  by newly published advisories (prototype-pollution gadgets, ReDoS, HTTP/2
  proxy bypass and DoS), which made `npm audit` fail the Frontend Build
  check.

- Configuration changes to a Control package no longer fail. Its `plugin.configure`
  operation completes immediately, because hosts pull the configuration. Before
  this, the host lifecycle dispatcher rejected the operation as unsupported.

- `docker-compose.prod.yml` keeps verified package copies on a disk-backed
  `plugin-artifacts` volume (`/var/lib/anixops`, pre-created in the image for
  uid 10001) instead of the 512 MB RAM-backed `/tmp` tmpfs. With the sixteen
  official packages (~0.5 GB of copies) the tmpfs filled up and package hosts
  failed with "verified artifact reference is unavailable"; found by the
  container cutover rehearsal on a production database copy. The Helm chart's
  disk-backed `/tmp` limit is raised from 1 Gi to 2 Gi.

- `TestElectorStopsWorkWhenRenewalsFail` waits for the leader flag to clear
  instead of reading it the moment the work returns; it failed under the race
  detector.

- The edge and release image jobs pin `sigstore/cosign-installer@v4.1.2`:
  the action publishes no floating `v4` tag, so the jobs failed to start.

- Periodic traffic resets now run at most once per calendar day.
  - The forward flow reset and node monthly reset workers also run at every
    start, so restarting the server (or a rescheduled container) on a reset
    day zeroed user, tunnel and node traffic a second time.
  - Each run now claims the day in `v2_system_config`
    (`scheduler.forward_flow_reset.last_day`,
    `scheduler.node_monthly_reset.last_day`). The claim is made in the same
    transaction as the reset.
  - Expiry checks still run every time.
- Forward traffic snapshots now lock the forward row while advancing the
  traffic cursor. Two processes applying the same gost or ansible snapshot
  could both read the old cursor and double-count the delta; the in-process
  lock only covered one process.
- `OrderService.Complete` and node self-registration now really lock their
  rows. They used the GORM v1 `gorm:query_option` setting, which GORM v1.25
  ignores.
- The node request-signature nonce cache is now safe for concurrent requests:
  the map had no lock, and the check-then-mark sequence let two requests with
  the same nonce both pass.

- Legacy `/api/v2` handlers now see the original request `Host` and TLS state
  through the package bridge. The bridge rebuilt every request for the
  placeholder host `package-bridge`, so `GET /api/v2/forward-agent/install.sh`
  defaulted `PANEL_URL` to `http://package-bridge` and Telegram webhook
  registration without an explicit URL pointed at the same host. The address
  is kept in the kernel's bridge snapshot only; package hosts built with the
  `v4.0.0` SDK still receive the unchanged metadata. Found by the local
  upgrade rehearsal against `v4.0.0-alpha.7`.

- `/api/v2` error responses now keep the exact body the legacy handler wrote
  on `data` and `panel` package routes (status >= 400 with a JSON body). The
  gateway used to wrap `{"error": ...}`/`{"message": ...}` failure bodies as
  `{"data":{"error":...}}` on data routes and reject them as an invalid panel
  envelope (502) on panel routes, so 39 routes (agent/node admin, invite,
  WireGuard keypair, traffic reports) lost their error messages or turned
  client errors into 502. Found by the local upgrade rehearsal against
  `v4.0.0-alpha.7`.

- Fixed `/api/v2` package route resolution picking the first declared matching
  pattern instead of the most specific one. `GET /api/v2/admin/users/stats`,
  `/admin/orders/stats` and `/admin/nodes/stats` were dispatched to the
  `/:id` routes of the same package (400 or a wrong body). Resolution now
  follows gin's precedence (a static segment beats a parameter, left to
  right), within a package and across packages; only equally specific
  matches remain an ambiguity error. Found by the local upgrade rehearsal; a
  new test resolves every catalogued route through each package's real
  `compat/v2-routes.json` and checks the resolved route ID.
- Fixed a process crash (`fatal error: concurrent map writes`) in the forward
  background error logger. The latency prober logs probe failures from
  parallel goroutines, so when several probe targets were unreachable at the
  same time the unsynchronized rate-limit map aborted the whole server; this
  cannot be caught by `recover`. Found by the local upgrade rehearsal, where the
  production release (`v4.0.0-alpha.7`) crashed within a second of startup.
- A package response over the size limit is now reported as `502
  plugin_response_too_large` instead of `plugin_host_unavailable`. The package
  bridge, `pkg/pluginhostsdk` and the kernel now apply the same body-size rule
  (the SDK used to count the whole encoded response against 1 MiB, so a legacy
  body just under 1 MiB passed the bridge and then failed in the host); the
  bridge and SDK return `codes.ResourceExhausted`, and the kernel maps it to the
  new `pluginhost.ErrResponseTooLarge`.
- A panic in a legacy `/api/v2` handler reached through the package bridge, in
  a package bridge or node-facing gRPC handler, or in a package host no longer
  terminates the process. The bridge HTTP adapter now answers such a panic
  with an empty `500` (the same response as the kernel's gin recovery
  middleware; partial handler output is discarded), and the WebSocket adapter
  closes the relay with `1011`. The package bridge session and the kernel
  node gRPC server install recovery interceptors (new `internal/panicrecovery`)
  outermost and return `codes.Internal`. `pkg/pluginhostsdk` recovers panics
  in `Dispatch`, `Migrate`, `OpenWebSocket`, `Health` and `Drain` as
  `codes.Internal`, and its new `RecoveryServerOptions()` is used by the
  shared control host and identity-platform host. The kernel now reports a
  host's `codes.Internal` as `pluginhost.ErrPackageFailed` (still wrapped in
  `ErrHostUnavailable`, so the gateway response is unchanged). Recovered
  panics are logged with a stack trace bounded to 16 KiB.

- PostgreSQL connection strings are now built by `database.PostgresDSN`, which
  single-quotes and escapes every value. Before, an empty `database.password`
  made the driver read `password= dbname=x` as the password `dbname=x` and
  connect to the user's default database; empty hosts and values containing
  spaces, quotes or backslashes broke the same way. An empty host or a zero
  port now falls back to the driver default. `cmd/sqlite2postgres
  -target-config` uses the same builder. `github.com/jackc/pgx/v5` is now a
  direct dependency.
- `cmd/server` now shuts down in order and waits for its background work. A
  SIGINT/SIGTERM root context stops up to ten background workers (forward
  runtime, bridge, reset, stats and latency workers, the Control plugin
  lifecycle worker, the plugin operation dispatcher and the topology
  executor), and shutdown runs: `/health` draining, HTTP drain (30s), wait for
  workers (15s), gRPC stop (10s), Control plugin host shutdown with its own
  15s timeout, then cache and database close. A listener failure or plugin
  and dispatcher initialization error after startup no longer calls
  `log.Fatal`: it runs the same shutdown and exits with status 1. Plugin poll
  interval settings are validated before any listener starts. A second signal
  still forces an immediate exit.

- A package host that crashes or is killed no longer leaves its routes failing
  until the next lifecycle operation or reboot. The host supervisor
  (`internal/pluginhost`) logs the exit status and restarts the host at the
  same generation, version, and verified artifact after 1 s, 2 s, 4 s, ...
  (capped at 30 s); after 5 restarts within 5 minutes it marks the host failed
  and stops restarting until the next explicit lifecycle operation (enable,
  update, rollback, or boot reconciliation), which also resets the budget.
  While a host is exited, restarting, or failed, dispatch, health, migration,
  and WebSocket requests fail immediately with `ErrHostUnavailable` instead of
  dialing a dead socket. Host stdout and stderr are now written to the kernel
  log line by line as `[pkg:<id> v:<version> gen:<n> stderr] <line>` (lines
  capped at 8 KiB) instead of being discarded; `TZ` and `LANG` are passed to
  hosts when set in the kernel environment, and both bundled hosts embed
  `time/tzdata`. Stopping a host now sends `SIGTERM` to its process group and
  waits up to 2 s before `SIGKILL` (the bundled hosts stop gracefully on
  `SIGTERM`); on Linux a host also receives `SIGKILL` if the kernel dies.
  `Stop` and watchdog restarts no longer hold the supervisor lock that request
  dispatch uses, and `(*pluginhost.Supervisor).Stats()` exposes per-package
  start, unexpected-exit, restart, and failure counters.
- Made historical `v4.0.0-alpha.*` tags audit-only in release automation and
  made unconfigured product stages fail closed. Docker publication now waits
  for signed package publication.
- Removed the production WebUI runtime's compiled local-module fallback; a
  package WebUI must use its verified Control-served bundle URL.

## 4.0.0 - 2026-07-20

### Added

- Published the formal plugin-only Control release with the complete signed
  sixteen-package cohort, V2 package manifests, evidence verification, and
  release-bound canary and support approvals.
- Added a root-pinned cold-start bootstrap path for the signed
  `identity-platform` package, so a new package-only database can establish
  authenticated Control routes without an unauthenticated direct HTTP fallback.
- Added live signed-package browser coverage and cross-repository Agent package
  host coverage for package registration, lifecycle, WebUI delivery, bridge
  routing, and telemetry retrieval.

### Fixed

- Made SQLite package-artifact writes tolerate transient reader/writer
  contention and use WAL mode for file-backed databases.
- Bound Control-host bridge route IDs to safe deterministic identifiers while
  preserving the original validated request metadata for package handlers.
- Made the live signed-WebUI CI gate build the pinned Agent source for both
  supported Linux architectures, and scoped the full-repository security scan
  around its deliberately malformed static-analysis fixture.
- Replaced the transient third-party `protoc` setup Action with a checksum-
  verified official `protoc` 29.2 archive in the Go quality gate.
- Made release binaries compile across Linux, macOS, and Windows without
  weakening package-host isolation: unsupported non-Unix hosts now fail closed
  instead of falling back from the required Unix descriptor protections, while
  non-Linux Unix hosts apply an explicit checked close-on-exec descriptor flag.

## 4.0.0-alpha.7 - 2026-07-18

### Fixed

- Hardened G115 conversion boundaries for topology and plugin observations:
  Agent-reported revisions must fit the signed database range, and non-positive
  terminal operation revisions are rejected before promotion comparisons.

## 4.0.0-alpha.6 - 2026-07-18

### Added

- Added the signed `nftables-forward` 1.2.0 package contract and WebUI runtime
  status fields for live ruleset SHA-256, per-rule packets, bytes, and
  unhealthy/reconciling state.
- Added a bounded `PluginObservedState` heartbeat contract. The Agent
  Supervisor accepts only private observation files from enabled official
  packages declaring `kernel.observed-state`, then injects its own version,
  config hash, and revisions.
- Added Control persistence for authorized runtime observations with exact
  signed-release capability checks, timestamp bounds, monotonic ordering, and
  bounded/de-duplicated rule counters.
- Added topology health gates that bind terminal Agent state and runtime
  evidence to exact version, config hash, revision, health, and nftables rule
  IDs. Missing evidence gets a durable 90-second wait window; mismatches fail
  closed and rollback uses the same terminal-state checks.
- The Supervisor now checks the runtime health socket on every heartbeat and
  emits a Supervisor-owned unhealthy observation instead of retaining stale
  plugin evidence. Control treats observations older than two minutes as
  degraded in the nftables package WebUI.

### Fixed

- Stopped raw Agent operation JSON, runtime errors, and unknown plugin fields
  from being copied into public topology observed-state responses. Public
  `/api/v3/operations` responses now use a fixed non-secret projection.
- Made the Agent client preserve an unhealthy observation without a live
  fingerprint while rejecting invalid non-healthy counter payloads.
- Isolated malformed heartbeat observation entries so a bad or unauthorized
  plugin record cannot suppress later valid records, and made rollback validate
  the restored nftables configuration rather than the replacement config.

### Known Gaps

- This remains an isolated alpha canary. Production traffic takeover still
  requires staging restore evidence, a legacy fallback rehearsal, rollout
  records, and a successful 72-hour canary before explicit stable-release
  authorization.

## 4.0.0-alpha.5 - 2026-07-17

### Added

- Added read-only topology deployment preview and diagnosis with structured
  DAG, rollout dependency, node assignment, signed Agent release, artifact,
  dependency, config-schema, nftables runtime, port, address-family, MTU, and
  secret-reference checks. Deployment status now includes safe operation
  linkage and an event timeline without returning config or result payloads.
- Added the admin topology workflow for topology creation, immutable revision
  editing, server-side diagnosis, config-hash preview, canary rollout-group
  planning, apply/status polling, and guarded rollback. Unsaved revisions are
  fenced from preview and deployment actions.
- Added the signed `nftables-forward` 1.1.0 package contract with one canonical
  Control/Agent configuration schema, safe observation-only defaults, and
  `plugin.runtime-state` plus `plugin.cleanup` capabilities. The 1.0.0 Control
  executor remains registered for rollback compatibility.

### Fixed

- Replaced the incompatible 1.0 package configuration fields with the exact
  Agent runtime contract and added fail-closed Control semantic admission, so
  invalid nftables plans are rejected before dispatch.
- Pinned official package builds and cross-repository tests to the published
  Agent `v4.0.0-alpha.5` commit `72bbdff19f03768fd8bd9c720e236f93e898043f`, which journals the original
  nftables table, recovers after `SIGKILL` or Agent restart, and restores or
  removes owned state through the signed cleanup entrypoint.
- Cleared the deployment preflight static-analysis gate without changing
  runtime behavior.
- Fixed the frontend API proxy target for Control instances bound to a specific
  IPv4 or IPv6 address, while retaining loopback proxying for wildcard binds.
- Moved the required Agent gRPC bind ahead of plugin workers and HTTP listeners
  so an occupied node-control port fails startup before a partial Control
  instance becomes reachable.

### Known Gaps

- Topology execution remains disabled by default and this release is limited
  to isolated canary use. Live staging restore evidence, legacy fallback
  rehearsal, kernel-observed ruleset health, rollout records, and a fresh
  72-hour canary are still required before production traffic cutover or a
  stable 4.0 release.

## 4.0.0-alpha.4 - 2026-07-17

### Added

- Added the signed `machine-telemetry` 1.1.0 reference package end to end:
  Agent-local Unix RPC snapshots, gopsutil-backed CPU/memory/disk/network/
  process/uptime metrics, namespaced heartbeat transport, Control persistence,
  read-only API state, and the matching WebUI status view.
- Added signed-release capability admission for telemetry. Control accepts
  metrics only from an enabled assignment whose exact Agent release verifies
  against an active AnixOps trust root and declares `telemetry.read`.
- Added canary-aware topology planning, dependency checks, scoped rollback,
  and pure-removal revisions, including protection of the active revision until
  a full rollout completes.

### Fixed

- Added lifecycle admission fencing for the Agent Supervisor so close waits for
  active operations, rejects new work while closing, and can be retried after a
  deadline without losing cleanup state.
- Propagated operation deadlines and cancellation through queue, handler, and
  plugin locks; canonicalized Agent timeout observations and mapped them to
  Control `timed_out` state.
- Added cross-repository process E2E coverage from the signed Agent package
  through telemetry persistence and the Control plugin API/WebUI executor,
  pinned to Agent commit `676b5ad1c339a157075ae46028eee06540ffc26b`.
- Corrected the attached upgrade runbook to use the actual `anix-control-*`
  release assets and default systemd layout, and attached the exact signature
  verifier used by the Machine Telemetry package instructions.
- Cleared the blocking static-analysis gate for telemetry error aggregation and
  topology observed-state test setup without changing runtime behavior.

### Known Gaps

- This remains an opt-in alpha. Production traffic stays on the legacy path;
  topology data-plane cutover, Secret-ID materialization, live staging evidence,
  and the 72-hour canary are still required before stable 4.0 authorization.

## 4.0.0-alpha.3 - 2026-07-17

### Added

- Added explicit `permission_mode`, plugin permission, and restricted-plugin
  metadata to login, registration, and profile responses so the WebUI can
  enforce the same actor-scoped authorization contract as Control.

### Fixed

- Filtered the signed WebUI catalog, routes, menus, permissions, and bundle
  assets by the authenticated actor's `plugin_api` grants, with per-plugin
  legacy-admin compatibility and fail-closed regular-user behavior.
- Rejected unauthorized plugin routes before importing their modules, ensuring
  an actor with no matching route permission performs zero bundle fetches.
- Served plugin assets only for the active, enabled, version-matched verified
  installation and marked responses `private, no-store`, so disable, update,
  rollback, or permission revocation takes effect without a stale bundle cache.
- Quarantined an invalid signed WebUI extension at the plugin boundary so one
  malformed or tampered release cannot prevent valid authorized extensions or
  kernel pages from loading.
- Preserved the `/api/v2/user/profile` compatibility path when legacy tooling
  exercises a database before the optional Kernel tables are migrated: regular
  users receive empty authoritative plugin permissions and legacy admins keep
  pre-Kernel behavior, while real database failures still fail closed.
- Pinned cross-repository package and Agent process evidence to Agent commit
  `a8e6331e4c81274460e409720f8680649b7c2d17`, the matching alpha.3 source.

## 4.0.0-alpha.2 - 2026-07-17

### Fixed

- Retried the complete payment callback transaction on bounded SQLite
  writer-contention errors, preserving atomic payment-record, order, and
  gateway-stat updates without changing PostgreSQL or semantic error behavior.
- Tracked asynchronous notification work and drained it before shared SQLite
  test cleanup so notification logging cannot cross test boundaries and lock a
  later payment transaction.
- Required the real `nftables-forward` Agent binary to report plugin version
  `1.0.0` before package-contract or signed-release builds can proceed.
- Pinned package builds and cross-repository process gates to Agent hotfix
  commit `555be48faebf80e6c9d61cea10705583cf7c32f1`.
- Blocked release tags whose version does not match the Control runtime,
  frontend package/lockfile, configuration templates, generated Swagger,
  changelog, and current-preview documentation.
- Required both installer configuration templates to expose the exact release
  version, with negative tests for mismatched or format-escaped version fields.

## 4.0.0-alpha.1 - 2026-07-17

### Added

- Added version-bound Control status executors for the signed
  `nftables-forward` and `nat-egress` WebUI packages, so real installed bundles
  resolve assignment, operation, revision, health, cleanup, and rollback state
  instead of failing with an unimplemented plugin route.
- Added an operational official-package center for release manifest/artifact
  import, installation intent, enable/disable/update/rollback actions,
  revisioned Schema or JSON configuration, operation polling/cancellation, and
  signed WebUI extension refresh with visible terminal errors.
- Added authenticated node-facing official package downloads and assignment
  reconciliation. Enabled Agent assignments now produce a durable,
  revision-ordered `install -> update(config) -> enable` chain, aggregate
  multiple roles fail-closed, and replay safely after Control reconnects or
  restarts without exposing package bytes to unassigned nodes.
- Added the node-plugin assignment matrix to the admin WebUI, including
  role-aware configuration, enable/disable/delete lifecycle actions, and
  operation/observed-state refresh for canary rollout.
- Added a real cross-repository signed Agent package process gate covering
  package download authorization, install/update/enable, immutable bundle
  files, socket health, disable cleanup, and terminal operation replay.
- Migrated the Control Go module to `github.com/AnixOps/anix-control/v4` while
  preserving the `/api/v2`, `v2_*`, and `v2board` compatibility namespaces.

### Fixed

- Fixed the nftables forward status topology formatter so the production lint
  gate accepts its whitespace and slash trimming logic.
- Hardened authenticated Agent node ID conversion and updated the signed-package
  process fixture to use current gRPC APIs with checked resource cleanup.
- Pinned package builds and cross-repository process gates to the verified Agent
  v4 commit `882024acfb1f125becec8138c3ade0173072ef71`.
- Fixed release-note generation to select the immutable changelog section for
  the current tag, including dated headings, instead of requiring an
  `Unreleased` section that no longer exists in a prepared release commit.

## 3.1.0-alpha.1 - 2026-07-17

### Added

- Added the authoritative 3.1-to-4.0 plugin-platform roadmap, defining signed
  service/WebUI packages, microkernel ownership, reproducible release gates,
  the 3.5 business-plugin migration, and the plugin-only 4.0 cutover criteria.
- Added signed WebUI extension metadata and catalog validation, dynamic
  namespaced admin route/menu registration with local-module identity checks,
  revisioned installation configuration guarded by release JSON Schema, and an
  opt-in durable Control-to-Agent lifecycle dispatcher with ACK/observed-state
  persistence.
- Added byte-identical Control/Agent manifest golden fixtures, Agent-side WebUI
  manifest decoding, Control-side dependency/conflict installation checks, and
  a bundled `machine-telemetry` reference WebUI module.
- Added signed `control_routes` validation and a fail-closed `/api/v3/plugins`
  backend gateway with verified installation checks, `plugin_api` access-group
  grants, and the opt-in version-exact `machine-telemetry` Control executor.
- Added the executable major-upgrade program with 3.1 promotion blockers,
  reproducible Control/Agent/package/browser/PostgreSQL gates, canary rules, and
  3.2-to-4.0 rollback boundaries.
- Added a repeatable destructive PostgreSQL restore rehearsal with schema/row
  evidence and a blocking PostgreSQL 16 CI job.
- Added a real cross-repository Control database/KernelOperationBridge to Agent
  process E2E gate, plus the Agent-side Supervisor and signed
  `machine-telemetry` process E2E.
- Added Chromium Playwright WebUI failure-isolation coverage and a CI browser
  gate for same-origin digest checks, route collision rejection, disabled
  plugins, and tampered bundles.
- Added deterministic `machine-telemetry` package release-contract checks with
  ephemeral Ed25519 signing, public-key-only verification, artifact binding,
  and tamper rejection; no private key is stored or uploaded.
- Added dependency-aware Control lifecycle plans with dependency-first
  execution, cancellation/restart recovery, reverse rollback, and focused
  durability coverage.
- Added feature-gated topology deployment fan-out with durable per-node steps,
  observed-state reconciliation, failure fencing, and reverse rollback. The
  executor remains disabled by default and requires Agent dispatch before it can
  run.
- Added production release-tag signing and upload wiring for the official
  `machine-telemetry` package, requiring the
  `ANIXOPS_PLUGIN_SIGNING_PRIVATE_KEY` GitHub secret and publishing package,
  manifest, signature, public-key, and checksum evidence.
- Added the `nftables-forward` reference package source with deterministic
  package builds, dependency-free WebUI smoke coverage, public-key-only
  signature verification, tamper rejection, and CI release-contract evidence.
- Added privileged Agent-side `nftables-forward` namespace acceptance proving
  TCP DNAT, UDP DNAT, plugin-created table rollback, and pre-existing nftables
  table snapshot restoration before production data-plane canary.
- Added release-tag signing and artifact verification wiring for the official
  `nftables-forward` package alongside `machine-telemetry`, pinning the Agent
  runtime source and publishing package, manifest, signature, public-key, and
  checksum evidence.
- Added 3.3 `gost-mesh` and `nat-egress` reference package sources with
  deterministic package builds, dependency-free WebUI modules, namespaced
  status routes, public-key-only signature verification, tamper rejection, and
  CI release-contract evidence.
- Added the real `nat-egress` Agent runtime with nftables masquerade, fwmark
  policy routing, interface-bound health probes, strict configuration and
  ownership checks, crash-safe state journaling, and privileged namespace
  acceptance for marked forwarding, wrong-mark isolation, NAT, and rollback.
  Production release signing, artifact verification, and the immutable Agent
  revision pin are wired and locally gate-verified.
- Added the real `gost-mesh` Agent runtime and signed auxiliary-runtime
  packaging for checksum-pinned GOST v3.2.6. The aggregate `tunnels[]` runtime
  supports QUIC and WSS with mandatory mutual TLS, source-policy routing,
  source-bound health probes, bounded restart, ownership journaling, and
  crash-safe cleanup. Privileged namespace acceptance proves TCP and UDP data
  paths, transport selection, wrong-SNI and untrusted-client rejection, health,
  and cleanup. TUIC is not advertised because the pinned GOST runtime does not
  implement it. Release signing and upload now require the real Agent binary
  and the archive- and binary-digest-pinned GOST executable. The package remains
  canary-only until Control Secret ID materialization and sustained rollout
  evidence are complete.
- Added Supervisor `plugin.runtime-state` and `plugin.cleanup` lifecycle
  contracts. Cleanup intent and version are persisted as `cleanup_pending`;
  failed target-version cleanup leaves the plugin disabled and blocks old-
  version restart, while automatic rollback starts the old version only after
  cleanup succeeds.
- Introduced the AnixOps Control / AnixOps Agent product identity, primary `anix-control` binaries, frontend archives and Docker images, stable/alpha/beta/RC release tag support, and a documented compatibility window with legacy `v2board-*` release aliases.
- Added a tag-pinned native release installer that downloads and verifies GitHub Actions-built panel/frontend assets without cloning or building on the target host, preserves configuration/data, and restores the previous application snapshot after a failed health check.
- Added detailed release installation and legacy migration guides covering fresh install, update, rollback, SQLite-to-PostgreSQL boundaries, foreign-panel migration limits, coordinated node rollout, and retained evidence.
- Added the first P0 WireGuard panel slice: `wireguard` node protocol template, stored per-user peer keypair/PSK/IP custody, native WireGuard `.conf` subscription output, sing-box 1.13-compatible WireGuard endpoint output, and targeted unit coverage.
- Added WireGuard UniProxy/gRPC runtime user fields so V2bX can receive panel-managed peer IP, public key, and preshared key for domestic entry termination.
- Updated P0 WireGuard status docs for the V2bX v2.3.3 runtime slice, which adds initial WireGuard peer online-state reporting from recent `wg show <iface> dump` handshakes.
- Extended the WireGuard relay runtime contract with entry/exit GOST TUN fields for V2bX entry policy routing and overseas exit NAT command application.
- Added a first admin WireGuard visual protocol form for CIDR, server keys, MTU, DNS, entry/exit GOST relay role, QUIC/WSS tunnel selection, one-click WSS compatibility mode, TUN addresses, routing table/priority, and exit NAT hints.
- Added deterministic `RELEASE_NOTES.md` generation to GitHub Release assets, with a CI self-test, release workflow policy guard, and artifact verification requirement.
- Added opt-in local deploy archive cleanup for stale ignored frontend/internal zip or tarball leftovers while keeping release builds GitHub Actions-only and preserving database backups.
- Attached `UPGRADE.md` to GitHub Release assets and guarded it with release workflow policy and artifact verification checks so tag releases include upgrade and rollback instructions.
- Added `docs/UPGRADE.md` with the GitHub Actions artifact verification, systemd/Docker upgrade, database migration, rollback, and post-upgrade evidence runbook.
- Added a root `README.md` that links the status registers, audit docs, deployment docs, local checks, compatibility surfaces, and GitHub Actions-only release policy.
- Added a safe local build artifact cleanup helper with CI self-tests so stale source-tree outputs can be removed without touching config, database, certificates, backups, or `web/node_modules`.
- Extended local cleanup coverage to frontend verification outputs including `web/public-check`, `web/coverage`, and `web/bundle-reports-check`, keeping local test/build artifacts out of the source tree.
- Added `docs/features.md` as the current feature status register for implemented, partial, planned, deferred, and compatibility surfaces, with an update rule for every feature-status-changing commit.

### Fixed

- Kept GOST Mesh status and IPv4 broadcast validation compatible with the
  repository's static-analysis and integer-safety release gates without
  changing the accepted configuration contract.
- Made `make run` create and use an isolated development configuration with
  loopback ports `19080` (API), `19000` (frontend), and `50052` (gRPC), avoiding
  collisions with an existing system `anix-control` service and its database.
- Made gRPC server lifecycle tests bind ephemeral loopback ports so `make run`
  can stay active while the full test suite runs.
- Made the PostgreSQL large-traffic regression derive its dashboard expectation
  from the local-day boundary, avoiding a false failure during the midnight
  hour without changing production aggregation semantics.
- Stabilized plugin runtime test gates by observing pre-handler gRPC stream
  rejection through the authoritative receive status, and by restoring Vitest
  mocked globals and timers after every frontend test.
- Silenced misleading frontend test-run stderr by mocking AdminLayout profile
  refreshes in its unit tests and escaping JSON examples in locale messages so
  vue-i18n no longer reports placeholder compilation errors during successful
  runs.
- Serialized Control package operations per installation, added target-level
  dependency/conflict transaction locks and lifecycle-generation idempotency,
  and made lease loss cancel the executor while automatic rollback remains
  bounded and lease-supervised.

- Enforced global MFA `enforce_for_all` and `enforce_for_admin` login enrollment policies by returning no-token enrollment-required responses for covered users who have not enabled MFA, with handler coverage for all-users, admin-only, and regular-user bypass prevention paths plus a Login page enrollment-required prompt.
- Enforced user-enabled TOTP/backup MFA during login before issuing JWTs, counting invalid MFA codes in the login rate limiter and adding backend handler coverage plus a frontend two-step MFA challenge flow.
- Blocked Alipay, WeChat, and USDT payment gateways from being enabled or used for new payment records until their live callback or confirmation implementations and tests exist, including historical enabled-row filtering.
- Made notification async sends return a completion signal and updated the user-ID copy regression test to wait for the send path, removing a timing race with shared service-test database cleanup.
- Fixed the integration workflow coverage upload by generating `coverage.out` during integration unit tests before uploading the artifact.
- Refreshed GitHub Actions workflow dependencies to current action major versions so CI/release jobs no longer depend on Node.js 20 action runtimes.
- Fixed the GitHub Actions CI baseline by pinning Go setup to `1.26.5` for stdlib vulnerability scanning and adding focused gRPC NodeLog/server-context tests so the gRPC coverage gate remains above 80%.
- Added a CI release-build policy check that fails deployment scripts containing unguarded local `go build` or frontend build commands, including the V2bX Ansible rollout helper.
- Guarded the legacy `config/scripts/deploy.sh` and `config/scripts/pre-deploy.sh` entrypoints behind `ALLOW_LOCAL_BUILD=1` and added CI self-tests so old local deploy paths cannot build by default.
- Guarded the local source-tree deploy script behind `ALLOW_LOCAL_BUILD=1`, documented GitHub Actions as the only release build source, and updated the generated release runbook to deploy release artifacts instead of building on the host.
- Upgraded vulnerable Go dependencies reported by `govulncheck`: `google.golang.org/grpc` to `v1.79.3`, `github.com/jackc/pgx/v5` to `v5.9.2`, and `github.com/quic-go/quic-go` to `v0.59.1`.
- Cleared production runtime `gosec` findings by range-checking sing-box integer conversion, tightening generated runtime file/directory permissions, and documenting reviewed config-path and subscriber credential JSON outputs.
- Replaced the weak default bootstrap admin password with a generated `crypto/rand` password when `admin.password` is empty.
- Replaced load balancer random and weighted node selection with `crypto/rand` and explicit random-source error handling.
- Hardened `cmd/verify` local E2E verification by requiring `V2BOARD_VERIFY_TOKEN`, restricting panel URLs to loopback hosts, allowlisting local Xray binary names, and writing temporary Xray configs with private permissions.
- Hardened `cmd/subtest` subscription test tooling by validating local YAML config paths and writing generated sample configs with private permissions.
- Hardened `cmd/configgen` by checking generated config write errors and writing integration client configs with private permissions.
- Hardened `cmd/report` by checking report generation and E2E cleanup errors, writing reports/configs with private permissions, validating local Xray binary names, and adding a local echo server header timeout.
- Hardened the integration mock server by checking JSON response encoding failures and adding HTTP header read timeouts.
- Hardened integration echo helpers by checking close/write/deadline/copy errors and documenting the intentional local echo response behavior.
- Hardened the integration local environment by checking process/probe cleanup errors, restricting reviewed local server binary names, and writing generated configs with private permissions.
- Hardened the shared test database helper by returning close failures through `CloseWithError` while keeping the legacy close wrapper observable.
- Hardened the integration runner by reporting config-directory setup failures, using private generated-file permissions, and logging generated-config cleanup failures.
- Hardened the integration binary manager by checking download/cache cleanup errors, bounding archive extraction, using private cache permissions, and scoping local file access through `os.Root`.
- Hardened the integration clients by checking shutdown/probe cleanup errors, allowlisting local client binaries before subprocess launch, and scoping manual binary lookup through `os.Root`.
- Hardened the migration dump parser by opening operator-provided dump files through `os.Root` and adding plain/gzip dump parser coverage.
- Hardened `cmd/sqlite2postgres` by logging database close failures, returning row-close failures, and covering table copy behavior.
- Hardened `cmd/integration-test` JSON-output tests by checking pipe close/copy errors and clearing package-local lint findings.
- Hardened `cmd/report` tests by checking listener/response cleanup and validating the echo server's assigned-port ping path.
- Hardened integration echo server tests by checking response/server cleanup errors and clearing package-local lint findings.
- Hardened integration local environment tests by checking echo shutdown, subprocess cleanup, and HTTP response close errors while clearing package-local lint findings.
- Hardened integration mock server tests by checking response close, JSON decode, server shutdown, and JSON fixture encoding errors while clearing package-local lint findings.
- Hardened integration binary manager tests and download URL selection by checking mock response writes, removing ineffectual assignments, and clearing package-local lint findings.
- Hardened the integration runner by propagating client stop failures into test results and preserving result duration updates while clearing package-local lint findings.
- Cleared `cmd/verify` lint findings by normalizing local Xray lookup error text.
- Cleared WebSocket Origin utility lint findings by normalizing scheme mapping through a tagged switch.
- Hardened database package tests by checking database close paths, isolating SQLite path tests under temporary directories, and clearing package-local lint findings.
- Hardened the integration setup script by logging database close failures and clearing package-local lint findings.
- Hardened middleware tests by checking node table migration and database cleanup errors while clearing package-local lint findings.
- Hardened integration client tests and HTTP probe cleanup by checking manager registration errors and logging deferred response body close failures while clearing package-local lint findings.
- Hardened command entrypoint shutdown paths by logging `cmd/migrate` and `cmd/server` database close failures while clearing package-local lint findings.
- Hardened router, smoke, and root integration tests by checking schema migration, database cleanup, response close, and port parsing failures while clearing package-local lint findings.
- Hardened websocket tests by checking client close failures and removed an unused client mutex while clearing package-local lint findings.
- Hardened GOST client and manager tests by returning response close failures, checking mock response writes, and removing an unused manager mutex while clearing package-local lint findings.
- Hardened cache tests by checking cache mutation/read errors and correcting concurrent access coverage to read typed values while clearing package-local lint findings.
- Hardened gRPC tests by checking database lifecycle, server serve, client connection close, and stream close errors while clearing package-local lint findings.
- Hardened E2E tests by checking JSON response decoding, database cleanup, and subscription group association errors while clearing package-local lint findings.
- Hardened integration E2E tests by checking echo shutdown, port probe, process signal/kill, and HTTP response body close errors while clearing package-local lint findings.
- Hardened handler package cleanup and tests by checking WebSocket, request/response body, Telegram update, database setup, and JSON decoding errors while clearing package-local lint findings.
- Hardened service small-file cleanup by checking migrations, benchmark setup, response/archive close paths, removing stale private helpers and fields, and clearing service staticcheck/unused findings outside the consolidated `service_test.go` suite.
- Hardened the consolidated service test suite by checking fixture creation, registration, order setup, auth-key generation, and cleanup errors, clearing the final Go lint baseline.
- Hardened forward node health checks, tag parsing, API token generation, and random node selection with explicit error handling and context-aware dialing.
- Enabled SMTP certificate verification for notification email delivery and made asynchronous notification send failures observable.
- Returned explicit MFA backup-code JSON parse errors instead of silently treating corrupt data as no remaining backup codes.
- Made dashboard and user subscription statistics cache writes/deletes explicit, with refresh paths returning cache failures and read paths logging non-fatal cache write errors.
- Made legacy server node config generation reject malformed JSON settings and return online-status cache update failures instead of silently producing partial state.
- Made Telegram broadcast, API request encoding, and admin ID parsing errors explicit instead of silently treating failures as success or empty configuration.
- Hardened local backup creation and restore with private backup-directory permissions, zip path traversal checks, non-regular entry rejection, and archive decompression size limits.
- Restricted local forward runtime command execution to `ansible-playbook` or absolute `ansible-playbook` paths before spawning runtime jobs.
- Replaced subscription template node ID MD5 hashing with SHA-256 and documented the remaining SS2022 MD5 path as a reviewed legacy compatibility requirement.
- Made WebSocket response and monitor streams handle JSON, deadline, write, close, and backpressure failures explicitly; also replaced UniProxy ETag MD5 hashing with SHA-256.
- Restricted WebSocket browser origins through a shared same-host/CORS allowlist policy and added agent WebSocket read/write deadlines.
- Cleared production-package `G104` findings outside `internal/service` by checking model JSON decode failures, Gost delete/update errors, server startup writes, and verification command I/O/process cleanup.
- Added range-checked gRPC protobuf integer conversions for node IDs, ports, TLS flags, and user device limits, and made traffic/online heartbeat update failures observable.
- Added gRPC bidirectional stream cancellation coverage, including online stream cancellation and status-stream connection cleanup.
- Added background worker cancellation/drain coverage for shared delayed cycles, the Gost stats idle loop, and runtime executor claimed-job cleanup.
- Added clean-agent bridge worker cancellation and retry coverage, including canceled NodeX translation draining to a failed runtime job and retry upsert of an existing bridge mapping.
- Made memory cache init/close lifecycle idempotent by closing and waiting for stale cleanup goroutines before replacing or restarting the cache.
- Isolated the shared service test SQLite database under a per-process temporary directory and close it before cleanup.
- Fixed node update cache invalidation to delete `node:<id>` keys using decimal node IDs instead of rune conversion.
- Added compatibility for the legacy `/api/v1/client/subscribe?token=` subscription endpoint.
- Added service and admin HTTP coverage for oversized traffic ranking requests, verifying the 200/1000 row caps used by `/admin/traffic/user-ranking`.
- Hardened EPay callbacks with constant-time signature comparison, signed amount parsing, and order amount verification before marking payments paid.
- Added a registry guard test so every plugin payment callback gateway must provide valid and tampered-signature coverage.
- Added mocked PayPal webhook verification tests covering remote signature success and rejection without external network calls.
- Made panel forward pause/resume idempotent while runtime jobs are pending or running, preventing duplicate runtime job enqueueing and stale status overwrites from repeated or bulk actions.
- Added a partial unique database guard for pending/running forward runtime jobs and a schema repair step that collapses historical duplicates before creating the guard.
- Filtered bulk forward pause/resume actions in the admin UI so only forwards that actually need the requested state change are submitted.
- Normalized Ansible Machines admin responses to the panel `code/msg/ts/data` envelope and added handler coverage for success and error responses.
- Normalized Forward Node management responses to the panel `code/msg/ts/data` envelope and expanded handler coverage for invalid ID, missing body, not-found, scope rejection, toggle, and sync-stats paths.
- Normalized Forward Rule management responses to the panel `code/msg/ts/data` envelope and expanded handler coverage for list, create, get, update, delete, toggle, missing body, invalid ID, and not-found paths.
- Normalized Forward stats, user-rule, and connection-test responses to the panel `code/msg/ts/data` envelope while preserving connection-test diagnostics under `data.success=false`.
- Expanded Forward observability response-envelope coverage for targets, trend, topology, and multi-ingress endpoints, with frontend API mapping tests for all observability calls.
- Expanded Forward internal traffic report/snapshot handler coverage for panel `code/msg/ts/data` success, binding-error, and service-error responses.
- Normalized admin traffic hourly and user-ranking responses to the panel `code/msg/ts/data` envelope while keeping the TrafficHourly page compatible with legacy and enveloped payloads.
- Normalized the admin dashboard success/database-error response to the panel `code/msg/ts/data` envelope while keeping the Dashboard page compatible with legacy and enveloped payloads.
- Normalized admin user stats success/database-error responses to the panel `code/msg/ts/data` envelope while keeping the Users page compatible with legacy and enveloped payloads.
- Normalized admin order stats success/database-error responses to the panel `code/msg/ts/data` envelope while keeping the Orders page compatible with legacy and enveloped payloads.
- Stabilized async notification service coverage by waiting for the final send status before asserting copied user IDs.
- Normalized admin node stats responses to the panel `code/msg/ts/data` envelope while keeping the Nodes page compatible with legacy and enveloped payloads.
- Normalized admin system info responses to the panel `code/msg/ts/data` envelope while keeping the AdminLayout version display compatible with legacy and enveloped payloads.
- Normalized admin invite stats responses to the panel `code/msg/ts/data` envelope while keeping the Invite page compatible with legacy and enveloped payloads.
- Normalized admin payment stats responses to the panel `code/msg/ts/data` envelope while keeping the Payment page compatible with legacy and enveloped payloads.
- Normalized admin subscription stats responses to the panel `code/msg/ts/data` envelope while keeping the Subscriptions page compatible with legacy and enveloped payloads.
- Normalized admin system backup stats success/user-error responses to the panel `code/msg/ts/data` envelope while keeping the System backup view compatible with legacy, enveloped, and `code=-1` payloads.
- Normalized admin load balancer stats success/user-error responses to the panel `code/msg/ts/data` envelope and added frontend API mapping coverage for the stats route.
- Normalized admin system backup config success/user-error responses to the panel `code/msg/ts/data` envelope while keeping sensitive-field masking and the System backup view compatible with legacy, enveloped, and `code=-1` payloads.
- Normalized admin system backup list/create/delete/restore success/user-error responses to the panel `code/msg/ts/data` envelope while keeping the System backup list compatible with legacy, enveloped, and `code=-1` payloads.
- Normalized admin invite config responses to the panel `code/msg/ts/data` envelope while keeping the Invite page compatible with legacy and enveloped payloads.
- Normalized user invite info/code/commission/withdrawal responses and admin invite config update/withdrawal responses to the panel `code/msg/ts/data` envelope while keeping the Invite page compatible with legacy, enveloped, and nested payloads.
- Normalized admin subscription settings responses to the panel `code/msg/ts/data` envelope while keeping System and Users subscription-link flows compatible with legacy and enveloped payloads.
- Normalized admin payment gateway list responses to the panel `code/msg/ts/data` envelope while keeping the Payment page compatible with legacy and enveloped payloads.
- Normalized admin payment gateway create/update/delete/toggle and payment-record list success/user-error responses to the panel `code/msg/ts/data` envelope while keeping the Payment page compatible with legacy, enveloped, and `code=-1` payloads.
- Normalized user payment channels/create/status/records success/user-error responses to the panel `code/msg/ts/data` envelope while preserving payment callback plain-text compatibility.
- Updated Auth and admin traffic E2E tests to assert the panel response envelope after login/register and traffic stats response normalization.
- Normalized legacy X402 and fiat payment create/check success and user-error responses to the panel `code/msg/ts/data` envelope while preserving X402, Stripe, and PayPal callback/webhook compatibility responses.
- Normalized user/admin MFA success and user-error responses to the panel `code/msg/ts/data` envelope while keeping the Admin MFA page compatible with legacy, enveloped, and error config payloads.
- Normalized user/admin notification success and user-error responses to the panel `code/msg/ts/data` envelope while keeping the Admin Notifications page compatible with legacy, enveloped, and `code=-1` templates, logs, email config, and mutation payloads.
- Normalized admin/user Telegram panel API success and user-error responses to the panel `code/msg/ts/data` envelope while preserving the public Telegram webhook `status=ok` compatibility response and keeping the Admin Telegram page compatible with legacy, enveloped, and `code=-1` payloads.
- Normalized admin subscription group CRUD success/user-error responses to the panel `code/msg/ts/data` envelope, made missing group deletes return a user error, and moved group delete cleanup into a transaction while keeping the Subscriptions page compatible with legacy, enveloped, and `code=-1` group payloads; template, protocol, and preview success payloads remain covered separately.
- Normalized admin subscription template CRUD success/user-error responses to the panel `code/msg/ts/data` envelope, made missing template update/delete operations return user errors, and kept the Subscriptions page compatible with legacy, enveloped, and `code=-1` template payloads.
- Normalized admin subscription protocol binding/read success-user-error responses to the panel `code/msg/ts/data` envelope, made missing protocol IDs fail instead of being silently ignored, and kept the Subscriptions page compatible with legacy, enveloped, and `code=-1` protocol payloads.
- Normalized admin subscription preview success/user-error responses to the panel `code/msg/ts/data` envelope, accepted the frontend `group_ids` request alias, and allowed preview to use the authenticated admin context when `user_id` is omitted.
- Normalized admin subscription user/plan group binding success-user-error responses to the panel `code/msg/ts/data` envelope, made missing users/plans/groups and missing relations fail explicitly, and kept Plans subscription-group flows compatible with enveloped errors.
- Normalized admin node management CRUD, protocol, log, raw-config, and auth-key success responses to the panel `code/msg/ts/data` envelope while keeping the Nodes page compatible with legacy and enveloped payloads.
- Normalized admin Agent list, task result, task history, monitor read, task creation, and execute-command success responses to the panel `code/msg/ts/data` envelope while keeping the Agent page compatible with legacy, enveloped, and nested payloads.
- Normalized admin user management CRUD, ban/unban, traffic reset, and subscribe-reset success and user-error responses to the panel `code/msg/ts/data` envelope, made missing user mutations fail explicitly instead of silently updating zero rows, and kept the Users page compatible with legacy, enveloped, nested, and `code=-1` mutation payloads.
- Normalized admin plan management list/detail/create/update/delete/assign success and user-error responses to the panel `code/msg/ts/data` envelope, made missing plan/user operations fail explicitly instead of silently updating or inserting, and kept the Plans page compatible with legacy, enveloped, nested, and `code=-1` payloads.
- Normalized admin order management list/detail/status/paid/cancel success and user-error responses to the panel `code/msg/ts/data` envelope, made missing orders and missing related plans fail explicitly instead of silently updating zero rows, and kept the Orders page compatible with legacy, enveloped, nested, localized, and `code=-1` payloads.
- Normalized user registration success/error and order-save success/error responses to the panel `code/msg/ts/data` envelope while preserving the existing token and order payloads under `data`.
- Normalized user login success/error responses to the panel `code/msg/ts/data` envelope while keeping the Login page compatible with enveloped token and error payloads.
- Normalized user order list and detail success/error responses to the panel `code/msg/ts/data` envelope while keeping the Orders page compatible with legacy and enveloped payloads.
- Normalized user subscription info success/error responses to the panel `code/msg/ts/data` envelope while keeping the Subscribe page compatible with legacy and enveloped payloads.
- Normalized user profile success/error responses to the panel `code/msg/ts/data` envelope while keeping the user store compatible with the enveloped profile payload.
- Normalized user dashboard success/error responses to the panel `code/msg/ts/data` envelope while preserving the subscription payload under `data.subscription`.
- Normalized user plan list success/database-error responses to the panel `code/msg/ts/data` envelope while keeping the Plans page compatible with legacy, enveloped, and `code=-1` payloads.
- Normalized user coupon-check success and business-error responses to the panel `code/msg/ts/data` envelope while keeping the Plans page compatible with legacy and enveloped coupon payloads.
- Normalized user knowledge list and detail success/error responses to the panel `code/msg/ts/data` envelope while keeping the Knowledge page compatible with legacy and enveloped article lists.
- Normalized user ticket list, create, detail, reply, and close success/error responses to the panel `code/msg/ts/data` envelope while keeping the Tickets page compatible with legacy and enveloped ticket payloads.
- Normalized public payment methods and payment-status responses to the panel `code/msg/ts/data` envelope with handler coverage for key payload fields and missing payment records.
- Normalized admin ticket list, reply, and close success/error responses to the panel `code/msg/ts/data` envelope while keeping the Tickets admin page compatible with legacy and enveloped payloads.
- Normalized admin coupon list, create, and delete success/error responses to the panel `code/msg/ts/data` envelope while keeping the Coupons admin page compatible with legacy and enveloped payloads.
- Normalized admin knowledge list, create, update, and delete success/error responses to the panel `code/msg/ts/data` envelope, preserved partial-update sort/visibility fields when omitted, and restored missing Knowledge admin page locale strings.
- Normalized admin system audit-log success and database-error responses to the panel `code/msg/ts/data` envelope while keeping the System audit page compatible with legacy, enveloped, and `code=-1` payloads.
- Normalized admin system config CRUD success and user-error responses to the panel `code/msg/ts/data` envelope while retaining sensitive-value masking and keeping the System runtime/config views compatible with legacy, enveloped, and `code=-1` payloads.
- Normalized admin load balancer CRUD and health-check success/user-error responses to the panel `code/msg/ts/data` envelope while keeping the System load balancer view compatible with legacy, enveloped, and `code=-1` payloads.

### Documentation

- Updated WireGuard P0 status docs to reflect the implemented panel peer/subscription slice while keeping full V2bX runtime, WSS compatibility UI, traffic/limit behavior, migration evidence, and GitHub Actions relay verification marked incomplete.
- Documented the P0 WireGuard dual-node relay plan, including WireGuard user access, domestic entry termination, default GOST relay+QUIC transport, overseas exit NAT, and WSS compatibility mode.
- Added the initial repository, concurrency, and performance audit baselines plus root `ROADMAP.md`, root `TODO.md`, and `docs/manual-intervention.md`.
- Documented the production root deployment command, Go/Node/npm prerequisites, deploy script self-test, and common recovery hints.
- Added a SQLite-to-PostgreSQL migration runbook covering dry run, import, verification evidence, and rollback.
- Added the traffic stats operations runbook covering `v2_server_log` indexes, query bounds, and retention maintenance.
- Added forwarding design, API, security, and compatibility baselines under `docs/forwarding/`, documenting the current runtime boundaries, Flux-shaped route contract, security controls, and remaining clone/runtime gaps.

### CI/CD

- Added `config/scripts/generate_release_notes.py` with a CI self-test so tag releases attach deterministic `RELEASE_NOTES.md` generated from the current `CHANGELOG.md` instead of relying only on GitHub's generated notes.
- Added `config/scripts/verify_release_artifacts.py` with a CI self-test and a release-job verification step so tag releases fail before publishing if required artifacts are missing or `RELEASE_MANIFEST.json`/`SHA256SUMS.txt` disagree with the release directory.
- Moved release manifest generation into `config/scripts/generate_release_manifest.py` with a CI self-test so release artifact metadata generation is directly validated instead of living only as inline workflow code.
- Added a machine-readable `RELEASE_MANIFEST.json` to GitHub Release assets with tag, commit, run metadata, CI build-source marker, manual-deployment flag, artifact sizes, and artifact SHA-256 hashes; the release workflow policy guard now fails if the manifest is removed.
- Attached SQLite-to-PostgreSQL migration dry-run output as `migration-dry-run.txt` in release artifacts, included it in release checksums, and extended the release workflow policy guard to prevent removing that evidence.
- Added a release workflow policy CI gate with self-tests so tag-gated release jobs keep their quality/security/race/test prerequisites, multi-platform binary matrix, Docker metadata, frontend archives, checksums, SBOM, operator deployment runbook, and generated release notes.
- Added a documentation sync CI gate with self-tests so implementation, frontend, deployment, workflow, or config changes must include maintained status documentation such as `CHANGELOG.md`, `TODO.md`, `docs/features.md`, audit docs, forwarding docs, guide docs, reference docs, or manual intervention notes.
- Added Go quality gates for `go mod tidy`, `gofmt`, `go vet`, full `go test ./...`, race testing, benchmark smoke testing, `govulncheck`, blocking production runtime `gosec`, non-blocking full-repository `golangci-lint` reports, and Docker build smoke testing.
- Promoted full-repository `golangci-lint` from report-only to a blocking CI gate after clearing the baseline.
- Updated the former full-repository `gosec` report to exclude generated code after all non-generated findings were cleared.
- Promoted the generated-file-excluded full-repository `gosec` report to a blocking CI gate while preserving the JSON artifact upload.
- Added `.golangci.yml` to keep frontend dependency trees out of Go lint reports.
- Added a SQLite-to-PostgreSQL migration dry-run CI gate and made release/backend builds depend on it.
- Added realistic service benchmarks for hourly traffic and user-ranking queries so benchmark smoke covers stats hot paths.
- Added forwarding runtime job benchmarks for admin listing filters and clean-agent heartbeat claiming so the service benchmark smoke covers runtime queue hot paths.
- Added a frontend bundle size report script and CI artifact that tracks total JS/CSS output plus heavy admin/runtime chunks such as Forward, Nodes, System, NodeX, LocalRuntime, echarts, and G6.
- Replaced the placeholder production deploy job with a release-attached `OPERATOR_DEPLOYMENT.md` manual deployment runbook.
- Added SPDX JSON SBOM generation to release assets using `anchore/sbom-action`.
