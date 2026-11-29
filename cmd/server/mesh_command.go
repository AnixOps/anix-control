package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/AnixOps/anix-control/v5/internal/backup"
	"github.com/AnixOps/anix-control/v5/internal/database"
	"github.com/AnixOps/anix-control/v5/internal/meshsecret"
	"github.com/AnixOps/anix-control/v5/internal/rootkey"
)

const meshCommandUsage = `usage:
  anix-control mesh reseal-secrets --old-root-key <file> [-config <path>]

reseal-secrets seals the mesh network keys again after the root key was
replaced: the keys of the regions and of the legacy networks sealed under the
old root key (the root.key file given by --old-root-key) are opened with it
and sealed under the current root key (data_dir/root.key), and the stored
desired configurations get the new sealed values (each node is sent its
configuration once more). It is one transaction: a key that does not open
under the old root key leaves everything unchanged. It prints counts only,
never a key. Run it while Control is stopped, before Control starts with the
new root key (Control does not start with a root key that cannot open its
stored keys).

Exit status: 0 done; 1 failed; 2 a usage or configuration error; 3 refused
(Control running).`

// Exit statuses of `mesh` (meshCommandUsage).
const (
	meshExitOK      = 0
	meshExitFailed  = 1
	meshExitUsage   = 2
	meshExitRefused = 3
)

// runMeshCommand runs `mesh ...`; handled is false for any other command. It
// never migrates the database.
func runMeshCommand(arguments []string, stdout, stderr io.Writer) (code int, handled bool) {
	if len(arguments) == 0 || arguments[0] != "mesh" {
		return 0, false
	}
	if len(arguments) < 2 || arguments[1] != "reseal-secrets" {
		_, _ = fmt.Fprintln(stderr, meshCommandUsage)
		return meshExitUsage, true
	}
	return resealMeshSecrets(arguments[2:], os.Environ(), stdout, stderr), true
}

func resealMeshSecrets(arguments, environ []string, stdout, stderr io.Writer) int {
	fail := func(code int, err error) int {
		_, _ = fmt.Fprintf(stderr, "mesh reseal-secrets: %v\n", err)
		return code
	}
	flags := flag.NewFlagSet("mesh reseal-secrets", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configFlag := flags.String("config", "", "the configuration file")
	oldFlag := flags.String("old-root-key", "", "the root.key file the keys are sealed under now")
	if err := flags.Parse(arguments); err != nil || flags.NArg() != 0 || strings.TrimSpace(*oldFlag) == "" {
		_, _ = fmt.Fprintln(stderr, meshCommandUsage)
		return meshExitUsage
	}
	command := &backupCommand{stdout: stdout, stderr: stderr, environ: environ}
	cfg, err := command.load(*configFlag, "", true)
	if err != nil {
		return fail(meshExitUsage, err)
	}
	if strings.TrimSpace(cfg.ModuleRuntime.CAKEK) == "" {
		return fail(meshExitUsage, errors.New("there is no current root key: put the new root.key into data_dir"))
	}
	current, err := rootkey.ParseKEK(cfg.ModuleRuntime.CAKEK)
	if err != nil {
		return fail(meshExitUsage, fmt.Errorf("the current root key: %w", err))
	}
	raw, err := os.ReadFile(*oldFlag) // #nosec G304 -- the file the administrator names.
	if err != nil {
		return fail(meshExitUsage, fmt.Errorf("the old root key file: %w", err))
	}
	old, err := rootkey.Parse(raw)
	if err != nil {
		return fail(meshExitUsage, fmt.Errorf("the old root key file: %w", err))
	}
	if old.Key.Equal(current) {
		return fail(meshExitUsage, errors.New("the old root key is the current one: there is nothing to seal again"))
	}
	lock, err := backup.LockExclusive(cfg.DataDir)
	if err != nil {
		if errors.Is(err, backup.ErrServiceRunning) {
			return fail(meshExitRefused, err)
		}
		return fail(meshExitFailed, err)
	}
	defer lock.Release()
	db, err := database.Open(&cfg.Database)
	if err != nil {
		return fail(meshExitFailed, fmt.Errorf("open the database: %w", err))
	}
	defer func() { _ = database.CloseHandle(db) }()
	if !db.Migrator().HasColumn("v5_mesh_region", "secret_sealed") {
		return fail(meshExitFailed, errors.New("the database is not at migration 0061_mesh_secret_sealing: start Control once with the old root key, then replace it"))
	}
	counts, err := meshsecret.Reseal(context.Background(), db, old.Key.Base64(), current.Base64())
	if err != nil {
		return fail(meshExitFailed, err)
	}
	_, _ = fmt.Fprintf(stdout, "Sealed again under the current root key: %d region key(s), %d legacy network key(s); %d desired configuration(s) updated.\n",
		counts.Regions, counts.Legacy, counts.Desired)
	return meshExitOK
}
