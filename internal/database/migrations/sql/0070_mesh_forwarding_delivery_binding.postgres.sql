ALTER TABLE v4_kernel_node_desired_config
    ADD COLUMN mesh_forwarding_generation bigint NOT NULL DEFAULT 0 CHECK (mesh_forwarding_generation >= 0),
    ADD COLUMN mesh_forwarding_session varchar(96) NOT NULL DEFAULT '';
