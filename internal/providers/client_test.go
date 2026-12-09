package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type memorySettings struct {
	sync.Mutex
	v map[string][]byte
}

func (s *memorySettings) SetSetting(k string, v any) error {
	s.Lock()
	defer s.Unlock()
	b, e := json.Marshal(v)
	s.v[k] = b
	return e
}
func (s *memorySettings) GetSetting(k string, v any) error {
	s.Lock()
	defer s.Unlock()
	b := s.v[k]
	if len(b) == 0 {
		return fmt.Errorf("missing")
	}
	return json.Unmarshal(b, v)
}
func testManager() *Manager { return New(&memorySettings{v: map[string][]byte{}}) }
func TestEndpointPreservesPrefix(t *testing.T) {
	for _, base := range []string{"https://example.com/proxy/v1", "https://example.com/proxy/v1/", "https://example.com/proxy/v1/chat/completions"} {
		if got := Endpoint(base, "chat/completions"); got != "https://example.com/proxy/v1/chat/completions" {
			t.Fatal(got)
		}
	}
}
func TestRealHTTPContractWithMockAndErrorRedaction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/proxy/v1/chat/completions" {
			t.Error(r.URL.Path)
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected key")
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		if body["model"] == "bad" {
			w.WriteHeader(401)
			fmt.Fprint(w, "secret-server-detail")
			return
		}
		if body["model"] == "slow" {
			time.Sleep(50 * time.Millisecond)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"你好"}}],"usage":{"prompt_tokens":4,"completion_tokens":2}}`)
	}))
	defer server.Close()
	m := testManager()
	c := Config{ID: "llm", Name: "mock only", BaseURL: server.URL + "/proxy/v1", Model: "mock", Mode: "chat-completions", Timeout: 5}
	if _, e := m.Save(c, "", false); e != nil {
		t.Fatal(e)
	}
	text, u, e := m.Text(context.Background(), "llm", "test", "")
	if e != nil || text != "你好" || u.Input != 4 {
		t.Fatal(text, u, e)
	}
	c.Model = "bad"
	m.Save(c, "", false)
	_, _, e = m.Text(context.Background(), "llm", "test", "")
	if e == nil || strings.Contains(e.Error(), "secret-server-detail") {
		t.Fatal("unsafe error", e)
	}
	c.Model = "slow"
	m.Save(c, "", false)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, e = m.Text(ctx, "llm", "test", "")
	if e == nil || !strings.Contains(e.Error(), "PROVIDER_INTERRUPTED") {
		t.Fatal(e)
	}
}
func TestInvalidProviderParametersAndURLs(t *testing.T) {
	m := testManager()
	c := Config{ID: "llm", BaseURL: "https://user:pass@example.com/v1", Model: "model", Mode: "chat-completions", Timeout: 5}
	if _, e := m.Save(c, "", false); e == nil {
		t.Fatal("embedded credentials accepted")
	}
	c.BaseURL = "https://example.com/v1"
	c.Parameters = map[string]any{"api_key": "x"}
	if _, e := m.Save(c, "", false); e == nil {
		t.Fatal("credential parameter accepted")
	}
}
