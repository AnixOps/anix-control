# anix.agent.v1 Control Stream

This document is the canonical protocol description for the SDK-owned
`anix.agent.v1` control stream.

Source of truth: this directory of `github.com/AnixOps/anix-control/sdk`
(`sdk/api/agent/v1`, Go package `agentv1pb`). The contract moved here from
`github.com/AnixOps/anix-agent/sdk`, which is frozen at v1.1.0. The move
changed only `option go_package`: the protobuf package, services, messages,
field numbers and types, and the registered file name
`api/grpc/agent/v1/agent.proto` are unchanged, so Agents built against the old
SDK keep working. Since then the contract only grows.
`agent_descriptor_test.go` proves the file descriptor is a superset of
v1.1.0's: every v1.1.0 message, field (name, number, label, type), enum value
and service method is still there unchanged, and only additions and
`go_package` differ. `internal/tests/protocompat` guards every later release
the same way.

`AgentControlService.ControlStream` is the v3 primary Agent-first bidirectional
gRPC control channel. Authentication reuses the configured node ID and node API
key as `x-node-id` and `x-api-key` metadata, or an agent client certificate.

`AgentEnrollment` (`agent_enrollment.proto`, a separate file of the same
package so `agent.proto` keeps its v1.1.0 descriptor) issues those
certificates. Its one URI SAN names the node:
`spiffe://anixops/<cluster>/agent/proxy-<id>` or
`spiffe://anixops/<cluster>/agent/forward-<id>`. `Enroll` takes the node
credential in metadata (`x-node-kind: forward` with a forward node's token)
or a one-time `anixagt_...` `enrollment_credential`; `Join` takes a node
group's `anixjoin_...` join token and issues the certificate of a node it
creates in the group ("Joining a node group" below); `Renew` and
`GetTrustBundle` need the current certificate. Certificates last 7 days and
are renewed after `renew_after_unix`, two thirds of the lifetime. With a
certificate the stream's node comes from it, every envelope's `node_id`
must name it, and `x-api-key` is not needed. `sdk/agentcontrol` has the
identity helpers and metadata keys. Every refusal names its reason in the
`x-anix-error-code` trailer ("Error codes" below). `IssueLinkCertificate`
and `GetLinkTrustBundle` serve a node that negotiated `forward.v1` its
forward link certificate, from a separate CA ("Forward link certificates"
below).

The client declares capabilities in `Hello`, sends application heartbeats,
automatically reconnects with jittered exponential backoff, acknowledges
desired operations, and reports applying plus terminal `ObservedState`.
Operation execution is injected by the Agent runtime. When a stream drops before
terminal observation, Control replays the same operation ID and revision; the
Agent's completed-operation cache returns the terminal state without executing
a completed operation twice.

Each `OperationAck` carries the active `session_id` and operation `revision`,
and each `ObservedState` carries the active `session_id`. Control rejects a
message from a replaced session or with a revision that does not match its
retained desired operation. On reconnect, the Agent includes its latest
observed revision in `Hello`; Control reconciles its counter before replying
and sends retained operations as one serialized replay batch. The Agent checks
revision freshness both on receipt and immediately before execution, reporting
queued stale work as `SUPERSEDED` without invoking the runtime handler.

Plugin lifecycle operations use a strict JSON envelope inside
`DesiredOperation.payload_json`. Schema `anixops.operation/v1` carries
`operation_id`, `idempotency_key`, `session_id`, `revision`, `plugin_id`,
`target_version`, `config_hash`, and `config`. Duplicated IDs and revisions
must match the protobuf fields. The config hash is SHA-256 over the exact JSON
bytes, and configuration may contain Secret IDs or `*_ref`, never secret values.

An Agent advertises `plugin.inspect/configure/enable/disable/update/rollback/health`
only with explicit `PluginSupervisorEnabled`. Legacy configurations do not
advertise or execute plugin operations. Delivery is at least once, so handlers
must be idempotent. REST polling, v2board gRPC data services, and the legacy
WebSocket synchronization path remain compatibility/fallback transports during
the v3 migration.

## Data plane

The stream can also carry each node's configuration, users and reports, in
place of UniProxy, the v2board gRPC services and the WebSocket. These payloads
are additions to `anix.agent.v1`:

| Direction | Payload | Capability |
|---|---|---|
| Control → Agent | `ControlToAgent.config` (`ConfigSnapshot`) | `config.v1` |
| Agent → Control | `AgentToControl.config_status` (`ConfigStatus`) | `config.v1` |
| Control → Agent | `ControlToAgent.users` (`UserDelta` of `NodeUser`) | `users.v1` |
| Agent → Control | `AgentToControl.traffic` (`TrafficReport` of `UserTraffic` and `OnlineUser`) | `reports.v1` |
| Agent → Control | `AgentToControl.logs` (`LogBatch` of `LogEntry`) | `reports.v1` |
| Agent → Control | `AgentToControl.status` (`NodeStatus`) | `reports.v1` |
| Control → Agent | `ControlToAgent.report_ack` (`ReportAck`) | `reports.v1` |
| Agent → Control | `AgentToControl.package_report` (`PackageReport`) | `package-reports.v1` |
| Control → Agent | `ControlToAgent.config` in format `anixops.nodeconfig/v2` (`NodeForwardState`) | `forward.v1` with `config.v1` |
| Agent → Control | `AgentToControl.package_report` of kind `forward.report` (`NodeForwardReport`) | `forward.v1` with `package-reports.v1` |
| Control → Agent | `ControlToAgent.config` with the member `network` (`NetworkPlan`) | `network.v1` with `config.v1` |
| Agent → Control | `AgentToControl.package_report` of kind `network.status` (`NetworkStatus`) | `network.v1` with `package-reports.v1` |
| Control → Agent | `ControlToAgent.config` with the member `mesh` (JSON, `docs/design/mesh-regions/agent-contract.md`) | `config.v1` (not negotiated) |
| Agent → Control | `AgentToControl.package_report` of kind `mesh.status` (JSON) | `mesh.v1` with `package-reports.v1` |
| Agent → Control | `AgentToControl.maintenance_events` (`MaintenanceEvents`) | `maintenance.v1` |
| Control → Agent | `ControlToAgent.maintenance_ack` (`MaintenanceAck` of `MaintenanceEventResult`) | `maintenance.v1` |
| Control → Agent | `ControlToAgent.alive_list` (`AliveList` of `UserAlive`) | `alive.v1` |
| Agent → Control | `AgentArtifacts.GetPluginManifest`, `DownloadPluginArtifact` (`artifacts.proto`; a service, not a stream payload) | `artifacts.v1` |
| Control → Agent | `DesiredOperation` of kind `agent.upgrade` (an Agent upgrade or rollback; no new message) | `upgrade.v1` |
| Agent → Control | `AgentToControl.destinations` (`DestinationReport` of `DestinationTraffic`) | `destinations.v1` |
| Control → Agent | `ControlToAgent.report_ack` (`ReportAck`) answering a `DestinationReport` | `destinations.v1` |

`Hello` gains `config_revision` and `users_cursor`, and `HelloAck` gains
`server_capabilities`.

An Agent that negotiates `config.v1`, `users.v1`, `reports.v1`, `alive.v1`
and, when it runs the plugin supervisor, `maintenance.v1` and
`artifacts.v1` needs no legacy path and no node API key: under
`agent_control.mtls: required`, which refuses the legacy paths, each has a
stream equivalent.

| Legacy path | Stream equivalent |
|---|---|
| `POST /api/v2/node/register` | `AgentEnrollment.Enroll` with a one-time `anixagt_` credential |
| `POST /api/v2/node/heartbeat` (`cpu_usage`, `memory_usage`, `disk_usage`, `uptime`) | `NodeStatus` (`reports.v1`); liveness also from `Heartbeat` |
| `POST /api/v2/node/heartbeat` (`online_users`, `upload`, `download`) | `TrafficReport` (`reports.v1`): `online`, and the per-user bytes, which Control adds to the node's counters |
| `POST /api/v2/node/runtime-health` (`healthy`, `error`) | `NodeStatus.runtime_healthy` and `runtime_error` (`reports.v1`) |
| `GET /api/v2/agent/ws`, `/api/v2/node/ws`: `heartbeat`, `pong` | `Heartbeat` |
| the WebSocket's `maintenance_events` and `maintenance_ack` | `MaintenanceEvents` and `MaintenanceAck` (`maintenance.v1`) |
| the WebSocket's `task.assign` (and `GET /api/v2/agent/tasks`, `POST /api/v2/agent/result`) | the `agent.diagnostic` operation, for an Agent that lists that capability: `DesiredOperation`, `OperationAck`, `ObservedState` |
| UniProxy `config`, the WebSocket's `config_update` | `ConfigSnapshot` (`config.v1`) |
| UniProxy `user`, the WebSocket's `user_update` and `user_ban` | `UserDelta` (`users.v1`) |
| UniProxy `push` and `alive`, `NodeLogService.ReportLogs` | `TrafficReport` and `LogBatch` (`reports.v1`) |
| UniProxy `alivelist` | `AliveList` (`alive.v1`) |
| `GET /api/v3/agent/plugin-releases/{plugin_id}/{version}/manifest` and `/artifact` (`X-API-Key`) | `AgentArtifacts.GetPluginManifest` and `DownloadPluginArtifact` by the client certificate (`artifacts.v1`) |
| `POST /admin/agent/tasks` (the administrator route that sent `task.assign` on the WebSocket) | the same route sends the `agent.diagnostic` operation on the stream when the node has no WebSocket and its Agent lists that capability |

### Negotiation

- A capability written `config.v1` is the `Capability` with name `config`
  and version `v1`; `sdk/agentcontrol` names them (`CapabilityConfig`,
  `CapabilityUsers`, `CapabilityReports`, `CapabilityPackageReports`,
  `CapabilityForward`, `CapabilityMaintenance`, `CapabilityAlive`,
  `CapabilityArtifacts`, `CapabilityUpgrade`, `CapabilityDestinations`;
  `DataPlaneCapabilities` lists them).
- The Agent lists the ones it implements in `Hello.capabilities`. Control
  lists the ones it serves in `HelloAck.server_capabilities`.
- A capability is in use on a session only when both lists have it
  (`agentcontrol.Negotiated`). Each side sends a payload only when the other
  advertised its capability:
  - Control sends `ConfigSnapshot` only to an Agent whose `Hello` lists
    `config.v1`, and `UserDelta` only with `users.v1`. It reads
    `Hello.config_revision` and `Hello.users_cursor` only then.
  - The Agent sends `ConfigStatus` only with `config.v1`, and `TrafficReport`,
    `LogBatch` and `NodeStatus` only with `reports.v1`, `PackageReport`
    only with `package-reports.v1`, `MaintenanceEvents` only with
    `maintenance.v1`, and `DestinationReport` only with `destinations.v1`,
    in `HelloAck.server_capabilities`. Control sends
    `AliveList` only with `alive.v1`. The Agent calls `AgentArtifacts`
    only with `artifacts.v1`.
    Without them it keeps the legacy transports.
- Older Agents send none of these capabilities or `Hello` fields and skip
  `server_capabilities`, so nothing changes for them.
- **The offer rule.** Control lists a capability in `server_capabilities`
  only when the Agent's `Hello` lists it at `v1` **and** Control serves it
  to the stream's node: the list is the intersection, so it is the
  session's negotiated set. What Control serves, by node kind:
  - `config.v1`: proxy and forward nodes;
  - `users.v1`: proxy nodes (`v5_node`; a forward node has no user list);
  - `reports.v1`: proxy nodes (a forward node's stream is not offered it
    yet; its reports join with the forward plugins);
  - `package-reports.v1`: proxy nodes, and forward nodes served `forward.v1`,
    `network.v1` or `mesh.v1` (their other package reports are refused:
    they have no plugin assignments);
  - `forward.v1` (see "Forwarding"): proxy and forward nodes, when the
    `Hello` lists it with a valid `node_capabilities` attribute and Control
    serves the session `config.v1`;
  - `network.v1` (see "Network model"): proxy and forward nodes, when the
    `Hello` lists it with a valid `device_capabilities` attribute and
    Control serves the session `config.v1`;
  - `mesh.v1` (see "Intranet mesh"): proxy and forward nodes, while
    Control runs the gated feature `mesh`;
  - `mesh_legacy_forwarding_v1` at version `v1`: offered on an authenticated
    stream when the Agent offers it for its selected local kernel and both
    sides negotiate `config.v1`, `mesh.v1`, and `package-reports.v1`. The offer
    applies only to that stream. Publication of migration forwarding plans
    remains disabled.
  - `maintenance.v1` (see "Maintenance events"): proxy nodes, whose node log
    stores the events;
  - `alive.v1` (see "Alive list"): proxy nodes, whose users have device
    limits;
  - `artifacts.v1` (see "Plugin artifacts"): proxy nodes, on a session
    authenticated by client certificate (`AgentArtifacts` reads no node
    API key, so a session on the API key is not offered it).
  - `upgrade.v1` (see "Agent upgrades"): proxy and forward nodes.
  - `releases.v1` (see "Release downloads"): proxy and forward nodes that
    are offered `upgrade.v1`, on a session authenticated by client
    certificate.
  - `destinations.v1` (see "Destination statistics"): proxy nodes, whatever
    the administrator's setting, so that turning the statistics on or off
    needs no reconnect.

  `reports.v1` carries one attribute: an Agent that lists it with
  `transient_ack: "v1"` asks for transient report acknowledgements ("Error
  codes"); Control's `reports.v1` echoes the attribute when it sends them.

  Before this rule Control 4.1 listed `users.v1` for every proxy node
  whatever the Agent listed. Nothing changes for any Agent: a capability
  was in use only when both lists had it, so an Agent that did not list
  `users.v1` never used it. An Agent built before advertisement lists no
  data-plane capability, is offered none and ignores the empty list; it
  keeps its legacy transports. An Agent reads `server_capabilities` as the
  negotiated set and must not assume a capability it did not list.
- An Agent that sends a payload the session did not negotiate
  (`config_status` without `config.v1`, or `traffic`, `logs` or `status`
  without `reports.v1`, `package_report` without `package-reports.v1`,
  `maintenance_events` without `maintenance.v1`, `destinations` without
  `destinations.v1`, in both lists) gets `InvalidArgument`, naming the
  capability it lacks, with the code `agent_capability_not_negotiated` in
  the trailer, and the stream ends. A Control built before these payloads existed answers
  them the same way, as an unknown payload ("control message payload is
  required").
- `diag.v1` means the Agent runs node-side diagnostics: the forward checks
  of the `agent.diagnostic` operation (see "Diagnostic operation"). It adds
  no payload. Control records it on the session and sends the forward
  checks only to a session that lists both `agent.diagnostic` and
  `diag.v1`. No separate `diag.*` operation kinds exist.

### Delivery

- **Configuration** (`config.v1`). A `ConfigSnapshot` is the node's whole
  configuration at `config_revision`: Control's desired configuration of the
  node, as stored. `config_hash` is the lowercase hex SHA-256 of the exact
  `config_json` bytes, and `format` names their schema
  (`anixops.nodeconfig/v1`, or `anixops.nodeconfig/v2` for a node whose
  Agent negotiated `forward.v1`, see "Forwarding"). The revision grows by one each time the hash
  changes, and only then.
  - **What it carries.** The document of a proxy node holds its node row,
    `raw_config`, its enabled `protocols` (each `config` is what the v2board
    `GetConfig` of that type renders) and `runtime`: `default`, the
    runtime configuration for no `node_type`, and `types`, the
    answer for each node type the node serves, by normalized type (the
    first protocol of that type), and `protocols`, the answer for each
    enabled protocol by protocol id (UniProxy's `protocol_id`; absent with
    a `raw_config`). An Agent runs the first protocol from `default` and
    the others from `protocols`, so a node serves two protocols of one
    type. A configuration Control would refuse is left out. (Before
    5.0.0-rc.28 the same member was named `legacy_pull`; it is gone.) A forward
    node's document holds its node row, `legacy_rules` (the rules
    `GET /api/v2/forward/agent/rules` serves, with the node's role) and
    `tunnels`. A snapshot carries no secret the legacy pulls do not send
    the node, and never the node's API key, secret or token.
  - **When Control sends one.**
    - After `HelloAck`, when `Hello.config_revision` is not the desired
      revision: 0 (none), older, or newer (a revision from another
      database). The desired configuration is rebuilt from the node's rows
      first. Same revision: nothing is sent.
    - When an administrator's node sync (`node.sync`, the legacy sync
      route) stores a changed configuration, is forced, or finds that the
      Agent has not applied the stored one. Such an Agent is not sent
      `node.reload`; an Agent without `config.v1` still is.
    - When a rebuild from the node's rows, about once a minute per session,
      moves the revision.

    A session is never sent a revision older than one it was already sent.
    A snapshot of the revision the Agent has may be sent again (a forced
    sync).
  - **The answer.** The Agent answers each snapshot with `ConfigStatus` of
    its `config_revision` and `config_hash`: `applied`, or `applied: false`
    with an `error` (also for a hash mismatch or an unknown `format`).
    `config_revision` is required; a status without one, or without the
    payload, ends the stream with `InvalidArgument`. Control records the
    last status per node and judges it against the desired configuration:
    `applied` or `failed` when it names the desired revision and hash,
    `stale` for an older revision, `mismatch` otherwise. Only an applied
    status naming the desired revision and hash becomes the node's applied
    revision.
  - **Node syncs.** A `node.sync` that pushed a snapshot ends on the
    Agent's `ConfigStatus` for that revision and hash, from any session of
    the node: applied ends it `SUCCEEDED`; not applied ends it `FAILED` with
    the Agent's `error`. A stale or mismatched status does not end it. A
    status that Control verified as applied at a newer revision ends it
    too: the node runs a newer desired configuration. An Agent that
    reconnects is sent the snapshot again by the `Hello` rule, so it can
    answer on the new session.
  - The Agent sends the revision it applied as `Hello.config_revision` on
    its next connection.
  - A snapshot replaces what the Agent runs, so a lost or repeated snapshot
    is harmless.
- **Users** (`users.v1`). A `UserDelta` carries the changes after the
  Agent's cursor. The cursor is Control's subscriber change log position
  (`v4_kernel_subscriber_change`); the users are the ones the legacy pulls
  (UniProxy `user`, v2board `GetUsers`) give the node: the active
  subscribers of its plan group.
  - One delta may span several messages. The Agent applies them together
    when the one with `last_page` arrives, then stores `cursor` and sends it
    as `Hello.users_cursor` on its next connection.
  - **Full resync.** With `full`, the pages together are the node's whole
    user set and replace the Agent's. Control sends one, after `HelloAck`,
    when it cannot resume from `Hello.users_cursor`:
    - the cursor is 0 (the Agent has no set);
    - the cursor is ahead of the change log (it came from another log, such
      as a restored database);
    - the change log no longer holds every change after the cursor (rows
      are kept 7 days); also when that happens while the Agent is connected.

    The pages carry the users in id order, at most 500 per page, and each
    the same `cursor`: the log's position read before the listing, so a
    change made during it is sent again as a delta. The last page has
    `last_page`; an empty set is one empty page. An Agent that loses the
    stream before `last_page` has no new cursor and sends its old one again.
  - **Deltas.** Otherwise Control sends, after `HelloAck`, the changes after
    the cursor, and then a delta for each batch of changes as the log
    advances (it is read about once a second), at most 500 changes per
    delta, each with `last_page`. A delta carries each changed user's
    current state: in `upserts` when the node serves the user now, in
    `removed_user_ids` otherwise. A removal may name a user the Agent never
    had, which it ignores. The Agent applies deltas in order.
  - `speed_limit_mbps` and `device_limit` are 0 for no limit, as the legacy
    pulls send them. `extra_json` holds protocol-specific fields, such as
    the WireGuard peer fields when the node's protocol is WireGuard; it is
    empty otherwise. A `NodeUser` never carries the e-mail, the password
    hash or the subscription token.
- **Reports** (`reports.v1`).
  - `TrafficReport` carries per-user bytes and online IPs for one window.
    `LogBatch` carries runtime logs; `fields_json` holds no secrets.
  - Each has a `batch_id`, unique per node and kept when resent:
    `node:<kind>-<id>:<boot id>:<sequence>`, with `<kind>` `proxy` or
    `forward`; at most 128 bytes. Control records a batch once per node,
    in the transaction that applies it, and remembers it for 7 days, longer
    than any spool keeps a batch.
  - Control applies a report where the node's legacy report goes, so a byte
    counts once whichever path carried it: `users` through the transaction
    of the legacy traffic report (the traffic log, the node's counters, the
    server statistics and the subscriber counters, at the node's rate);
    `online` replaces the node's whole alive set, as the legacy online
    report does, so a report without `online` entries clears it; `entries`
    into the node log, as the legacy log batch; `NodeStatus` into the
    node's heartbeat, system and runtime-health columns, as the legacy
    status report and runtime-health report.
  - Control answers each `TrafficReport` and `LogBatch` with a `ReportAck`
    for its `batch_id`, with the `request_id` of the message it answers:
    - `applied: true` when this delivery recorded it;
    - `applied: false` and no `error` when a committed delivery had
      recorded it before; nothing is counted again;
    - `applied: false` and an `error` when Control refuses it for good: no
      `batch_id` or one over 128 bytes, a `user_id` of 0, bytes beyond the
      64-bit counter range, `fields_json` that is not JSON, or a node that
      no longer exists.

    In each case the Agent drops the batch from its spool. Each refusal
    names its `error_code` ("Codes in acknowledgements"). Control sends no
    `ReportAck` for a batch it cannot record for now (its database failed),
    and keeps the stream open; the Agent resends the batch later. An Agent
    that negotiated `transient_ack` gets `report_unavailable` with a retry
    hint instead. A refused
    or unrecorded batch is not remembered, so a resend after the fault is
    applied.
  - A batch stays on the stream: the Agent never resends it over a legacy
    transport, which has no batch ids and could count it twice.
  - `NodeStatus` is the node's system and runtime health. Each replaces the
    previous one, and Control does not acknowledge it. It replaces both
    `POST /api/v2/node/heartbeat` and `POST /api/v2/node/runtime-health`,
    with their side effects together: the CPU, memory and disk usage and
    the uptime, `last_check_at` and the node's status (online, never
    re-enabling a disabled node), `runtime_healthy`, `runtime_error` (cut
    to 4096 bytes) and `runtime_checked_at`, and a sighting of the
    session's transport in the transport inventory (`mtls-stream` or
    `apikey-stream`, at most one write a minute). Unlike the legacy
    runtime-health report, a `NodeStatus` always carries both: when the
    runtime health changes between two system samples, the Agent sends a
    `NodeStatus` with its current system usage too (zeros would be
    recorded). `online_users` comes from `TrafficReport.online`, and the
    heartbeat's `upload` and `download` from the per-user bytes of
    `TrafficReport`.
  - A report whose envelope `node_id` is not the stream's node ends the
    stream with `PermissionDenied`, as any other message does.
- **Intranet mesh** (`mesh.v1`; `docs/design/mesh-regions/agent-contract.md`,
  `internal/meshregion`, gated by the feature `mesh`):
  - **Configuration.** The configuration document (either format) of a
    node in an enabled region carries the member `mesh`, negotiated or
    not (an Agent without the mesh ignores it): `networks`, one per region
    the node is in. Without the member the node runs no mesh. A region or
    membership change pushes the touched nodes' configurations at once.
  - **Status.** The Agent sends its mesh status as a `PackageReport` with
    `plugin_id` `mesh`, `kind` `mesh.status`, `version` `v1` and a JSON
    object with a `networks` array. Control accepts it only on a session
    that negotiated `mesh.v1` and keeps the latest per node; it refuses
    (drops, logs and counts) one without it, another version, a future one
    and a malformed payload.
- **Network model** (`network.v1`; `docs/design/network-model`,
  `sdk/network`, contract `anixops.network.v1`, a draft until the Agent
  executor ships):
  - **Hello.** The Agent lists `network.v1` with the attribute
    `device_capabilities`: its `DeviceCapabilities` as protojson (the kinds
    and versions it runs, its policy-routing range). A missing, oversize or
    malformed attribute, or one naming another device, leaves `network.v1`
    out of `server_capabilities` and the stream goes on. Control records
    the capabilities and whether the session negotiated `network.v1`.
  - **Plan.** While the device's last `Hello` negotiated it, its
    configuration document (either format) carries the member `network`:
    its `NetworkPlan` as protojson with proto field names, stamped with a
    generation and hash (generation 0 while the model gives the device
    nothing: the Agent keeps what it runs). A model write that moves the
    plan pushes the configuration at once. The Agent applies the plan
    whole or refuses it whole (`Unsupported` lists kinds it does not run).
  - **Status.** The Agent sends its `NetworkStatus` as a `PackageReport`
    with `plugin_id` `network`, `kind` `network.status`, `version` `v1`.
    Control accepts it only on a session that negotiated `network.v1` and
    refuses (drops, logs and counts) one without it, another version, a
    future one, and one whose payload fails `network.CheckStatus`
    (`device_ref` must be the stream's node). Its `public_keys` (the
    anx-server key of an ANX-Line accepting end) let Control plan the
    paths waiting for them.
- **Forwarding** (`forward.v1`; `docs/architecture/forward-sdk.md` section
  8). The node forwards for Control's routes. `sdk/forward/wire` encodes
  and checks every rule below; the Agent and Control both use it.
  - **Hello.** The Agent lists `forward.v1` with the attribute
    `node_capabilities`: its `anixops.forward.v1.NodeCapabilities` (the
    drivers' `EngineCapabilities`, kernel, cgroup, IPv6, Agent version) as
    protojson with the proto field names, at most 16 KiB, at most 8
    engines, each a known engine once, enums the contract defines, texts
    within 1 KiB; `node_ref`, when set, names the stream's node. An Agent
    that lists `forward.v1` lists `config.v1` and `package-reports.v1` too.
    A missing or malformed attribute is not an error: Control leaves
    `forward.v1` out of `server_capabilities` and the stream goes on.
  - **Inventory.** On each `Hello` Control records the node's capabilities
    and whether the session negotiated `forward.v1`; a `Hello` without it
    clears that flag. A node whose last `Hello` negotiated it is in
    Control's forwarding inventory, and a change of its capabilities
    replans every route before the `Hello`'s snapshot is built.
  - **Desired state.** While the flag is set, the node's configuration
    (every snapshot, whatever triggered it) has the format
    `anixops.nodeconfig/v2`: the `anixops.nodeconfig/v1` document plus the
    member `forward`, the node's `NodeForwardState` as protojson with the
    proto field names (`generation` and other 64-bit numbers as strings).
    `generation` 0 means Control has no state for the node yet (its first
    plan was refused): the Agent keeps what it runs. Otherwise the Agent
    applies the state only when `generation` is newer than the one it
    runs, compares `state_hash` (never contents) and persists the applied
    state. Every plan that moves the node's generation pushes a new
    snapshot at once; `config_revision` grows with it. `ConfigStatus`
    answers the snapshot as for v1 (`applied` false only when the document
    as a whole cannot be applied); hop errors go in the report. An Agent
    without `forward.v1` keeps v1 and never receives forwarding. A v1
    snapshot carries no forwarding and leaves the forwarding state the
    Agent applied as it is; only a v2 state without the hops (an empty
    state removes everything the drivers own) takes them away.
  - **Reports.** The Agent sends its `anixops.forward.v1.NodeForwardReport`
    as a `PackageReport` with `plugin_id` `forward`, `kind`
    `forward.report`, `version` `v1` and `payload_json` its protojson, every
    60 s and after an apply or a health change (at most one every 10 s).
    Control accepts it only on a session that negotiated `forward.v1`, not
    from a plugin release, and refuses (drops, logs and counts; the stream
    stays open) one sent without it (`unnegotiated`), another `version`
    (`invalid`), an oversize or future one, and one whose payload fails the
    checks (`bad_payload`): `node_ref` must be the stream's node; a
    `Counters.node_ref` empty or the same; route ids of 1 to 64 ASCII
    letters and digits; hop indexes below 8; `counter_epoch` 1 to 128
    bytes, each (route, hop, epoch) once; at most 16384 counters, health
    entries and errors; counters within the signed 64-bit range. The
    256 KiB payload cap bounds a report to roughly 800 hops of counters.
  - **Counters.** Cumulative within a `counter_epoch`, which ends only when
    the hop's counter objects are re-created (the driver's rule). Control
    keeps, per route, hop, node and epoch, the largest values reported and
    adds their growth to its traffic ledger; a new epoch counts in full, a
    decrease counts nothing, and a report observed before the stored one
    is dropped whole. A lost or repeated report therefore loses or doubles
    nothing.
  - **Generation recovery.** The report's `generation` and `state_hash`
    are those of the state the Agent holds (the last one it accepted, even
    when hops failed). After Control's database is reset or restored, the
    generations Control stamps can be lower than that, and the Agent
    ignores them. So a report is *ahead* of the node's stored state when
    its `generation` is higher, or equal with another non-empty
    `state_hash`; Control then moves the node's generation to the reported
    one when the `state_hash` is the same, else to the reported one plus
    one, keeping the node's hops, and pushes a new snapshot at once. Every
    later plan stamps above it. The operator command
    `anix-control forward reset-node <node_ref>` forces a generation above
    both. Agents need no change: they only have to keep reporting the
    generation and `state_hash` they hold, and keep ignoring older
    generations. Until the first report after a reset (at most 60 s) the
    Agent ignores the lower generation and keeps running what it runs.
  - **Heartbeat.** `HelloAck.heartbeat_interval_seconds` is 60 for a
    forward node's session that negotiated `forward.v1` (20 otherwise). A
    certificate revoked while the stream is open ends it at the next
    heartbeat, so within a minute on such a session.
  - **Link certificates.** Encrypted links between nodes use the node's
    forward link certificate, never the Agent certificate; see "Forward
    link certificates".
- **Package reports** (`package-reports.v1`). A `PackageReport` is the latest
  observation of one `kind` that an Agent plugin package makes on the node,
  such as the systemd services table of `machine-telemetry`
  (`docs/architecture/package-reports.md`).
  - **Fields.** `plugin_id` is the reporting package. `kind` names the
    payload schema: lowercase dot-separated words, at most 64 bytes
    (`systemd.services`); a new schema version is a new kind. `version` is
    the release of `plugin_id` the Agent runs. `payload_json` is a JSON
    object in the kind's schema, at most 256 KiB
    (`agentcontrol.MaxPackageReportPayloadBytes`). `observed_at_unix_ms` is
    when the plugin took the observation; 0 means when Control received it.
  - **Latest value wins.** Control keeps one report per node, `plugin_id`
    and `kind`: a report replaces the stored one unless that one was
    observed later, and no history is kept. Control does not acknowledge a
    `PackageReport`; the Agent neither spools nor resends it, and sends the
    next observation instead.
  - **Authorization.** Control accepts a report only when the node has an
    enabled assignment of `plugin_id` at `version`, and that release is a
    signed official (AnixOps) Agent release, still verifying against the
    trust root, whose manifest declares the capability the kind requires.
    Control knows each kind it accepts; a package cannot add one.

    | Kind | Capability | Schema |
    |---|---|---|
    | `systemd.services` | `telemetry.systemd.read` | `sdk/telemetry/systemdreport` |

    The kind `forward.report` of `plugin_id` `forward` is not authorized by
    a release: it needs `forward.v1` on the session (see "Forwarding").
  - **Sanitizing.** Control stores the payload only as the kind's sanitizer
    re-encodes it: unknown fields are dropped, and a payload the sanitizer
    refuses is refused. For `systemd.services` that is a payload with a
    `Description` or `ExecStart` field, more than 512 units, a unit name
    over 256 bytes, or a malformed field.
  - **Refusal.** A report that is malformed, oversize, observed more than a
    minute in the future, of an unknown kind, not authorized or refused by
    its sanitizer is dropped, logged and counted
    (`anixops_agent_package_reports_refused_total{reason}`); so is one
    Control cannot record now (`anixops_agent_package_reports_total{result="unrecorded"}`).
    The stream stays open.
  - Packages read the reports of their own `plugin_id` through the kernel
    API view `kapi_package_report_v1`.
- **Maintenance events** (`maintenance.v1`). The Agent keeps the plugin
  supervisor's health incidents and recoveries in a durable outbox until
  Control has stored them. Before `maintenance.v1` it sent them only on the
  legacy agent WebSocket (`maintenance_events`, answered by
  `maintenance_ack`), which `agent_control.mtls: required` refuses; a gRPC
  Agent opened a WebSocket for them alone.
  - **The batch.** `MaintenanceEvents.version` is the event schema,
    `anixops.maintenance/v1` (`agentcontrol.MaintenanceSchemaV1`), and
    `events_json` holds the events oldest first, each one JSON object of
    that schema, the same object the WebSocket batch carries: at most 16 KiB
    per event, 50 events and 256 KiB per batch
    (`agentcontrol.MaxMaintenance*`). Control checks each event as the
    Agent's outbox does before it queues one
    (`agentcontrol.ParseMaintenanceEvent`: `schema_version` 1, identities,
    error code, times, enumerations, a failure or a recovery that is
    consistent) and that its `node_id` is the stream's node. Fields the
    schema does not know are dropped.
  - **Stored once.** Control stores each event once per node and
    `event_id`, as a row of the node's log (`v5_node_log`, source
    `maintenance`, `trace_id` the event id when it fits, `fields_json` the
    event, `logged_at` its `occurred_at`; level `error` for P0 and P1,
    `warning` for P2, `info` for P3 and recoveries), in the transaction that
    records the event id (kept 7 days).
  - **The answer.** Control answers every batch with one `MaintenanceAck`
    with the `request_id` of the batch, its `version`, and one
    `MaintenanceEventResult` per event, in the batch's order, with the
    `event_id` when the event could be read:
    - `persisted: true`: stored, by this delivery or an earlier one (a
      resend after a lost acknowledgement is not stored again); the Agent
      removes the event from its outbox;
    - `persisted: false` with an `error`: refused for good (malformed,
      another node's, a batch of another `version` or over the bounds, a
      node that no longer exists); Control refuses it again on every
      delivery, so the Agent may drop it;
    - `persisted: false` without an `error`: Control could not store it now
      (its database failed); the Agent keeps it and sends it again, not
      before `retry_after_ms`. The result carries `maintenance_unavailable`.

    Every refusal names its `error_code` ("Codes in acknowledgements").

    A bad event never ends the stream; only `maintenance_events` without
    `maintenance.v1` negotiated does. A result has the fields of the
    WebSocket protocol's per-event acknowledgement (`event_id`,
    `persisted`, `error`), so the Agent's outbox applies it unchanged (it
    removes persisted events only). Control never answered
    `maintenance_events` on the WebSocket: an outbox that had only the
    WebSocket did not drain against it.
  - Metric: `anixops_agent_maintenance_events_total{result}` (`persisted`,
    `duplicate`, `refused`, `unrecorded`).

