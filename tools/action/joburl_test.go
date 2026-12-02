// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Copyright © 2025 Ronmi Ren <ronmi.ren@gmail.com>

package action

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/raohwork/forgejo-mcp/tools"
)

func TestParseJobURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want jobRef
	}{
		{
			name: "job with attempt",
			raw:  "https://git.example.com/org/repo/actions/runs/992/jobs/3/attempt/1",
			want: jobRef{Owner: "org", Repo: "repo", RunNumber: 992, JobIndex: 3, Attempt: 1},
		},
		{
			name: "job without attempt, trailing slash",
			raw:  "https://git.example.com/org/repo/actions/runs/7/jobs/0/",
			want: jobRef{Owner: "org", Repo: "repo", RunNumber: 7, JobIndex: 0},
		},
		{
			name: "logs download link",
			raw:  "https://git.example.com/org/repo/actions/runs/7/jobs/2/attempt/3/logs",
			want: jobRef{Owner: "org", Repo: "repo", RunNumber: 7, JobIndex: 2, Attempt: 3},
		},
		{
			name: "instance under a subpath, query and fragment ignored",
			raw:  "https://example.com/forgejo/org/repo/actions/runs/5/jobs/1?foo=bar#L10",
			want: jobRef{Owner: "org", Repo: "repo", RunNumber: 5, JobIndex: 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseJobURL(tt.raw)
			if err != nil {
				t.Fatalf("parseJobURL(%q) error: %v", tt.raw, err)
			}
			if got != tt.want {
				t.Errorf("parseJobURL(%q) = %+v, want %+v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestParseJobURLRejects(t *testing.T) {
	for _, raw := range []string{
		"https://git.example.com/org/repo/actions/runs/992",
		"https://git.example.com/org/repo/actions/runs/992/jobs/x",
		"https://git.example.com/org/repo/issues/3",
		"https://git.example.com/org/repo/actions/runs/1/jobs/99999999999999999999",
	} {
		if ref, err := parseJobURL(raw); err == nil {
			t.Errorf("parseJobURL(%q) = %+v, want error", raw, ref)
		}
	}
}

// The web UI numbers the jobs of a run by ascending job ID; the URL index must
// land on the same job even when the API lists them in another order.
func TestResolveJobRefUsesUIOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/repos/org/repo/actions/runs":
			// A neighbour run first: the number must be matched exactly.
			w.Write([]byte(`{"total_count":2,"workflow_runs":[{"id":1550,"index_in_repo":991},{"id":1551,"index_in_repo":992}]}`))
		case "/api/v1/repos/org/repo/actions/runs/1551/jobs":
			w.Write([]byte(`[{"id":2359,"name":"validate-nginx"},{"id":2356,"name":"build"},{"id":2360,"name":"deploy"},{"id":2357,"name":"test"},{"id":2358,"name":"test-socks-tls"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cl, err := tools.NewClient(srv.URL, "token", "16.0.0", srv.Client())
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	job, err := resolveJobRef(cl, jobRef{Owner: "org", Repo: "repo", RunNumber: 992, JobIndex: 3})
	if err != nil {
		t.Fatalf("resolveJobRef: %v", err)
	}
	if job.ID != 2359 || job.Name != "validate-nginx" {
		t.Errorf("job at index 3 = %d %q, want 2359 validate-nginx", job.ID, job.Name)
	}

	if _, err := resolveJobRef(cl, jobRef{Owner: "org", Repo: "repo", RunNumber: 992, JobIndex: 5}); err == nil {
		t.Error("index past the last job: want error")
	}
	if _, err := resolveJobRef(cl, jobRef{Owner: "org", Repo: "repo", RunNumber: 993, JobIndex: 0}); err == nil {
		t.Error("run number absent from the response: want error")
	}
}
