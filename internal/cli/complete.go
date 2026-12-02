package cli

import "github.com/spf13/cobra"

// Shell completion only reads local files; pressing Tab never talks to Notion.
func setupCompletion(root *cobra.Command) {}