- **Alive list** (`alive.v1`). Every user's number of online devices
  (distinct IPs) across all nodes: what UniProxy `alivelist` answers,
  counted from the same source (the online sets `TrafficReport.online` and
  UniProxy `alive` replace per node). The Agent enforces
  `NodeUser.device_limit` against it; with `users.v1` alone it counted
  only its own node's connections.
  - **The list.** `AliveList.entries` are the users with at least one
    device online, in user id order, each with `alive_count`; a user not
    listed has none. One list may span several messages of at most 10 000
    entries, each with the list's `revision` (it grows by one with every
    list sent on the session); the last has `last_page`. The Agent replaces
    its whole list when `last_page` arrives; an empty list is one empty
    page. `computed_at_unix_ms` is when Control counted.
  - **When.** After `HelloAck`, then whenever the counts change, checked
    once a minute (the default `pull_interval` at which Agents pulled
    `alivelist`). Control counts at most once every 10 seconds for all
    sessions. A lost list is replaced by the next one; a reconnect starts
    with a new list.
  - The list holds every user, not only the node's: it is what
    `alivelist` answers, and the Agent reads the entries of its users.
- **Destination statistics** (`destinations.v1`). Each user's traffic by
  destination for one window, the source of the 访问统计 pages
  (`docs/reference/destination-stats.md`).
  - **The batch.** `DestinationReport.entries` hold, per user, destination
    and sniffed protocol, the bytes and the connections opened in the
    window. `domain` is the registrable domain (`example.com` for
    `www.example.com`), lowercase; a destination without a domain is its
    address network (`a.b.c.0/24`, a `/48` of IPv6); the traffic beyond the
    Agent's per-window limit of destinations is one entry with an empty
    `domain`. At most 50 000 entries; a domain of at most 255 bytes and a
    protocol of at most 32.
  - **Delivery.** As a `TrafficReport`: `batch_id` is kept when resent and
    unique per node among all its report batches
    (`node:<kind>-<id>:<boot id>:destinations-<sequence>`), Control records
    it once and answers `ReportAck` (`applied`, a replay, or a refusal with
    `report_invalid`, `report_batch_id_invalid` or `report_counter_overflow`). A batch
    Control cannot record now gets the same transient answer as a
    `TrafficReport` on the session.
  - **Off.** While the administrator's setting is off, Control claims and
    drops every batch with `applied: true`, so the Agent forgets it.
  - The window's end (`window_end_unix_ms`) picks the UTC hour it counts in;
    a window ending more than 10 minutes ahead of Control's clock, or
    without an end, counts in the current hour.
