-- 0067_agent_cert_lifetime (PostgreSQL): the lifetime in days of the Agent
-- mTLS certificate an administrator chose for a node, for machines that are
-- offline for long periods (v5_node.agent_cert_lifetime_days and
-- v5_forward_node.agent_cert_lifetime_days, internal/agentpki). 0 is the
-- default of 7 days. Additive.
ALTER TABLE "v5_node" ADD "agent_cert_lifetime_days" bigint NOT NULL DEFAULT 0;
ALTER TABLE "v5_forward_node" ADD "agent_cert_lifetime_days" bigint NOT NULL DEFAULT 0;
