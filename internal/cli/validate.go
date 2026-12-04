package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/manifest"
	"github.com/ctxtra/ctxtra/internal/mcp/upstream"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// validateResult is the data of source validate --json.
type validateResult struct {
	Dir         string `json:"dir"`
	Collections int    `json:"collections_cnt"`
	Skills      int    `json:"skills_cnt"`
	MCPServers  int    `json:"mcp_servers_cnt"`
	RepoSets    int    `json:"repo_sets_cnt"`
}

// validateSource is source validate: it reads the manifest of the folder
// dir, a checkout of a source, and its collections, the way sessions read
// them from an accepted commit, and reports their mistakes. It reads no
// config and runs and fetches nothing. 1 when it finds an error.
func validateSource(stdio IO, dir string, asJSON bool) int {
	fail := func(err error) int { return failEnv(stdio, "source validate", asJSON, err) }
	if info, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return fail(fmt.Errorf("%s does not exist", paths.Tilde(dir)))
	} else if err != nil {
		return fail(err)
	} else if !info.IsDir() {
		return fail(fmt.Errorf("%s is not a folder", paths.Tilde(dir)))
	}
	file := filepath.Join(dir, manifest.FileName)
	noManifest := false
	switch st, err := fs.Stat(source.CheckoutFiles(dir), manifest.FileName); {
	case errors.Is(err, fs.ErrNotExist):
		// A source of skills needs no manifest: the search finds them.
		noManifest = true
	case err != nil:
		return fail(fmt.Errorf("%s: %w", manifest.FileName, err))
	case !st.Mode().IsRegular():
		return fail(fmt.Errorf("%s is not a regular file", manifest.FileName))
	}
	// One read, with the limits of sessions.
	top := paths.Real(dir)
	name := filepath.Base(top)
	cat := catalog.Checkout(name, top)
	m, merrs := cat.Manifest(cat.Source(name))
	if m == nil {
		m = &manifest.Manifest{}
	}
	var errs, warns []string
	for _, e := range merrs {
		errs = append(errs, e.Err.Error())
	}
	for _, e := range resolve.CheckCollections(cat, name) {
		errs = append(errs, e.Err.Error())
	}
	skills := 0
	if sm, err := cat.SkillMap(cat.Source(name)); sm != nil {
		skills = len(sm.Skills)
		// A manifest that can't be read has its own error.
		unread := sm.Declared && len(merrs) > 0 && strings.Contains(sm.Failed(), manifest.FileName+" can't be read")
		if err != nil && !unread {
			errs = append(errs, err.Error())
		}
		// A skill the manifest declares must work, and so must the source's
		// folders; a skill the search finds is a warning. The manifest's own
		// errors are reported once.
		for _, d := range sm.Diagnostics {
			switch {
			case d.Severity != skillmap.Warning || slices.ContainsFunc(merrs, func(me *catalog.Error) bool { return sameError(me.Err, d.Message) }):
			case sm.Declared || d.Dir == "" && d.Name == "":
				errs = append(errs, d.String())
			default:
				warns = append(warns, d.String())
			}
		}
	}
	if noManifest && skills == 0 {
		errs = append(errs, fmt.Sprintf("%s has no %s, and the search finds no skills in it", paths.Tilde(dir), manifest.FileName))
	}
	for _, s := range m.MCPServers {
		if !s.Broken() {
			warns = append(warns, secretNotes(s.Name, upstream.Server{Headers: s.Headers, Env: s.Env}, "manifest")...)
		}
	}
	if asJSON {
		writeJSON(stdio.Out, validateResult{dir, len(m.Collections), skills, len(m.MCPServers), len(m.RepoSets)},
			slices.Concat(diagnostics("error", errs), diagnostics("warning", warns)))
	} else {
		if noManifest {
			fmt.Fprintf(stdio.Out, "validated %s: no %s; %s found by the search\n", paths.Tilde(dir), manifest.FileName, plural(skills, "skill"))
		} else {
			fmt.Fprintf(stdio.Out, "validated %s: %s, %s, %s, %s\n", paths.Tilde(file), plural(len(m.Collections), "collection"),
				plural(skills, "skill"), plural(len(m.MCPServers), "MCP server"), plural(len(m.RepoSets), "repo set"))
		}
		for _, e := range errs {
			fmt.Fprintf(stdio.Out, "error: %s\n", e)
		}
		for _, w := range warns {
			fmt.Fprintf(stdio.Out, "warning: %s\n", w)
		}
		fmt.Fprintf(stdio.Out, "%s, %s\n", plural(len(errs), "error"), plural(len(warns), "warning"))
	}
	if len(errs) > 0 {
		return 1
	}
	return 0
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// sameError reports whether msg is the text of err, or of the yamlx error
// it is, without its place.
func sameError(err error, msg string) bool {
	var ye *yamlx.Error
	return err.Error() == msg || errors.As(err, &ye) && ye.Msg == msg
}
