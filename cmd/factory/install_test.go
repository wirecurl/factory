package main

import (
	"maps"
	"testing"
)

func TestServeArgs(t *testing.T) {
	unit := `[Service]
ExecStart=/usr/local/bin/factory serve --addr 127.0.0.1:8080 --link-addr :7443 --domain f.example.com --email=a@example.com
Restart=on-failure
`
	got, ok := serveArgs(unit)
	want := map[string]string{"addr": "127.0.0.1:8080", "link-addr": ":7443", "domain": "f.example.com", "email": "a@example.com"}
	if !ok || !maps.Equal(got, want) {
		t.Fatalf("serveArgs = %v, %v; want %v", got, ok, want)
	}
	if _, ok := serveArgs(""); ok {
		t.Fatal("no unit has no args")
	}
	if _, ok := serveArgs("ExecStart=/usr/local/bin/factory host\n"); ok {
		t.Fatal("a host unit is not a server's")
	}
}
