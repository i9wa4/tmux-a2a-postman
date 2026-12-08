package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/i9wa4/tmux-panepals/internal/workspace"
)

// RunMigrate performs an explicit offline cutover or rollback. It never infers
// paths from the current runtime, so an operator must name both trees.
func RunMigrate(args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	legacyState := fs.String("legacy-state", "", "absolute old state root")
	state := fs.String("state", "", "absolute new state root")
	legacyConfig := fs.String("legacy-config", "", "absolute old config file")
	config := fs.String("config", "", "absolute new config file")
	apply := fs.Bool("apply", false, "perform offline cutover")
	rollback := fs.Bool("rollback", false, "reactivate unchanged old state")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *apply == *rollback {
		return errors.New("usage: panepals migrate (--apply|--rollback) --legacy-state ABS --state ABS --legacy-config ABS --config ABS")
	}
	paths := workspace.MigrationPaths{LegacyState: *legacyState, State: *state, LegacyConfig: *legacyConfig, Config: *config}
	if *apply {
		if err := workspace.MigrateLegacyOffline(paths); err != nil {
			return err
		}
		fmt.Printf("migration completed: %s -> %s\n", paths.LegacyState, paths.State)
		return nil
	}
	if err := workspace.RollbackLegacyOffline(paths); err != nil {
		return err
	}
	fmt.Printf("migration rolled back: %s\n", paths.LegacyState)
	return nil
}
