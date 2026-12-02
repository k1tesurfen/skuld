package cli

import "github.com/spf13/cobra"

func runUI(cmd *cobra.Command) error { return cmd.Help() }
