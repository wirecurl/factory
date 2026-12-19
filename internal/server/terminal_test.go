package server

import (
	"strings"
	"testing"

	"golang.org/x/net/websocket"

	"factory/internal/auth"
	"factory/internal/host"
)

func TestOnlyTheOwnerOpensATerminalFromFactorysOwnPage(t *testing.T) {
	e := newEnv(t)
	st, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := st.AddUser(auth.NewHandle(), "Bob", auth.Member, auth.Passkey{ID: "b"})
	cy, _ := st.AddUser(auth.NewHandle(), "Cy", auth.Member, auth.Passkey{ID: "c"})
	_, bobKey, _ := st.NewKey(bob.ID, "script")
	_, cyKey, _ := st.NewKey(cy.ID, "script")
	e.srv.Auth = &auth.Passkeys{Store: st}

	const id = "20260101-000000-cccccc"
	if err := e.hostStore.Save(&host.Run{ID: id, Owner: "Bob", State: host.StateIdle}); err != nil {
		t.Fatal(err)
	}
	e.waitFor(t, "the run is mirrored", func() bool { _, err := e.central.Load(id); return err == nil })

	wsURL := "ws" + strings.TrimPrefix(e.ts.URL, "http") + "/api/runs/" + id + "/terminal"
	dial := func(key, origin string) (*websocket.Conn, error) {
		c, err := websocket.NewConfig(wsURL, origin)
		if err != nil {
			t.Fatal(err)
		}
		c.Header.Set("Authorization", "Bearer "+key)
		return websocket.DialConfig(c)
	}
	if _, err := dial(cyKey, e.ts.URL); err == nil {
		t.Fatal("someone else opened a terminal in Bob's run")
	}
	if _, err := dial(bobKey, "https://elsewhere.example"); err == nil {
		t.Fatal("another site opened a terminal")
	}

	ws, err := dial(bobKey, e.ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	var got terminalError
	if err := websocket.JSON.Receive(ws, &got); err != nil || got.Code != "asleep" {
		t.Fatalf("a sleeping sandbox: %+v, %v", got, err)
	}
}
