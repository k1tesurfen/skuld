package notion

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// DecodeID URL-decodes a property ID as returned by the API ("MW%7DA" → "MW}A").
func DecodeID(id string) string {
	if d, err := url.PathUnescape(id); err == nil {
		return d
	}
	return id
}

// User is a Notion user (person or bot). Query results often carry only object and id.
type User struct {
	Object string  `json:"object,omitempty"`
	ID     string  `json:"id"`
	Name   string  `json:"name,omitempty"`
	Type   string  `json:"type,omitempty"`
	Bot    *BotRef `json:"bot,omitempty"`
}

// BotRef is the bot part of a user; for a personal access token the owner is the person.
type BotRef struct {
	Owner struct {
		Type string `json:"type"`
		User *User  `json:"user,omitempty"`
	} `json:"owner"`
	WorkspaceName string `json:"workspace_name,omitempty"`
}

// RichText is one piece of rich text.
type RichText struct {
	Type        string          `json:"type"`
	PlainText   string          `json:"plain_text"`
	Href        string          `json:"href,omitempty"`
	Annotations Annotations     `json:"annotations"`
	Text        *TextContent    `json:"text,omitempty"`
	Mention     json.RawMessage `json:"mention,omitempty"`
}

// TextContent is the text of a rich text piece of type "text".
type TextContent struct {
	Content string `json:"content"`
	Link    *struct {
		URL string `json:"url"`
	} `json:"link,omitempty"`
}

// Annotations are the inline styles of a rich text piece.
type Annotations struct {
	Bold          bool   `json:"bold"`
	Italic        bool   `json:"italic"`
	Strikethrough bool   `json:"strikethrough"`
	Underline     bool   `json:"underline"`
	Code          bool   `json:"code"`
	Color         string `json:"color,omitempty"`
}

// Plain joins the plain text of rich text pieces.
func Plain(rt []RichText) string {
	var b strings.Builder
	for _, t := range rt {
		b.WriteString(t.PlainText)
	}
	return b.String()
}

// TextInput builds rich text input from a string, split into pieces of at most 2000 characters
// (the API limit per piece).
func TextInput(s string) []map[string]any {
	out := []map[string]any{}
	r := []rune(s)
	for len(r) > 0 {
		n := min(len(r), 2000)
		out = append(out, map[string]any{"type": "text", "text": map[string]any{"content": string(r[:n])}})
		r = r[n:]
	}
	return out
}

// Option is a status or select option.
type Option struct {
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Color string `json:"color,omitempty"`
}

// Group is a status group (To-do, In progress, Complete) with its option IDs.
type Group struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Color     string   `json:"color"`
	OptionIDs []string `json:"option_ids"`
}

// PropertySchema is one column of a data source.
type PropertySchema struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Status *struct {
		Options []Option `json:"options"`
		Groups  []Group  `json:"groups"`
		// DefaultOption is the name of the option new pages get.
		DefaultOption string `json:"default_option,omitempty"`
	} `json:"status,omitempty"`
	Select *struct {
		Options []Option `json:"options"`
	} `json:"select,omitempty"`
	Relation *struct {
		DataSourceID string `json:"data_source_id"`
		DatabaseID   string `json:"database_id"`
	} `json:"relation,omitempty"`
}

// UnmarshalJSON decodes the property and URL-decodes its ID.
func (p *PropertySchema) UnmarshalJSON(data []byte) error {
	type raw PropertySchema
	if err := json.Unmarshal(data, (*raw)(p)); err != nil {
		return err
	}
	p.ID = DecodeID(p.ID)
	return nil
}

// DataSource is the schema of a data source.
type DataSource struct {
	ID         string                    `json:"id"`
	Title      []RichText                `json:"title"`
	Properties map[string]PropertySchema `json:"properties"`
}

// Name returns the data source's title.
func (d DataSource) Name() string { return Plain(d.Title) }

// Date is a date property value. Start is "2026-12-12" or a full timestamp.
type Date struct {
	Start    string  `json:"start"`
	End      *string `json:"end,omitempty"`
	TimeZone *string `json:"time_zone,omitempty"`
}

// Ref is a reference by ID (relation entries).
type Ref struct {
	ID string `json:"id"`
}

// PropertyValue is a property of a page.
type PropertyValue struct {
	ID             string     `json:"id"`
	Type           string     `json:"type"`
	Title          []RichText `json:"title,omitempty"`
	RichText       []RichText `json:"rich_text,omitempty"`
	Status         *Option    `json:"status,omitempty"`
	Select         *Option    `json:"select,omitempty"`
	People         []User     `json:"people,omitempty"`
	Date           *Date      `json:"date,omitempty"`
	Relation       []Ref      `json:"relation,omitempty"`
	Checkbox       bool       `json:"checkbox,omitempty"`
	LastEditedBy   *User      `json:"last_edited_by,omitempty"`
	LastEditedTime string     `json:"last_edited_time,omitempty"`
}

