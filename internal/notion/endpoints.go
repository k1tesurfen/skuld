package notion

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// Me returns the user behind the token. For a personal access token this is a bot whose
// owner is the person (see MeOwner).
func (c *Client) Me(ctx context.Context) (User, error) {
	var u User
	err := c.do(ctx, http.MethodGet, "/users/me", nil, &u)
	return u, err
}

// Person returns the human behind u: u itself for a person, the owning user for a bot.
func Person(u User) (User, bool) {
	if u.Type == "person" {
		return u, true
	}
	if u.Bot != nil && u.Bot.Owner.User != nil {
		return *u.Bot.Owner.User, true
	}
	return User{}, false
}

// DataSource returns the schema of a data source.
func (c *Client) DataSource(ctx context.Context, id string) (DataSource, error) {
	var d DataSource
	err := c.do(ctx, http.MethodGet, "/data_sources/"+url.PathEscape(id), nil, &d)
	return d, err
}

// Query is the body of a data source query.
type Query struct {
	Filter      any    `json:"filter,omitempty"`
	Sorts       []any  `json:"sorts,omitempty"`
	PageSize    int    `json:"page_size,omitempty"`
	StartCursor string `json:"start_cursor,omitempty"`
}

type pageList struct {
	Results    []Page `json:"results"`
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor"`
}

// QueryOnce returns one page of results (at most q.PageSize).
func (c *Client) QueryOnce(ctx context.Context, dataSource string, q Query) ([]Page, error) {
	if q.PageSize == 0 {
		q.PageSize = 100
	}
	var l pageList
	err := c.do(ctx, http.MethodPost, "/data_sources/"+url.PathEscape(dataSource)+"/query", q, &l)
	return l.Results, err
}

// QueryAll returns all results, following the cursor. filterProps (optional, decoded property
// IDs) limits the returned properties.
func (c *Client) QueryAll(ctx context.Context, dataSource string, q Query, filterProps ...string) ([]Page, error) {
	path := "/data_sources/" + url.PathEscape(dataSource) + "/query"
	if len(filterProps) > 0 {
		v := url.Values{}
		for _, p := range filterProps {
			v.Add("filter_properties[]", p)
		}
		path += "?" + v.Encode()
	}
	q.PageSize = 100
	var all []Page
	for {
		var l pageList
		if err := c.do(ctx, http.MethodPost, path, q, &l); err != nil {
			return nil, err
		}
		all = append(all, l.Results...)
		if !l.HasMore || l.NextCursor == "" {
			return all, nil
		}
		q.StartCursor = l.NextCursor
	}
}

// Page returns one page.
func (c *Client) Page(ctx context.Context, id string) (Page, error) {
	var p Page
	err := c.do(ctx, http.MethodGet, "/pages/"+url.PathEscape(id), nil, &p)
	return p, err
}

// UpdatePage sets properties (keyed by property ID) and returns the updated page.
func (c *Client) UpdatePage(ctx context.Context, id string, props map[string]any) (Page, error) {
	var p Page
	err := c.do(ctx, http.MethodPatch, "/pages/"+url.PathEscape(id), map[string]any{"properties": props}, &p)
	return p, err
}

// SetTrash moves a page to the trash (true) or restores it (false).
func (c *Client) SetTrash(ctx context.Context, id string, trash bool) (Page, error) {
	var p Page
	err := c.do(ctx, http.MethodPatch, "/pages/"+url.PathEscape(id), map[string]any{"in_trash": trash}, &p)
	return p, err
}

// CreatePage creates a page in a data source.
func (c *Client) CreatePage(ctx context.Context, dataSource string, props map[string]any) (Page, error) {
	var p Page
	body := map[string]any{
		"parent":     map[string]any{"type": "data_source_id", "data_source_id": dataSource},
		"properties": props,
	}
	err := c.do(ctx, http.MethodPost, "/pages", body, &p)
	return p, err
}

type blockList struct {
	Results    []Block `json:"results"`
	HasMore    bool    `json:"has_more"`
	NextCursor string  `json:"next_cursor"`
}

// Children returns all direct children of a block or page.
func (c *Client) Children(ctx context.Context, id string) ([]Block, error) {
	var all []Block
	cursor := ""
	for {
		v := url.Values{"page_size": {"100"}}
		if cursor != "" {
			v.Set("start_cursor", cursor)
		}
		var l blockList
		if err := c.do(ctx, http.MethodGet, "/blocks/"+url.PathEscape(id)+"/children?"+v.Encode(), nil, &l); err != nil {
			return nil, err
		}
		all = append(all, l.Results...)
		if !l.HasMore || l.NextCursor == "" {
			return all, nil
		}
		cursor = l.NextCursor
	}
}

// Tree returns the children of id with nested children loaded up to depth levels.
func (c *Client) Tree(ctx context.Context, id string, depth int) ([]Block, error) {
	blocks, err := c.Children(ctx, id)
	if err != nil {
		return nil, err
	}
	if depth <= 1 {
		return blocks, nil
	}
	for i, b := range blocks {
		// Child pages and databases are separate pages: shown as a title only.
		if !b.HasChildren || b.Type == "child_page" || b.Type == "child_database" {
			continue
		}
		kids, err := c.Tree(ctx, b.ID, depth-1)
		if err != nil {
			return nil, err
		}
		blocks[i].Children = kids
	}
	return blocks, nil
}

// AppendParagraphs appends one paragraph block per entry to the end of a page.
func (c *Client) AppendParagraphs(ctx context.Context, id string, paragraphs []string) ([]Block, error) {
	var children []any
	for _, p := range paragraphs {
		children = append(children, map[string]any{
			"object": "block", "type": "paragraph",
			"paragraph": map[string]any{"rich_text": TextInput(p)},
		})
	}
	var l blockList
	err := c.do(ctx, http.MethodPatch, "/blocks/"+url.PathEscape(id)+"/children", map[string]any{"children": children}, &l)
	return l.Results, err
}

// SetToDo checks or unchecks a to_do block.
func (c *Client) SetToDo(ctx context.Context, id string, checked bool) (Block, error) {
	var b Block
	err := c.do(ctx, http.MethodPatch, "/blocks/"+url.PathEscape(id), map[string]any{"to_do": map[string]any{"checked": checked}}, &b)
	return b, err
}

// Database returns the data source IDs of a database (container of data sources).
func (c *Client) Database(ctx context.Context, id string) ([]string, error) {
	var d struct {
		DataSources []struct {
			ID string `json:"id"`
		} `json:"data_sources"`
	}
	if err := c.do(ctx, http.MethodGet, "/databases/"+url.PathEscape(id), nil, &d); err != nil {
		return nil, err
	}
	var ids []string
	for _, s := range d.DataSources {
		ids = append(ids, s.ID)
	}
	return ids, nil
}

var reID = regexp.MustCompile(`(?i)[0-9a-f]{8}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{12}`)

// ParseID extracts a page/database ID from an ID or a Notion URL and returns it in the dashed
// UUID form; ok is false if there is none.
func ParseID(s string) (string, bool) {
	all := reID.FindAllString(s, -1)
	if len(all) == 0 {
		return "", false
	}
	h := strings.ToLower(strings.ReplaceAll(all[len(all)-1], "-", ""))
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], true
}
