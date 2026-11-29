-- 0064_mesh_local_legacy_transition_port (SQLite): the names of the local
-- legacy networks an administrator registers for a node (the network the
-- installer on the host configured; names only, never a key), and the
-- transition port mesh setting (internal/meshregion, docs/design/mesh-regions).
-- Additive; a NULL transition_port means the default, 11012.
CREATE TABLE `v5_mesh_node_local_legacy` (`id` integer PRIMARY KEY AUTOINCREMENT,`node_ref` text NOT NULL,`name` text NOT NULL,`created_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_node_local_legacy_name` ON `v5_mesh_node_local_legacy`(`node_ref`,`name`);
ALTER TABLE `v5_mesh_settings` ADD `transition_port` integer;
