-- 0065_mesh_legacy_members (PostgreSQL): the nodes in the delivery set of a
-- legacy network that do not bridge it, with the state of their migration out
-- (internal/meshregion, docs/design/mesh-regions; spec section 15.11.3). A row
-- holds the node reference, the node's virtual address in the legacy network,
-- the state (active, migrating_out, migrated), an optional phase (replacing)
-- and dates; never a key. Additive.
CREATE TABLE "v5_mesh_legacy_member" ("id" bigserial,"legacy_id" bigint NOT NULL,"node_ref" varchar(32) NOT NULL,"address" varchar(15) NOT NULL,"state" varchar(16) NOT NULL,"phase" varchar(16),"added_at" timestamptz NOT NULL,"migrate_requested_at" timestamptz,"migrated_at" timestamptz,PRIMARY KEY ("id"));
CREATE UNIQUE INDEX IF NOT EXISTS "idx_v5_mesh_legacy_member_node" ON "v5_mesh_legacy_member" ("legacy_id","node_ref");
