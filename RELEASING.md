# Releasing

A `v*` tag runs [release.yml](.github/workflows/release.yml): CI, with the setup contract tests, then
[release-build.yml](.github/workflows/release-build.yml), which builds the archives and checksums with
GoReleaser and signs their provenance. release.yml creates a draft release with them, verifies the draft's
files, then publishes the release. It then opens a PR in the Homebrew tap that moves `ctxtra` to the
newest release (`vX.Y.Z`), and `ctxtra-rc` to the newest release or release candidate (`vX.Y.Z-rc.N`).
Other tags, such as `-beta.1`, go to neither. A formula never moves to an older version. A pushed tag is
installable with `go install` at once, even while the release is a draft, so tag only a commit that passed
CI on `main`.

## Release candidates

Tag a release candidate to try a change in real use before users get it. Install `atelpis/tap/ctxtra-rc`
to get it: users of `atelpis/tap/ctxtra` don't see release candidates, in the tap or in update notices.
When the candidate works, tag the release on the same commit. Its users then get exactly what you tested.
Tags are in one line: while a candidate is out, the next release includes it. To release a fix without an
unfinished feature, keep the feature off behind an experimental variable.

## Provenance

Releases from v0.8.6-rc.1 on meet [SLSA Build Level 3](https://slsa.dev/spec/v1.2/build-track-basics):
they're built on GitHub-hosted runners, by a reusable workflow whose build job has no access to signing, and
their provenance is signed in a separate job. Releases from v0.2.0 through v0.8.5 meet Level 2.

release-build.yml runs in two jobs. The build job runs GoReleaser and the Go toolchain with a read-only
token: it can't sign or change a release. It hands the attest job the SHA-256 of each archive and of
`checksums.txt`. The attest job signs a provenance attestation for those digests with `actions/attest`,
and runs no build tools. GitHub's runners and Sigstore record the signing workflow, the tag, the commit
and the runner in the signature. The build doesn't use the Actions cache.

Before publishing, release.yml downloads the draft's files from GitHub. The draft must have exactly the
built files, byte for byte, with `checksums.txt` listing each archive. Each archive and `checksums.txt`
must verify against the attached bundle, signed by release-build.yml on a GitHub-hosted runner for the
tag and commit. Otherwise the release stays a draft. [verify-release.sh](.github/scripts/verify-release.sh)
does the check.

The provenance covers the release archives and `checksums.txt`. It doesn't cover GitHub's source
archives, `go install`, or the Homebrew formulas, which build from source.

To verify a downloaded archive with GitHub CLI:

```bash
gh release download vX.Y.Z --repo ctxtra/ctxtra --pattern 'ctxtra_*_linux_amd64.tar.gz' --pattern ctxtra.sigstore.json
gh attestation verify ctxtra_X.Y.Z_linux_amd64.tar.gz --repo ctxtra/ctxtra \
  --signer-workflow ctxtra/ctxtra/.github/workflows/release-build.yml \
  --source-ref refs/tags/vX.Y.Z --deny-self-hosted-runners --bundle ctxtra.sigstore.json
```

Choose the archive for your platform. release.yml signed releases through v0.8.5 itself: for those, use
`--signer-workflow ctxtra/ctxtra/.github/workflows/release.yml`. Releases through v0.4.0 were built under
`atelpis/ctxtra`. For those releases, download from `ctxtra/ctxtra`, but use `atelpis/ctxtra` for both `--repo` and
`--signer-workflow` when verifying the attached bundle: a transfer doesn't change the signed identity.
For releases without an attached bundle, try
`gh attestation verify ARCHIVE --repo atelpis/ctxtra` to fetch their attestations from GitHub.
Availability after the transfer must be checked; a failed lookup is not successful verification.

## Curl installer

`https://ctxtra.dev/install.sh` redirects to the raw `install.sh` file at a reviewed commit in
the public repository. After a change to the script, update the Cloudflare redirect to the new
commit and check that `curl -q -fsSL --proto '=https' https://ctxtra.dev/install.sh` returns the
script. The script finds the latest stable release on GitHub each time it runs, so a new binary
release by itself needs no redirect change.

## Each release

1. CI and e2e are green on `main`, and the latest nightly e2e-latest run is green or its failure is
   understood.
2. Do the checks that the tests don't cover: [e2e/README.md](e2e/README.md), "checked by hand before a
   release".
3. If `internal/setup/testdata/contract` changed since the last release, say in the changelog that users
   should run `ctxtra setup` (and trust the hooks again in Codex). Each setup needs a fixture in
   `testdata/clients/<id>/<agent>` with its files and `client.json`, named after the change (for example
   `claude-plugin`): the upgrade tests run them. Without one, `TestContract` fails, and so does the release.
4. In `CHANGELOG.md`, rename `## Unreleased` to `## vX.Y.Z` and add a new empty `## Unreleased`.
   Add an **Upgrade** note only when users need to take action. Omit no-action notes.
   The release fails without the version section. A release candidate uses the section of
   its version: `v0.2.0-rc.1` takes `## v0.2.0`. Merge the changelog change into `main` and wait for
   CI and e2e to pass on that commit before tagging it. Do not tag an unmerged release branch.
5. `git tag vX.Y.Z && git push origin vX.Y.Z`. For a release candidate, use `vX.Y.Z-rc.N`: it becomes a
   prerelease, and `ctxtra-rc` in the tap moves to it. `ctxtra` stays on the newest release. To release a
   tested candidate, tag the release on the candidate's commit. Never move or delete a pushed tag: the Go
   module proxy keeps the first one. Fix a bad release with the next patch version.
6. In the tap, wait until every check of the PR has passed, then publish its bottles with the tap's
   publish workflow: `gh workflow run publish.yml --repo atelpis/homebrew-tap -f pull_request=N -f head_sha=SHA`, with the PR's
   number and head commit. It adds the bottles to the formula, pushes to `main` and closes the PR: don't
   merge the PR in GitHub. A new tap PR closes the older ones that aren't published yet: it bumps to the
   newest versions. A re-run of the `homebrew` job, for a failed or cancelled one, does the same.
7. Check it: `brew update && brew upgrade ctxtra` (or `ctxtra-rc`), `ctxtra version`, `ctxtra doctor`, and one
   agent session.
8. After a stable release, check the Cloudflare website build and confirm that the docs header and
   changelog on [ctxtra.dev](https://ctxtra.dev) show the new version.

## Website rebuilds

After publishing a stable release, the workflow sends an HTTP POST to the website's Cloudflare deploy
hook. Tags containing `-`, including release candidates, skip it. The hook starts a build of
`ctxtra-website` from its production branch, `main`. The website reads the latest stable release at build
time.

To configure the hook:

1. In the Cloudflare dashboard, open Workers & Pages → ctxtra-website → Settings → Builds → Deploy hooks.
   Create a deploy hook for `main`.
2. Run `gh secret set WEBSITE_DEPLOY_HOOK_URL --repo ctxtra/ctxtra` and paste the hook URL at the prompt.
   Keep the URL private: anyone with it can start a build.

Without the secret, the workflow skips the hook quietly. A failed request warns without failing the
release. The workflow hides the response and curl errors so they cannot expose the hook URL.

## Homebrew tap

release.yml opens the PR in `atelpis/homebrew-tap` with the `HOMEBREW_TAP_TOKEN` secret: a fine-grained
token with Contents and Pull requests write access to the tap only. Without it, the release only warns, and
the formula's `url` and `sha256` need the same change by hand. The formula never runs `ctxtra setup`: setup
changes the agents' configs in your home folder, so it stays a command you run.

`ctxtra-rc` is the same formula as `ctxtra` under another name, with `conflicts_with "ctxtra"`. Keep their
builds and tests the same. Without `Formula/ctxtra-rc.rb` in the tap, the job bumps only `ctxtra` and warns.

The tap stays at `atelpis/homebrew-tap` even though ctxtra's source lives at `ctxtra/ctxtra`. When changing
the source repository, update the formula's `homepage` and `head` too: the release workflow changes only
`url` and `sha256`. Verify the source checksum and bottles before publishing the tap update.
