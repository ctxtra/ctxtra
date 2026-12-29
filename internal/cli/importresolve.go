package cli

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/importline"
	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
)

// open returns the repository at address, l's or its ssh address; a
// github.com address that ctxtra wrote from a shorthand asks for no
// credentials, so that ssh can be tried instead.
func open(l *importline.Line, address string) *source.Repo {
	r := source.Open(address)
	r.NoPrompt = address == l.Repo && l.GitHubSSH() != "" && strings.HasPrefix(address, "https://")
	return r
}

// reCredentials matches git's messages when a remote wants credentials it
// doesn't get: a private repository over https.
var reCredentials = regexp.MustCompile(`(?i)could not read (username|password)|authentication failed|terminal prompts disabled|repository .* not found|returned error: 40[13]`)

// connect reads the default branch of l's repository: over https, then
// over ssh for a github.com repository that needs credentials. address is
// the one that worked.
func (im *lineImport) connect(l *importline.Line) (repo *source.Repo, address, def string, err error) {
	address = l.Repo
	if err := source.CheckURL(address); err != nil {
		return nil, "", "", &importline.Refusal{Msg: err.Error()}
	}
	repo = open(l, address)
	def, err = repo.DefaultBranch(im.ctx)
	if err != nil && l.GitHubSSH() != "" && strings.HasPrefix(address, "https://") && reCredentials.MatchString(err.Error()) {
		ssh := l.GitHubSSH()
		r := open(l, ssh)
		d, sshErr := r.DefaultBranch(im.ctx)
		if sshErr != nil {
			return nil, "", "", fmt.Errorf("%v; over ssh too: %v", err, sshErr)
		}
		fmt.Fprintf(im.Err, "%s needs credentials over https; ssh works, so ctxtra uses %s\n", address, ssh)
		return r, ssh, d, nil
	}
	return repo, address, def, err
}

// resolveVersion reads the default branch and turns the line's version
// into what the source follows.
func (im *lineImport) resolveVersion() error {
	var err error
	if im.repo, im.address, im.def, err = im.connect(im.line); err != nil {
		return err
	}
	l := im.line
	switch {
	case l.Tree != nil:
		return im.resolveTree()
	case l.RefFrom == importline.At && importline.FullCommit.MatchString(l.Ref):
		im.ref = config.Ref{Kind: config.Rev, Name: l.Ref}
	case l.RefFrom == importline.At:
		im.ref = config.Ref{Kind: config.Tag, Name: l.Ref}
	case l.RefFrom == importline.Pin:
		return im.resolvePin()
	case l.RefFrom == importline.Fragment:
		branches, tags, err := im.repo.RemoteRefs(im.ctx)
		if err != nil {
			return err
		}
		ref, ok := refOf(l.Ref, branches, tags)
		if !ok {
			return fmt.Errorf("#%s is no branch, tag or full commit ID of %s", l.Ref, im.address)
		}
		im.ref = ref
	default:
		im.ref = config.Ref{Kind: config.Branch, Name: im.def}
	}
	return nil
}

// resolveTree splits the parts after /tree/ into the version and the path:
// the longest start that is a branch or tag, else the first part.
func (im *lineImport) resolveTree() error {
	branches, tags, err := im.repo.RemoteRefs(im.ctx)
	if err != nil {
		return err
	}
	parts := im.line.Tree
	for n := len(parts); n > 0; n-- {
		if ref, ok := refOf(strings.Join(parts[:n], "/"), branches, tags); ok && ref.Kind != config.Rev {
			im.ref, im.line.Path = ref, strings.Join(parts[n:], "/")
			return nil
		}
	}
	ref, ok := refOf(parts[0], branches, tags)
	if !ok {
		return fmt.Errorf("%s is no branch, tag or full commit ID of %s", parts[0], im.address)
	}
	im.ref, im.line.Path = ref, strings.Join(parts[1:], "/")
	return nil
}