- **Plugin artifacts** (`artifacts.v1`). `AgentArtifacts`
  (`artifacts.proto`, a separate file of the same package) serves an
  enrolled Agent the signed plugin releases assigned to its node: what
  `GET /api/v3/agent/plugin-releases/{plugin_id}/{version}/manifest` and
  `/artifact` serve to the node API key.
  - **Authentication.** A valid agent client certificate of a proxy node,
    enabled; no `x-api-key` is read. The node is the certificate's.
  - **Authorization**, as the HTTP download's: the node has an enabled
    assignment of `plugin_id` at `version`, the installation is enabled,
    and the release is a signed official AnixOps release still verifying
    against the trust root.
  - **Addresses.** The request names the content address the
    `agent.plugin.install` operation's configuration carries: its
    `manifest` or `artifact` `sha256` and `size`, with `plugin_id` and
    `version` (the HTTP URL's path). The configuration is unchanged: an
    Agent with `artifacts.v1` reads the same fields and calls the service
    instead of the URL. Another address is refused.
  - **Answers.** `GetPluginManifest` returns the canonical manifest bytes
    with `PluginRelease`, the release as the HTTP download's `X-AnixOps-*`
    headers describe it (artifact and manifest digests and sizes,
    `signature`, `signature_algorithm` `ed25519`, `publisher`, `key_id`,
    `plugin_api_version`). `DownloadPluginArtifact` streams the artifact
    (at most 64 MiB) in chunks of at most 1 MiB with their `offset`, the
    first carrying `PluginRelease`. The bytes are the HTTP download's, so
    the Agent verifies them unchanged: the sizes and SHA-256 of both
    documents against the configuration, the manifest's ed25519 signature
    against its trust root, and the artifact's digest in the manifest.
  - A node runs at most 2 downloads at once (`ResourceExhausted`,
    `plugin_release_download_busy`: retry later).
  - The HTTP download stays: `agent_control.mtls: required` does not
    refuse it (it is not a legacy Agent channel), so an Agent that has not
    enrolled yet, or a Control without `artifacts.v1`, still installs over
    it with the node API key. An enrolled Agent no longer holds the key and
    uses `AgentArtifacts`.
- **Release downloads** (`releases.v1`). `AgentArtifacts.DownloadRelease`
  moves the files of an `agent.upgrade` operation onto the session's mTLS
  connection, so a node never fetches its Agent or kernel over a separate
  https request to Control.
  - **Authentication.** A valid agent client certificate of a proxy or
    forward node, enabled, as `upgrade.v1` is offered.
  - **Request.** `kind` is `agent` (`version` the release tag, `asset` an
    `UpgradeArtifact.asset`) or `anx-node` (`version` the
    `UpgradeKernel.version`, `asset` its package) and the `offset` to start
    at. Control reads the file from `agent_install.artifact_dir` (the files
    the https URL serves) and refuses a missing one (`NotFound`,
    `release_not_found`) and a name that is no release file
    (`InvalidArgument`, `invalid_release_request`).
  - **Answer.** The file from `offset` in chunks of at most 1 MiB with their
    `offset`. An Agent whose stream breaks asks again from the next offset
    it has not received, so a link that cuts long HTTP/2 streams still
    completes the download.
  - **Verification** stays with the Agent: it checks the whole file's size,
    SHA-256 and release signature against the operation, as for the https
    download.
  - A node runs at most 2 downloads at once, plugin and release downloads
    together (`ResourceExhausted`, `plugin_release_download_busy`).
  - The operation still carries its https `url`; an Agent without
    `releases.v1`, or whose gRPC download fails, uses it.

## Diagnostic operation

`agent.diagnostic` is a desired operation an Agent runs when it lists the
capability of the same name. It replaces the WebSocket's `task.assign`.

**Payload.** `payload_json` is `{"task": task}`, the WebSocket's
`task.assign` payload:

```json
{"task": {"id": "fwdiag-4f1c...", "type": "diagnostic", "action": "forward.connect",
          "params": {"route_id": "01J...", "hop_index": 1, "generation": 7, "timeout_ms": 2000,
                     "target_policy": "public_only"},
          "timeout": 2}}
```

- `timeout` is in seconds.
- `deadline_unix_ms` is set. Past it, the Agent answers
  `operation deadline exceeded`, as for every operation.
- The Agent refuses an action it does not know: `FAILED`, with a message
  naming it.

**Answer.** The terminal state is `SUCCEEDED` with `state_json`:

```json
{"success": true, "output": "1 of 1 upstreams reachable", "error": "", "duration_ms": 14, "result": {...}}
```

- Control records `success`, `output`, `error` and `duration_ms` for the
  generic actions.
- A forward check also carries `result` (below).
- A check that ran is `SUCCEEDED` whatever it found. `FAILED` means the
  check could not run at all: an unknown action, or malformed parameters.

### Generic actions

The generic actions are those of the administrator routes
(`internal/service/agent_diagnostic_actions.go`). `service` is `gost`, and
nothing else.

| Action | Params | Does |
|---|---|---|
| `service_status` | `service` | the unit's status |
| `service_restart` | `service` | restarts the unit |
| `log_tail` | `service`, `lines` (1 to 1000, default 100) | the unit's last lines |

On a forward node, gost belongs to the forward component (its own unit and
hot updates). An Agent may refuse `service_restart` there as `FAILED`:
`managed by the forward component`.

### Forward diagnostic checks

Since F3c, Control's route diagnosis (`ForwardControl.DiagnoseRoute`,
`docs/architecture/forward-sdk.md` section 7.6) sends four more actions,
one hop of one route each. Only the kernel sends them: the administrator
routes and the KernelNodeOps `agent.diagnostic` kind refuse them
(`service.ForwardDiagnosticChecks`, `ValidateForwardDiagnosticCheck`).
Control sends them only to a session that lists `agent.diagnostic` and
`diag.v1`, and one at a time per node. An Agent lists `diag.v1` only when
it implements all four.

