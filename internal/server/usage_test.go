package server

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"factory/internal/host"
	"factory/internal/meter"
	"factory/internal/vault"
)

func TestRunAndCredentialUsage(t *testing.T) {
	e := newEnv(t)
	ledger, err := meter.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.Open(t.TempDir(), filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	cred, _ := v.Add("", vault.ClaudeSubscription, "", "sk-ant-oat01-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1234")
	e.srv.Meter, e.srv.Vault = ledger, v

	const id = "20260101-000000-abcdef"
	if err := e.central.Save(&host.Run{ID: id, State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
	// A run that made no request yet used nothing.
	code, body := do(t, "GET", e.ts.URL+"/api/runs/"+id+"/usage", "")
	var use meter.RunUse
	if code != 200 || json.Unmarshal([]byte(body), &use) != nil || use.Requests != 0 {
		t.Fatalf("before = %d %s", code, body)
	}

	ledger.Record(id, cred.ID, meter.Answer{Model: "claude-sonnet-5-5", Tokens: meter.Tokens{Input: 1000, Output: 100}})
	code, body = do(t, "GET", e.ts.URL+"/api/runs/"+id+"/usage", "")
	if json.Unmarshal([]byte(body), &use) != nil || code != 200 || use.Requests != 1 || use.Models["claude-sonnet-5-5"] == nil || use.Cost != 0.003 {
		t.Fatalf("after = %d %s", code, body)
	}
	if code, _ := do(t, "GET", e.ts.URL+"/api/runs/20990101-000000-ffffff/usage", ""); code != 404 {
		t.Fatalf("an unknown run = %d", code)
	}

	// The credential shows what this server's runs used of it.
	_, body = do(t, "GET", e.ts.URL+"/api/credentials", "")
	var list struct {
		Credentials []struct {
			ID      string `json:"id"`
			Factory *Share `json:"factory"`
		} `json:"credentials"`
	}
	if json.Unmarshal([]byte(body), &list) != nil || len(list.Credentials) != 1 || list.Credentials[0].Factory == nil ||
		list.Credentials[0].Factory.Five.Tokens.Input != 1000 || list.Credentials[0].Factory.Week.Requests != 1 {
		t.Fatalf("credentials = %s", body)
	}
}
