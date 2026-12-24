#!/usr/bin/env bash
# verify-release.sh BUILT DOWNLOADED
#
# Checks a draft release before release.yml publishes it. BUILT holds what
# release-build.yml returned: the archives, checksums.txt and
# ctxtra.sigstore.json. DOWNLOADED holds the draft's files, downloaded from
# GitHub. The draft must have exactly the built files, byte for byte;
# checksums.txt must list exactly the archives, with their SHA-256; and each
# archive and checksums.txt must verify against the attached bundle, signed
# by SIGNER_WORKFLOW on a GitHub-hosted runner for GITHUB_REF at GITHUB_SHA.
#
# Environment: GITHUB_REPOSITORY, GITHUB_REF, GITHUB_SHA, SIGNER_WORKFLOW.

set -euo pipefail

if [ $# -ne 2 ]; then
  echo "usage: verify-release.sh BUILT DOWNLOADED" >&2
  exit 2
fi
built=$1 downloaded=$2
: "${GITHUB_REPOSITORY:?}" "${GITHUB_REF:?}" "${GITHUB_SHA:?}" "${SIGNER_WORKFLOW:?}"

fail() {
  echo "::error::$*" >&2
  exit 1
}

if command -v sha256sum >/dev/null; then
  sha256() { sha256sum -- "$1" | cut -d ' ' -f 1; }
else
  sha256() { shasum -a 256 -- "$1" | cut -d ' ' -f 1; }
fi

names() { (cd "$1" && find . -mindepth 1 -maxdepth 1 -print | sed 's|^\./||' | LC_ALL=C sort); }

built_names=$(names "$built")
downloaded_names=$(names "$downloaded")
missing=$(LC_ALL=C comm -23 <(printf '%s\n' "$built_names") <(printf '%s\n' "$downloaded_names"))
extra=$(LC_ALL=C comm -13 <(printf '%s\n' "$built_names") <(printf '%s\n' "$downloaded_names"))
[ -z "$missing" ] || fail "the draft is missing: $(tr '\n' ' ' <<<"$missing")"
[ -z "$extra" ] || fail "the draft has files the build didn't make: $(tr '\n' ' ' <<<"$extra")"

archives=()
while read -r name; do
  case $name in
    checksums.txt | ctxtra.sigstore.json) ;;
    *.tar.gz) archives+=("$name") ;;
    *) fail "unexpected file: $name" ;;
  esac
done <<<"$built_names"
[ ${#archives[@]} -gt 0 ] || fail "no archives"
for name in "${archives[@]}" checksums.txt ctxtra.sigstore.json; do
  [ -f "$built/$name" ] || fail "missing from the build: $name"
  [ -f "$downloaded/$name" ] && [ ! -L "$downloaded/$name" ] || fail "not a regular file: $name"
  cmp -s "$built/$name" "$downloaded/$name" || fail "$name differs from the build"
done

# checksums.txt: one "SHA256  NAME" line for each archive, and nothing else.
listed=()
while read -r sum name extra_field || [ -n "$sum" ]; do
  [ -n "$sum$name" ] || continue
  [ -z "$extra_field" ] || fail "checksums.txt: unexpected line for $name"
  [ "$(sha256 "$downloaded/$name" 2>/dev/null)" = "$sum" ] || fail "checksums.txt: wrong or unknown entry: $name"
  listed+=("$name")
done <"$downloaded/checksums.txt"
[ "$(printf '%s\n' ${listed[@]+"${listed[@]}"} | LC_ALL=C sort)" = "$(printf '%s\n' "${archives[@]}" | LC_ALL=C sort)" ] ||
  fail "checksums.txt doesn't list exactly the archives"

for name in "${archives[@]}" checksums.txt; do
  gh attestation verify "$downloaded/$name" --repo "$GITHUB_REPOSITORY" \
    --signer-workflow "$SIGNER_WORKFLOW" --source-ref "$GITHUB_REF" --source-digest "$GITHUB_SHA" \
    --deny-self-hosted-runners --bundle "$downloaded/ctxtra.sigstore.json" ||
    fail "$name: attestation verification failed"
done
echo "verified ${#archives[@]} archives and checksums.txt"