**Parameters**, normalized by Control:

| Param | Meaning |
|---|---|
| `route_id` | the route (1 to 64 printable characters) |
| `hop_index` | the hop, 0 to 7 |
| `generation` | optional: the generation Control wants the node to run |
| `timeout_ms` | each dial or wait, 100 to 10000 (default 3000) |
| `upstream` | `forward.connect` and `forward.udp_probe` only, optional: `host:port` of one upstream of the hop; probe only that one |
| `target_policy` | `forward.connect` and `forward.udp_probe` only: `public_only` (default) or `allow_private`, the most the check may dial among targets |

**The safety rule, mandatory.** The Agent resolves the hop from the
`NodeForwardState` it has applied, the `NodeHop` with that `route_id` and
`hop_index`, and probes only what that hop holds: its listener, and its
upstreams. A check names a hop, never an address to dial.

- When the hop is not in the applied state, the result is `failed` with
  code `hop_not_applied`.
- An `upstream` that is not one of the hop's upstreams (`address:port` as
  rendered) is `failed` with `unknown_upstream`, and nothing is dialled.
- For a target (an upstream without `node_ref`), every address its host
  resolves to passes `validate.CheckTargetAddress` under the stricter of
  the hop's `target_policy` and the `target_policy` parameter, the check
  the forwarding path already makes. A refused address is an item
  `skipped` with `target_not_allowed`, and is not dialled.
