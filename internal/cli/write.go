package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/k1tesurfen/skuld/internal/blocks"
	"github.com/k1tesurfen/skuld/internal/schema"
	"github.com/k1tesurfen/skuld/internal/tasks"
)

func init() { commands = append(commands, addCmd, statusCmd, doneCmd, rmCmd, focusCmd, nowCmd) }

// label is "otter · Title" for messages.
func label(v tasks.View, t tasks.Task) string {
	if w := v.Handles.Word(t.ID); w != "" {
		return outHead.Render(w) + " · " + t.Title
	}
	return t.Title
}

func addCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "add <title…>",
		Short: "Add a task: default status, assigned to me; prints its word",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := newService()
			if err != nil {
				return err
			}
			t, err := svc.Create(cmd.Context(), strings.Join(args, " "))
			if err != nil {
				return err
			}
			v, err := svc.View()
			if err != nil {
				return err
			}
			if flags.json {
				return printJSON(toJSON(v, t))
			}
			fmt.Printf("Added %s %s\n", label(v, t), outMuted.Render("("+t.StatusName+")"))
			return nil
		},
	}
}

func statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status <task> [status]",
		Short: "Change the status ('arbeit', 'feedback', …); picker if omitted",
		Long: `Sets the Notion status of a task. The status is matched loosely: "arbeit" finds
"In Arbeit", "feedback" finds "Feedback warten". Without a status, a picker opens.
<task> is a word, a Notion URL or ID, or a unique part of the title (quote titles with spaces).`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := newService()
			if err != nil {
				return err
			}
			t, err := resolve(cmd.Context(), svc, args[0])
			if err != nil {
				return err
			}
			sch, err := svc.Schema(cmd.Context(), tasks.SchemaMaxAge)
			if err != nil {
				return err
			}
			var opt schema.StatusOption
			if len(args) == 2 {
				m := sch.MatchStatus(args[1])
				switch len(m) {
				case 0:
					return fmt.Errorf("no status matches %q — one of: %s", args[1], statusNames(sch.Statuses))
				case 1:
					opt = m[0]
				default:
					if opt, err = pickStatus(m, t.StatusID); err != nil {
						return err
					}
				}
			} else if opt, err = pickStatus(sch.Statuses, t.StatusID); err != nil {
				return err
			}
			if opt.ID == t.StatusID {
				fmt.Printf("Already %s.\n", opt.Label())
				return nil
			}
			old := t.StatusName
			t, _, err = svc.SetStatus(cmd.Context(), t, opt.ID)
			if err != nil {
				return err
			}
			v, _ := svc.View()
			if flags.json {
				return printJSON(toJSON(v, t))
			}
			fmt.Printf("%s: %s → %s\n", label(v, t), outMuted.Render(old), blocks.StatusGlyph(t.Kind, t.StatusColor)+" "+t.StatusName)
			return nil
		},
	}
}

func statusNames(opts []schema.StatusOption) string {
	var n []string
	for _, o := range opts {
		n = append(n, o.Label())
	}
	return strings.Join(n, ", ")
}

func pickStatus(opts []schema.StatusOption, current string) (schema.StatusOption, error) {
	if !isTTY() || flags.json {
		return schema.StatusOption{}, fmt.Errorf("which status? One of: %s", statusNames(opts))
	}
	var hopts []huh.Option[string]
	for _, o := range opts {
		l := o.Label() + "  " + outMuted.Render(o.Group)
		if o.ID == current {
			l += outMuted.Render(" · current")
		}
		hopts = append(hopts, huh.NewOption(l, o.ID))
	}
	id := current
	if err := huh.NewSelect[string]().Title("Status").Options(hopts...).Value(&id).Run(); err != nil {
		return schema.StatusOption{}, err
	}
	for _, o := range opts {
		if o.ID == id {
			return o, nil
		}
	}
	return schema.StatusOption{}, errors.New("no status picked")
}

func doneCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "done <task>",
		Short: "Mark a task done",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := newService()
			if err != nil {
				return err
			}
			t, err := resolve(cmd.Context(), svc, strings.Join(args, " "))
			if err != nil {
				return err
			}
			if t.Kind == schema.KindDone {
				fmt.Printf("Already %s.\n", t.StatusName)
				return nil
			}
			v, _ := svc.View()
			word, old := v.Handles.Word(t.ID), t.StatusName
			t, _, err = svc.MarkDone(cmd.Context(), t)
			if err != nil {
				return err
			}
			if flags.json {
				return printJSON(toJSON(v, t))
			}
			fmt.Printf("%s %s\n", outOK.Render("✓ "+t.StatusName+":"), label(v, t))
			if word != "" {
				fmt.Println(outMuted.Render(fmt.Sprintf("Undo: skuld status %s %q", word, old)))
			}
			return nil
		},
	}
}

