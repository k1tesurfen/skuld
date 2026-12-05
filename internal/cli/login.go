package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/k1tesurfen/skuld/internal/config"
	"github.com/k1tesurfen/skuld/internal/notion"
	"github.com/k1tesurfen/skuld/internal/schema"
	"github.com/k1tesurfen/skuld/internal/secrets"
)

func init() { commands = append(commands, loginCmd, logoutCmd) }

// asker reads answers from stdin; on a terminal it prints the questions.
type asker struct {
	in  *bufio.Reader
	tty bool
}

func (a asker) line(prompt, def string) string {
	if a.tty {
		if def != "" {
			prompt += " [" + def + "]"
		}
		fmt.Print(prompt + ": ")
	}
	s, _ := a.in.ReadString('\n')
	if s = strings.TrimSpace(s); s == "" {
		return def
	}
	return s
}

func (a asker) yes(prompt string) bool {
	if !a.tty {
		return true
	}
	ans := strings.ToLower(a.line(prompt+" [Y/n]", ""))
	return ans == "" || ans == "y" || ans == "yes" || ans == "j"
}

// choose asks for one of options (1-based numbers); optional adds "0 = none".
func (a asker) choose(prompt string, options []string, optional bool) (int, error) {
	if !a.tty {
		return -1, fmt.Errorf("%s: ambiguous, run `skuld login` in a terminal", prompt)
	}
	fmt.Println(prompt)
	for i, o := range options {
		fmt.Printf("  %d  %s\n", i+1, o)
	}
	if optional {
		fmt.Println("  0  none")
	}
	for {
		n, err := strconv.Atoi(a.line("Number", ""))
		if err == nil && n >= 1 && n <= len(options) {
			return n - 1, nil
		}
		if err == nil && optional && n == 0 {
			return -1, nil
		}
		fmt.Println(outWarn.Render("Please enter one of the numbers."))
	}
}