- A check never changes the node.

**`result`:**

```json
{"check": "forward.connect", "route_id": "01J...", "hop_index": 1, "generation": 7,
 "status": "failed", "code": "", "message": "1 of 2 upstreams unreachable",
 "items": [
   {"target": "198.51.100.10:443", "protocol": "tcp", "status": "ok", "rtt_us": 912},
   {"target": "198.51.100.11:443", "protocol": "tcp", "status": "failed", "code": "unreachable", "message": "connect: connection refused"}
 ]}
```

- `generation` is the generation the node runs.
- `status` and each item's `status` are `ok`, `failed`, `inconclusive` or
  `skipped`. The result is `failed` when an item failed, else
  `inconclusive` when one is, else `ok` (`skipped` when every item was).
- `code` is a stable reason. Control shows each item as one step;
  without items, the result itself.
- At most 64 items. `state_json` stays under 64 KiB.

| Action | Checks | Items and codes |
|---|---|---|
| `forward.listen` | The hop's own listener holds its port. On `ENGINE_NFTABLES`: the hop's rules are in the driver's table (`inet anixops_fwd`) and Observe reports no error for the hop. On `ENGINE_GOST`: a socket of the managed gost process is bound to the port (TCP listening, UDP bound), per protocol of `listen.protocol`. | one per protocol, target `address:port` (`*` for every address): `ok` `listening`; `failed` `not_listening` or `hop_error` |
| `forward.port_conflict` | No foreign object claims the port: a socket of another process bound to it, and a rule of another nftables table (any family, iptables-nft included, nat table included) that rewrites destinations (`dnat`, `redirect`, `tproxy`, or the `DNAT`, `REDIRECT` and `TPROXY` targets) and matches the port, as the nftables driver's conflict detection (`sdk/forward/driver/nftables`) reads the ruleset. Read only. | one per conflict: `failed` `foreign_listener` (message names the process) or `foreign_nat_rule` (message names the table and chain); none: result `ok`; `nft` missing: item `inconclusive` `nft_unavailable` |
| `forward.connect` | A TCP connect to each upstream within `timeout_ms`, all at once. For an encrypted link the carrier's TCP connect is enough; no handshake is needed. | one per upstream: `ok` `reachable` with `rtt_us`; `failed` `unreachable` or `timeout`; `skipped` `target_not_allowed` |
| `forward.udp_probe` | For each upstream, one datagram of at most 64 bytes (`anixops-diag <task id>`), from a connected UDP socket, and a wait of `timeout_ms` for any datagram back. | `ok` `reply` with `rtt_us`; `failed` `port_unreachable` (ICMP port unreachable); `inconclusive` `no_reply`, never `failed`: a UDP service need not answer; `skipped` `target_not_allowed` |

A next hop (an upstream with `node_ref`) is probed on its link's carrier
only: `forward.connect` skips a QUIC link (`skipped`, `link_not_tcp`), and
`forward.udp_probe` skips a TLS, WSS or gRPC link (`skipped`,
`link_not_udp`).

An Agent without these checks keeps working. Control marks its node steps
`SKIPPED` (`node_vantage_unavailable`) and dials what it can from its own
vantage.

### Reality target probe

A proxy node's Agent that lists the capability `reality.probe` (v1) also
runs the action `reality.probe`: from the node's own network it tells
whether a site can serve as a REALITY target (dest and SNI). Control sends
it for Reality target probing (`internal/realitytarget`,
`/api/v4/kernel/nodes/{id}/reality-targets/probe`), only to a session that
lists `agent.diagnostic` and `reality.probe`. The probe is the Agent's own
code, not a call into a proxy core, so it does not depend on the core.

| Param | Meaning |
|---|---|
| `server_name` | a host name, never an address; the Agent resolves it with the node's resolver |
| `port` | 1 to 65535, default 443 |
| `timeout_ms` | the TLS checks, 100 to 10000 (default 5000); the REALITY handshake adds up to 12 s |

**The safety rule, mandatory.** The Agent dials only a public address the
name resolves to (IPv4 first): private, loopback, link-local, shared
(100.64.0.0/10) and reserved answers are refused as `private_address` and
nothing is dialled. One dial, one TLS handshake, one `GET /`, then, when
those pass, one REALITY handshake through the target: a throwaway REALITY
server on 127.0.0.1 (fresh key pair, the address already dialled as dest)
and a REALITY client (uTLS fingerprint `chrome`) through it, with the
REALITY library linked into the Agent. A site can pass every TLS check and
still break REALITY (www.microsoft.com from a Germany node did), so only
this tells. A probe never changes the node.

**`result`:**

```json
{"server_name": "www.example.com", "port": 443, "address": "93.184.215.14:443",
 "verdict": "ok", "connect_ms": 3, "handshake_ms": 9, "tls_version": "TLS 1.3",
 "alpn": "h2", "curve": "X25519MLKEM768", "cert_names": ["www.example.com"],
 "cert_issuer": "DigiCert Inc", "cert_not_after": "2027-01-15T23:59:59Z",
 "cert_chain_bytes": 3810, "ocsp_stapled": true, "http_status": 200,
 "server_header": "ECAcc", "cdn": "", "reality_ms": 5012}
```

- `verdict` is `ok` when the target passes every hard requirement, else
  `failed` with `failures`, the codes of the requirements it missed, and
  `error`, the first one's reason: `resolve`, `private_address`, `connect`,
  `tls_handshake`, `tls13` (not TLS 1.3), `h2` (ALPN not h2), `x25519` (key
  exchange neither X25519 nor X25519MLKEM768), `certificate` (the chain does
  not verify for the name), `http` (`GET /` failed), `redirect` (`GET /`
  redirects to another host; adding or removing `www.` is the same host)
  and `reality` (the REALITY client did not authenticate through the
  target, or its data did not arrive).
- `reality_ms` is the REALITY handshake's time; most of it is the server
  learning the target's post-handshake records (up to 5 s), so it does not
  rank targets.
- `cdn` names the CDN the response headers show (`cloudflare`,
  `cloudfront`, `fastly`, `akamai`), for Control's ranking.
- The diagnostic answer's `success` is `verdict == "ok"`.

### Reachability probe

A proxy node's Agent that lists the capability `reach.probe` (v1) also runs
the action `reach.probe`: from the node's own network it tells whether other
nodes' public addresses answer. Control sends it every 10 minutes to the
vantages the administrator marked (`internal/reachprobe`,
`/api/v4/kernel/reach`), only to a session that lists `agent.diagnostic` and
`reach.probe`, and compares the answers of the domestic and overseas
vantages.

