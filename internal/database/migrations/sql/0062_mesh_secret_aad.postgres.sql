-- 0062_mesh_secret_aad (PostgreSQL): the sealed mesh network keys are sealed
-- again with additional data that covers the format version and the root
-- key's version, and the configuration hashes an Agent reported are stored
-- as a MAC of the hash instead of the hash (the Go step does both). The two
-- hash columns now hold 67 characters ("h1:" and 64 hex).
ALTER TABLE "v4_kernel_node_config_status" ALTER COLUMN "reported_hash" TYPE varchar(80);
ALTER TABLE "v4_kernel_node_config_status" ALTER COLUMN "applied_hash" TYPE varchar(80);
