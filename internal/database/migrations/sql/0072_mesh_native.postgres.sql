-- 0072_mesh_native (PostgreSQL): the tables of the native mesh protocol
-- (internal/meshnative, internal/model/mesh_native.go): the network of a
-- region, its state and listen port, the CA keys (private keys sealed under the root key),
-- node ids, identities and device consent, certificates, revocations, suspensions, graph
-- manifests and pages, and panel nonces. Additive.
CREATE TABLE "v5_mesh_native_network" ("id" bigserial,"region_id" bigint NOT NULL,"network_id" varchar(32) NOT NULL,"state" varchar(16) NOT NULL,"next_node_id" bigint NOT NULL,"graph_version" bigint NOT NULL,"listen_port" bigint NOT NULL,"state_changed_at" timestamptz NOT NULL,"created_at" timestamptz NOT NULL,"updated_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_network_network" ON "v5_mesh_native_network" ("network_id");
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_network_port" ON "v5_mesh_native_network" ("listen_port");
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_network_region" ON "v5_mesh_native_network" ("region_id");
CREATE TABLE "v5_mesh_native_ca_key" ("id" bigserial,"native_id" bigint NOT NULL,"key_id" smallint NOT NULL,"public_key" varchar(44) NOT NULL,"private_sealed" text NOT NULL,"not_after" timestamptz NOT NULL,"created_at" timestamptz NOT NULL,"retired_at" timestamptz,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_ca_key_id" ON "v5_mesh_native_ca_key" ("native_id","key_id");
CREATE TABLE "v5_mesh_native_node" ("id" bigserial,"native_id" bigint NOT NULL,"node_id" bigint NOT NULL,"member_ref" varchar(40) NOT NULL,"instance_id" varchar(64),"static_public" varchar(44),"sign_public" varchar(44),"generation" bigint NOT NULL,"consent" varchar(16),"consent_at" timestamptz,"created_at" timestamptz NOT NULL,"updated_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_node_id" ON "v5_mesh_native_node" ("native_id","node_id");
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_node_member" ON "v5_mesh_native_node" ("native_id","member_ref");
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_node_sign" ON "v5_mesh_native_node" ("native_id","sign_public");
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_node_static" ON "v5_mesh_native_node" ("native_id","static_public");
CREATE TABLE "v5_mesh_native_certificate" ("id" bigserial,"native_id" bigint NOT NULL,"node_id" bigint NOT NULL,"generation" bigint NOT NULL,"ca_key_id" smallint NOT NULL,"certificate" bytea NOT NULL,"cert_hash" varchar(64) NOT NULL,"core_hash" varchar(64) NOT NULL,"auth_hash" varchar(64) NOT NULL,"static_public" varchar(44) NOT NULL,"sign_public" varchar(44) NOT NULL,"not_before" timestamptz NOT NULL,"not_after" timestamptz NOT NULL,"graph_version" bigint NOT NULL,"created_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_certificate_generation" ON "v5_mesh_native_certificate" ("native_id","node_id","generation");
CREATE TABLE "v5_mesh_native_revocation" ("id" bigserial,"native_id" bigint NOT NULL,"type" smallint NOT NULL,"node_id" bigint NOT NULL,"min_generation" bigint NOT NULL,"key_hash" varchar(32) NOT NULL,"since" bigint NOT NULL,"expires_at" timestamptz NOT NULL,"created_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_revocation_item" ON "v5_mesh_native_revocation" ("native_id","type","node_id","min_generation","key_hash");
CREATE TABLE "v5_mesh_native_suspension" ("id" bigserial,"native_id" bigint NOT NULL,"node_id" bigint NOT NULL,"since" bigint NOT NULL,"created_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_suspension_node" ON "v5_mesh_native_suspension" ("native_id","node_id");
CREATE TABLE "v5_mesh_native_graph" ("id" bigserial,"native_id" bigint NOT NULL,"version" bigint NOT NULL,"manifest" bytea NOT NULL,"manifest_hash" varchar(64) NOT NULL,"issued_at" timestamptz NOT NULL,"valid_until" timestamptz NOT NULL,"created_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_graph_version" ON "v5_mesh_native_graph" ("native_id","version");
CREATE TABLE "v5_mesh_native_page" ("id" bigserial,"native_id" bigint NOT NULL,"hash" varchar(64) NOT NULL,"kind" smallint NOT NULL,"data" bytea NOT NULL,"last_version" bigint NOT NULL,"created_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_page_hash" ON "v5_mesh_native_page" ("native_id","hash");
CREATE TABLE "v5_mesh_native_nonce" ("id" bigserial,"native_id" bigint NOT NULL,"member_ref" varchar(40) NOT NULL,"nonce_hash" varchar(64) NOT NULL,"expires_at" timestamptz NOT NULL,"used_at" timestamptz,"created_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE INDEX IF NOT EXISTS "idx_v5_mesh_native_nonce_expiry" ON "v5_mesh_native_nonce" ("expires_at");
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_native_nonce_hash" ON "v5_mesh_native_nonce" ("nonce_hash");
