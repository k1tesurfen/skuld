package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/huh"

	"github.com/k1tesurfen/skuld/internal/config"
	"github.com/k1tesurfen/skuld/internal/notion"
	"github.com/k1tesurfen/skuld/internal/secrets"
	"github.com/k1tesurfen/skuld/internal/store"
	"github.com/k1tesurfen/skuld/internal/tasks"
)

// newService builds the task service; replaced in tests.
var newService = defaultService

// defaultService builds the task service for the logged-in user.
func defaultService() (*tasks.Service, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if !cfg.LoggedIn() {
		return nil, tasks.ErrNotLoggedIn
	}
	token, err := secrets.GetToken()
	if err != nil {
		return nil, err
	}
	return &tasks.Service{Cfg: cfg, API: notion.New(token), Store: store.New(), Now: time.Now}, nil
}

// localService is a service without a token: it can only read cache and state (no network,
// no Keychain access). Used by `skuld now` and shell completion. Replaced in tests.
var localService = func() (*tasks.Service, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if !cfg.LoggedIn() {
		return nil, tasks.ErrNotLoggedIn
	}
	return &tasks.Service{Cfg: cfg, Store: store.New(), Now: time.Now}, nil
}

// view returns the current view: refreshed from Notion, or the cache (with a warning on stderr)
// when Notion is unreachable and there is a cache.
func view(ctx context.Context, svc *tasks.Service) (tasks.View, error) {
	v, err := svc.Refresh(ctx, false)
	if err == nil {
		return v, nil
	}
	if notion.IsUnreachable(err) {
		if cached, cerr := svc.View(); cerr == nil && cached.Schema != nil {
			fmt.Fprintln(os.Stderr, outWarn.Render("Offline — showing the cache from "+cached.OpenAt.Local().Format("Mon 15:04")+"."))
			return cached, nil
		}
	}
	return v, err
}

// resolve finds the task a reference means (see tasks.View.Resolve). The cache is tried first;
// if it doesn't know the reference, the list is refreshed. With several matches a picker opens
// (terminal) or the candidates are listed (pipe). The task is then read fresh from Notion, so
// writes and undo hints start from its current values.
func resolve(ctx context.Context, svc *tasks.Service, ref string) (tasks.Task, error) {
	v, err := svc.View()
	if err != nil {
		return tasks.Task{}, err
	}
	m, err := v.Resolve(ref)
	if err != nil || len(m.Candidates) > 0 || v.OpenAt.IsZero() {
		if v, err = svc.Refresh(ctx, false); err != nil {
			return tasks.Task{}, err
		}
		if m, err = v.Resolve(ref); err != nil {
			return tasks.Task{}, err
		}
	}
	if len(m.Candidates) > 0 {
		id, err := pick(v, ref, m.Candidates)
		if err != nil {
			return tasks.Task{}, err
		}
		m.ID = id
	}
	return svc.Fetch(ctx, m.ID)
}

func pick(v tasks.View, ref string, cands []tasks.Task) (string, error) {
	if !isTTY() || flags.json {
		var b strings.Builder
		fmt.Fprintf(&b, "%q matches %d tasks — use a word:", ref, len(cands))
		for _, t := range cands {
			fmt.Fprintf(&b, "\n  %-7s %s", v.Handles.Word(t.ID), t.Title)
		}
		return "", errors.New(b.String())
	}
	var opts []huh.Option[string]
	for _, t := range cands {
		label := t.Title
		if w := v.Handles.Word(t.ID); w != "" {
			label = w + "  " + t.Title
		}
		opts = append(opts, huh.NewOption(label, t.ID))
	}
	var id string
	err := huh.NewSelect[string]().Title(fmt.Sprintf("%q matches %d tasks", ref, len(cands))).Options(opts...).Value(&id).Run()
	return id, err
}
