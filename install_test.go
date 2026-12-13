package ctxtra

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInstall(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("installer supports macOS and Linux")
	}
	script, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	fixtures := t.TempDir()
	home := filepath.Join(t.TempDir(), "home with spaces")
	binDir := filepath.Join(home, ".local", "bin")
	link := filepath.Join(binDir, "ctxtra")
	installDir := filepath.Join(home, ".local", "lib", "ctxtra")
	write := func(name string, body []byte, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(fixtures, name), body, mode); err != nil {
			t.Fatal(err)
		}
	}
	write("curl", []byte(`#!/bin/sh
set -eu
destination=
while [ "$#" -gt 1 ]; do
    case $1 in
        -o) destination=$2; shift ;;
    esac
    shift
done
releases=https://github.com/ctxtra/ctxtra/releases
case $1 in
    "$releases/latest")
        if [ "$TEST_FAILURE" = latest ]; then exit 1; fi
        printf '%s/tag/%s' "$releases" "$TEST_TAG" ;;
    "$releases/download/$TEST_TAG/checksums.txt") cp "$TEST_FIXTURES/$TEST_TAG.sha" "$destination" ;;
    "$releases/download/$TEST_TAG/ctxtra_${TEST_TAG#v}_${TEST_OS}_${TEST_ARCH}.tar.gz")
        if [ "$TEST_FAILURE" = network ]; then
            printf 'partial download' >"$destination"
            exit 1
        fi
        cp "$TEST_FIXTURES/$TEST_TAG.tar.gz" "$destination"
        if [ "$TEST_FAILURE" = checksum ]; then printf 'bad' >>"$destination"; fi
        ;;
    *) exit 1 ;;
esac
`), 0o755)
	write("sysctl", []byte(`#!/bin/sh
[ "$*" = "-n sysctl.proc_translated" ] && [ -n "${TEST_ROSETTA:-}" ] && printf '1\n'
`), 0o755)
	write("uname", []byte(`#!/bin/sh
case $1 in
    -s) printf '%s\n' "$TEST_UNAME_OS" ;;
    -m) printf '%s\n' "$TEST_UNAME_ARCH" ;;
esac
`), 0o755)
	for _, version := range []string{"1.0.0", "1.1.0"} {
		archive := installArchive(t, version)
		write("v"+version+".tar.gz", archive, 0o644)
		manifest := fmt.Sprintf("%x  ctxtra_%s_linux_amd64.tar.gz\n%x  ctxtra_%s_darwin_arm64.tar.gz\n",
			sha256.Sum256(archive), version, sha256.Sum256(archive), version)
		write("v"+version+".sha", []byte(manifest), 0o644)
	}
	runArgs := func(args []string, tag, osName, arch, failure string, env ...string) (string, error) {
		cmd := exec.Command("/bin/sh", append([]string{"-s", "--"}, args...)...)
		cmd.Stdin = bytes.NewReader(script)
		cmd.Env = append(os.Environ(),
			"HOME="+home, "PATH="+fixtures+":/usr/bin:/bin",
			"SHELL=/bin/zsh", "ZDOTDIR=", "XDG_CONFIG_HOME=", "CTXTRA_NO_MODIFY_PATH=",
			"TEST_FIXTURES="+fixtures, "TEST_TAG="+tag, "TEST_FAILURE="+failure,
			"TEST_UNAME_OS="+osName, "TEST_UNAME_ARCH="+arch, "TEST_OS="+strings.ToLower(osName),
			"TEST_ARCH="+map[string]string{"x86_64": "amd64", "arm64": "arm64"}[arch])
		cmd.Env = append(cmd.Env, env...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	run := func(tag, osName, arch, failure string, env ...string) (string, error) {
		return runArgs(nil, tag, osName, arch, failure, env...)
	}
	const fullPath = `"$HOME/.local/bin/ctxtra" onboard`
	assertVersion := func(want string) {
		t.Helper()
		out, err := exec.Command(link, "version").CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("installed version = %q, %v, want %s", out, err, want)
		}
		staged, err := filepath.Glob(filepath.Join(installDir, ".install.*"))
		if err != nil || len(staged) != 0 {
			t.Fatalf("installer left staging directories %v, %v", staged, err)
		}
	}
	profile := filepath.Join(home, ".zshrc")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profile, []byte("# existing config"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := run("v1.0.0", "Darwin", "arm64", ""); err != nil {
		t.Fatalf("fresh install: %v\n%s", err, out)
	} else if !strings.Contains(out, "Added ~/.local/bin to PATH in "+profile) || !strings.Contains(out, fullPath) {
		t.Fatalf("installer did not report the updated profile and the full path:\n%s", out)
	}
	startup, err := os.ReadFile(profile)
	if err != nil || !bytes.HasPrefix(startup, []byte("# existing config\n")) {
		t.Fatalf("existing profile was not preserved: %q, %v", startup, err)
	}
	shell := exec.Command("/bin/sh", "-ec", `. "$1"; ctxtra version`, "sh", profile)
	shell.Env = append(os.Environ(), "HOME="+home, "PATH=/usr/bin:/bin")
	if out, err := shell.CombinedOutput(); err != nil || string(out) != "v1.0.0\n" {
		t.Fatalf("ctxtra is not available with the updated profile: %q, %v", out, err)
	}
	assertVersion("v1.0.0")
	for _, tc := range []struct{ tag, arch, failure, message string }{
		{"v1.1.0", "x86_64", "network", "could not download ctxtra_1.1.0_linux_amd64.tar.gz"},
		{"v1.1.0", "x86_64", "checksum", "checksum mismatch"},
		{"v1.1.0", "riscv64", "", "unsupported architecture"},
		{"v1.1.0-rc.1", "x86_64", "", "could not determine the latest stable release tag"},
	} {
		if out, err := run(tc.tag, "Linux", tc.arch, tc.failure); err == nil || !strings.Contains(out, tc.message) {
			t.Fatalf("want %q: %v\n%s", tc.message, err, out)
		}
		assertVersion("v1.0.0")
	}
	if out, err := run("v1.1.0", "Linux", "x86_64", ""); err != nil {
		t.Fatalf("upgrade: %v\n%s", err, out)
	} else if strings.Contains(out, fullPath) {
		t.Fatalf("upgrade suggested onboarding:\n%s", out)
	}
	if got, err := os.ReadFile(profile); err != nil || !bytes.Equal(got, startup) {
		t.Fatalf("upgrade rewrote the shell profile: %q, %v", got, err)
	}
	assertVersion("v1.1.0")
	for _, arg := range []string{"v1.0.0", "1.0.0"} {
		if out, err := runArgs([]string{arg}, "v1.0.0", "Linux", "x86_64", "latest"); err != nil {
			t.Fatalf("install %s: %v\n%s", arg, err, out)
		}
		assertVersion("v1.0.0")
	}
	for _, args := range [][]string{{"latest"}, {"v1.0"}, {"v1.0.0", "v1.1.0"}} {
		if out, err := runArgs(args, "v1.1.0", "Linux", "x86_64", ""); err == nil {
			t.Fatalf("install %q succeeded:\n%s", args, out)
		}
		assertVersion("v1.0.0")
	}
	if out, err := run("v1.1.0", "Darwin", "x86_64", "", "TEST_ROSETTA=1", "TEST_ARCH=arm64"); err != nil {
		t.Fatalf("install under Rosetta: %v\n%s", err, out)
	}
	assertVersion("v1.1.0")
	if out, err := run("v1.1.0", "Darwin", "x86_64", ""); err == nil || !strings.Contains(out, "no valid checksum for ctxtra_1.1.0_darwin_amd64.tar.gz") {
		t.Fatalf("Intel Mac install: %v\n%s", err, out)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(link, []byte("manual install"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := run("v1.1.0", "Linux", "x86_64", ""); err == nil || !strings.Contains(out, "already exists") {
		t.Fatalf("existing binary: %v\n%s", err, out)
	}
	if got, err := os.ReadFile(link); err != nil || string(got) != "manual install" {
		t.Fatalf("existing binary was changed: %q, %v", got, err)
	}

	t.Run("path opt-out", func(t *testing.T) {
		home := t.TempDir()
		if out, err := run("v1.1.0", "Linux", "x86_64", "", "HOME="+home, "CTXTRA_NO_MODIFY_PATH=1"); err != nil {
			t.Fatalf("opt-out install: %v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(home, ".zshrc")); !os.IsNotExist(err) {
			t.Fatalf("opt-out install touched the shell profile: %v", err)
		}
	})

	t.Run("already on PATH", func(t *testing.T) {
		home := t.TempDir()
		path := fixtures + ":" + filepath.Join(home, ".local", "bin") + ":/usr/bin:/bin"
		if out, err := run("v1.1.0", "Linux", "x86_64", "", "HOME="+home, "PATH="+path); err != nil {
			t.Fatalf("install with bin directory on PATH: %v\n%s", err, out)
		} else if strings.Contains(out, fullPath) {
			t.Fatalf("install with bin directory on PATH suggested the full path:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(home, ".zshrc")); !os.IsNotExist(err) {
			t.Fatalf("install with bin directory on PATH touched the shell profile: %v", err)
		}
		other := filepath.Join(t.TempDir(), "ctxtra")
		if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if out, err := run("v1.1.0", "Linux", "x86_64", "", "HOME="+home, "PATH="+filepath.Dir(other)+":"+path); err != nil {
			t.Fatalf("install with another ctxtra on PATH: %v\n%s", err, out)
		} else if !strings.Contains(out, "Your shell finds "+other+" before ") {
			t.Fatalf("installer did not report the other ctxtra on PATH:\n%s", out)
		}
	})

	t.Run("bash startup files", func(t *testing.T) {
		home := t.TempDir()
		login := filepath.Join(home, ".bash_login")
		if err := os.WriteFile(login, []byte("# custom login\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := run("v1.1.0", "Linux", "x86_64", "", "HOME="+home, "SHELL=/bin/bash"); err != nil {
			t.Fatalf("Bash install: %v\n%s", err, out)
		}
		for _, name := range []string{login, filepath.Join(home, ".bashrc")} {
			startup, err := os.ReadFile(name)
			if err != nil || !bytes.Contains(startup, []byte(`export PATH="$HOME/.local/bin${PATH:+:$PATH}"`)) {
				t.Errorf("Bash startup file %s lacks the PATH update: %q, %v", name, startup, err)
			}
		}
		if _, err := os.Stat(filepath.Join(home, ".profile")); !os.IsNotExist(err) {
			t.Fatalf("Bash install created a lower-priority login profile: %v", err)
		}
	})
}

func installArchive(t *testing.T, version string) []byte {
	t.Helper()
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	members := tar.NewWriter(compressed)
	body := []byte("#!/bin/sh\nprintf 'v" + version + "\\n'\n")
	if err := members.WriteHeader(&tar.Header{Name: "ctxtra", Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := members.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := members.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}
