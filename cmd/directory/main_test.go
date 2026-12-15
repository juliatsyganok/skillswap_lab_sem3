package main

import (
	"strings"
	"testing"
)

func TestDirectoryRejectsInvalidShutdownTimeout(t *testing.T) {
	for _, value := range []string{"", "slow", "0s", "-1s"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("DIRECTORY_SHUTDOWN_TIMEOUT", value)
			if err := run(); err == nil || !strings.Contains(err.Error(), "DIRECTORY_SHUTDOWN_TIMEOUT") {
				t.Fatalf("expected shutdown timeout validation, got %v", err)
			}
		})
	}
}
