-- 0065_mesh_legacy_members (SQLite): the nodes in the delivery set of a legacy
-- network that do not bridge it, with the state of their migration out
-- (internal/meshregion, docs/design/mesh-regions; spec section 15.11.3). A row
-- holds the node reference, the node's virtual address in the legacy network,
-- the state (active, migrating_out, migrated), an optional phase (replacing)
-- and dates; never a key. Additive.
CREATE TABLE `v5_mesh_legacy_member` (`id` integer PRIMARY KEY AUTOINCREMENT,`legacy_id` integer NOT NULL,`node_ref` text NOT NULL,`address` text NOT NULL,`state` text NOT NULL,`phase` text,`added_at` datetime NOT NULL,`migrate_requested_at` datetime,`migrated_at` datetime);
CREATE UNIQUE INDEX `idx_v5_mesh_legacy_member_node` ON `v5_mesh_legacy_member`(`legacy_id`,`node_ref`);
