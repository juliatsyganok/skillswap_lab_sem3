package main

import "testing"

func TestMigratorRequiresDatabaseURL(t *testing.T) {
	t.Setenv("SKILLSWAP_DATABASE_URL", "")
	if err := run(0, false); err == nil || err.Error() != "SKILLSWAP_DATABASE_URL is required" {
		t.Fatalf("expected missing URL error, got %v", err)
	}
}
