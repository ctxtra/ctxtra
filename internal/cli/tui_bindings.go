package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/edit"
	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// bindingsData is the app's Bindings part of the snapshot: each binding of
// the config as written, and what it adds in a session where its conditions
// hold, as doctor checks it. It reads local files only.
func (b tuiBackend) bindingsData(env *resolve.Env) tui.BindingsData {
	usedBy := map[string][]tui.Line{}
	for _, cs := range env.Catalog.Sources() {
		for _, name := range env.Config.SourceUses(cs.Name).Bindings {
			usedBy[name] = append(usedBy[name], tui.NewLine(cs.Name))
		}
	}
	var ed *config.Editor
	if data, err := os.ReadFile(env.Path); err == nil {
		ed, _ = config.NewEditor(data)
	}
	var out tui.BindingsData
	for _, cb := range env.Config.Bindings {
		// A name the config can't use is kept as written: escaped.
		r := tui.Binding{Name: tui.NewLine(cb.Name).String(), Broken: cb.Broken(), Sources: usedBy[cb.Name], Where: whereRows(env, cb)}
		switch text, err := bindingText(ed, cb.Name); {
		case err != nil:
			r.NoYAML = tui.NewLine(err.Error())
		default:
			r.YAML, r.Removal = tui.NewText(text), tui.BindingRemoval{YAML: tui.NewText(text), Token: text}
			if body, err := ed.BindingBody(cb.Name); err == nil {
				r.Edit = &tui.BindingEdit{Body: body, Token: text}
			}
		}
		var errs []string
		for _, e := range cb.Errs {
			errs = append(errs, (&catalog.Error{File: env.Path, Err: e}).Error())
		}
		res := env.Alone(cb, resolve.Input{Dir: b.dir})
		errs = append(errs, errorTexts(res.Errors)...)
		// An error found while resolving can leave out the whole binding,
		// such as a ! repo set that can't be read.
		for _, e := range res.Errors {
			if e.Err.Out() == yamlx.OutPart && e.Err.Part == (yamlx.Part{Kind: "binding", Name: cb.Name}) {
				r.Broken = true
			}
		}
		for _, t := range res.Trace {
			if t.Reason != "" {
				r.Broken = true
				errs = append(errs, "the binding is left out: "+t.Reason)
			}
			for _, u := range t.Unavailable {
				errs = append(errs, fmt.Sprintf("source %s can't be used here: %s", u, env.Catalog.Source(u).Why))
			}
		}
		for _, h := range res.Dropped {
			errs = append(errs, fmt.Sprintf("%s is left out: over %s", fileName(h), h.Over))
		}
		for _, e := range errs {
			l := tui.NewLine(fix.WithoutCommand(e))
			if !slices.Contains(r.Errors, l) {
				r.Errors = append(r.Errors, l)
			}
		}
		if r.Broken {
			// A binding that an error leaves out adds nothing.
			res.Files, res.Dropped, res.Skills, res.MCPServers, res.MCPConflicts = nil, nil, nil, nil, nil
		}
		for _, c := range res.MCPConflicts {
			r.Warnings = append(r.Warnings, tui.NewLine(c.Notice()))
		}
		for _, h := range slices.Concat(res.Files, res.Dropped) {
			r.Files = append(r.Files, tui.BindingItem{Name: tui.NewLine(fileName(h)), Source: tui.NewLine(h.Source)})
		}
		for _, h := range res.Skills {
			r.Skills = append(r.Skills, tui.BindingItem{Name: tui.NewLine(h.Name), Source: tui.NewLine(h.Source)})
		}
		for _, s := range res.MCPServers {
			it := tui.BindingItem{Name: tui.NewLine(s.ID), Source: tui.NewLine(s.Source)}
			if s.Unapproved != "" {
				it.Note = tui.NewLine("not approved")
			}
			r.Servers = append(r.Servers, it)
		}
		out.Bindings = append(out.Bindings, r)
	}
	return out
}

// bindingText is binding name as the config has it, for the card and the
// remove dialog.
func bindingText(ed *config.Editor, name string) (string, error) {
	switch {
	case ed == nil:
		return "", errors.New("the config can't be read")
	case name == "":
		return "", errors.New("it has no name")
	}
	return ed.Text(config.Bindings, name)
}

// fileName is a file as Context names it: its path in its source, or on
// disk with ~.
func fileName(h resolve.Hit) string {
	if h.Source != "" {
		return h.SourcePath
	}
	return paths.Tilde(h.Path)
}