// resolvePin turns gh's pin into the source's version, as gh resolves it: a
// qualified ref, else a branch, a tag, then a commit ID, also a short one. A
// tag stays a tag; a branch or a commit becomes the commit, since gh keeps a
// pinned skill where it is.
func (im *lineImport) resolvePin() error {
	pin := im.line.Ref
	branches, tags, err := im.repo.RemoteRefs(im.ctx)
	if err != nil {
		return err
	}
	tag, isTag := strings.CutPrefix(pin, "refs/tags/")
	branch, isBranch := strings.CutPrefix(pin, "refs/heads/")
	switch {
	case isTag && slices.Contains(tags, tag):
		im.ref = config.Ref{Kind: config.Tag, Name: tag}
		return nil
	case isBranch && slices.Contains(branches, branch):
	case isTag || isBranch:
		return fmt.Errorf("%s has no %s", im.address, pin)
	case slices.Contains(branches, pin):
		branch = pin
	case slices.Contains(tags, pin):
		im.ref = config.Ref{Kind: config.Tag, Name: pin}
		return nil
	case reHex.MatchString(pin):
		// gh asks for the commit only once no branch or tag has the pin's
		// name, in its own case.
		c, err := im.repo.ResolveCommitID(im.ctx, pin)
		if err != nil {
			return fmt.Errorf("%s is no branch, tag or commit of %s: %w", pin, im.address, err)
		}
		im.ref = config.Ref{Kind: config.Rev, Name: c}
		return nil
	default:
		return fmt.Errorf("%s is no branch, tag or commit of %s", pin, im.address)
	}
	// The remote's branch names are git's, wider than the ones a source can
	// follow: the pin needs only the commit.
	c, err := im.repo.BranchHead(im.ctx, branch)
	if err != nil {
		return err
	}
	im.ref = config.Ref{Kind: config.Rev, Name: c}
	return nil
}

// reHex is a commit ID, or the start of one, as gh takes it.
var reHex = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`)

// refOf is what name is in the remote: a branch, a tag, or a full commit ID.
func refOf(name string, branches, tags []string) (config.Ref, bool) {
	switch {
	case slices.Contains(branches, name):
		return config.Ref{Kind: config.Branch, Name: name}, true
	case slices.Contains(tags, name):
		return config.Ref{Kind: config.Tag, Name: name}, true
	case importline.FullCommit.MatchString(name):
		return config.Ref{Kind: config.Rev, Name: name}, true
	}
	return config.Ref{}, false
}

// chooseSource finds the source to reuse, one for the same repository and
// version without subdir, or names a new one.
func (im *lineImport) chooseSource() error {
	id := config.RepoID(im.address)
	for _, src := range im.env.Config.Sources {
		if src.Repo != "" && config.RepoID(src.Repo) == id && src.Ref == im.ref && config.CleanSubdir(src.Subdir) == "" {
			im.reused, im.srcName = src, src.Name
			return nil
		}
	}
	name := im.o.name
	if name == "" {
		name = importline.SourceName(id, im.ref, im.def)
	}
	where := " before " + string(im.line.Installer)
	if im.plugin != nil {
		where = ""
	}
	if err := config.CheckName(name); err != nil {
		return fmt.Errorf("%v; choose the source's name with --name%s", err, where)
	}
	if old := im.env.Config.Source(name); old != nil {
		return fmt.Errorf("the name %s is taken by the source for %s; choose another name with --name%s", name, describeEntry(old), where)
	}
	im.srcName = name
	return nil
}

// fetch gets the commit to plan with into the cache: the branch's or tag's
// commit for a new source, the accepted one for a reused source.
func (im *lineImport) fetch() error {
	var err error
	if im.reused != nil {
		e := im.env.Lock.Entry(im.reused.Name)
		if e == nil || !lock.Compare(e, im.reused).Same() {
			return fmt.Errorf("the source %s has no commit accepted for its address and version; review one with ctxtra source update %s, then import again", im.srcName, im.srcName)
		}
		im.repo, im.commit, im.accepted = source.Open(resolve.RemoteOf(im.reused)), e.Commit, e
		err = im.repo.FetchCommit(im.ctx, im.commit)
	} else if im.plugin != nil {
		im.commit, im.head, err = im.fetchPluginStart()
	} else {
		im.commit, err = fetchRef(im.ctx, im.repo, im.ref)
		im.head = im.commit
	}
	if err != nil {
		return err
	}
	if err := im.repo.Validate(im.ctx, im.commit); err != nil {
		return err
	}
	if im.snap, err = im.repo.Snapshot(im.ctx, im.commit, ""); err != nil {
		return err
	}
	im.date, _ = im.repo.CommitDate(im.ctx, im.commit)
	im.skills = skillmap.Search(skillmap.CaseExact(im.snap), skillmap.Options{})
	return nil
}
