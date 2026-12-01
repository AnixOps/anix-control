-- 0059_mesh_legacy_networks (SQLite): the networks of the previous
-- implementation an administrator registered for a migration, with their
-- network key sealed under the root key, and the mesh nodes that bridge
-- them (internal/meshregion, docs/design/mesh-regions; spec section 15.11.3).
CREATE TABLE `v5_mesh_legacy_network` (`id` integer PRIMARY KEY AUTOINCREMENT,`code` text NOT NULL,`name` text NOT NULL,`secret_sealed` text NOT NULL,`secure_mode` numeric NOT NULL,`cipher` text NOT NULL,`cidr` text NOT NULL,`subnets` text NOT NULL,`peers` text NOT NULL,`created_at` datetime NOT NULL,`updated_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_legacy_network_code` ON `v5_mesh_legacy_network`(`code`);
CREATE UNIQUE INDEX `idx_v5_mesh_legacy_network_name` ON `v5_mesh_legacy_network`(`name`);
CREATE TABLE `v5_mesh_legacy_bridge` (`id` integer PRIMARY KEY AUTOINCREMENT,`legacy_network_id` integer NOT NULL,`node_ref` text NOT NULL,`address` text NOT NULL,`created_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_legacy_bridge_node` ON `v5_mesh_legacy_bridge`(`legacy_network_id`,`node_ref`);
CREATE UNIQUE INDEX `idx_v5_mesh_legacy_bridge_address` ON `v5_mesh_legacy_bridge`(`legacy_network_id`,`address`);
