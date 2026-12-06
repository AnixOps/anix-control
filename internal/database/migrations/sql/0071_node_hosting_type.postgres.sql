-- 0071_node_hosting_type (PostgreSQL): how a node's machine is hosted
-- (v5_node.hosting_type, internal/bigcloud): "standard" is the default;
-- "big_cloud" is a mainland big-cloud machine that runs only the Agent and
-- forwards with the Agent's nftables. Additive.
ALTER TABLE "v5_node" ADD "hosting_type" varchar(16) NOT NULL DEFAULT 'standard';
