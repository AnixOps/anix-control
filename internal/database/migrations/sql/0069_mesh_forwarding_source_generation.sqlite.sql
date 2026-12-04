-- 0069_mesh_forwarding_source_generation. Authority changes bump this
-- row in their own transaction. Ordinary observations do not.

CREATE TABLE v5_mesh_forwarding_source_generation (id integer PRIMARY KEY, generation integer NOT NULL);

INSERT INTO v5_mesh_forwarding_source_generation (id, generation) VALUES (1, 1);

CREATE TRIGGER v5_mesh_forwarding_region_insert AFTER INSERT ON v5_mesh_region
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_region_delete AFTER DELETE ON v5_mesh_region
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_region_update AFTER UPDATE OF "id", "code", "cidr", "enabled", "secret_sealed" ON v5_mesh_region
WHEN OLD."id" IS NOT NEW."id" OR
    OLD."code" IS NOT NEW."code" OR
    OLD."cidr" IS NOT NEW."cidr" OR
    OLD."enabled" IS NOT NEW."enabled" OR
    OLD."secret_sealed" IS NOT NEW."secret_sealed"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_member_insert AFTER INSERT ON v5_mesh_member
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_member_delete AFTER DELETE ON v5_mesh_member
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_member_update AFTER UPDATE OF "id", "region_id", "node_ref", "address", "home", "boundary", "static_key" ON v5_mesh_member
WHEN OLD."id" IS NOT NEW."id" OR
    OLD."region_id" IS NOT NEW."region_id" OR
    OLD."node_ref" IS NOT NEW."node_ref" OR
    OLD."address" IS NOT NEW."address" OR
    OLD."home" IS NOT NEW."home" OR
    OLD."boundary" IS NOT NEW."boundary" OR
    OLD."static_key" IS NOT NEW."static_key"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_legacy_network_insert AFTER INSERT ON v5_mesh_legacy_network
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_legacy_network_delete AFTER DELETE ON v5_mesh_legacy_network
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_legacy_network_update AFTER UPDATE OF "id", "code", "name", "secret_sealed", "secure_mode", "cipher", "cidr", "subnets", "peers", "listen_port", "decommission_state" ON v5_mesh_legacy_network
WHEN OLD."id" IS NOT NEW."id" OR
    OLD."code" IS NOT NEW."code" OR
    OLD."name" IS NOT NEW."name" OR
    OLD."secret_sealed" IS NOT NEW."secret_sealed" OR
    OLD."secure_mode" IS NOT NEW."secure_mode" OR
    OLD."cipher" IS NOT NEW."cipher" OR
    OLD."cidr" IS NOT NEW."cidr" OR
    OLD."subnets" IS NOT NEW."subnets" OR
    OLD."peers" IS NOT NEW."peers" OR
    OLD."listen_port" IS NOT NEW."listen_port" OR
    OLD."decommission_state" IS NOT NEW."decommission_state"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_legacy_bridge_insert AFTER INSERT ON v5_mesh_legacy_bridge
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_legacy_bridge_delete AFTER DELETE ON v5_mesh_legacy_bridge
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_legacy_bridge_update AFTER UPDATE OF "id", "legacy_network_id", "node_ref", "address" ON v5_mesh_legacy_bridge
WHEN OLD."id" IS NOT NEW."id" OR
    OLD."legacy_network_id" IS NOT NEW."legacy_network_id" OR
    OLD."node_ref" IS NOT NEW."node_ref" OR
    OLD."address" IS NOT NEW."address"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_legacy_member_insert AFTER INSERT ON v5_mesh_legacy_member
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_legacy_member_delete AFTER DELETE ON v5_mesh_legacy_member
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_legacy_member_update AFTER UPDATE OF "legacy_id", "node_ref", "address", "state", "phase" ON v5_mesh_legacy_member
WHEN OLD."legacy_id" IS NOT NEW."legacy_id" OR
    OLD."node_ref" IS NOT NEW."node_ref" OR
    OLD."address" IS NOT NEW."address" OR
    OLD."state" IS NOT NEW."state" OR
    OLD."phase" IS NOT NEW."phase"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_settings_insert AFTER INSERT ON v5_mesh_settings
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_settings_delete AFTER DELETE ON v5_mesh_settings
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_settings_update AFTER UPDATE OF "id", "host_group_supernet", "host_group_prefix", "transition_port" ON v5_mesh_settings
WHEN OLD."id" IS NOT NEW."id" OR
    OLD."host_group_supernet" IS NOT NEW."host_group_supernet" OR
    OLD."host_group_prefix" IS NOT NEW."host_group_prefix" OR
    OLD."transition_port" IS NOT NEW."transition_port"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_host_group_insert AFTER INSERT ON v5_mesh_host_group
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_host_group_delete AFTER DELETE ON v5_mesh_host_group
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_host_group_update AFTER UPDATE OF "id", "segment", "gateway_ref", "standby_ref" ON v5_mesh_host_group
WHEN OLD."id" IS NOT NEW."id" OR
    OLD."segment" IS NOT NEW."segment" OR
    OLD."gateway_ref" IS NOT NEW."gateway_ref" OR
    OLD."standby_ref" IS NOT NEW."standby_ref"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_node_local_legacy_insert AFTER INSERT ON v5_mesh_node_local_legacy
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_node_local_legacy_delete AFTER DELETE ON v5_mesh_node_local_legacy
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_node_local_legacy_update AFTER UPDATE OF "node_ref", "name" ON v5_mesh_node_local_legacy
WHEN OLD."node_ref" IS NOT NEW."node_ref" OR
    OLD."name" IS NOT NEW."name"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_device_insert AFTER INSERT ON v5_mesh_device
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_device_delete AFTER DELETE ON v5_mesh_device
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_device_update AFTER UPDATE OF "id", "region_id", "static_key" ON v5_mesh_device
WHEN OLD."id" IS NOT NEW."id" OR
    OLD."region_id" IS NOT NEW."region_id" OR
    OLD."static_key" IS NOT NEW."static_key"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_device_token_insert AFTER INSERT ON v5_mesh_device_token
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_device_token_delete AFTER DELETE ON v5_mesh_device_token
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_device_token_update AFTER UPDATE OF "device_id" ON v5_mesh_device_token
WHEN OLD."device_id" IS NOT NEW."device_id"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_external_bridge_insert AFTER INSERT ON v5_mesh_external_bridge
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_external_bridge_delete AFTER DELETE ON v5_mesh_external_bridge
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_external_bridge_update AFTER UPDATE OF "node_ref", "interface", "routes", "allow" ON v5_mesh_external_bridge
WHEN OLD."node_ref" IS NOT NEW."node_ref" OR
    OLD."interface" IS NOT NEW."interface" OR
    OLD."routes" IS NOT NEW."routes" OR
    OLD."allow" IS NOT NEW."allow"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_node_insert AFTER INSERT ON v5_node
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_node_delete AFTER DELETE ON v5_node
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;

CREATE TRIGGER v5_mesh_forwarding_node_update AFTER UPDATE OF "id", "server_os" ON v5_node
WHEN OLD."id" IS NOT NEW."id" OR
    OLD."server_os" IS NOT NEW."server_os"
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; END;
