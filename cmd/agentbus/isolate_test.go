package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// testRoot is the folder runIsolated made for this test process: the
// tests' HOME and stand-ins are in it, and it goes when the tests end.
var testRoot string

// runIsolated runs m as on a machine of its own, so no test, and no
// service, runner or agent a test starts, reads the person's own home or
// asks a real agent CLI about their accounts (agy usage --json, codex login
// status, claude auth status). HOME is a new folder; the XDG folders and
// the agents' own config folders are unset, so they follow it, as on CI. An
// agent CLI installed here is shadowed on PATH by a stand-in that is logged
// in nowhere; one that is not installed stays missing. A test's own fakes
// (fakeAgentDir) go first on PATH and still win.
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
	os.Setenv("PATH", stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
	os.Setenv("HOME", home)
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR"} {
		os.Unsetenv(k)
	}
	return m.Run()
}
