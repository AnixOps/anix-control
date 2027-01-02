// Package migrations prepares Control's database schema: an ordered list of
// numbered steps, applied once each and recorded with the program version
// (design: docs/design/single-binary/README.md section 3.3; operator and
// developer reference: docs/reference/database-migrations.md).
//
// # Steps
//
// A step is a pair of SQL files in sql/, NNNN_name.sqlite.sql and
// NNNN_name.postgres.sql (until PostgreSQL is removed, every step has both),
// numbered from 0001 without gaps, and optionally a Go function for the same
// number in goSteps that runs after the SQL in the same transaction, for data
// the statements cannot convert. A statement ends with a semicolon at the end
// of a line; lines starting with "--" are comments.
//
// 0001_baseline is the schema a fresh Control built before this package: the
// statements that start executed on an empty database, recorded once from the
// legacy oracle (legacy_oracle_test.go) and frozen. The kernel API views are
// not steps: packagestore.EnsureKernelAPIViews creates them at every start,
// because some exist only once the node secret split is finalized.
//
// # Running
//
// Migrate runs at every start (cmd/server bootstrapDatabase, inside the
// PostgreSQL bootstrap lock) and in the migrate command:
//
//   - In an empty database it creates v5_schema_migration and v5_control_meta
//     and applies every step.
//   - A database an earlier Control created (tables, no v5_schema_migration)
//     is adopted once: see adopt.go. The runner completes it to the baseline
//     additively, checks that every baseline table, column and index is
//     present, records 0001_baseline and applies the later steps.
//   - Otherwise it applies the steps the database has not recorded yet.
//
// Each step runs in one transaction (SQLite and PostgreSQL both run DDL in
// transactions), together with its v5_schema_migration row (version, name,
// checksum, applied_at, program_version) and the schema_version key of
// v5_control_meta. The run then records program_version.
//
// Migrate refuses to start, with a message that says what to do, when the
// database has a step this program does not know (a newer Control migrated
// it), when an applied step's name or checksum differs from this program's
// (a released migration was edited), when a step is missing below the
// newest applied one, or when min_program_version is newer than this
// program.
//
// # Adding a migration
//
//  1. Change the model (internal/model) as the code needs it.
//  2. Add sql/NNNN_name.sqlite.sql and sql/NNNN_name.postgres.sql with the
//     next number. Write the statements GORM would generate for the change
//     (the baseline shows the exact column and index syntax of each
//     dialect). Never edit a step that was merged: its checksum is in every
//     database that applied it.
//  3. If data must be converted, register a Go function for the number in
//     goSteps; it receives the step's transaction and the dialect. If code
//     older than this release would misread the converted data, set
//     minProgramVersions for the number to this release's version.
//  4. Run the tests. TestFreshSchemaEqualsTheLegacySchema compares the fresh
//     schema with the one the models build, and adopts a database at the
//     baseline; a migration that changes a model, creates a table or drops
//     one with its model records that in the legacy oracle, in
//     postBaselineIndexes, laterModels or retiredKernelModels (see
//     docs/reference/database-migrations.md, "Changing a model").
//     TestUpgradedSchemaEqualsFresh checks the upgrade from every earlier
//     step, and TestTemplateMigrationAppliesSQLAndGoInOneTransaction is the
//     template for a step's own test.
//
// # The steps
//
//   - 0001_baseline: the schema of release 4.2.1.
//   - 0002_server_log_buckets: hourly v2_server_log buckets.
//   - 0003_acme_cache: the panel certificate store (v5_acme_cache).
//   - 0004_drop_route_modes: drops the route-mode revisions and the shadow
//     mismatch samples, and removes the stored route modes from the Control
//     package configurations, audited (drop_route_modes.go).
//   - 0005_backups: the backup bundles (v5_backup).
//   - 0006_destination_stats: each user's traffic by destination
//     (v5_destination_stat).
//   - 0007_egress_routes: the domain egress routes between proxy nodes
//     (v5_egress_route).
//   - 0008_reality_target_probes: the latest probe of each candidate
//     REALITY target from each proxy node (v5_reality_target_probe).
//   - 0009_reality_target_auto: each proxy node's automatic REALITY target
//     selection (v5_reality_target_auto).
//   - 0010_node_entries: the addresses subscribers reach a proxy node at
//     beyond its host (v5_node_entry).
//   - 0011_subscription_group_protocols: each subscription group's order and
//     display names of its node protocols (v5_subscription_group_protocol).
//   - 0012_forward_route_subscriptions: the forward routes published in
//     subscriptions at their entry nodes (v5_forward_route_subscription).
//   - 0013_iwan_lines: the Panabit iWAN lines (v5_iwan_line) and the line of
//     an iWAN node entry (v5_node_entry.iwan_line_id).
//   - 0014_forward_latency: the forward routes' latency history
//     (v4_kernel_forward_latency).
//   - 0015_forward_dns_vantage: the vantage selectors of the entry HA DNS
//     bindings (v4_kernel_forward_dns_vantage).
//   - 0016_network_model: the device network model, its sealed ANX-Line
//     link keys and each device's plan generation and reported facts
//     (v4_kernel_network_model, v4_kernel_network_transport_key,
//     v4_kernel_network_device).
//   - 0017_node_groups_make_regular_nodes: every node group makes regular
//     nodes; former forward groups become proxy groups without a template.
//   - 0018_node_network: each device's own network settings, which the
//     network model's automatic components follow (v4_kernel_node_network).
//   - 0020_node_groups_without_templates: a node group no longer has a kind,
//     a protocol template or subscription groups; joining nodes stay clean.
//   - 0021_drop_load_balancer: the load balancer feature is removed; its
//     table v2_load_balancer is dropped.
//   - 0022_reverse_proxies: the panel HTTP(S) reverse proxies
//     (v5_reverse_proxy).
//   - 0023_node_uplinks: each device's uplinks and the uplink each next
//     device of its routes gets (v4_kernel_node_uplinks).
//   - 0024_traffic_categories: the administrator's traffic category rules
//     and the remote category lists (v5_traffic_category_rule,
//     v5_traffic_category_source).
//   - 0025_drop_registration_keys: node registration is removed; the
//     registration keys (v2_authorized_key, kapi_registration_key_v1) and
//     their moved credentials are dropped.
//   - 0026_drop_server_hysteria: Hysteria v1 is removed; the Xboard-era
//     v2_server_hysteria table a database imported from Xboard may hold is
//     dropped.
//   - 0027_drop_node_credentials: nodes authenticate with mTLS only; the
//     node API keys, shared secrets and forward node tokens (columns of
//     v2_node and v2_forward_node), the clean agents
//     (v2_forward_clean_agent), the moved credentials
//     (v4_kernel_node_credential) and their kernel API views are dropped.
//   - 0028_drop_flux_tables: the 4.1 flux forwarding tables (forwards,
//     tunnels, grants, speed limits, port bindings, runtime jobs, traffic
//     cursors, bridge tasks, legacy rules, smart routes, log and stats) and
//     the v4.2 upgrade's archive, node check and drop records are dropped.
//   - 0029_node_exit_policy: whether a proxy node refuses mainland-China
//     destinations as an exit, and what its Agent reported refusing
//     (v5_node_exit_policy).
//   - 0030_ss2022_user_keys: each user's random Shadowsocks 2022 key
//     (v5_user_ss2022_key) and the protocol revision of each Agent
//     (v4_kernel_agent_transport.protocol_revision).
//   - 0031_drop_legacy_originals: the node secret split is finalized-only;
//     the original JSON documents finalize kept for unsplit
//     (v4_kernel_protocol_secret rows of scope legacy_original) are
//     deleted.
//   - 0032_cross_border_standby_and_entry_pools: the cross-border standby
//     channels (v5_l2_standby), the entry pool policy and assignments
//     (v5_entry_pool_policy, v5_user_entry_pool, v5_node_entry.pool) and
//     the clients' failure reports (v5_client_failure_report).
//   - 0033_node_region: where a device is, for the topology map
//     (v4_kernel_node_network.region).
//   - 0034_drop_identity_leftovers: the kernel's MFA login attempts
//     (v2_mfa_login_attempt) and the identity cutover log
//     (v4_kernel_identity_cutover) are dropped.
//   - 0035_network_lines: the network as lines (v5_line, v5_transport)
//     and whether a device is on a cloud that scans its machines
//     (v4_kernel_node_network.scan_cloud).
//   - 0036_forward_routes_as_lines: forward routes move into v5_line
//     (created again with the route's columns) and
//     v4_kernel_forward_route goes.
//   - 0037_entitlement_devices: the devices users registered for a
//     licensed feature (v5_entitlement_device, internal/entitlement).
//   - 0038_egress_route_fallbacks: the backup exits of an egress route
//     (v5_egress_route.fallbacks).
//   - 0039_reach_probes: the reachability probe's vantages and their
//     latest answers (v5_reach_vantage, v5_reach_probe,
//     internal/reachprobe).
//   - 0040_table_prefix: the 51 tables Control kept from V2Board (v2_*)
//     take the v5_ prefix, with their idx_ indexes and, on PostgreSQL, the
//     primary key and foreign key constraints and id sequences named after
//     them (table_prefix.go); the node secret split's records follow. The
//     steps above name the tables as they were when they ran.
//   - 0041_ss2022_server_keys: a Shadowsocks 2022 protocol without a
//     server_key gets, as a stored secret, the key earlier releases derived
//     from its node's created_at (ss2022_server_keys.go); Control derives
//     no key from then on.
//   - 0042_drop_topology_and_plugin_leftovers: the topology deployment,
//     lifecycle plan, plugin WebUI asset and remote module runtime tables,
//     and v3_kernel_operation's topology and lifecycle plan columns, go
//     with the features the 2026-11 slimming audit removed.
//   - 0043_lease_generation: v4_kernel_lease.generation, the fencing token
//     leader work checks in the transaction of its writes (internal/lease).
//   - 0044_node_temporary_proxies: the SOCKS5 proxies a proxy node serves
//     for a limited time on an internal address (v5_node_temporary_proxy,
//     internal/tempproxy).
//   - 0045_mesh_regions: the intranet mesh regions with the four default
//     regions, the nodes' fixed addresses and the latest status of each
//     node (v5_mesh_region, v5_mesh_member, v5_mesh_status,
//     internal/meshregion).
//   - 0046_mesh_addresses: the mesh's global settings, the personal devices
//     with their pool addresses, the host groups, the names gateway nodes
//     publish and the region changes (v5_mesh_settings, v5_mesh_device,
//     v5_mesh_host_group, v5_mesh_device_name, v5_mesh_region_change,
//     internal/meshregion).
//   - 0047_mesh_enrollment: one-time enrollment credentials for mesh
//     devices without an Agent and the enrolled devices' tokens
//     (v5_mesh_enrollment, v5_mesh_device_token, internal/meshregion).
//   - 0048_mesh_full_nodes: mesh devices without an Agent that run as full
//     nodes with a fixed address and confirmed subnets (v5_mesh_full_node,
//     internal/meshregion).
//   - 0049_node_group_relays: v5_node_group.relays and release_caches, the
//     region relays a group's nodes reach Control through
//     (internal/nodegroup, docs/design/region-relay).
//   - 0050_mesh_native_keys: v5_mesh_member.static_key and
//     v5_mesh_device.static_key, the static public keys Control lists in
//     each region network's native_keys (internal/meshregion).
//   - 0051_mesh_external_bridges: the mesh's external network bridge nodes
//     and the addresses held back until a bridge node confirms its new
//     allow list (v5_mesh_external_bridge, v5_mesh_bridge_hold,
//     internal/meshregion).
//   - 0052_mesh_subnet_requests: the subnets a mesh full node without an
//     Agent asks to advertise, pending an administrator's approval
//     (v5_mesh_full_node.requested_subnets, requested_at,
//     internal/meshregion).
//   - 0053_drop_legacy_node_tag: data only; v5_node.tags "legacy-node"
//     (the only tag of the nodes from before the 5.0 Agent) becomes NULL.
//   - 0054_mesh_paths: the custom paths of the region networks, stored by
//     member identity (v5_mesh_path, internal/meshregion).
//   - 0055_mesh_preferred_region: the preferred region of the automatic
//     region choice (v5_mesh_enrollment.preferred_region_id,
//     v5_mesh_settings.preferred_region_id, internal/meshregion).
//   - 0056_mesh_responder_port: the UDP port of the border nodes' region
//     probe responders (v5_mesh_settings.responder_port,
//     internal/meshregion).
//   - 0057_mesh_region_basis: why a member or device is in its region
//     (v5_mesh_member.region_basis, v5_mesh_device.region_basis,
//     internal/meshregion).
//   - 0058_mesh_auto_nodes: the Agent nodes added to the mesh without a
//     region, which the panel places by their measured latencies
//     (v5_mesh_auto_node, internal/meshregion).
//   - 0059_mesh_legacy_networks: the networks of the previous implementation
//     registered for a migration, with their sealed network key, and the
//     nodes that bridge them (v5_mesh_legacy_network,
//     v5_mesh_legacy_bridge, internal/meshregion).
//   - 0060_mesh_legacy_listen_port: the port a legacy network item listens
//     on at its bridge nodes (v5_mesh_legacy_network.listen_port,
//     internal/meshregion).
//   - 0061_mesh_secret_sealing: the network key of a mesh region is sealed
//     under the root key (v5_mesh_region.secret_sealed, internal/meshsecret),
//     the legacy network keys of 0059 are written again in the v1 sealed
//     form, and the stored desired configurations hold references to the
//     sealed keys instead of the keys (a network that no longer exists is sealed
//     as an orphan reference, which is held and never delivered). A Go step; it needs the root key
//     (meshsecret.KEK) only when there is a key to seal.
//   - 0062_mesh_secret_aad: the sealed mesh network keys, and the references to
//     them in the stored desired configurations, are sealed again with
//     additional data that covers the format version and the kek_id, each
//     checked by opening it at once; the configuration hashes an Agent reported
//     (v4_kernel_node_config_status) are stored as "h1:" and the HMAC of the
//     hash, and the two columns are widened. A Go step; it needs the root key
//     (meshsecret.KEK) only when there is a value to convert.
//   - 0063_mesh_legacy_ports: 0060 gave every legacy network the listen port
//     11011; by id, the first network keeps it and each later one with the
//     same port gets the next free one that is not the region network port,
//     the transition port or the responder port
//     (v5_mesh_legacy_network.listen_port, internal/meshregion). A Go step.
//   - 0064_mesh_local_legacy_transition_port: the names of the local legacy
//     networks an administrator registers for a node
//     (v5_mesh_node_local_legacy), and the transition port setting
//     (v5_mesh_settings.transition_port, internal/meshregion).
//   - 0065_mesh_legacy_members: the nodes of a legacy network's delivery set
//     that do not bridge (v5_mesh_legacy_member, internal/meshregion): node
//     reference, virtual address, state and dates; never a key.
//   - 0066_mesh_legacy_progress: the membership record of a legacy network
//     (v5_mesh_legacy_seen: address, node reference, source, first and last
//     seen; never a key) and the decommission columns of
//     v5_mesh_legacy_network (ready_since, ready_checked_at,
//     decommission_state, decommission_requested_at, secret_deleted_at and
//     decommission_nodes, the node references the confirmation of a
//     decommissioning waits for), internal/meshregion.
//   - 0067_agent_cert_lifetime: the Agent certificate lifetime in days an
//     administrator chose for a node (v5_node.agent_cert_lifetime_days,
//     v5_forward_node.agent_cert_lifetime_days; 0 is the default of 7 days,
//     internal/agentpki).
//   - 0068_mesh_device_conflict_hold: temporarily keeps a conflicted
//     device pool address out of reassignment after its holder moves.
//   - 0069_mesh_forwarding_source_generation: generation of the database
//     authority for mesh migration forwarding, advanced by source row writes.
//   - 0070_mesh_forwarding_delivery_binding: generation and Agent stream
//     accepting the migration authorization of a desired configuration.
//   - 0071_node_hosting_type: how a node's machine is hosted
//     (v5_node.hosting_type: standard or big_cloud, internal/bigcloud).
//   - 0072_mesh_native: the tables of the native mesh protocol
//     (v5_mesh_native_*: network with its listen port, CA key sealed under
//     the root key, node with a device's consent,
//     certificate, revocation, suspension, graph, page and nonce,
//     internal/meshnative).
package migrations
