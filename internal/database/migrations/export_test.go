package migrations

// Internals the external tests use.
var (
	RunSteps              = run
	LoadSteps             = loadSteps
	Statements            = statements
	SplitTopLevel         = splitTopLevel
	RenameDerived         = renameDerivedNames
	SealMeshSecrets       = sealMeshSecrets
	RewriteMeshSecretsAAD = rewriteMeshSecretsAAD
	ReassignLegacyPorts   = reassignLegacyListenPorts
)