// UnmarshalJSON decodes the value and URL-decodes its ID.
func (p *PropertyValue) UnmarshalJSON(data []byte) error {
	type raw PropertyValue
	if err := json.Unmarshal(data, (*raw)(p)); err != nil {
		return err
	}
	p.ID = DecodeID(p.ID)
	return nil
}

// Page is a page (a row of a data source).
type Page struct {
	Object         string                   `json:"object"`
	ID             string                   `json:"id"`
	URL            string                   `json:"url"`
	CreatedTime    time.Time                `json:"created_time"`
	LastEditedTime time.Time                `json:"last_edited_time"`
	CreatedBy      User                     `json:"created_by"`
	LastEditedBy   User                     `json:"last_edited_by"`
	InTrash        bool                     `json:"in_trash"`
	Archived       bool                     `json:"archived"`
	Properties     map[string]PropertyValue `json:"properties"`
}

// Prop returns the property with the given (decoded) ID and its name.
func (p Page) Prop(id string) (PropertyValue, string, bool) {
	for name, v := range p.Properties {
		if v.ID == id {
			return v, name, true
		}
	}
	return PropertyValue{}, "", false
}

// Title returns the page's title (the property of type title).
func (p Page) Title() string {
	for _, v := range p.Properties {
		if v.Type == "title" {
			return Plain(v.Title)
		}
	}
	return ""
}

// Block is a content block. The type-specific part is decoded into Content; Children are
// filled by the caller for blocks with HasChildren.
type Block struct {
	ID             string       `json:"id"`
	Type           string       `json:"type"`
	HasChildren    bool         `json:"has_children"`
	LastEditedTime time.Time    `json:"last_edited_time"`
	Content        BlockContent `json:"-"`
	Children       []Block      `json:"children,omitempty"`
}

// BlockContent is the union of the type-specific fields skuld renders.
type BlockContent struct {
	RichText   []RichText   `json:"rich_text,omitempty"`
	Checked    bool         `json:"checked,omitempty"`
	Language   string       `json:"language,omitempty"`
	Caption    []RichText   `json:"caption,omitempty"`
	Icon       *Icon        `json:"icon,omitempty"`
	Title      string       `json:"title,omitempty"`      // child_page, child_database
	URL        string       `json:"url,omitempty"`        // bookmark, embed, link_preview
	Expression string       `json:"expression,omitempty"` // equation
	Name       string       `json:"name,omitempty"`       // file name
	Cells      [][]RichText `json:"cells,omitempty"`      // table_row
	FileType   string       `json:"type,omitempty"`       // file | external (media blocks)
	File       *struct {
		URL string `json:"url"`
	} `json:"file,omitempty"`
	External *struct {
		URL string `json:"url"`
	} `json:"external,omitempty"`
}

// Icon is a page/callout icon.
type Icon struct {
	Type  string `json:"type"`
	Emoji string `json:"emoji,omitempty"`
}

type blockJSON struct {
	ID             string    `json:"id"`
	Type           string    `json:"type"`
	HasChildren    bool      `json:"has_children"`
	LastEditedTime time.Time `json:"last_edited_time"`
	Children       []Block   `json:"children,omitempty"`
}

// UnmarshalJSON decodes a block from the API (content under the key named by type) or from the
// cache (content under "content").
func (b *Block) UnmarshalJSON(data []byte) error {
	var j blockJSON
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}
	*b = Block{ID: j.ID, Type: j.Type, HasChildren: j.HasChildren, LastEditedTime: j.LastEditedTime, Children: j.Children}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(data, &all); err != nil {
		return err
	}
	raw, ok := all["content"]
	if !ok {
		raw, ok = all[j.Type]
	}
	if ok && len(raw) > 0 && raw[0] == '{' {
		return json.Unmarshal(raw, &b.Content)
	}
	return nil
}

// MarshalJSON writes the cache form (content under "content").
func (b Block) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		blockJSON
		Content BlockContent `json:"content"`
	}{blockJSON{b.ID, b.Type, b.HasChildren, b.LastEditedTime, b.Children}, b.Content})
}

// Plain returns the block's text.
func (b Block) Plain() string { return Plain(b.Content.RichText) }

// Label is the option's name without emoji (see NoEmoji), for display. Filters still need Name.
func (o Option) Label() string { return NoEmoji(o.Name) }

// NoEmoji drops emoji from s ("🚧 In Arbeit" → "In Arbeit") and tidies the spaces left behind.
// Go has no Emoji property, so it drops pictographic symbols (So from U+2000 up, which keeps
// © and °) plus the joiners, variation selectors, keycaps, skin tones and tags emoji are built from.
func NoEmoji(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0x200D, r == 0x20E3, r >= 0xFE00 && r <= 0xFE0F, r >= 0x1F3FB && r <= 0x1F3FF,
			r >= 0xE0020 && r <= 0xE007F, unicode.Is(unicode.So, r) && r >= 0x2000:
			continue
		}
		b.WriteRune(r)
	}
	if out := strings.Join(strings.Fields(b.String()), " "); out != "" {
		return out
	}
	return s // nothing but emoji: better than an empty label
}