func rmCmd() *cobra.Command {
	var undo bool
	cmd := &cobra.Command{
		Use:     "rm <task>",
		Aliases: []string{"delete"},
		Short:   "Delete a task (moves it to Notion's trash; --undo brings it back)",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := newService()
			if err != nil {
				return err
			}
			ref := strings.Join(args, " ")
			if undo {
				v, err := svc.View()
				if err != nil {
					return err
				}
				m, err := v.Resolve(ref) // the word stays reserved for 14 days
				if err != nil || m.ID == "" {
					return fmt.Errorf("%q: give the word or the Notion page ID of the deleted task", ref)
				}
				t, err := svc.Restore(cmd.Context(), m.ID)
				if err != nil {
					return err
				}
				v, _ = svc.View()
				if flags.json {
					return printJSON(toJSON(v, t))
				}
				fmt.Printf("%s %s\n", outOK.Render("Restored:"), label(v, t))
				return nil
			}
			t, err := resolve(cmd.Context(), svc, ref)
			if err != nil {
				return err
			}
			v, _ := svc.View()
			again := v.Handles.Word(t.ID)
			if again == "" {
				again = t.ID
			}
			if _, err := svc.Delete(cmd.Context(), t); err != nil {
				return err
			}
			if flags.json {
				return printJSON(toJSON(v, t))
			}
			fmt.Printf("%s %s\n", outOK.Render("Deleted:"), label(v, t))
			fmt.Println(outMuted.Render("Undo: skuld rm --undo " + again))
			return nil
		},
	}
	cmd.Flags().BoolVar(&undo, "undo", false, "restore a deleted task from the trash")
	return cmd
}

func focusCmd() *cobra.Command {
	var clear bool
	cmd := &cobra.Command{
		Use:   "focus [<task>]",
		Short: "Set the local focus task (or --clear); without arguments, show it",
		Long: `The focus task is a purely local marker (never written to Notion): it is pinned on top
of the list, shown by ` + "`skuld now`" + `, and cleared when the task leaves your open list.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := newService()
			if err != nil {
				return err
			}
			if clear {
				if len(args) > 0 {
					return errors.New("--clear takes no task")
				}
				if err := svc.SetFocus(""); err != nil {
					return err
				}
				fmt.Println("Focus cleared.")
				return nil
			}
			if len(args) == 0 {
				v, err := svc.View()
				if err != nil {
					return err
				}
				t, ok := v.FocusTask()
				if !ok {
					fmt.Println(outMuted.Render("No focus set — skuld focus <task>."))
					return nil
				}
				fmt.Println(outWarn.Render("★ ") + label(v, t))
				return nil
			}
			t, err := resolve(cmd.Context(), svc, strings.Join(args, " "))
			if err != nil {
				return err
			}
			if t.Kind == schema.KindDone {
				return fmt.Errorf("%q is %s — focus only works on open tasks", t.Title, t.StatusName)
			}
			v, err := svc.View()
			if err != nil {
				return err
			}
			if _, ok := v.Find(t.ID); !ok || !tasks.Has(t.Assignees, svc.Cfg.Notion.Me) {
				return fmt.Errorf("%q is not in your open tasks", t.Title)
			}
			if err := svc.SetFocus(t.ID); err != nil {
				return err
			}
			fmt.Println(outWarn.Render("★ Focus: ") + label(v, t))
			return nil
		},
	}
	cmd.Flags().BoolVar(&clear, "clear", false, "clear the focus")
	return cmd
}

func nowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "now",
		Short: "Print the focus task in one line (for prompts); exit 1 if none",
		Long:  "Reads only local files (no network), so it is fast enough for a shell prompt or status line.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := localService()
			if err != nil {
				return errSilent
			}
			v, err := svc.View()
			if err != nil {
				return errSilent
			}
			t, ok := v.FocusTask()
			if !ok {
				return errSilent
			}
			if flags.json {
				return printJSON(toJSON(v, t))
			}
			if w := v.Handles.Word(t.ID); w != "" {
				fmt.Println(w + " · " + t.Title)
			} else {
				fmt.Println(t.Title)
			}
			return nil
		},
	}
}
