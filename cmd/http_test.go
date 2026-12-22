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

func TestStreamableHTTPStatelessJSON(t *testing.T) {
	h := newHTTPMux(func(*http.Request) *mcp.Server { return createServer(&tools.Client{}) })

	doReq := func(method, path, body, sessionID string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if method == http.MethodGet {
			req.Header.Set("Accept", "text/event-stream")
		} else {
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Content-Type", "application/json")
		}
		if sessionID != "" {
			req.Header.Set("Mcp-Session-Id", sessionID)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"local-test","version":"1"}}}`
	r := doReq(http.MethodPost, "/mcp", initBody, "")
	if r.Code != http.StatusOK {
		t.Fatalf("initialize: HTTP %d: %s", r.Code, r.Body.String())
	}
	if ct := r.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("initialize Content-Type: got %q, want application/json", ct)
	}

	// Requests without a session ID or with a stale session ID (e.g. after container restart) must succeed.
	toolsBody := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
	for _, sid := range []string{"", "STALE-SESSION-ID-AFTER-RESTART"} {
		r = doReq(http.MethodPost, "/mcp", toolsBody, sid)
		if r.Code != http.StatusOK {
			t.Fatalf("tools/list (session=%q): HTTP %d: %s", sid, r.Code, r.Body.String())
		}
		if ct := r.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Fatalf("tools/list (session=%q) Content-Type: got %q, want application/json", sid, ct)
		}
		if !strings.Contains(r.Body.String(), `"name":"merge_pull_request"`) {
			t.Fatalf("tools/list (session=%q) missing merge_pull_request: %s", sid, r.Body.String())
		}
	}

	// Standalone SSE GET must return 405 Method Not Allowed with Allow: POST.
	for _, path := range []string{"/", "/mcp", "/sse"} {
		r = doReq(http.MethodGet, path, "", "")
		if r.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s: got HTTP %d, want 405", path, r.Code)
		}
		if allow := r.Header().Get("Allow"); allow != http.MethodPost {
			t.Fatalf("GET %s: got Allow=%q, want POST", path, allow)
		}
	}
}

func TestStreamableHTTPClientListsTools(t *testing.T) {
	server := httptest.NewServer(newHTTPMux(func(*http.Request) *mcp.Server {
		return createServer(&tools.Client{})
	}))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatalf("StreamableClientTransport.Connect failed: %v", err)
	}
	defer session.Close()

	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	var hasListIssues, hasMergePR bool
	for _, tool := range list.Tools {
		switch tool.Name {
		case "list_repo_issues":
			hasListIssues = true
		case "merge_pull_request":
			hasMergePR = true
		}
	}
	if !hasListIssues || !hasMergePR {
		t.Fatalf("expected list_repo_issues and merge_pull_request in tools/list (got list_repo_issues=%v, merge_pull_request=%v)", hasListIssues, hasMergePR)
	}
}

func TestStreamableHTTPStatelessNoGoroutineLeak(t *testing.T) {
	h := newHTTPMux(func(*http.Request) *mcp.Server { return createServer(&tools.Client{}) })

	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"local-test","version":"1"}}}`
	toolsBody := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`

	runtime.GC()
	gBefore := runtime.NumGoroutine()

	for range 64 {
		for _, body := range []string{initBody, toolsBody} {
			req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("POST /mcp: HTTP %d: %s", rec.Code, rec.Body.String())
			}
		}
	}

	runtime.GC()
	if delta := runtime.NumGoroutine() - gBefore; delta > 2 {
		t.Fatalf("unexpected goroutine growth after 64 stateless requests: +%d", delta)
	}
}
