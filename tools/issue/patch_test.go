// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Copyright © 2025 Ronmi Ren <ronmi.ren@gmail.com>

package issue

import (
	"strings"
	"testing"
)

const patchTestBody = `Some prose a human wrote.

<!-- managed:begin -->
status: in-progress
<!-- managed:end -->

/cc @someone — a note added after the block.`

func TestApplyBodyPatch(t *testing.T) {
	tests := []struct {
		name          string
		body          string
		search        string
		replace       string
		allowMultiple bool
		want          string
		wantErr       string
	}{
		{
			name:    "replaces the match and leaves the rest byte-for-byte",
			body:    patchTestBody,
			search:  "status: in-progress",
			replace: "status: done",
			want:    strings.Replace(patchTestBody, "status: in-progress", "status: done", 1),
		},
		{
			name:    "a multi-line search matches across newlines",
			body:    patchTestBody,
			search:  "<!-- managed:begin -->\nstatus: in-progress\n<!-- managed:end -->",
			replace: "<!-- managed:begin -->\nstatus: done\n<!-- managed:end -->",
			want:    strings.Replace(patchTestBody, "status: in-progress", "status: done", 1),
		},
		{
			name:    "an empty replacement deletes the match",
			body:    "keep this\ndrop this\n",
			search:  "drop this\n",
			replace: "",
			want:    "keep this\n",
		},
		{
			name:    "a missing search is refused, not appended",
			body:    patchTestBody,
			search:  "status: blocked",
			replace: "status: done",
			wantErr: "not found",
		},
		{
			// The whole reason the tool exists: an ambiguous match means the
			// caller does not know which occurrence it is editing.
			name:    "an ambiguous search is refused",
			body:    "dup\nmiddle\ndup\n",
			search:  "dup",
			replace: "x",
			wantErr: "matches 2 times",
		},
		{
			name:          "allow_multiple replaces every occurrence",
			body:          "dup\nmiddle\ndup\n",
			search:        "dup",
			replace:       "x",
			allowMultiple: true,
			want:          "x\nmiddle\nx\n",
		},
		{
			name:    "an empty search is refused",
			body:    patchTestBody,
			search:  "",
			replace: "anything",
			wantErr: "must not be empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := applyBodyPatch(tt.body, tt.search, tt.replace, tt.allowMultiple)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected an error containing %q, got none", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected an error containing %q, got %q", tt.wantErr, err.Error())
				}
				if got != "" {
					t.Fatalf("expected no body on error, got %q", got)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("patched body mismatch:\n got: %q\nwant: %q", got, tt.want)
			}
		})
	}
}

// A patch is not idempotent by design — the second application cannot find its
// own search text any more, and saying so is better than writing twice.
func TestApplyBodyPatchIsNotIdempotent(t *testing.T) {
	once, err := applyBodyPatch(patchTestBody, "status: in-progress", "status: done", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err = applyBodyPatch(once, "status: in-progress", "status: done", false); err == nil {
		t.Fatal("expected the second application to fail, it succeeded")
	}
}
