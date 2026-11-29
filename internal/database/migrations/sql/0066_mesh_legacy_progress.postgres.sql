-- 0066_mesh_legacy_progress (PostgreSQL): the membership record of a legacy
-- network (the addresses seen in it, with the node of ours that has the
-- address when one is known and where it was seen first; never a key), and the
-- decommission columns of the legacy network: when the decommission
-- conditions began to hold (ready_since, ready_checked_at), the state (empty,
-- withdrawing or done), when it was confirmed, when the network key was
-- deleted, and the node references the confirmation waits for
-- (internal/meshregion, docs/design/mesh-regions; spec section 15.11.3).
-- Additive.
CREATE TABLE "v5_mesh_legacy_seen" ("id" bigserial,"legacy_id" bigint NOT NULL,"address" varchar(15) NOT NULL,"node_ref" varchar(32),"source" varchar(16) NOT NULL,"first_seen_at" timestamptz NOT NULL,"last_seen_at" timestamptz NOT NULL,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_legacy_seen_address" ON "v5_mesh_legacy_seen" ("legacy_id","address");
ALTER TABLE "v5_mesh_legacy_network" ADD "ready_since" timestamptz;
ALTER TABLE "v5_mesh_legacy_network" ADD "ready_checked_at" timestamptz;
ALTER TABLE "v5_mesh_legacy_network" ADD "decommission_state" varchar(16) NOT NULL DEFAULT '';
ALTER TABLE "v5_mesh_legacy_network" ADD "decommission_requested_at" timestamptz;
ALTER TABLE "v5_mesh_legacy_network" ADD "secret_deleted_at" timestamptz;
ALTER TABLE "v5_mesh_legacy_network" ADD "decommission_nodes" text NOT NULL DEFAULT '';
-- A member that is not migrated has an address of its own in the network; a
-- migrated one keeps its address, which is free again.
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_legacy_member_address" ON "v5_mesh_legacy_member" ("legacy_id","address") WHERE state <> 'migrated';
