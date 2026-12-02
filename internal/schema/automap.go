package schema

import (
	"regexp"
	"sort"

	"github.com/k1tesurfen/skuld/internal/config"
	"github.com/k1tesurfen/skuld/internal/notion"
)

// Mapping is the result of AutoMap: a proposal for the [properties] and [status] config, plus
// what `skuld login` has to ask when the guess is ambiguous.
type Mapping struct {
	Props  config.Properties
	Status config.Status
	// People lists all people properties; if there are more than two, login asks.
	People []Prop
	// Names maps property and option IDs to display names (for the config comments).
	Names config.Names
}

var (
	reAssignee = regexp.MustCompile(`(?i)zust|assign|owner|verantw|bearbeit`)
	reLead     = regexp.MustCompile(`(?i)leit|lead|manager|\bpl\b`)
	reDue      = regexp.MustCompile(`(?i)bis|due|deadline|frist|termin|datum|date`)
	rePrio     = regexp.MustCompile(`(?i)prio`)
	reProject  = regexp.MustCompile(`(?i)projekt|project|kunde|client|customer`)
	reFigma    = regexp.MustCompile(`(?i)figma`)
	reDrive    = regexp.MustCompile(`(?i)drive`)
)

// AutoMap guesses the mapping from the property types and names of a data source.
func AutoMap(ds notion.DataSource) Mapping {
	var props []Prop
	for name, p := range ds.Properties {
		props = append(props, Prop{ID: p.ID, Name: name, Type: p.Type})
	}
	sort.Slice(props, func(i, j int) bool { return props[i].Name < props[j].Name })
	m := Mapping{Names: config.Names{DataSource: ds.Name(), Properties: map[string]string{}, Options: map[string]string{}}}
	for _, p := range props {
		m.Names.Properties[p.ID] = p.Name
	}
	pick := func(typ string, re *regexp.Regexp, fallback bool, taken ...string) string {
		var first string
		for _, p := range props {
			if p.Type != typ || contains(taken, p.ID) {
				continue
			}
			if re != nil && re.MatchString(p.Name) {
				return p.ID
			}
			if first == "" {
				first = p.ID
			}
		}
		if fallback {
			return first
		}
		return ""
	}
	m.Props.Title = pick("title", nil, true)
	m.Props.Status = pick("status", nil, true)
	for _, p := range props {
		if p.Type == "people" {
			m.People = append(m.People, p)
		}
	}
	m.Props.Assignee = pick("people", reAssignee, len(m.People) == 1)
	m.Props.Lead = pick("people", reLead, false, m.Props.Assignee)
	if m.Props.Assignee == "" && len(m.People) == 2 && m.Props.Lead != "" {
		m.Props.Assignee = pick("people", nil, true, m.Props.Lead)
	}
	m.Props.Due = pick("date", reDue, true)
	m.Props.Prio = pick("select", rePrio, false)
	m.Props.Project = pick("relation", reProject, false)
	m.Props.Figma = pick("relation", reFigma, false)
	m.Props.Drive = pick("relation", reDrive, false)

	for _, p := range ds.Properties {
		if p.ID != m.Props.Status || p.Status == nil {
			continue
		}
		for _, o := range p.Status.Options {
			m.Names.Options[o.ID] = o.Name
			if o.Name == p.Status.DefaultOption {
				m.Status.DefaultNew = o.ID
			}
		}
		for _, o := range statusOptions(p) {
			if m.Status.DefaultNew == "" && o.Kind == KindTodo {
				m.Status.DefaultNew = o.ID
			}
			if m.Status.Done == "" && o.Kind == KindDone {
				m.Status.Done = o.ID
			}
		}
	}
	return m
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
