package main

import (
	"strings"
	"testing"
)

func TestRunRejectsArgumentsBeforeApplyingMigrations(t *testing.T) {
	err := run([]string{"down"})
	if err == nil || !strings.Contains(err.Error(), "usage: migrate") {
		t.Fatalf("run() error = %v, want usage error", err)
	}
}
