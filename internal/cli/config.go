package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/k1tesurfen/skuld/internal/config"
)

func init() { commands = append(commands, configCmd) }

func configCmd() *cobra.Command {
	show := func(cmd *cobra.Command, args []string) error {
		if _, err := config.Load(); err != nil {
			return err
		}
		data, err := os.ReadFile(config.Path())
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("no config yet — run `skuld login`")
		}
		if err != nil {
			return err
		}
		fmt.Println(outMuted.Render(config.Path()))
		fmt.Print(string(data))
		return nil
	}
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show or edit the settings (property mapping, watcher, notifications)",
		Args:  cobra.NoArgs,
		RunE:  show,
	}
	cmd.AddCommand(
		&cobra.Command{Use: "show", Short: "Print the config file", Args: cobra.NoArgs, RunE: show},
		&cobra.Command{
			Use:   "path",
			Short: "Print the config file path",
			Args:  cobra.NoArgs,
			Run:   func(cmd *cobra.Command, args []string) { fmt.Println(config.Path()) },
		},
		&cobra.Command{
			Use:   "edit",
			Short: "Open the config file in $VISUAL / $EDITOR (vi if unset) and check it afterwards",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				path := config.Path()
				if _, err := os.Stat(path); err != nil {
					return errors.New("no config file yet — run `skuld login` first")
				}
				editor := os.Getenv("VISUAL")
				if editor == "" {
					editor = os.Getenv("EDITOR")
				}
				if editor == "" {
					editor = "vi"
				}
				parts := strings.Fields(editor)
				c := exec.Command(parts[0], append(parts[1:], path)...)
				c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
				if err := c.Run(); err != nil {
					return fmt.Errorf("%s: %w", editor, err)
				}
				if _, err := config.Load(); err != nil {
					return fmt.Errorf("%w\nThe file was saved like this — fix it with `skuld config edit`", err)
				}
				fmt.Println("Config OK.")
				return nil
			},
		},
	)
	return cmd
}
