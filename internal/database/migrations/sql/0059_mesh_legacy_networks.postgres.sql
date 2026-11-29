-- 0059_mesh_legacy_networks (PostgreSQL): the networks of the previous
-- implementation an administrator registered for a migration, with their
-- network key sealed under the root key, and the mesh nodes that bridge
-- them (internal/meshregion, docs/design/mesh-regions; spec section 15.11.3).
CREATE TABLE "v5_mesh_legacy_network" ("id" bigserial,"code" varchar(16) NOT NULL,"name" varchar(64) NOT NULL,"secret_sealed" text NOT NULL,"secure_mode" boolean NOT NULL,"cipher" varchar(16) NOT NULL,"cidr" varchar(18) NOT NULL,"subnets" text NOT NULL,"peers" text NOT NULL,"created_at" timestamptz NOT NULL,"updated_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_legacy_network_code" ON "v5_mesh_legacy_network" ("code");
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_legacy_network_name" ON "v5_mesh_legacy_network" ("name");
CREATE TABLE "v5_mesh_legacy_bridge" ("id" bigserial,"legacy_network_id" bigint NOT NULL,"node_ref" varchar(32) NOT NULL,"address" varchar(15) NOT NULL,"created_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_legacy_bridge_node" ON "v5_mesh_legacy_bridge" ("legacy_network_id","node_ref");
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_legacy_bridge_address" ON "v5_mesh_legacy_bridge" ("legacy_network_id","address");
