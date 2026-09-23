package main

import (
	"strings"
	"testing"
)

func TestRunRejectsArgumentsBeforeStartingServer(t *testing.T) {
	err := run([]string{"migrate"})
	if err == nil || !strings.Contains(err.Error(), "usage: mithril") {
		t.Fatalf("run() error = %v, want usage error", err)
	}
}
