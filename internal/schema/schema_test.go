package schema_test

import (
	"context"
	"strings"
	"testing"

	"github.com/k1tesurfen/skuld/internal/fakenotion"
	"github.com/k1tesurfen/skuld/internal/schema"
)

func resolved(t *testing.T) schema.Schema {
	t.Helper()
	fake := fakenotion.New(t)
	ds, err := fake.Client().DataSource(context.Background(), fakenotion.TasksDS)
	if err != nil {
		t.Fatal(err)
	}
	s, err := schema.Resolve(fakenotion.Config(), ds)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestResolveDecodesIDsAndGroups(t *testing.T) {
	s := resolved(t)
	if s.Assignee.Name != "zuständig" || s.Project.Name != "Kunde / Projekt" || s.ProjectsDS != fakenotion.ProjectsDS {
		t.Errorf("props: %+v / %+v / %q", s.Assignee, s.Project, s.ProjectsDS)
	}
	kinds := map[string]schema.Kind{}
	for _, o := range s.Statuses {
		kinds[o.ID] = o.Kind
	}
	if kinds[fakenotion.OptOpen] != schema.KindTodo || kinds[fakenotion.OptReview] != schema.KindProgress || kinds[fakenotion.OptDone] != schema.KindDone {
		t.Errorf("kinds %v", kinds)
	}
	if ids := s.CompleteIDs(); len(ids) != 1 || ids[0] != fakenotion.OptDone {
		t.Errorf("complete %v", ids)
	}
}

func TestResolveReportsBadMapping(t *testing.T) {
	fake := fakenotion.New(t)
	ds, _ := fake.Client().DataSource(context.Background(), fakenotion.TasksDS)
	c := fakenotion.Config()
	c.Properties.Assignee = fakenotion.PropDue // a date, not people
	c.Properties.Prio = "gone"
	c.Status.Done = fakenotion.OptOpen
	_, err := schema.Resolve(c, ds)
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{"properties.assignee", "properties.prio", "status.done"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
}

func TestAutoMap(t *testing.T) {
	fake := fakenotion.New(t)
	ds, _ := fake.Client().DataSource(context.Background(), fakenotion.TasksDS)
	m := schema.AutoMap(ds)
	want := fakenotion.Config()
	want.Properties.Figma, want.Properties.Drive = "", ""
	if m.Props != want.Properties {
		t.Errorf("props\n got %+v\nwant %+v", m.Props, want.Properties)
	}
	if m.Status != want.Status {
		t.Errorf("status %+v", m.Status)
	}
}

func TestMatchStatus(t *testing.T) {
	s := resolved(t)
	cases := map[string]string{
		"arbeit": fakenotion.OptWorking, "In Arbeit": fakenotion.OptWorking, "feedback": fakenotion.OptFeedback,
		"review": fakenotion.OptReview, "offen": fakenotion.OptOpen, "erledigt": fakenotion.OptDone,
		"done": fakenotion.OptDone, "vorl": fakenotion.OptTentative,
	}
	for q, want := range cases {
		got := s.MatchStatus(q)
		if len(got) != 1 || got[0].ID != want {
			t.Errorf("MatchStatus(%q) = %+v, want %s", q, got, want)
		}
	}
	if got := s.MatchStatus("xyzzy"); len(got) != 0 {
		t.Errorf("nonsense matched %+v", got)
	}
}

func TestMyTasksFilter(t *testing.T) {
	s := resolved(t)
	f := s.MyTasksFilter("me", false).(map[string]any)["and"].([]any)
	if len(f) != 2 {
		t.Fatalf("filter %+v", f)
	}
	st := f[1].(map[string]any)["status"].(map[string]any)
	if st["does_not_equal"] != "Erledigt ✔️" {
		t.Errorf("status filter %+v", st)
	}
	if all := s.MyTasksFilter("me", true).(map[string]any)["and"].([]any); len(all) != 1 {
		t.Errorf("with done: %+v", all)
	}
}