| Param | Meaning |
|---|---|
| `targets` | 1 to 64 `{"host", "ports"}`: an address or a host name, and 1 to 4 ports |
| `timeout_ms` | each connection, 100 to 10000 (default 3000) |

**The safety rule, mandatory.** A host name resolves with the node's
resolver; only a public address (IPv4 first) is dialled, as for
`reality.probe`. A target without one answers `error` and nothing is
dialled. Each port gets one TCP connection, closed as soon as it is set up:
no data is sent and no user traffic is involved. At most 16 connections run
at a time.

**`result`:**

```json
{"targets": [{"host": "203.0.113.7", "address": "203.0.113.7", "reachable": true,
  "ports": [{"port": 443, "state": "open", "ms": 41}, {"port": 22, "state": "timeout"}]}]}
```

- `targets` answers in the order asked. A port's `state` is `open`,
  `refused` (the host answered with a reset), `timeout`, `reset`,
  `unreachable` (no route) or `error`.
- `reachable` is true when any port is `open` or `refused`.
- The diagnostic answer's `success` is true when every target is reachable.

## Agent upgrades

`upgrade.v1` lets Control upgrade the Agent (owner decision H19,
`docs/architecture/forward-sdk.md` section 9, O4). Control pushes; an Agent
never upgrades on its own, and an Agent version is a Control version (H25).
Control runs a campaign: the nodes, ordered by the SHA-256 of their name
(the same canaries every time), are split into batches of 5%, 25% and 100%
(cumulative), each lasting at least 30 minutes; a batch rolls back when
more than 5% of its offered nodes fail. The capability adds no message:
it uses `DesiredOperation`, `OperationAck`, `ObservedState` and the next
`Hello`.

- **Negotiation.** An Agent lists `upgrade.v1` only when it can apply an
  upgrade: the privileged updater is installed (`systemctl is-active
  anixops-agent-updater.path`) and it embeds the official release key.
  Control offers it to proxy and forward nodes whose `Hello` lists it, and
  sends `agent.upgrade` only on a session that negotiated it (a capability
  named `agent.upgrade` in the `Hello` is not enough). A node whose Agent
  does not negotiate it is skipped by the campaign (`upgrade_unsupported`;
  re-run the installer to upgrade it) and does not count as a failure.
- **The operation.** `DesiredOperation.kind` is `agent.upgrade`;
  `payload_json` is `agentcontrol.UpgradeRequest` (schema
  `anixops.agent-upgrade/v1`, at most 16 KiB; fields may be added and an
  Agent ignores the ones it does not know; `agentcontrol.ParseUpgradeRequest`
  checks it):

  | Field | Meaning |
  |---|---|
  | `schema` | `anixops.agent-upgrade/v1` |
  | `campaign_id` | the campaign, 1 to 64 bytes |
  | `action` | `upgrade` or `rollback` |
  | `target_version` | the release to run afterwards (`v4.2.0`) |
  | `previous_version` | for an upgrade, the release the Agent ran when offered; for a rollback, the release being left |
  | `artifacts` | for an upgrade, one per architecture (`amd64`, `arm64`): `arch`, `asset` (the release zip's name), `url` (https, Control's control mirror `/install/agent/<tag>/<asset>`), `sha256` (lowercase hex), `size` (bytes, at most 256 MiB), `signature` (base64 Ed25519 over the zip's exact bytes: the release's `.sig`). A rollback carries none. |
  | `kernels` | optional, at most one per architecture: the kernel the Agent runs as its anixcore core, installed with the upgrade. `name` (`anx-node`), `version` (without `v`, `0.1.0-alpha.2`), `arch`, `asset` (`anx-node-<version>-<target>-linux-musl.tar.gz`), `url` (https, Control's `/install/kernel/anx-node/<version>/<asset>`), `sha256`, `size` (at most 64 MiB), `sums` (the release's `SHA256SUMS`, which lists `asset` with `sha256`) and `sums_signature` (its `SHA256SUMS.sig`: `ssh-keygen -Y sign`, namespace `anx-release`). The Agent verifies the signature with the kernel release key it embeds, never a key Control sends. Control offers the newest release in `<artifact_dir>/anx-node/`; with kernels it also offers the upgrade to nodes that already run `target_version`, whose Agent installs a kernel it does not have yet (else answers `current`). An Agent that predates the field ignores it. A rollback carries none. |

  An Agent names the kernel it has installed in its `Hello`: the label
  `kernel.anx-node` is the installed release's version (without `v`,
  `agentcontrol.LabelKernelVersion`), left out when no kernel is installed.
  Control shows it and does not require it; an older Agent sends no such
  label. A kernel-only upgrade is an `upgrade` whose `target_version` is the
  release the node already runs, with `kernels`: the Agent installs the
  kernel and keeps its binary, and Control does not roll such a node back.

  `deadline_unix_ms` is the offer plus 9 minutes: past it the Agent reports
  `operation deadline exceeded` and does not start.
- **What the Agent does for `upgrade`**, in order:
  1. Acknowledge (`OperationAck`), or refuse it with an error when another
     upgrade is in progress (`upgrade_in_progress`) or the request does not
     parse (`upgrade_invalid_request`).
  2. If it already runs `target_version`, report `SUCCEEDED` with
     `state_json` `{"phase":"current"}` and stop. This is also the answer
     to a replay: Control replays an operation without a terminal state
     after a reconnect, so the new Agent receives the upgrade it was
     restarted by.
  3. Pick the artifact of its `GOARCH` (else `FAILED`,
     `upgrade_no_artifact`) and report `APPLYING` `{"phase":"downloading"}`.
     Download `url` into the staging directory
     `/var/lib/anixops-agent/upgrade/` (at most `size` bytes).
  4. Report `APPLYING` `{"phase":"verifying"}`. Check the size, the SHA-256
     and the Ed25519 signature with the official release key compiled into
     the Agent (`plugins.official_public_key`, the key `install.sh`
     embeds), never a key from Control or the mirror. Any mismatch:
     `FAILED` with `upgrade_digest_mismatch` or `upgrade_signature_invalid`,
     and the staged file is removed.
  5. Hand off to the privileged updater: write the request
     (`/var/lib/anixops-agent/upgrade/request.json`: the operation id, the
     action, the target and previous versions, the staged file, its size,
     SHA-256 and signature) to a temporary file, report `SUCCEEDED` with
     `{"phase":"handed_off"}`, then rename the request into place. The
     observed state goes first because the updater restarts the Agent.
     No updater (`anixops-agent-updater.path` not active):
     `FAILED`, `upgrade_updater_unavailable`.
- **What the updater does** (`anixops-agent-updater.service`, a root
  oneshot that the path unit starts when the request appears; it runs the
  installed, root-owned `/usr/lib/anixops-agent/anix-agent upgrade apply`):
  consume the request (rename it, so the path unit does not fire again);
  verify the staged release again (size, SHA-256, signature with the key
  compiled into the installed binary); refuse a `target_version` older than
  the running one unless the action is a rollback to the kept release
  (`upgrade_downgrade_refused`); unpack `anix-agent` and check that its
  `version` prints `target_version`; copy the running binary to
  `/usr/lib/anixops-agent/anix-agent.prev` with its version and SHA-256
  next to it (`anix-agent.prev.json`); install the new binary by an atomic
  rename; restart `anix-agent.service`. If the new Agent does not stay
  active for 30 seconds, reinstate `anix-agent.prev` and restart again. It
  writes the outcome to `/var/lib/anixops-agent/upgrade/result.json`, which
  the next Agent logs. gost (`anixops-gost.service`) keeps running: the
  updater never restarts it, so forwarding continues; a gost binary in the
  release is installed as the next one gost starts with, and only when its
  SHA-256 is the pinned one.
- **What the Agent does for `rollback`**: acknowledge; if it already runs
  `target_version`, `SUCCEEDED` `{"phase":"current"}`; else check that
  `anix-agent.prev.json` names `target_version` (else `FAILED`,
  `upgrade_no_previous_release`) and hand off the same way. The updater
  swaps `anix-agent.prev` back after checking its recorded SHA-256.
- **Closing the loop.** Control counts a node upgraded when a session that
  connected after the offer reports `target_version` in
  `Hello.agent_version` (with or without the leading `v`) and, when the
  session negotiated `config.v1`, no `ConfigStatus` reported after the
  reconnect is `failed` (Control waits a minute for one). A node fails when
  it refuses the operation, reports `FAILED`, reconnects with another
  version after `handed_off` (the updater kept or reinstated the old one),
  or has not reconnected with `target_version` 10 minutes after the offer;
  an upgraded node that later reports another version or a failed
  configuration during its batch fails too. A node offline for its whole
  batch is skipped (`node_offline`), and so is a connected one that never
  acknowledged the operation during its batch (`offer_failed`): neither
  counts towards the 5%.
- **Rollback of a batch.** When more than 5% of a batch's offered nodes
  fail, Control stops the campaign and sends `agent.upgrade` with action
  `rollback` and `target_version` the node's previous release to every node
  of that batch that runs the target version; a node that reconnects with
  another version is rolled back. Earlier batches keep the new release;
  later batches are never offered it.
- A host that runs one Agent for two node identities (`proxy-<id>` and
  `forward-<id>`) is upgraded through whichever is offered first; the other
  answers `current`, or already reports the target when its turn comes.
- The `ObservedState.state_json` of an `agent.upgrade` is
  `agentcontrol.UpgradeState`: `phase`, `version`, and `error_code` with
  one of the `upgrade_*` codes above when it fails.
- Packages cannot send `agent.upgrade`: it is not one of the Agent Control
  operations `agent.operation` (KernelNodeOps) or
  `POST /admin/nodes/:id/agent-control/operations` accept. Only the kernel's
  campaign worker sends it.

## Joining a node group

`AgentEnrollment.Join` is the bootstrap of a machine that is not a node
yet (5.0 node onboarding, `docs/design/node-onboarding`, "Join Protocol").
Its credential is a node group's join token: `anixjoin_` and the base64url
encoding of 32 random bytes (`agentcontrol.JoinTokenPrefix`). The token
stands for the group, not for a node, so one install command joins any
number of machines and each becomes a node of the group. The installer
tells it from an `anixagt_` enrollment credential, which enrolls an
existing node, by its prefix. The call needs no client certificate.

`JoinRequest`:

