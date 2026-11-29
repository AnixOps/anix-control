### Added

- An administrator can give a node a longer Agent certificate lifetime, 7 to 90 days (default 7), for machines that stay offline for long periods: the 凭据 tab of the node page has a 证书有效期（天） field and `PUT /api/v4/kernel/agents/certificate-lifetime` sets it (audited as `agent_certificate_lifetime_set`). It applies from the node's next enrollment or renewal, for every Agent version; the trust bundle keeps retired CAs for the longest lifetime. Migration `0067_agent_cert_lifetime` adds the column to `v5_node` and `v5_forward_node`. Forward link certificates are unchanged.
