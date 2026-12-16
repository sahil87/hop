package main

import (
	"errors"
	"io"

	"github.com/spf13/cobra"

	"github.com/sahil87/hop/internal/proc"
	"github.com/sahil87/hop/internal/update"
)

// updateRun is a package-level seam defaulting to update.Run so tests in
// cmd/hop can verify exit-code translation without spawning shll or brew.
var updateRun = func(currentVersion string, skipBrewUpdate bool, out, errOut io.Writer) error {
	return update.Run(currentVersion, skipBrewUpdate, out, errOut)
}

func newUpdateCmd() *cobra.Command {
	var skipBrewUpdate bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "self-update the hop binary",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			err := updateRun(version, skipBrewUpdate, cmd.OutOrStdout(), cmd.ErrOrStderr())
			var exitErr *update.ExitError
			if errors.As(err, &exitErr) {
				// Delegated subprocess already streamed its stderr; preserve
				// its exact exit code without printing a duplicate error line.
				return &errExitCode{code: exitErr.Code}
			}
			// internal/update writes its own missing-binary hint to stderr
			// before returning proc.ErrNotFound. Map it to errSilent so
			// translateExit does not also print the underlying
			// "binary not found on PATH" message.
			if errors.Is(err, proc.ErrNotFound) {
				return errSilent
			}
			return err
		},
	}
	cmd.Flags().BoolVar(&skipBrewUpdate, "skip-brew-update", false,
		"no-op when delegating to shll; on Homebrew fallback, skip the internal `brew update` refresh")
	return cmd
}
