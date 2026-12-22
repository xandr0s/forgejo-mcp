// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Copyright © 2025 Ronmi Ren <ronmi.ren@gmail.com>

package pullreq

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v2"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/raohwork/forgejo-mcp/tools"
)

const testForgejoVersion = "11.0.1+gitea-1.22.0"

func TestMergePullRequestDefinition(t *testing.T) {
	def := (MergePullRequestImpl{}).Definition()

	if def.Name != "merge_pull_request" {
		t.Fatalf("expected tool name merge_pull_request, got %q", def.Name)
	}
	if def.Annotations == nil {
		t.Fatal("expected tool annotations to be set")
	}
	if def.Annotations.ReadOnlyHint {
		t.Error("expected ReadOnlyHint=false")
	}
	if def.Annotations.DestructiveHint == nil || !*def.Annotations.DestructiveHint {
		t.Error("expected DestructiveHint=true")
	}
	if def.Annotations.IdempotentHint {
		t.Error("expected IdempotentHint=false")
	}

	schema, ok := def.InputSchema.(*jsonschema.Schema)
	if !ok || schema == nil {
		t.Fatalf("expected *jsonschema.Schema input schema, got %T", def.InputSchema)
	}

	for _, req := range []string{"owner", "repo", "index"} {
		if !slices.Contains(schema.Required, req) {
			t.Errorf("expected %q in required fields, got %v", req, schema.Required)
		}
	}
	if _, hasForce := schema.Properties["force_merge"]; hasForce {
		t.Error("force_merge must not be exposed in input schema")
	}

	methodProp, ok := schema.Properties["method"]
	if !ok {
		t.Fatal("expected method property in input schema")
	}
	wantEnum := []any{"merge", "rebase", "rebase-merge", "squash", "fast-forward-only"}
	if !slices.Equal(methodProp.Enum, wantEnum) {
		t.Errorf("method enum mismatch: got %v, want %v", methodProp.Enum, wantEnum)
	}
}

func TestBuildMergeOption(t *testing.T) {
	tests := []struct {
		name      string
		params    MergePullRequestParams
		wantOwner string
		wantRepo  string
		wantOpt   forgejo.MergePullRequestOption
		wantErr   string
	}{
		{
			name: "defaults to merge with force_merge=false and delete_branch_after_merge=false",
			params: MergePullRequestParams{
				Owner: "x-projects",
				Repo:  "forgejo-mcp",
				Index: 7,
			},
			wantOwner: "x-projects",
			wantRepo:  "forgejo-mcp",
			wantOpt: forgejo.MergePullRequestOption{
				Style:                  forgejo.MergeStyleMerge,
				DeleteBranchAfterMerge: false,
				ForceMerge:             false,
			},
		},
		{
			name: "trims owner repo method and head_commit_id, preserves title and message",
			params: MergePullRequestParams{
				Owner:                  " x-projects ",
				Repo:                   " forgejo-mcp ",
				Index:                  12,
				Method:                 " squash ",
				Title:                  "feat: add merge_pull_request",
				Message:                "line 1\nline 2",
				DeleteBranchAfterMerge: true,
				HeadCommitID:           " deadbeef ",
			},
			wantOwner: "x-projects",
			wantRepo:  "forgejo-mcp",
			wantOpt: forgejo.MergePullRequestOption{
				Style:                  forgejo.MergeStyleSquash,
				Title:                  "feat: add merge_pull_request",
				Message:                "line 1\nline 2",
				DeleteBranchAfterMerge: true,
				ForceMerge:             false,
				HeadCommitId:           "deadbeef",
			},
		},
		{
			name:    "rebase allowed",
			params:  MergePullRequestParams{Owner: "o", Repo: "r", Index: 1, Method: "rebase"},
			wantOpt: forgejo.MergePullRequestOption{Style: forgejo.MergeStyleRebase},
		},
		{
			name:    "rebase-merge allowed",
			params:  MergePullRequestParams{Owner: "o", Repo: "r", Index: 1, Method: "rebase-merge"},
			wantOpt: forgejo.MergePullRequestOption{Style: forgejo.MergeStyleRebaseMerge},
		},
		{
			name:    "fast-forward-only allowed",
			params:  MergePullRequestParams{Owner: "o", Repo: "r", Index: 1, Method: "fast-forward-only"},
			wantOpt: forgejo.MergePullRequestOption{Style: forgejo.MergeStyle("fast-forward-only")},
		},
		{
			name:    "empty owner rejected",
			params:  MergePullRequestParams{Owner: "   ", Repo: "r", Index: 1},
			wantErr: "owner must not be empty",
		},
		{
			name:    "empty repo rejected",
			params:  MergePullRequestParams{Owner: "o", Repo: "", Index: 1},
			wantErr: "repo must not be empty",
		},
		{
			name:    "zero index rejected",
			params:  MergePullRequestParams{Owner: "o", Repo: "r", Index: 0},
			wantErr: "index must be a positive integer",
		},
		{
			name:    "negative index rejected",
			params:  MergePullRequestParams{Owner: "o", Repo: "r", Index: -3},
			wantErr: "index must be a positive integer",
		},
		{
			name:    "unsupported method rejected",
			params:  MergePullRequestParams{Owner: "o", Repo: "r", Index: 1, Method: "manually-merged"},
			wantErr: "invalid merge method",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			owner, repo, opt, err := buildMergeOption(tt.params)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %q", tt.wantErr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantOwner != "" && owner != tt.wantOwner {
				t.Errorf("owner mismatch: got %q, want %q", owner, tt.wantOwner)
			}
			if tt.wantRepo != "" && repo != tt.wantRepo {
				t.Errorf("repo mismatch: got %q, want %q", repo, tt.wantRepo)
			}
			if opt != tt.wantOpt {
				t.Errorf("option mismatch:\n got: %+v\nwant: %+v", opt, tt.wantOpt)
			}
		})
	}
}

