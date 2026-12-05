package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"

	"github.com/k1tesurfen/skuld/internal/blocks"
	"github.com/k1tesurfen/skuld/internal/dates"
	"github.com/k1tesurfen/skuld/internal/schema"
	"github.com/k1tesurfen/skuld/internal/tasks"
)

func init() { commands = append(commands, lsCmd, showCmd) }

// taskJSON is the --json shape of a task.
type taskJSON struct {
	Word      string   `json:"word,omitempty"`
	ID        string   `json:"id"`
	URL       string   `json:"url"`
	Title     string   `json:"title"`
	Status    string   `json:"status"`
	Focus     bool     `json:"focus,omitempty"`
	Due       string   `json:"due,omitempty"`
	Prio      string   `json:"prio,omitempty"`
	Projects  []string `json:"projects,omitempty"`
	Assignees []string `json:"assignees,omitempty"`
	Leads     []string `json:"leads,omitempty"`
	Created   string   `json:"created"`
	Edited    string   `json:"edited"`
}

func toJSON(v tasks.View, t tasks.Task) taskJSON {
	names := func(ps []tasks.Person) []string {
		var out []string
		for _, p := range ps {
			out = append(out, p.Name)
		}
		return out
	}
	return taskJSON{
		Word: v.Handles.Word(t.ID), ID: t.ID, URL: t.URL, Title: t.Title, Status: t.StatusName,
		Focus: v.Focus == t.ID, Due: t.Due, Prio: t.PrioName, Projects: v.ProjectNames(t),
		Assignees: names(t.Assignees), Leads: names(t.Leads),
		Created: t.Created.Format(time.RFC3339), Edited: t.Edited.Format(time.RFC3339),
	}
}

func lsCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List my open tasks, newest first (focus task on top)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, err := newService()
			if err != nil {
				return err
			}
			v, err := view(cmd.Context(), svc)
			if err != nil {
				return err
			}
			list := v.Ordered()
			if all {
				if v, err = svc.LoadDone(cmd.Context()); err != nil {
					return err
				}
				list = append(v.Ordered(), v.Done...)
			}
			if flags.json {
				out := []taskJSON{}
				for _, t := range list {
					out = append(out, toJSON(v, t))
				}
				return printJSON(out)
			}
			if len(list) == 0 {
				fmt.Println(outMuted.Render("Nothing open."))
				return nil
			}
			w := newTable(os.Stdout)
			w.width = termWidth()
			for _, t := range list {
				mark := " "
				if t.ID == v.Focus {
					mark = outWarn.Render("★")
				}
				title := ansi.Truncate(t.Title, 56, "…")
				if t.Kind == schema.KindDone {
					title = outMuted.Render(title)
				}
				fmt.Fprintf(w, "%s %s\t%s %s\t%s\n", mark, outHead.Render(v.Handles.Word(t.ID)),
					blocks.StatusGlyph(t.Kind, t.StatusColor), title, outProject.Render(strings.Join(v.ProjectNames(t), ", ")))
			}
			return w.Flush()
		},
	}
	cmd.Flags().BoolVarP(&all, "all", "a", false, "also list done tasks (the 100 newest)")
	return cmd
}

func showCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <task>",
		Short: "Show a task: fields and page content",
		Long:  "<task> is a word (`otter`), a Notion URL or page ID, or words of the title.",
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
			v, err := svc.View()
			if err != nil {
				return err
			}
			content, cerr := svc.Content(cmd.Context(), t)
			if flags.json {
				return printJSON(struct {
					taskJSON
					Content []string `json:"content"`
				}{toJSON(v, t), blocks.PlainLines(content)})
			}
			printTask(v, t)
			fmt.Println()
			if cerr != nil {
				return cerr
			}
			for _, l := range blocks.Render(content, termWidth()).Lines {
				fmt.Println(l.Text)
			}
			return nil
		},
	}
}

// printTask prints the info block of a task (same fields as the TUI info pane).
func printTask(v tasks.View, t tasks.Task) {
	now := time.Now()
	fmt.Println(outTitle.Render(t.Title))
	head := []string{}
	if w := v.Handles.Word(t.ID); w != "" {
		head = append(head, outHead.Render(w))
	}
	if t.ID == v.Focus {
		head = append(head, outWarn.Render("★ focus"))
	}
	head = append(head, blocks.StatusGlyph(t.Kind, t.StatusColor)+" "+t.StatusName)
	fmt.Println(strings.Join(head, outMuted.Render(" · ")))
	w := newTable(os.Stdout)
	row := func(k, val string) {
		if val != "" {
			fmt.Fprintf(w, "%s\t%s\n", outMuted.Render(k), val)
		}
	}
	row("Project", outProject.Render(strings.Join(v.ProjectNames(t), ", ")))
	row("Due", dates.Format(t.Due, now))
	row("Prio", t.PrioName)
	row("Assignees", tasks.Names(t.Assignees))
	row("Lead", tasks.Names(t.Leads))
	row("Created", dates.Stamp(t.Created, now)+outMuted.Render(" by "+v.UserName(t.CreatedBy)))
	if v.EditedByPerson(t) {
		row("Edited", dates.Stamp(t.Edited, now)+outMuted.Render(" by "+v.UserName(t.EditedBy)))
	}
	var links []string
	if n := len(t.Figma); n > 0 {
		links = append(links, fmt.Sprintf("Figma (%d)", n))
	}
	if n := len(t.Drive); n > 0 {
		links = append(links, fmt.Sprintf("Drive (%d)", n))
	}
	row("Files", strings.Join(links, " · "))
	row("URL", outMuted.Render(t.URL))
	w.Flush()
}