// whereRows are the conditions of b, one row per entry, with the entries of
// the repo sets it links to.
func whereRows(env *resolve.Env, b *config.Binding) []tui.WhereRow {
	var out []tui.WhereRow
	add := func(key string, depth int, e config.Entry) {
		out = append(out, tui.WhereRow{Key: key, Text: tui.NewLine(strings.TrimPrefix(e.Text, "!")), Not: e.Not, Depth: depth})
	}
	repo := func(depth int, r config.RepoEntry) {
		out = append(out, tui.WhereRow{Key: "repos", Text: tui.NewLine(strings.TrimPrefix(r.Text, "!")), Not: r.Not, Depth: depth})
		for _, s := range r.Subdirs {
			out = append(out, tui.WhereRow{Key: "repos", Text: tui.NewLine("folder " + strings.TrimPrefix(s.Text, "!")), Not: s.Not, Depth: depth + 1})
		}
	}
	if l := b.Location; l != nil {
		for _, e := range l.Dirs {
			add("folders", 0, e)
		}
		for _, r := range l.Repos {
			repo(0, r)
		}
		for _, e := range l.RepoSets {
			out = append(out, tui.WhereRow{Key: "repos", Text: tui.NewLine("repo set " + strings.TrimPrefix(e.Text, "!")), Not: e.Not})
			if e.Err != nil {
				continue
			}
			if set, err := env.Catalog.RepoSet(e); err == nil {
				for _, r := range set.Entries {
					repo(1, r)
				}
			}
		}
	}
	for _, e := range b.Profiles {
		add("profiles", 0, e)
	}
	for _, e := range b.Agents {
		add("agents", 0, e)
	}
	return out
}

// errBindingChanged stops a remove or an edit whose binding changed since
// the app showed it.
var errBindingChanged = errors.New("the binding changed")

// RemoveBinding removes binding name, as binding remove does, when its
// text under the config's lock is still the one r shows; otherwise it
// removes nothing and returns the binding as it is now.
func (b tuiBackend) RemoveBinding(_ context.Context, name string, r *tui.BindingRemoval) (*tui.BindingRemoval, error) {
	var out bytes.Buffer
	s := newSources(IO{In: strings.NewReader(""), Out: &out, Err: &out})
	var fresh *tui.BindingRemoval
	err := s.write(func(tx *edit.Tx) error {
		text, err := tx.Config.Text(config.Bindings, name)
		if err != nil {
			return err
		}
		if text != r.Token {
			fresh = &tui.BindingRemoval{YAML: tui.NewText(text), Token: text}
			return errBindingChanged
		}
		return tx.Config.Remove(config.Bindings, name)
	})
	if fresh != nil {
		return fresh, nil
	}
	return nil, err
}

// RenameBinding gives binding name the name to, as binding rename does.
func (b tuiBackend) RenameBinding(_ context.Context, name, to string) error {
	var out bytes.Buffer
	s := newSources(IO{In: strings.NewReader(""), Out: &out, Err: &out})
	return s.write(func(tx *edit.Tx) error { return renameBinding(tx.Config, name, to) })
}

// EditBinding writes body as the YAML of binding name, with the checks of
// binding add --replace, when its text under the config's lock is still the
// one was has; otherwise it writes nothing and returns the binding as it is
// now.
func (b tuiBackend) EditBinding(_ context.Context, name, body string, was *tui.BindingEdit) (*tui.BindingEdit, error) {
	var out bytes.Buffer
	s := newSources(IO{In: strings.NewReader(""), Out: &out, Err: &out})
	var fresh *tui.BindingEdit
	err := s.write(func(tx *edit.Tx) error {
		text, err := tx.Config.Text(config.Bindings, name)
		if err != nil {
			return err
		}
		if text != was.Token {
			now, err := tx.Config.BindingBody(name)
			if err != nil {
				return err
			}
			fresh = &tui.BindingEdit{Body: now, Token: text}
			return errBindingChanged
		}
		if err := tx.Config.ReplaceBindingBody(name, body); err != nil {
			return err
		}
		_, _, err = checkBinding(s.file, tx.Config.Bytes(), name)
		return err
	})
	if fresh != nil {
		return fresh, nil
	}
	return nil, err
}

// BindingDiff is the change from the YAML old to new, line by line.
func (b tuiBackend) BindingDiff(old, new string) []tui.DefLine {
	// The text as it is, not as it is shown: a tab isn't spaces.
	split := func(s string) []string {
		return strings.Split(strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), "\n")
	}
	var out []tui.DefLine
	for _, l := range definitionDiffLines(split(old), split(new)) {
		out = append(out, tui.DefLine{Op: l.op, Text: tui.NewLine(l.text)})
	}
	return out
}
