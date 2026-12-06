package catalog

import (
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/trust"
)

// Checkout is the catalog of a config with one source, name, that has the
// files of the folder dir as an accepted commit of a repo source would
// have them. The files of nested repositories and submodules are left out.
func Checkout(name, dir string) *Catalog {
	src := &config.Source{Name: name, Repo: dir}
	c := &Catalog{
		conf:     &config.Config{Sources: []*config.Source{src}},
		base:     dir,
		sources:  map[string]*Source{},
		renamed:  map[string]string{},
		trust:    trust.New(nil),
		store:    &storeUse{marked: map[string]error{}},
		searched: &searchUse{},
	}
	s := &Source{Source: src, State: Active, Top: dir, fsys: source.CheckoutFiles(dir)}
	c.sources[name] = s
	c.order = []*Source{s}
	return c
}
