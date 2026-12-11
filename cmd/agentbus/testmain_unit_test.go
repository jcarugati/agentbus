//go:build !integration

package main

import (
	"os"
	"testing"
)

// The integration build's TestMain (fake_integration_test.go) runs the
// tests isolated too.
func TestMain(m *testing.M) {
	os.Exit(runIsolated(m))
}
