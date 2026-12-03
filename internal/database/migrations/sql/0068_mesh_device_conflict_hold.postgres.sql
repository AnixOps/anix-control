CREATE TABLE "v5_mesh_device_conflict_hold" ("device_id" bigint PRIMARY KEY,"region_id" bigint NOT NULL,"address" varchar(15) NOT NULL,"expires_at" timestamptz NOT NULL);
CREATE INDEX "idx_v5_mesh_device_conflict_expiry" ON "v5_mesh_device_conflict_hold" ("region_id","expires_at");
