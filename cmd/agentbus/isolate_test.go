package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/staysup/agentbus/proctag"
	"github.com/staysup/agentbus/racetest"
)

// testRoot is the folder runIsolated made for this test process: the
// tests' HOME and stand-ins are in it, and it goes when the tests end.
var testRoot string

// runIsolated runs m as on a machine of its own, so no test, and no
// service, runner or agent a test starts, reads the person's own home or
// credentials, or asks a real agent CLI about their accounts (agy usage
// --json, codex login status, claude auth status). The environment keeps
// only what keptEnv names, so no exported token or proxy reaches a test or
// what it starts (the fake agent writes its whole environment to a report).
// HOME is a new folder, and the XDG and agent config folders follow it, as
// on CI. An agent CLI installed here is shadowed on PATH by a stand-in that
// is logged in nowhere; one that is not installed stays missing. A test's
// own fakes (fakeAgentDir) go first on PATH and still win.
func runIsolated(m *testing.M) int {
	dir, err := os.MkdirTemp("", "agentbus-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "isolating the tests:", err)
		return 1
	}
	testRoot = dir
	defer os.RemoveAll(dir)
	home, stubs := filepath.Join(dir, "home"), filepath.Join(dir, "bin")
	for _, d := range []string{home, stubs} {
		if err := os.Mkdir(d, 0o700); err != nil {
			fmt.Fprintln(os.Stderr, "isolating the tests:", err)
			return 1
		}
	}
	for _, name := range []string{"claude", "codex", "agy", "opencode"} {
		if _, err := exec.LookPath(name); err != nil {
			continue
		}
		if err := os.WriteFile(filepath.Join(stubs, name), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "isolating the tests:", err)
			return 1
		}
	}
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); !keptEnv(k) {
			os.Unsetenv(k)
		}
	}
	os.Setenv("PATH", stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
	os.Setenv("HOME", home)
	return m.Run()
}

// keptEnv says the tests keep variable k of the environment they were
// started in: what Go, the OS and the tests' own switches need, and the
// process tags of a turn that runs the tests (proctag), so its end still
// stops what they started. Go's are named one by one: GOPROXY, GOAUTH and
// the like can hold a credential. Every test sets the rest it needs itself.
func keptEnv(k string) bool {
	switch k {
	case "PATH", "TMPDIR", "TERM", "LANG", "USER", "LOGNAME", "SHELL", "TZ", "CI", "CC", "CXX",
		"XDG_RUNTIME_DIR", "SYSTEMROOT", "COMSPEC", proctag.Turn, proctag.Workspace,
		"GOPATH", "GOMODCACHE", "GOCACHE", "GOENV", "GOROOT", "GOOS", "GOARCH", "GOTOOLCHAIN", racetest.Var:
		return true
	}
	for _, p := range []string{"LC_", "CGO_", "PKG_CONFIG", "AGENTBUS_TEST_", "AGENTBUS_WALL_", "ABTEST_"} {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}
