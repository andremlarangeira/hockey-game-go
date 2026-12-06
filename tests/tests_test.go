package tests_test

import (
	"testing"

	"app/tests"
)

func TestResolveDatabaseURL(t *testing.T) {
	const fallback = "sqlite::memory:"

	cases := []struct {
		name      string
		input     string
		wantLocal bool
	}{
		{name: "empty", input: "", wantLocal: false},
		{name: "whitespace", input: "   ", wantLocal: false},
		{name: "sqlite_file", input: "sqlite:storage/database.sqlite", wantLocal: false},
		{name: "sqlite_memory", input: "sqlite::memory:", wantLocal: false},
		{name: "postgres_loopback_ip", input: "postgres://user@127.0.0.1:55432/hockey_go_test?sslmode=disable", wantLocal: true},
		{name: "postgresql_localhost", input: "postgresql://localhost:5432/hockey_go_test", wantLocal: true},
		{name: "postgres_unix_socket_tmp", input: "postgres:///hockey_go_test?host=/tmp", wantLocal: true},
		{name: "postgres_unix_socket_subdir", input: "postgres://user@/hockey_go_test?host=/tmp/hockey_go_pg", wantLocal: true},
		{name: "postgres_remote_dns", input: "postgres://user@db.prod.example.com:5432/prod", wantLocal: false},
		{name: "postgres_remote_ip", input: "postgres://user@10.0.0.5:5432/prod", wantLocal: false},
		{name: "postgres_multi_host_injection", input: "postgres://user@127.0.0.1,evil.example.com:5432/db", wantLocal: false},
		{name: "postgres_query_host_remote_override", input: "postgres://user@127.0.0.1:5432/db?host=evil.example.com", wantLocal: false},
		{name: "postgres_query_hostaddr_remote", input: "postgres://user@localhost:5432/db?hostaddr=203.0.113.10", wantLocal: false},
		{name: "postgres_query_hostaddr_loopback", input: "postgres://user@localhost:5432/db?hostaddr=127.0.0.1", wantLocal: true},
		{name: "postgres_empty_host", input: "postgres:///hockey_go_test", wantLocal: false},
		{name: "malformed_url", input: "postgres://[::1", wantLocal: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tests.ResolveDatabaseURL(tc.input)
			if tc.wantLocal {
				if got != tc.input {
					t.Fatalf("case %s: expected local postgres DSN to be preserved", tc.name)
				}
			} else {
				if got != fallback {
					t.Fatalf("case %s: expected fallback to %s", tc.name, fallback)
				}
			}
		})
	}
}
