// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Copyright © 2025 Ronmi Ren <ronmi.ren@gmail.com>

package issue

import (
	"context"
	"fmt"
	"strings"

	"codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v2"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/raohwork/forgejo-mcp/tools"
	"github.com/raohwork/forgejo-mcp/types"
)

// PatchIssueBodyParams defines the parameters for the patch_issue_body tool.
// It identifies the issue and carries the exact text to find and what to put
// in its place.
type PatchIssueBodyParams struct {
	// Owner is the username or organization name that owns the repository.
	Owner string `json:"owner"`
	// Repo is the name of the repository.
	Repo string `json:"repo"`
	// Index is the issue number.
	Index int `json:"index"`
	// Search is the exact text to find in the current body.
	Search string `json:"search"`
	// Replace is the text to put in its place. Empty deletes the match.
	Replace string `json:"replace"`
	// AllowMultiple permits a search that matches more than once; without it
	// an ambiguous match is refused.
	AllowMultiple bool `json:"allow_multiple,omitempty"`
	// DryRun reports what would change without writing it.
	DryRun bool `json:"dry_run,omitempty"`
}

// applyBodyPatch replaces `search` with `replace` in `body`.
//
// The count guard is the whole point of the tool. `edit_issue` can only replace
// a body wholesale, which means a client that wants to touch one section has to
// send back everything else too — including whatever a human changed between the
// read and the write. A patch touches only the matched text, and refuses rather
// than guess when the match is ambiguous.
func applyBodyPatch(body, search, replace string, allowMultiple bool) (string, error) {
	if search == "" {
		return "", fmt.Errorf("search text must not be empty")
	}

	count := strings.Count(body, search)
	switch {
	case count == 0:
		return "", fmt.Errorf("search text not found in the issue body")
	case count > 1 && !allowMultiple:
		return "", fmt.Errorf(
			"search text matches %d times (expected exactly 1); pass allow_multiple to replace them all",
			count)
	}

	n := 1
	if allowMultiple {
		n = -1
	}
	return strings.Replace(body, search, replace, n), nil
}

// PatchIssueBodyImpl implements the MCP tool for patching part of an issue body.
type PatchIssueBodyImpl struct {
	Client *tools.Client
}

// Definition describes the `patch_issue_body` tool. It requires the issue's
// `index` plus the `search`/`replace` pair, and refuses an ambiguous match
// unless `allow_multiple` is set. It is not idempotent: applying the same patch
// twice fails the second time, because the search text is gone.
func (PatchIssueBodyImpl) Definition() *mcp.Tool {
	return &mcp.Tool{
		Name:  "patch_issue_body",
		Title: "Patch Issue Body",
		Description: "Replace an exact fragment of an issue's body, leaving the rest of it untouched. " +
			"Safer than edit_issue for a body written partly by someone else: it never sends back text " +
			"it did not change, so a concurrent edit outside the fragment cannot be clobbered. " +
			"Refuses when the search text is missing, or matches more than once without allow_multiple.",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: tools.BoolPtr(false),
			IdempotentHint:  false,
		},
		InputSchema: &jsonschema.Schema{
			Type: "object",
			Properties: map[string]*jsonschema.Schema{
				"owner": {
					Type:        "string",
					Description: "Repository owner (username or organization name)",
				},
				"repo": {
					Type:        "string",
					Description: "Repository name",
				},
				"index": {
					Type:        "integer",
					Description: "Issue index number",
				},
				"search": {
					Type:        "string",
					Description: "Exact text to find in the current body, newlines and all",
				},
				"replace": {
					Type:        "string",
					Description: "Text to put in its place (empty string deletes the match)",
				},
				"allow_multiple": {
					Type:        "boolean",
					Description: "Replace every occurrence (optional, defaults to false — an ambiguous match is refused)",
				},
				"dry_run": {
					Type:        "boolean",
					Description: "Report the result without writing it (optional, defaults to false)",
				},
			},
			Required: []string{"owner", "repo", "index", "search", "replace"},
		},
	}
}

// Handler implements the logic for patching an issue body: read the current
// body, apply the patch locally, then write it back with the SDK's edit call.
func (impl PatchIssueBodyImpl) Handler() mcp.ToolHandlerFor[PatchIssueBodyParams, any] {
	return func(ctx context.Context, req *mcp.CallToolRequest, args PatchIssueBodyParams) (*mcp.CallToolResult, any, error) {
		p := args

		current, _, err := impl.Client.GetIssue(p.Owner, p.Repo, int64(p.Index))
		if err != nil {
			return nil, nil, fmt.Errorf("failed to get issue: %w", err)
		}

		patched, err := applyBodyPatch(current.Body, p.Search, p.Replace, p.AllowMultiple)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to patch issue #%d: %w", p.Index, err)
		}

		if patched == current.Body {
			return &mcp.CallToolResult{
				Content: []mcp.Content{
					&mcp.TextContent{
						Text: fmt.Sprintf("Issue #%d already reads that way — nothing written", p.Index),
					},
				},
			}, nil, nil
		}

		if p.DryRun {
			return &mcp.CallToolResult{
				Content: []mcp.Content{
					&mcp.TextContent{
						Text: fmt.Sprintf("Dry run — issue #%d not written. Resulting body:\n\n%s",
							p.Index, patched),
					},
				},
			}, nil, nil
		}

		issue, _, err := impl.Client.EditIssue(p.Owner, p.Repo, int64(p.Index), forgejo.EditIssueOption{
			Body: &patched,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("failed to edit issue: %w", err)
		}

		issueWrapper := &types.Issue{Issue: issue}

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{
					Text: issueWrapper.ToMarkdown(),
				},
			},
		}, nil, nil
	}
}
