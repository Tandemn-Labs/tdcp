package main

import (
	"strings"
	"testing"
)

func TestInvalidConfiguration(t *testing.T) {
	for _, test := range []struct {
		name, databaseURL, timeout, message string
	}{
		{"missing database", "", "1h", "DATABASE_URL is required"},
		{"missing timeout", "postgres://localhost/resource_map", "", "CLUSTER_TIMEOUT"},
		{"invalid timeout", "postgres://localhost/resource_map", "later", "CLUSTER_TIMEOUT"},
		{"zero timeout", "postgres://localhost/resource_map", "0s", "CLUSTER_TIMEOUT"},
		{"negative timeout", "postgres://localhost/resource_map", "-1s", "CLUSTER_TIMEOUT"},
		{"below database precision", "postgres://localhost/resource_map", "1ns", "CLUSTER_TIMEOUT"},
		{"invalid database URL", "postgres://owner:secret@%xx/resource_map", "1h", "DATABASE_URL is invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", test.databaseURL)
			t.Setenv("CLUSTER_TIMEOUT", test.timeout)
			err := run(t.Context())
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("got %v, want %q", err, test.message)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("configuration error exposed database credentials")
			}
		})
	}
}