| Field | Meaning |
|---|---|
| `csr_der` | PKCS#10 request in DER; only its public key is used, Control ignores its subject and SANs |
| `join_token` | the group's `anixjoin_...` token |
| `machine_fingerprint` | lowercase hex SHA-256 of `"anixops-join-v1\n"` followed by the machine ID from `/etc/machine-id`; it selects the node a machine may rejoin and is never authentication |
| `hostname` | the machine's host name; a new node's name when `requested_name` is empty |
| `requested_name` | `install.sh --name`; made unique within the group with a `-2`, `-3` suffix |
| `connect_host` | `install.sh --host`, the address clients connect to; when empty, the first `public_addresses` entry |
| `public_addresses` | the machine's addresses as Control sees them, from `GET /install/ip` over IPv4 and IPv6, IPv4 first (behind a proxy the gRPC peer address is the proxy's) |
| `arch`, `os` | the Agent's `GOARCH` and `GOOS` |
| `agent_version`, `instance_id` | recorded with the enrollment, as for `Enroll` |
| `reset` | `install.sh --reset`: never rejoin, always create a node |

`JoinResponse` carries the node's `certificate` (an `AgentCertificate`,
issued as `Enroll` issues it), `node` (`proxy-<id>` or `forward-<id>` by
the group's kind: the node the Agent runs as), `node_name`, `group`,
`created` (false when the machine rejoined its earlier node) and `approval`:
`approved`, or `pending` when the group requires approval and an
administrator has not approved the node yet. A pending node connects with
its certificate, but Control withholds its `config.v1` and `users.v1`
snapshots until it is approved: no `ConfigSnapshot` and no `UserDelta`
reach the session, and a `node.sync` of the node fails as offline. Once an
administrator approves it, Control pushes the configuration on the open
session and starts its users within a second. A rejected node is disabled
and its certificates are revoked (`agent_cert_revoked` at the next
heartbeat).

**Rejoining.** A machine that lost its local state (a reinstalled Agent,
`uninstall --purge`) presents the same fingerprint again. Cloned images
often share `/etc/machine-id`, so Control rejoins the earlier node only when
all of these hold: a live node of the same group has the same fingerprint,
its last known public address is one of `public_addresses`, it has not been
seen on the Agent Control stream for 5 minutes, and `reset` is false. It
then revokes that node's certificates and issues a new one
(`created: false`). In every other case it creates a new node. A machine
that still holds a valid identity does not call `Join`.

**Refusals.** Every unusable token (malformed or unknown, of a deleted
group, expired, or of a group at its node cap) gets one answer without
detail: `PermissionDenied` with `join_rejected` ("Error codes" below).
Control audits each refusal with the reason and the peer's address
(`agent_join_rejected`). A rejoin is not counted against the node cap. Join
is rate limited per peer address (`ResourceExhausted`, no code: retry
later). A malformed field (a fingerprint that is not hex SHA-256, an
address that is not an IP address) is `InvalidArgument`.

**What a join creates.** A new node gets the group's defaults (rate, tags,
monthly traffic limit and reset day, sort) and, in a proxy group, the
protocols of the group's template, each with its own secrets (a Reality key
pair and short ID, a Shadowsocks 2022 server key, a WireGuard server key
pair) and port (fixed, or random in a range and distinct from the node's
other protocols), in the group's subscription groups. A forward group's
node is a forward node, created as the forward inventory creates one. The
enrollment is recorded with method `join_token`, the certificate is issued
as `Enroll` issues it, and the join is audited as `agent_join`; the
administrators are notified after the commit.

**Status.** Control serves `Join` (5.0 node groups, Control's
`internal/nodegroup`); an administrator manages groups and their tokens
under `/api/v4/kernel/node-groups`.

## Forward link certificates

Encrypted links between forward nodes (gost's TLS, WSS, QUIC and gRPC
links) are mutual TLS with each node's link certificate (owner decision H28,
`docs/architecture/forward-sdk.md` sections 6.2 and 14). gost verifies a
certificate chain and the dialled server name, not SPIFFE URIs, and must
never hold the Agent's Control key, so Control runs a dedicated forward link
CA: a self-signed root, separate from the CA of agent, module and kernel
certificates, that signs nothing but link certificates.

**Profile.** A link certificate names exactly one node:

| Field | Value |
|---|---|
| Subject CN and the only DNS SAN | the node's identity name, `proxy-<id>` or `forward-<id>`: the `server_name` the planner gives an encrypted link by default |
| The only URI SAN | the node's SPIFFE ID, `spiffe://anixops/<cluster>/agent/forward-<id>`: the `peer_identity` and `ingress_peers` of the state |
| Extended key usage | `serverAuth` and `clientAuth` |
| Key usage | digital signature (and key encipherment for RSA) |
| Lifetime | 7 days, like the agent certificate; renew after `renew_after_unix`, two thirds of it |
| Issuer | the current forward link CA (ECDSA P-256, name-constrained to `spiffe://anixops` URIs) |

**Authorization.** Both RPCs need a valid agent client certificate: a call
without one, or with only the node API key or forward token, answers
`agent_cert_invalid`; a revoked, expired or foreign certificate answers its
`agent_cert_*` code. `IssueLinkCertificate` also needs the node enabled and
its Agent's last `Hello` to have negotiated `forward.v1` (proxy and forward
nodes alike): otherwise `link_cert_not_negotiated`. The CSR may name only the
node's DNS name and SPIFFE ID (both may be left out; Control assigns both),
no IP address or e-mail name, and its key must not be the agent
certificate's key: otherwise `link_cert_request_invalid`. Control copies
nothing from the CSR but its public key.

**Trust bundle.** `LinkCertificate.trust_bundle_der` and
`GetLinkTrustBundle` answer every link CA a peer may present a certificate
from: the current CA, a next CA (trusted at once, signing only one link
certificate lifetime after the rotation) and a retired CA until the last
link certificate it signed has expired. A node that refreshes the bundle at
least at every renewal therefore trusts a new CA before any peer presents a
certificate it signed.

**Revocation.** Revoking, replacing or disabling a node's credentials,
deleting the node or `RetireNode` revokes its link certificates with its
agent certificates (`v4_kernel_forward_link_certificate.revoked_at`), and
the node gets no new one. Peers do not check revocation (gost has no CRL or
OCSP check): a revoked link certificate verifies until its `not_after`, at
most 7 days later. Until then what keeps a removed node out is its peers'
state: their listeners admit only the `ingress_sources` addresses of the
routes' previous hops. A disabled or deleted node leaves Control's
forwarding inventory, and a plan that still names it is refused, so the
administrator removes it from its routes, whose next plan drops its
addresses from its peers' `ingress_sources` and upstreams.

**What the Agent does (F3b).**

1. **A key of its own.** Generate a separate key pair for the link
   certificate (ECDSA P-256 recommended; P-384, Ed25519 and RSA of at least
   2048 bits are accepted). Never reuse the agent identity key, and never
   give gost the agent key or certificate.
2. **When to ask.** After the agent certificate is enrolled or renewed and
   a `HelloAck` lists `forward.v1`, call `IssueLinkCertificate` over the
   mTLS connection with a CSR for the link key (its SANs, if any, the node's
   DNS name and SPIFFE ID). Control records the `Hello`'s `forward.v1`
   before it sends the `HelloAck`, so the call may follow the `HelloAck`
   at once. Renew at `renew_after_unix` with a new key, and whenever the
   node has no valid link certificate. A node whose `forward.v1` is not
   negotiated has no link certificate to ask for: on
   `link_cert_not_negotiated` (the last `Hello` did not negotiate it, or
   Control could not record it, which it logs) ask again after the next
   `HelloAck` that lists it, reconnecting with backoff if needed; on
   `link_cert_unavailable` keep what it has and retry with backoff; on
   `link_cert_request_invalid` fix the request (an Agent bug); on an
   `agent_cert_*` code handle the agent certificate first.
3. **Where to store it.** Not in the Agent's PKI directory: in gost's
   directory, `/var/lib/anixops-gost/tls` (the gost driver's
   `DefaultLinkCert`, `DefaultLinkKey` and `DefaultLinkCA`):
   `link.crt` (the certificate, PEM), `link.key` (the link key, PKCS#8
   PEM) and `link-ca.crt` (the whole link trust bundle, PEM). The directory
   is owned by the Agent's user with group `anixops-gost`, mode 0750; the
   files are owned by the Agent's user, group `anixops-gost`, mode 0640, so
   only the Agent writes them and only gost reads them. Write each file to
   a temporary file in the same directory and rename it; write the key and
   the certificate before the bundle that must verify the peers.
4. **Keep the bundle current.** Rewrite `link-ca.crt` from every
   `IssueLinkCertificate` answer, and call `GetLinkTrustBundle` at least
   hourly and at start-up; rewrite it whenever the set of CAs changes, not
   only at renewal.
5. **Reload gost.** gost reads the files when it creates its services and
   hops. After any of the three files changed, call the gost driver's
   `ReloadCredentials` (`(*gost.Driver).ReloadCredentials(ctx)`), not the
   supervisor's reload: it checks that the files load, re-creates through
   gost's web API the services with encrypted listeners and replaces the
   hops with encrypted dialers, and records the hops whose services it
   re-created as starting a new `counter_epoch`, handing their last
   counters to the `WithRetiredCounters` hook (report them as for any
   ended epoch). Other hops keep their epochs; established connections run
   on with the old certificate. A node with a mux or QUIC listener
   restarts gost instead: every connection ends and every hop starts a new
   epoch. It does nothing while gost is stopped (a start reads the files)
   and is serialised with `Apply`. A supervisor reload outside the driver
   would leave the epoch unmoved, so Control would see the counters fall
   and count nothing for that interval. Without the three files the gost
   driver carries RAW links only.
6. **On revocation.** When the agent certificate is revoked
   (`agent_cert_revoked`), delete the link key and certificate along with
   it and reload gost; ask again after enrolling anew.

## Agent health metrics

