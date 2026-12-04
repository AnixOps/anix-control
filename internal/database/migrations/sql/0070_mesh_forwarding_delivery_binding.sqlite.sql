ALTER TABLE v4_kernel_node_desired_config
    ADD COLUMN mesh_forwarding_generation integer NOT NULL DEFAULT 0 CHECK (mesh_forwarding_generation >= 0);
ALTER TABLE v4_kernel_node_desired_config
    ADD COLUMN mesh_forwarding_session text NOT NULL DEFAULT '';
