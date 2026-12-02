package cmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/raohwork/forgejo-mcp/tools"
)

func TestStreamableHTTPExpiresAbandonedSessions(t *testing.T) {
	const timeout = time.Second
	h := newHTTPMux(func(*http.Request) *mcp.Server { return createServer(&tools.Client{}) }, timeout)
	request := func(method, body, id string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/", strings.NewReader(body))
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Content-Type", "application/json")
		if id != "" {
			req.Header.Set("Mcp-Session-Id", id)
		}
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		return r
	}
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"local-test","version":"1"}}}`
	initialized := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	gBefore := runtime.NumGoroutine()
	ids := make(map[string]bool)
	for range 64 {
		r := request(http.MethodPost, init, "")
		id := r.Header().Get("Mcp-Session-Id")
		if r.Code != 200 || id == "" || ids[id] {
			t.Fatalf("initialize: HTTP %d, unique session ID = %v", r.Code, id != "" && !ids[id])
		}
		ids[id] = true
		if r := request(http.MethodPost, initialized, id); r.Code != http.StatusAccepted {
			t.Fatalf("initialized: HTTP %d", r.Code)
		}
		if len(ids) == 1 {
			r := request(http.MethodPost, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, id)
			if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"name":"list_repo_issues"`) {
				t.Fatalf("tools/list on active session: HTTP %d: %s", r.Code, r.Body.String())
			}
		}
	}
	time.Sleep(timeout + 100*time.Millisecond)
	runtime.GC()
	runtime.ReadMemStats(&after)
	remaining := 0
	for id := range ids {
		r := request(http.MethodDelete, "", id)
		if r.Code != http.StatusNotFound {
			remaining++
		}
	}
	t.Logf("sessions left after idle timeout: %d/%d; heap delta %.1f MiB; goroutine delta %d", remaining, len(ids), float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/(1<<20), runtime.NumGoroutine()-gBefore)
	if remaining != 0 {
		t.Fatalf("%d abandoned sessions did not expire", remaining)
	}
	if r := request(http.MethodPost, init, ""); r.Code != http.StatusOK || r.Header().Get("Mcp-Session-Id") == "" {
		t.Fatalf("initialize after expiry: HTTP %d", r.Code)
	} else {
		request(http.MethodDelete, "", r.Header().Get("Mcp-Session-Id"))
	}
}

func TestLegacySSEListsTools(t *testing.T) {
	server := httptest.NewServer(newHTTPMux(func(*http.Request) *mcp.Server {
		return createServer(&tools.Client{})
	}, time.Minute))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.SSEClientTransport{Endpoint: server.URL + "/sse"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if tool.Name == "list_repo_issues" {
			return
		}
	}
	t.Fatal("legacy SSE tools/list did not return list_repo_issues")
}