`Heartbeat.metrics` carries plugin telemetry (`plugin.*`, persisted per
assigned plugin) and the Agent's own health: names `agent_control_*`,
`agent_identity_*` and `agent_dataplane_*` (lowercase letters, digits and
`_`, at most 108 bytes), finite values, at most 64. Control keeps the latest
heartbeat's set of these with the live session and shows it in the session
views (the node's agent-control status, the transport inventory); a
heartbeat without any keeps the last set. Other names are dropped.

## Error codes

A refused call names its reason in the `x-anix-error-code` trailer
(`agentcontrol.MetadataErrorCode`), and its status message starts with the
same code. HTTP answers of the legacy agent paths carry it as the `code` of
their JSON body.

| Code | Status | Where | Meaning, and what the Agent does |
|---|---|---|---|
| `agent_mtls_required` | `Unauthenticated` | `ControlStream`, `Enroll`, the legacy HTTP and WebSocket agent paths (HTTP 403) | `agent_control.mtls: required` refuses the node API key (and its `Enroll` bootstrap): enroll with a one-time credential and present the certificate |
| `agent_cert_revoked` | `Unauthenticated` (`PermissionDenied` when the node was found disabled or deleted after the certificate check) | `ControlStream` (at connection, and on an open stream at the next `Heartbeat`), `Renew`, `GetTrustBundle`, `IssueLinkCertificate`, `GetLinkTrustBundle` | the certificate, its enrollment or its node's credentials were revoked, or the node was disabled or deleted, which revokes them: discard it and enroll again |
| `agent_cert_expired` | `Unauthenticated` | the same | the certificate's `not_after` has passed: discard it and enroll again |
| `agent_cert_invalid` | `Unauthenticated` | the same; `Renew`, `GetTrustBundle`, `IssueLinkCertificate` and `GetLinkTrustBundle` without a certificate | not an agent certificate of this Control: unparsable, not chaining to the agent trust bundle, not yet valid, without client-auth usage or exactly one agent SPIFFE ID, or presented to a Control without the agent PKI: enroll again |
| `agent_cert_wrong_cluster` | `Unauthenticated` | the same | an agent certificate of another cluster: enroll with this Control |
| `agent_cert_wrong_node` | `Unauthenticated`, or `PermissionDenied` for an envelope | `ControlStream` | the certificate names another node than `x-node-id` or `x-node-kind`, or an envelope's `node_id`: a configuration error of the Agent; keep the certificate |
| `agent_enrollment_rejected` | `Unauthenticated` | `Enroll` | the bootstrap is unusable (unknown, used, expired or revoked enrollment credential, wrong node key or token, malformed `x-node-id` or `x-node-kind`, none given); one answer for all, so credentials cannot be probed |
| `join_rejected` | `PermissionDenied` | `Join` | the join token is unusable: malformed or unknown, its group deleted, expired, or at its node cap; one answer for all, so tokens cannot be probed. Ask the administrator for the current command (the token may have been reset) |
| `link_cert_not_negotiated` | `FailedPrecondition` | `IssueLinkCertificate` | the node's Agent did not negotiate `forward.v1` in its last `Hello`: ask again after a `HelloAck` that lists it |
| `link_cert_request_invalid` | `InvalidArgument` | `IssueLinkCertificate` | the CSR is malformed, uses an unsupported key or the agent certificate's key, or names anything but the node's DNS name and SPIFFE ID: an Agent bug; fix the request, with a fresh key |
| `link_cert_unavailable` | `FailedPrecondition` | `IssueLinkCertificate`, `GetLinkTrustBundle` | this Control issues no link certificates (no built-in CA, an external PKI, `agent_control.mtls: off`) or has no link CA yet: keep the current link certificate and retry later |

| `agent_capability_not_negotiated` | `InvalidArgument` | `ControlStream` | a data-plane payload whose capability the session did not negotiate; the stream ends: an Agent bug |
| `invalid_plugin_release_address` | `InvalidArgument` | `AgentArtifacts` | the address lacks `plugin_id`, `version`, a 64-hex `sha256` or a positive `size` |
| `plugin_release_address_mismatch` | `InvalidArgument` | `AgentArtifacts` | the address is not the release's verified content: reconcile the operation again |
| `plugin_release_not_assigned` | `PermissionDenied` | `AgentArtifacts` | the certificate's node has no enabled assignment of the release (another node's release, a forward node, a disabled installation or an unofficial release) |
| `plugin_release_not_found` | `NotFound` | `AgentArtifacts` | the assigned release or its artifact is gone |
| `plugin_release_integrity_failed` | `FailedPrecondition` | `AgentArtifacts` | the stored release no longer verifies; an operator must republish it |
| `plugin_release_download_busy` | `ResourceExhausted` | `AgentArtifacts.DownloadPluginArtifact` | the node runs as many downloads as allowed: retry later |

On `AgentArtifacts` the certificate codes above apply too (`agent_cert_*`,
and `agent_cert_revoked` with `PermissionDenied` for a disabled or deleted
node), and `agent_cert_invalid` answers a call without a certificate.

A transient failure (`Unavailable`: the certificate check or the release
could not be read from the database) carries no code: retry.
`sdk/agentcontrol` names the codes (`ErrorCode*`).

### Codes in acknowledgements

The data plane's answers carry a machine-readable `error_code` next to
their text `error`, which stays for people. A code is lowercase words joined
by `_`, at most 64 bytes; a later Control may add codes, and an Agent treats
an unknown refusal code as it treated a non-empty `error` before codes
existed. `sdk/agentcontrol` names them (`ReportErrorCode*`,
`MaintenanceErrorCode*`, `ConfigErrorCode*`).

| Code | In | Meaning, and what the Agent does |
|---|---|---|
| `report_batch_id_invalid` | `ReportAck` | no `batch_id`, or one over 128 bytes: refused for good, drop the batch |
| `report_invalid` | `ReportAck` | a malformed entry (a `user_id` of 0, `fields_json` that is not JSON): drop |
| `report_counter_overflow` | `ReportAck` | bytes beyond the 64-bit counter range: drop |
| `report_node_gone` | `ReportAck` | the node no longer exists: drop |
| `report_unavailable` | `ReportAck` (`applied` false, `error` empty, `retry_after_ms` set) | Control could not record the batch now: keep it, send it again not before `retry_after_ms` |
| `maintenance_schema_unsupported` | `MaintenanceEventResult` | the batch's `version` is not `anixops.maintenance/v1`: refused for good |
| `maintenance_batch_too_large` | `MaintenanceEventResult` | more than 50 events or 256 KiB in the batch: refused; send smaller batches |
| `maintenance_event_invalid` | `MaintenanceEventResult` | the event is not a valid `anixops.maintenance/v1` event: refused for good |
| `maintenance_event_wrong_node` | `MaintenanceEventResult` | the event's `node_id` is not the stream's node: refused for good |
| `maintenance_node_gone` | `MaintenanceEventResult` | the node no longer exists: refused for good |
| `maintenance_unavailable` | `MaintenanceEventResult` (`persisted` false, `error` empty, `retry_after_ms` set) | Control could not store the event now: keep it, send it again not before `retry_after_ms` |
| `config_format_unsupported` | `ConfigStatus` (set by the Agent) | the snapshot's `format` is unknown to the Agent |
| `config_hash_mismatch` | `ConfigStatus` (Agent) | `config_hash` is not the SHA-256 of `config_json` |
| `config_invalid` | `ConfigStatus` (Agent) | the document does not parse or fails the Agent's checks |
| `config_apply_failed` | `ConfigStatus` (Agent) | the Agent could not run the configuration |

- **Every refusal has a code.** A `ReportAck` with an `error` and a
  `MaintenanceEventResult` with an `error` always carry their code.
- **Transient answers.** A `MaintenanceEventResult` that is neither
  persisted nor refused carries `maintenance_unavailable` and
  `retry_after_ms` (30 s). Its `error` stays empty, so an Agent built
  before codes keeps the event, as before.
- **Transient report acknowledgements are negotiated.** Before codes,
  Control sent no `ReportAck` for a batch it could not record, because an
  Agent drops a batch on any `ReportAck`. Control keeps that silence for
  every Agent except one whose `Hello` lists `reports.v1` with the
  attribute `transient_ack: "v1"`
  (`agentcontrol.ReportsAttributeTransientAck`); Control echoes the
  attribute on its `reports.v1` (`agentcontrol.TransientReportAcks`) and
  then answers such a batch with `applied: false`, no `error`,
  `report_unavailable` and `retry_after_ms` (15 s). Such an Agent keeps a
  batch answered with `report_unavailable`.
- **Configuration.** Control sends nothing back for a `ConfigStatus`; the
  Agent sets `error_code` when `applied` is false. Control keeps it with
  the node's last status (`v4_kernel_node_config_status.reported_error_code`;
  a malformed code is not kept, unknown well-formed ones are) and a
  `node.sync` that fails on the status reports it at the start of its
  message (`config_apply_failed: <error>`).

The checked-in Go files are generated, not handwritten. From the repository
root, run:

```bash
bash sdk/api/agent/gen.sh
```

The script maps the virtual path `api/grpc/agent/v1` onto this directory so the
registered file name stays `api/grpc/agent/v1/agent.proto` (and
`agent_enrollment.proto`, `artifacts.proto` beside it).

Verified generator versions: `libprotoc 29.2`, `protoc-gen-go v1.36.11`, and
`protoc-gen-go-grpc 1.6.1`.

## Native mesh

A session whose Agent lists `mesh-native.v1`, while Control runs the
`mesh-native` feature, gets `mesh-native.v1` in
`HelloAck.server_capabilities` (proxy and forward nodes). Control then serves
`anix.agent.v1.AgentMeshNative` (`mesh_native.proto`) on the Agent Control
listener to the same client certificate. The node is the certificate's; a
request names only the `network_id` of the configuration section `native`.

| RPC | Answer |
| --- | --- |
| `GetEnrollmentParameters` | parameters of one request, nonce valid 10 minutes |
| `RequestCertificate` | takes the kernel's signed request (at most 317 bytes) |
| `GetCertificate` | the certificate to use, empty while there is none |
| `GetGraphHead` | 40 bytes: version (u64 LE) and manifest hash |
| `GetGraphManifest` | the signed manifest |
| `GetGraphPages` | one message per asked hash, at most 512 hashes |
| `WatchGraphHeads` | the head now and after each new version (the new-graph notice) |

Refusals carry their code in the `x-anix-error-code` trailer:
`invalid_request`, `not_found`, `nonce_invalid`, `generation_conflict`,
`key_conflict`, `member_suspended`, `mesh_native_disabling`, `rate_limited`,
`mesh_config_held`. A node that waits for approval, and a network that is not
one of the node's regions or is off, answer `not_found`.
