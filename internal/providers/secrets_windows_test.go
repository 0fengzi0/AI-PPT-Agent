//go:build windows

package providers

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWindowsVaultNeverReturnsKey(t *testing.T) {
	m := testManager()
	key := "test-only-not-a-real-key"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("key did not reach intended provider")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer server.Close()
	c := Config{ID: "llm", Name: "vault test", BaseURL: server.URL, Model: "mock", Mode: "chat-completions", Timeout: 5}
	if _, e := m.Save(c, key, false); e != nil {
		t.Fatal(e)
	}
	var sealed []byte
	m.settings.GetSetting("credential.llm", &sealed)
	if bytes.Contains(sealed, []byte(key)) {
		t.Fatal("key persisted in clear")
	}
	if !m.List()[0].HasKey {
		t.Fatal("missing masked state")
	}
	if _, _, e := m.Text(context.Background(), "llm", "test", ""); e != nil {
		t.Fatal(e)
	}
	m.Save(c, "", true)
	if m.List()[0].HasKey {
		t.Fatal("key not cleared")
	}
}
