-- 0061_mesh_secret_sealing (PostgreSQL): the network key of a mesh region is
-- sealed under the root key, as a legacy network's is (internal/meshsecret).
-- The Go step seals the plaintext keys of v5_mesh_region.secret into the new
-- column and empties the old one, writes the legacy network keys of 0059 in
-- the v1 sealed form, and replaces the plaintext keys in the stored desired
-- configurations with references to the sealed keys.
ALTER TABLE "v5_mesh_region" ADD "secret_sealed" text NOT NULL DEFAULT '';
