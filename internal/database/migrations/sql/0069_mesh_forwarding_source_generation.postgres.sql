-- 0069_mesh_forwarding_source_generation. Authority changes bump this
-- row in their own transaction. Ordinary observations do not.

CREATE TABLE v5_mesh_forwarding_source_generation (id bigint PRIMARY KEY, generation bigint NOT NULL);

INSERT INTO v5_mesh_forwarding_source_generation (id, generation) VALUES (1, 1);

CREATE FUNCTION v5_mesh_forwarding_source_changed() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $body$
BEGIN UPDATE v5_mesh_forwarding_source_generation SET generation = generation + 1 WHERE id = 1; RETURN NULL; END; $body$;

CREATE TRIGGER v5_mesh_forwarding_region_membership AFTER INSERT OR DELETE ON v5_mesh_region
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_region_update AFTER UPDATE OF "id", "code", "cidr", "enabled", "secret_sealed" ON v5_mesh_region
FOR EACH ROW WHEN (
    OLD."id" IS DISTINCT FROM NEW."id" OR
    OLD."code" IS DISTINCT FROM NEW."code" OR
    OLD."cidr" IS DISTINCT FROM NEW."cidr" OR
    OLD."enabled" IS DISTINCT FROM NEW."enabled" OR
    OLD."secret_sealed" IS DISTINCT FROM NEW."secret_sealed"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_member_membership AFTER INSERT OR DELETE ON v5_mesh_member
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_member_update AFTER UPDATE OF "id", "region_id", "node_ref", "address", "home", "boundary", "static_key" ON v5_mesh_member
FOR EACH ROW WHEN (
    OLD."id" IS DISTINCT FROM NEW."id" OR
    OLD."region_id" IS DISTINCT FROM NEW."region_id" OR
    OLD."node_ref" IS DISTINCT FROM NEW."node_ref" OR
    OLD."address" IS DISTINCT FROM NEW."address" OR
    OLD."home" IS DISTINCT FROM NEW."home" OR
    OLD."boundary" IS DISTINCT FROM NEW."boundary" OR
    OLD."static_key" IS DISTINCT FROM NEW."static_key"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_legacy_network_membership AFTER INSERT OR DELETE ON v5_mesh_legacy_network
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_legacy_network_update AFTER UPDATE OF "id", "code", "name", "secret_sealed", "secure_mode", "cipher", "cidr", "subnets", "peers", "listen_port", "decommission_state" ON v5_mesh_legacy_network
FOR EACH ROW WHEN (
    OLD."id" IS DISTINCT FROM NEW."id" OR
    OLD."code" IS DISTINCT FROM NEW."code" OR
    OLD."name" IS DISTINCT FROM NEW."name" OR
    OLD."secret_sealed" IS DISTINCT FROM NEW."secret_sealed" OR
    OLD."secure_mode" IS DISTINCT FROM NEW."secure_mode" OR
    OLD."cipher" IS DISTINCT FROM NEW."cipher" OR
    OLD."cidr" IS DISTINCT FROM NEW."cidr" OR
    OLD."subnets" IS DISTINCT FROM NEW."subnets" OR
    OLD."peers" IS DISTINCT FROM NEW."peers" OR
    OLD."listen_port" IS DISTINCT FROM NEW."listen_port" OR
    OLD."decommission_state" IS DISTINCT FROM NEW."decommission_state"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_legacy_bridge_membership AFTER INSERT OR DELETE ON v5_mesh_legacy_bridge
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_legacy_bridge_update AFTER UPDATE OF "id", "legacy_network_id", "node_ref", "address" ON v5_mesh_legacy_bridge
FOR EACH ROW WHEN (
    OLD."id" IS DISTINCT FROM NEW."id" OR
    OLD."legacy_network_id" IS DISTINCT FROM NEW."legacy_network_id" OR
    OLD."node_ref" IS DISTINCT FROM NEW."node_ref" OR
    OLD."address" IS DISTINCT FROM NEW."address"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_legacy_member_membership AFTER INSERT OR DELETE ON v5_mesh_legacy_member
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_legacy_member_update AFTER UPDATE OF "legacy_id", "node_ref", "address", "state", "phase" ON v5_mesh_legacy_member
FOR EACH ROW WHEN (
    OLD."legacy_id" IS DISTINCT FROM NEW."legacy_id" OR
    OLD."node_ref" IS DISTINCT FROM NEW."node_ref" OR
    OLD."address" IS DISTINCT FROM NEW."address" OR
    OLD."state" IS DISTINCT FROM NEW."state" OR
    OLD."phase" IS DISTINCT FROM NEW."phase"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_settings_membership AFTER INSERT OR DELETE ON v5_mesh_settings
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_settings_update AFTER UPDATE OF "id", "host_group_supernet", "host_group_prefix", "transition_port" ON v5_mesh_settings
FOR EACH ROW WHEN (
    OLD."id" IS DISTINCT FROM NEW."id" OR
    OLD."host_group_supernet" IS DISTINCT FROM NEW."host_group_supernet" OR
    OLD."host_group_prefix" IS DISTINCT FROM NEW."host_group_prefix" OR
    OLD."transition_port" IS DISTINCT FROM NEW."transition_port"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_host_group_membership AFTER INSERT OR DELETE ON v5_mesh_host_group
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_host_group_update AFTER UPDATE OF "id", "segment", "gateway_ref", "standby_ref" ON v5_mesh_host_group
FOR EACH ROW WHEN (
    OLD."id" IS DISTINCT FROM NEW."id" OR
    OLD."segment" IS DISTINCT FROM NEW."segment" OR
    OLD."gateway_ref" IS DISTINCT FROM NEW."gateway_ref" OR
    OLD."standby_ref" IS DISTINCT FROM NEW."standby_ref"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_node_local_legacy_membership AFTER INSERT OR DELETE ON v5_mesh_node_local_legacy
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_node_local_legacy_update AFTER UPDATE OF "node_ref", "name" ON v5_mesh_node_local_legacy
FOR EACH ROW WHEN (
    OLD."node_ref" IS DISTINCT FROM NEW."node_ref" OR
    OLD."name" IS DISTINCT FROM NEW."name"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_device_membership AFTER INSERT OR DELETE ON v5_mesh_device
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_device_update AFTER UPDATE OF "id", "region_id", "static_key" ON v5_mesh_device
FOR EACH ROW WHEN (
    OLD."id" IS DISTINCT FROM NEW."id" OR
    OLD."region_id" IS DISTINCT FROM NEW."region_id" OR
    OLD."static_key" IS DISTINCT FROM NEW."static_key"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_device_token_membership AFTER INSERT OR DELETE ON v5_mesh_device_token
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_device_token_update AFTER UPDATE OF "device_id" ON v5_mesh_device_token
FOR EACH ROW WHEN (
    OLD."device_id" IS DISTINCT FROM NEW."device_id"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_external_bridge_membership AFTER INSERT OR DELETE ON v5_mesh_external_bridge
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_external_bridge_update AFTER UPDATE OF "node_ref", "interface", "routes", "allow" ON v5_mesh_external_bridge
FOR EACH ROW WHEN (
    OLD."node_ref" IS DISTINCT FROM NEW."node_ref" OR
    OLD."interface" IS DISTINCT FROM NEW."interface" OR
    OLD."routes" IS DISTINCT FROM NEW."routes" OR
    OLD."allow" IS DISTINCT FROM NEW."allow"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_node_membership AFTER INSERT OR DELETE ON v5_node
FOR EACH ROW EXECUTE FUNCTION v5_mesh_forwarding_source_changed();

CREATE TRIGGER v5_mesh_forwarding_node_update AFTER UPDATE OF "id", "server_os" ON v5_node
FOR EACH ROW WHEN (
    OLD."id" IS DISTINCT FROM NEW."id" OR
    OLD."server_os" IS DISTINCT FROM NEW."server_os"
) EXECUTE FUNCTION v5_mesh_forwarding_source_changed();