func TestMergePullRequestHandler(t *testing.T) {
	t.Run("success with defaults", func(t *testing.T) {
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("expected POST, got %s", r.Method)
			}
			if r.URL.Path != "/api/v1/repos/myorg/myrepo/pulls/42/merge" {
				t.Errorf("unexpected path: %s", r.URL.Path)
			}
			if r.Header.Get("Authorization") != "token test-token" {
				t.Errorf("unexpected Authorization header: %q", r.Header.Get("Authorization"))
			}
			if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
				t.Fatalf("failed to decode request body: %v", err)
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		cl, err := tools.NewClient(server.URL, "test-token", testForgejoVersion, server.Client())
		if err != nil {
			t.Fatalf("NewClient failed: %v", err)
		}

		res, _, err := (MergePullRequestImpl{Client: cl}).Handler()(context.Background(), nil, MergePullRequestParams{
			Owner: "myorg",
			Repo:  "myrepo",
			Index: 42,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if gotBody["Do"] != "merge" {
			t.Errorf("expected Do=merge, got %v", gotBody["Do"])
		}
		if gotBody["delete_branch_after_merge"] != false {
			t.Errorf("expected delete_branch_after_merge=false, got %v", gotBody["delete_branch_after_merge"])
		}
		if gotBody["force_merge"] != false {
			t.Errorf("expected force_merge=false, got %v", gotBody["force_merge"])
		}

		txt := res.Content[0].(*mcp.TextContent).Text
		if !strings.Contains(txt, "#42") || !strings.Contains(txt, "myorg/myrepo") || !strings.Contains(txt, "merge") {
			t.Errorf("unexpected result text: %q", txt)
		}
		if strings.Contains(txt, "deletion") {
			t.Errorf("did not expect branch deletion notice when delete_branch_after_merge=false: %q", txt)
		}
	})

	t.Run("success with squash and all optional fields", func(t *testing.T) {
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
				t.Fatalf("failed to decode request body: %v", err)
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		cl, err := tools.NewClient(server.URL, "test-token", testForgejoVersion, server.Client())
		if err != nil {
			t.Fatalf("NewClient failed: %v", err)
		}

		res, _, err := (MergePullRequestImpl{Client: cl}).Handler()(context.Background(), nil, MergePullRequestParams{
			Owner:                  "myorg",
			Repo:                   "myrepo",
			Index:                  9,
			Method:                 "squash",
			Title:                  "feat: title",
			Message:                "detailed message",
			DeleteBranchAfterMerge: true,
			HeadCommitID:           "abc123def456",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if gotBody["Do"] != "squash" {
			t.Errorf("expected Do=squash, got %v", gotBody["Do"])
		}
		if gotBody["MergeTitleField"] != "feat: title" {
			t.Errorf("expected MergeTitleField='feat: title', got %v", gotBody["MergeTitleField"])
		}
		if gotBody["MergeMessageField"] != "detailed message" {
			t.Errorf("expected MergeMessageField='detailed message', got %v", gotBody["MergeMessageField"])
		}
		if gotBody["delete_branch_after_merge"] != true {
			t.Errorf("expected delete_branch_after_merge=true, got %v", gotBody["delete_branch_after_merge"])
		}
		if gotBody["head_commit_id"] != "abc123def456" {
			t.Errorf("expected head_commit_id='abc123def456', got %v", gotBody["head_commit_id"])
		}
		if gotBody["force_merge"] != false {
			t.Errorf("expected force_merge=false, got %v", gotBody["force_merge"])
		}

		txt := res.Content[0].(*mcp.TextContent).Text
		if !strings.Contains(txt, "squash") || !strings.Contains(txt, "Source branch deletion requested.") {
			t.Errorf("unexpected result text: %q", txt)
		}
	})

	t.Run("success with fast-forward-only", func(t *testing.T) {
		var gotBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
				t.Fatalf("failed to decode request body: %v", err)
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		cl, err := tools.NewClient(server.URL, "test-token", testForgejoVersion, server.Client())
		if err != nil {
			t.Fatalf("NewClient failed: %v", err)
		}

		_, _, err = (MergePullRequestImpl{Client: cl}).Handler()(context.Background(), nil, MergePullRequestParams{
			Owner:  "myorg",
			Repo:   "myrepo",
			Index:  3,
			Method: "fast-forward-only",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if gotBody["Do"] != "fast-forward-only" {
			t.Errorf("expected Do=fast-forward-only, got %v", gotBody["Do"])
		}
	})

	httpErrors := []struct {
		name     string
		status   int
		body     string
		contains []string
	}{
		{
			name:     "404 not found",
			status:   http.StatusNotFound,
			body:     `{"message":"The target couldn't be found."}`,
			contains: []string{"HTTP 404", "not found", "The target couldn't be found."},
		},
		{
			name:     "405 not allowed",
			status:   http.StatusMethodNotAllowed,
			body:     ``,
			contains: []string{"HTTP 405", "branch protection", "405"},
		},
		{
			name:     "409 conflict",
			status:   http.StatusConflict,
			body:     `{"message":"head commit sha does not match"}`,
			contains: []string{"HTTP 409", "conflict", "head commit sha does not match"},
		},
		{
			name:     "413 quota exceeded",
			status:   http.StatusRequestEntityTooLarge,
			body:     `{"message":"quota exceeded"}`,
			contains: []string{"HTTP 413", "quota exceeded"},
		},
		{
			name:     "423 repo archived",
			status:   http.StatusLocked,
			body:     `{"message":"repository is archived"}`,
			contains: []string{"HTTP 423", "archived"},
		},
	}

	for _, tc := range httpErrors {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			cl, err := tools.NewClient(server.URL, "test-token", testForgejoVersion, server.Client())
			if err != nil {
				t.Fatalf("NewClient failed: %v", err)
			}

			_, _, err = (MergePullRequestImpl{Client: cl}).Handler()(context.Background(), nil, MergePullRequestParams{
				Owner: "myorg",
				Repo:  "myrepo",
				Index: 5,
			})
			if err == nil {
				t.Fatalf("expected error for HTTP %d, got nil", tc.status)
			}
			for _, want := range tc.contains {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected error to contain %q, got %q", want, err.Error())
				}
			}
		})
	}

	t.Run("unexpected 204 returns error instead of false success", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()

		cl, err := tools.NewClient(server.URL, "test-token", testForgejoVersion, server.Client())
		if err != nil {
			t.Fatalf("NewClient failed: %v", err)
		}

		_, _, err = (MergePullRequestImpl{Client: cl}).Handler()(context.Background(), nil, MergePullRequestParams{
			Owner: "myorg",
			Repo:  "myrepo",
			Index: 5,
		})
		if err == nil || !strings.Contains(err.Error(), "204") {
			t.Fatalf("expected error mentioning status 204, got %v", err)
		}
	})

	t.Run("validation failure sends no HTTP request", func(t *testing.T) {
		var calls atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		cl, err := tools.NewClient(server.URL, "test-token", testForgejoVersion, server.Client())
		if err != nil {
			t.Fatalf("NewClient failed: %v", err)
		}

		_, _, err = (MergePullRequestImpl{Client: cl}).Handler()(context.Background(), nil, MergePullRequestParams{
			Owner:  "myorg",
			Repo:   "myrepo",
			Index:  0,
			Method: "invalid",
		})
		if err == nil {
			t.Fatal("expected validation error, got nil")
		}
		if calls.Load() != 0 {
			t.Fatalf("expected 0 HTTP calls on validation error, got %d", calls.Load())
		}
	})
}
