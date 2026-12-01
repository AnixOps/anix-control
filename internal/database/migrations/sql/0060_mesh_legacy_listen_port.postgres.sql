-- 0060_mesh_legacy_listen_port (PostgreSQL): the port a legacy network item
-- listens on at its bridge nodes. It differs from the region network port,
-- so that a bridge node runs both networks (internal/meshregion). Existing
-- rows get 11011; the panel checks the range and the uniqueness on save.
ALTER TABLE "v5_mesh_legacy_network" ADD "listen_port" bigint NOT NULL DEFAULT 11011;