func loginCmd() *cobra.Command {
	var dataSource string
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Store your Notion token and map the task database",
		Long: `Asks for a Notion personal access token (or reuses the one in the Keychain), verifies
it, finds the task data source and maps its properties by type (title, status, people, date,
select, relations). The mapping is written to ` + config.Path() + `.

Create the token in Notion under Settings → Connections → Develop or manage integrations
(personal access token). It is stored in the macOS Keychain (service "skuld", account "notion").

If stdin is not a terminal, the token is read from the first line of stdin.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return login(cmd.Context(), dataSource)
		},
	}
	cmd.Flags().StringVar(&dataSource, "data-source", "", "data source ID, database ID or database URL")
	return cmd
}

func login(ctx context.Context, dataSource string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	a := asker{in: bufio.NewReader(os.Stdin), tty: term.IsTerminal(int(os.Stdin.Fd()))}

	token := ""
	stored, err := secrets.GetToken()
	if err == nil && stored != "" && a.yes("Use the Notion token stored in the Keychain?") {
		token = stored
	}
	if token == "" {
		if a.tty {
			fmt.Print("Notion personal access token (input hidden): ")
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err != nil {
				return err
			}
			token = string(b)
		} else {
			token, _ = a.in.ReadString('\n')
		}
		token = strings.TrimSpace(token)
	}
	if token == "" {
		return errors.New("no token given")
	}

	client := notion.New(token)
	me, err := client.Me(ctx)
	if err != nil {
		return fmt.Errorf("could not verify the token: %w", err)
	}
	person, ok := notion.Person(me)
	if !ok {
		id := a.line("The token belongs to a bot without an owner. Your Notion user ID", cfg.Notion.Me)
		if _, ok := notion.ParseID(id); !ok {
			return errors.New("no user ID given")
		}
		person = notion.User{ID: id}
	}
	fmt.Printf("Token OK — you are %s.\n", outTitle.Render(orDash(person.Name)))

	if dataSource == "" {
		dataSource = a.line("Task data source (ID, database ID or URL)", cfg.Notion.DataSourceID)
	}
	ds, err := findDataSource(ctx, client, dataSource)
	if err != nil {
		return err
	}
	m := schema.AutoMap(ds)
	if err := askPeople(a, &m); err != nil {
		return err
	}
	cfg.Notion = config.Notion{DataSourceID: ds.ID, Me: person.ID}
	cfg.Properties, cfg.Status = m.Props, m.Status
	s, err := schema.Resolve(cfg, ds)
	if err != nil {
		return err
	}

	fmt.Printf("\nData source %s\n", outTitle.Render(ds.Name()))
	w := newTable(os.Stdout)
	row := func(k string, p schema.Prop) {
		v := outMuted.Render("—")
		if p.ID != "" {
			v = p.Name
		}
		fmt.Fprintf(w, "  %s\t%s\n", outHead.Render(k), v)
	}
	row("title", s.Title)
	row("status", s.Status)
	row("assignee", s.Assignee)
	row("lead", s.Lead)
	row("due", s.Due)
	row("prio", s.Prio)
	row("project", s.Project)
	row("figma", s.Figma)
	row("drive", s.Drive)
	def, _ := s.StatusByID(s.DefaultNew)
	done, _ := s.StatusByID(s.Done)
	fmt.Fprintf(w, "  %s\t%s\n", outHead.Render("new tasks"), def.Label())
	fmt.Fprintf(w, "  %s\t%s\n", outHead.Render("done"), done.Label())
	w.Flush()
	fmt.Println()
	if !a.yes("Save this?") {
		return errors.New("nothing saved")
	}
	if token != stored {
		if err := secrets.SetToken(token); err != nil {
			return err
		}
	}
	m.Names.Me = person.Name
	if err := config.Save(cfg, m.Names); err != nil {
		return err
	}
	fmt.Printf("Saved %s. Token in the Keychain.\nTry `skuld ls` or just `skuld`.\n", config.Path())
	return nil
}

// findDataSource accepts a data source ID, or a database ID/URL (then its first data source).
func findDataSource(ctx context.Context, c *notion.Client, ref string) (notion.DataSource, error) {
	id, ok := notion.ParseID(ref)
	if !ok {
		return notion.DataSource{}, fmt.Errorf("%q is not a Notion ID or URL", ref)
	}
	ds, err := c.DataSource(ctx, id)
	if err == nil {
		return ds, nil
	}
	if !notion.IsStatus(err, 404) && !notion.IsStatus(err, 400) {
		return ds, err
	}
	ids, derr := c.Database(ctx, id)
	if derr != nil || len(ids) == 0 {
		return ds, fmt.Errorf("no data source or database %s visible to the token: %w", id, err)
	}
	return c.DataSource(ctx, ids[0])
}

// askPeople resolves which people property is the assignee and which the lead, if the names
// didn't make it clear.
func askPeople(a asker, m *schema.Mapping) error {
	if len(m.People) == 0 {
		return errors.New("the data source has no people property to find your tasks by")
	}
	names := make([]string, len(m.People))
	for i, p := range m.People {
		names[i] = p.Name
	}
	if m.Props.Assignee == "" {
		i, err := a.choose("Which people property holds the assignee (\"my tasks\")?", names, false)
		if err != nil {
			return err
		}
		m.Props.Assignee = m.People[i].ID
	}
	if m.Props.Lead == "" && len(m.People) > 1 && a.tty {
		i, err := a.choose("Which people property holds the project lead?", names, true)
		if err != nil {
			return err
		}
		if i >= 0 && m.People[i].ID != m.Props.Assignee {
			m.Props.Lead = m.People[i].ID
		}
	}
	return nil
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func logoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Remove the Notion token from the Keychain",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := secrets.DeleteToken(); err != nil {
				return err
			}
			fmt.Println("Token removed from the Keychain.")
			return nil
		},
	}
}
