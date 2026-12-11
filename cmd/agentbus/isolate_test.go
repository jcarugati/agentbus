package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/staysup/agentbus/harness"
	"github.com/staysup/agentbus/proctag"
	"github.com/staysup/agentbus/racetest"
)

// testRoot also holds the shared integration binary until all tests finish.
var testRoot string

// Fake agents record their environment. Give them a clean home and shadow
// installed CLIs so account probes cannot reach the developer's agents.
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
	for _, h := range harness.All() {
		info := h.Info()
		if _, err := exec.LookPath(info.Name); err != nil || info.Program != "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(stubs, info.Name), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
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

// Name Go settings individually: GOPROXY and GOAUTH can contain credentials.
func keptEnv(k string) bool {
	switch k {
	case "PATH", "TMPDIR", "TERM", "LANG", "USER", "LOGNAME", "SHELL", "TZ", "CI", "CC", "CXX", "PKG_CONFIG",
		"XDG_RUNTIME_DIR", "SYSTEMROOT", "COMSPEC", proctag.Turn, proctag.Workspace,
		"GOPATH", "GOMODCACHE", "GOCACHE", "GOROOT", "GOOS", "GOARCH", "GOTOOLCHAIN", racetest.Var:
		return true
	}
	return strings.HasPrefix(k, "LC_") || strings.HasPrefix(k, "CGO_") || strings.HasPrefix(k, "PKG_CONFIG_")
}

func TestKeptEnv(t *testing.T) {
	for _, k := range []string{"GH_TOKEN", "GOENV", "GOPROXY", "AGENTBUS_TEST_TOKEN", "HTTP_PROXY", "CODEX_HOME"} {
		if keptEnv(k) {
			t.Errorf("tests inherit %s", k)
		}
	}
}
