-- 0072_mesh_native (SQLite): the tables of the native mesh protocol
-- (internal/meshnative, internal/model/mesh_native.go): the network of a
-- region, its state and listen port, the CA keys (private keys sealed under the root key),
-- node ids, identities and device consent, certificates, revocations, suspensions, graph
-- manifests and pages, and panel nonces. Additive.
CREATE TABLE `v5_mesh_native_network` (`id` integer PRIMARY KEY AUTOINCREMENT,`region_id` integer NOT NULL,`network_id` text NOT NULL,`state` text NOT NULL,`next_node_id` integer NOT NULL,`graph_version` integer NOT NULL,`listen_port` integer NOT NULL,`state_changed_at` datetime NOT NULL,`created_at` datetime NOT NULL,`updated_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_native_network_network` ON `v5_mesh_native_network`(`network_id`);
CREATE UNIQUE INDEX `idx_v5_mesh_native_network_port` ON `v5_mesh_native_network`(`listen_port`);
CREATE UNIQUE INDEX `idx_v5_mesh_native_network_region` ON `v5_mesh_native_network`(`region_id`);
CREATE TABLE `v5_mesh_native_ca_key` (`id` integer PRIMARY KEY AUTOINCREMENT,`native_id` integer NOT NULL,`key_id` integer NOT NULL,`public_key` text NOT NULL,`private_sealed` text NOT NULL,`not_after` datetime NOT NULL,`created_at` datetime NOT NULL,`retired_at` datetime);
CREATE UNIQUE INDEX `idx_v5_mesh_native_ca_key_id` ON `v5_mesh_native_ca_key`(`native_id`,`key_id`);
CREATE TABLE `v5_mesh_native_node` (`id` integer PRIMARY KEY AUTOINCREMENT,`native_id` integer NOT NULL,`node_id` integer NOT NULL,`member_ref` text NOT NULL,`instance_id` text,`static_public` text,`sign_public` text,`generation` integer NOT NULL,`consent` text,`consent_at` datetime,`created_at` datetime NOT NULL,`updated_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_native_node_id` ON `v5_mesh_native_node`(`native_id`,`node_id`);
CREATE UNIQUE INDEX `idx_v5_mesh_native_node_member` ON `v5_mesh_native_node`(`native_id`,`member_ref`);
CREATE UNIQUE INDEX `idx_v5_mesh_native_node_sign` ON `v5_mesh_native_node`(`native_id`,`sign_public`);
CREATE UNIQUE INDEX `idx_v5_mesh_native_node_static` ON `v5_mesh_native_node`(`native_id`,`static_public`);
CREATE TABLE `v5_mesh_native_certificate` (`id` integer PRIMARY KEY AUTOINCREMENT,`native_id` integer NOT NULL,`node_id` integer NOT NULL,`generation` integer NOT NULL,`ca_key_id` integer NOT NULL,`certificate` blob NOT NULL,`cert_hash` text NOT NULL,`core_hash` text NOT NULL,`auth_hash` text NOT NULL,`static_public` text NOT NULL,`sign_public` text NOT NULL,`not_before` datetime NOT NULL,`not_after` datetime NOT NULL,`graph_version` integer NOT NULL,`created_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_native_certificate_generation` ON `v5_mesh_native_certificate`(`native_id`,`node_id`,`generation`);
CREATE TABLE `v5_mesh_native_revocation` (`id` integer PRIMARY KEY AUTOINCREMENT,`native_id` integer NOT NULL,`type` integer NOT NULL,`node_id` integer NOT NULL,`min_generation` integer NOT NULL,`key_hash` text NOT NULL,`since` integer NOT NULL,`expires_at` datetime NOT NULL,`created_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_native_revocation_item` ON `v5_mesh_native_revocation`(`native_id`,`type`,`node_id`,`min_generation`,`key_hash`);
CREATE TABLE `v5_mesh_native_suspension` (`id` integer PRIMARY KEY AUTOINCREMENT,`native_id` integer NOT NULL,`node_id` integer NOT NULL,`since` integer NOT NULL,`created_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_native_suspension_node` ON `v5_mesh_native_suspension`(`native_id`,`node_id`);
CREATE TABLE `v5_mesh_native_graph` (`id` integer PRIMARY KEY AUTOINCREMENT,`native_id` integer NOT NULL,`version` integer NOT NULL,`manifest` blob NOT NULL,`manifest_hash` text NOT NULL,`issued_at` datetime NOT NULL,`valid_until` datetime NOT NULL,`created_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_native_graph_version` ON `v5_mesh_native_graph`(`native_id`,`version`);
CREATE TABLE `v5_mesh_native_page` (`id` integer PRIMARY KEY AUTOINCREMENT,`native_id` integer NOT NULL,`hash` text NOT NULL,`kind` integer NOT NULL,`data` blob NOT NULL,`last_version` integer NOT NULL,`created_at` datetime NOT NULL);
CREATE UNIQUE INDEX `idx_v5_mesh_native_page_hash` ON `v5_mesh_native_page`(`native_id`,`hash`);
CREATE TABLE `v5_mesh_native_nonce` (`id` integer PRIMARY KEY AUTOINCREMENT,`native_id` integer NOT NULL,`member_ref` text NOT NULL,`nonce_hash` text NOT NULL,`expires_at` datetime NOT NULL,`used_at` datetime,`created_at` datetime NOT NULL);
CREATE INDEX `idx_v5_mesh_native_nonce_expiry` ON `v5_mesh_native_nonce`(`expires_at`);
CREATE UNIQUE INDEX `idx_v5_mesh_native_nonce_hash` ON `v5_mesh_native_nonce`(`nonce_hash`);
