package ctxtra

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestVerifyRelease runs .github/scripts/verify-release.sh, which release.yml
// runs on a draft release before publishing it, with a gh that verifies
// every attestation except those named in TEST_UNVERIFIABLE.
func TestVerifyRelease(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("the script runs on a Linux runner")
	}
	script, err := filepath.Abs(".github/scripts/verify-release.sh")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	gh := `#!/bin/sh
printf '%s\n' "$*" >>"$TEST_GH_LOG"
for f in $TEST_UNVERIFIABLE; do
    case $3 in */"$f") exit 1 ;; esac
done
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(gh), 0o755); err != nil {
		t.Fatal(err)
	}

	archives := map[string]string{
		"ctxtra_1.2.3_darwin_arm64.tar.gz": "darwin",
		"ctxtra_1.2.3_linux_amd64.tar.gz":  "linux",
	}
	checksums := func(names ...string) string {
		var b strings.Builder
		for _, name := range names {
			fmt.Fprintf(&b, "%x  %s\n", sha256.Sum256([]byte(archives[name])), name)
		}
		return b.String()
	}
	good := map[string]string{
		"ctxtra_1.2.3_darwin_arm64.tar.gz": "darwin",
		"ctxtra_1.2.3_linux_amd64.tar.gz":  "linux",
		"checksums.txt":                    checksums("ctxtra_1.2.3_darwin_arm64.tar.gz", "ctxtra_1.2.3_linux_amd64.tar.gz"),
		"ctxtra.sigstore.json":             "{}\n",
	}
	with := func(changes map[string]string) map[string]string {
		files := maps.Clone(good)
		for name, body := range changes {
			if body == "" {
				delete(files, name)
			} else {
				files[name] = body
			}
		}
		return files
	}

	tests := []struct {
		name         string
		built        map[string]string
		downloaded   map[string]string
		unverifiable string
		wantErr      string
	}{
		{name: "verified"},
		{
			name:       "altered archive",
			downloaded: with(map[string]string{"ctxtra_1.2.3_linux_amd64.tar.gz": "changed"}),
			wantErr:    "ctxtra_1.2.3_linux_amd64.tar.gz differs from the build",
		},
		{
			name:       "altered bundle",
			downloaded: with(map[string]string{"ctxtra.sigstore.json": "[]\n"}),
			wantErr:    "ctxtra.sigstore.json differs from the build",
		},
		{
			name:       "missing archive",
			downloaded: with(map[string]string{"ctxtra_1.2.3_darwin_arm64.tar.gz": ""}),
			wantErr:    "the draft is missing: ctxtra_1.2.3_darwin_arm64.tar.gz",
		},
		{
			name:       "missing bundle",
			downloaded: with(map[string]string{"ctxtra.sigstore.json": ""}),
			wantErr:    "the draft is missing: ctxtra.sigstore.json",
		},
		{
			name:       "extra file",
			downloaded: with(map[string]string{"ctxtra_1.2.3_windows_amd64.tar.gz": "windows"}),
			wantErr:    "files the build didn't make: ctxtra_1.2.3_windows_amd64.tar.gz",
		},
		{
			name:    "unexpected built file",
			built:   with(map[string]string{"notes.md": "notes"}),
			wantErr: "unexpected file: notes.md",
		},
		{
			name: "checksum mismatch",
			built: with(map[string]string{"checksums.txt": strings.Replace(good["checksums.txt"],
				"ctxtra_1.2.3_linux_amd64", "ctxtra_1.2.3_darwin_arm64", 1)}),
			wantErr: "checksums.txt: wrong or unknown entry",
		},
		{
			name:    "archive not in checksums",
			built:   with(map[string]string{"checksums.txt": checksums("ctxtra_1.2.3_linux_amd64.tar.gz")}),
			wantErr: "checksums.txt doesn't list exactly the archives",
		},
		{
			name: "archive listed twice",
			built: with(map[string]string{"checksums.txt": checksums("ctxtra_1.2.3_darwin_arm64.tar.gz",
				"ctxtra_1.2.3_linux_amd64.tar.gz", "ctxtra_1.2.3_linux_amd64.tar.gz")}),
			wantErr: "checksums.txt doesn't list exactly the archives",
		},
		{
			name: "extra entry without a newline",
			built: with(map[string]string{"checksums.txt": good["checksums.txt"] +
				strings.Repeat("0", 64) + "  extra.tar.gz"}),
			wantErr: "checksums.txt: wrong or unknown entry: extra.tar.gz",
		},
		{
			name:    "no archives",
			built:   map[string]string{"checksums.txt": "", "ctxtra.sigstore.json": "{}\n"},
			wantErr: "no archives",
		},
		{
			name:         "unverifiable archive",
			unverifiable: "ctxtra_1.2.3_linux_amd64.tar.gz",
			wantErr:      "ctxtra_1.2.3_linux_amd64.tar.gz: attestation verification failed",
		},
		{
			name:         "unverifiable checksums",
			unverifiable: "checksums.txt",
			wantErr:      "checksums.txt: attestation verification failed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			built, downloaded := tt.built, tt.downloaded
			if built == nil {
				built = good
			}
			if downloaded == nil {
				downloaded = built
			}
			dirs := [2]string{t.TempDir(), t.TempDir()}
			for i, files := range []map[string]string{built, downloaded} {
				for name, body := range files {
					if err := os.WriteFile(filepath.Join(dirs[i], name), []byte(body), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			log := filepath.Join(t.TempDir(), "gh.log")
			cmd := exec.Command(script, dirs[0], dirs[1])
			cmd.Env = append(os.Environ(),
				"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"GITHUB_REPOSITORY=ctxtra/ctxtra",
				"GITHUB_REF=refs/tags/v1.2.3",
				"GITHUB_SHA=0123abcd",
				"SIGNER_WORKFLOW=ctxtra/ctxtra/.github/workflows/release-build.yml",
				"TEST_GH_LOG="+log,
				"TEST_UNVERIFIABLE="+tt.unverifiable,
			)
			out, err := cmd.CombinedOutput()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(string(out), tt.wantErr) {
					t.Fatalf("got %v and\n%s\nwant an error with %q", err, out, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			calls, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			var want strings.Builder
			for _, name := range []string{"ctxtra_1.2.3_darwin_arm64.tar.gz", "ctxtra_1.2.3_linux_amd64.tar.gz", "checksums.txt"} {
				fmt.Fprintf(&want, "attestation verify %s --repo ctxtra/ctxtra"+
					" --signer-workflow ctxtra/ctxtra/.github/workflows/release-build.yml"+
					" --source-ref refs/tags/v1.2.3 --source-digest 0123abcd"+
					" --deny-self-hosted-runners --bundle %s\n",
					filepath.Join(dirs[1], name), filepath.Join(dirs[1], "ctxtra.sigstore.json"))
			}
			if string(calls) != want.String() {
				t.Errorf("gh calls:\n%s\nwant:\n%s", calls, want.String())
			}
		})
	}
}
