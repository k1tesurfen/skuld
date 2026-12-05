package cli

import (
	"github.com/spf13/cobra"
)

// Shell completion only reads local files (state and cache); pressing Tab never talks to Notion.

// setupCompletion registers task-word completion for the commands that take a task, and status
// names as the second argument of `skuld status`.
func setupCompletion(root *cobra.Command) {
	for _, c := range root.Commands() {
		switch c.Name() {
		case "show", "done", "rm", "focus":
			c.ValidArgsFunction = firstArg(completeTasks)
		case "status":
			c.ValidArgsFunction = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
				if len(args) == 1 {
					return completeStatuses()
				}
				return firstArg(completeTasks)(cmd, args, toComplete)
			}
		}
	}
}

type completeFunc = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective)

func firstArg(f completeFunc) completeFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return f(cmd, args, toComplete)
	}
}

func completeTasks(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	svc, err := localService()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	v, err := svc.View()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	for _, t := range v.Ordered() {
		if w := v.Handles.Word(t.ID); w != "" {
			out = append(out, w+"\t"+t.Title)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
}

func completeStatuses() ([]string, cobra.ShellCompDirective) {
	svc, err := localService()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	v, err := svc.View()
	if err != nil || v.Schema == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	for _, o := range v.Schema.Statuses {
		out = append(out, o.Label()+"\t"+o.Group)
	}
	return out, cobra.ShellCompDirectiveNoFileComp | cobra.ShellCompDirectiveKeepOrder
}
