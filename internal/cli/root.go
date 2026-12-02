// Package cli wires the cobra commands.
package cli

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type globalFlags struct {
	json bool
}

var flags globalFlags

// Version is set at build time (`make build`: git commit and build time).
var Version = "dev"

// commands collects the subcommands; each file adds its own in init.
var commands []func() *cobra.Command

// Execute runs the skuld command tree.
func Execute() int {
	root := &cobra.Command{
		Use:           "skuld",
		Short:         "Settle your obligations: your Notion tasks in the terminal",
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !isTTY() {
				return cmd.Help()
			}
			return runUI(cmd)
		},
	}
	root.PersistentFlags().BoolVar(&flags.json, "json", false, "machine-readable output")
	for _, c := range commands {
		root.AddCommand(c())
	}
	setupCompletion(root)
	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, outErr.Render("Error:"), err)
		return 1
	}
	return 0
}

func isTTY() bool { return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())) }

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
