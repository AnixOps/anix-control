CREATE TABLE `v5_mesh_device_conflict_hold` (`device_id` integer PRIMARY KEY,`region_id` integer NOT NULL,`address` text NOT NULL,`expires_at` datetime NOT NULL);
CREATE INDEX `idx_v5_mesh_device_conflict_expiry` ON `v5_mesh_device_conflict_hold` (`region_id`,`expires_at`);
