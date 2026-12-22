// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Copyright © 2025 Ronmi Ren <ronmi.ren@gmail.com>

package pullreq

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v2"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/raohwork/forgejo-mcp/tools"
)

const mergeStyleFastForwardOnly forgejo.MergeStyle = "fast-forward-only"

var allowedMergeMethods = map[string]forgejo.MergeStyle{
	"merge":             forgejo.MergeStyleMerge,
	"rebase":            forgejo.MergeStyleRebase,
	"rebase-merge":      forgejo.MergeStyleRebaseMerge,
	"squash":            forgejo.MergeStyleSquash,
	"fast-forward-only": mergeStyleFastForwardOnly,
}

// MergePullRequestParams defines the parameters for the merge_pull_request tool.
// force_merge is intentionally omitted so branch protection rules are never bypassed.
type MergePullRequestParams struct {
	// Owner is the username or organization name that owns the repository.
	Owner string `json:"owner"`
	// Repo is the name of the repository.
	Repo string `json:"repo"`
	// Index is the pull request number.
	Index int `json:"index"`
	// Method selects the merge strategy (Forgejo API field `Do`). Defaults to "merge".
	Method string `json:"method,omitempty"`
	// Title overrides the merge commit title (Forgejo API field `MergeTitleField`).
	Title string `json:"title,omitempty"`
	// Message overrides the merge commit message (Forgejo API field `MergeMessageField`).
	Message string `json:"message,omitempty"`
	// DeleteBranchAfterMerge requests deleting the head branch after merge. Defaults to false.
	DeleteBranchAfterMerge bool `json:"delete_branch_after_merge,omitempty"`
	// HeadCommitID enforces that the PR head commit matches this SHA before merging.
	HeadCommitID string `json:"head_commit_id,omitempty"`
}

// MergePullRequestImpl implements the MCP tool for merging a pull request.
// This is a destructive, non-idempotent operation that uses the Forgejo SDK.
type MergePullRequestImpl struct {
	Client *tools.Client
}

// Definition describes the `merge_pull_request` tool. It requires `owner`, `repo`,
// and `index`. Branch protection checks are enforced by Forgejo (`force_merge` is always false).
func (MergePullRequestImpl) Definition() *mcp.Tool {
	return &mcp.Tool{
		Name:        "merge_pull_request",
		Title:       "Merge Pull Request",
		Description: "Merge an open pull request in a repository. Branch protection rules, required approvals, and status checks are enforced by Forgejo (force_merge is always disabled).",
		Annotations: &mcp.ToolAnnotations{
			ReadOnlyHint:    false,
			DestructiveHint: tools.BoolPtr(true),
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
					Description: "Pull request index number",
					Minimum:     tools.Float64Ptr(1),
				},
				"method": {
					Type:        "string",
					Description: "Merge strategy (maps to Forgejo API `Do`): 'merge', 'rebase', 'rebase-merge', 'squash', or 'fast-forward-only' (optional, defaults to 'merge')",
					Enum:        []any{"merge", "rebase", "rebase-merge", "squash", "fast-forward-only"},
				},
				"title": {
					Type:        "string",
					Description: "Custom merge commit title (maps to `MergeTitleField`) (optional)",
				},
				"message": {
					Type:        "string",
					Description: "Custom merge commit message (maps to `MergeMessageField`) (optional)",
				},
				"delete_branch_after_merge": {
					Type:        "boolean",
					Description: "Delete the source branch after merging (optional, defaults to false)",
				},
				"head_commit_id": {
					Type:        "string",
					Description: "Expected head commit SHA; Forgejo rejects the merge with HTTP 409 if the branch has moved (optional)",
				},
			},
			Required: []string{"owner", "repo", "index"},
		},
	}
}

func buildMergeOption(p MergePullRequestParams) (owner, repo string, opt forgejo.MergePullRequestOption, err error) {
	owner = strings.TrimSpace(p.Owner)
	if owner == "" {
		return "", "", forgejo.MergePullRequestOption{}, fmt.Errorf("owner must not be empty")
	}

	repo = strings.TrimSpace(p.Repo)
	if repo == "" {
		return "", "", forgejo.MergePullRequestOption{}, fmt.Errorf("repo must not be empty")
	}

	if p.Index <= 0 {
		return "", "", forgejo.MergePullRequestOption{}, fmt.Errorf("index must be a positive integer, got %d", p.Index)
	}

	method := strings.TrimSpace(p.Method)
	if method == "" {
		method = "merge"
	}

	style, ok := allowedMergeMethods[method]
	if !ok {
		return "", "", forgejo.MergePullRequestOption{}, fmt.Errorf(
			"invalid merge method %q: must be one of merge, rebase, rebase-merge, squash, fast-forward-only",
			p.Method,
		)
	}

	opt = forgejo.MergePullRequestOption{
		Style:                  style,
		Title:                  p.Title,
		Message:                p.Message,
		DeleteBranchAfterMerge: p.DeleteBranchAfterMerge,
		ForceMerge:             false,
		HeadCommitId:           strings.TrimSpace(p.HeadCommitID),
	}
	return owner, repo, opt, nil
}

func formatMergeError(statusCode int, err error, owner, repo string, index int, style forgejo.MergeStyle) error {
	switch statusCode {
	case 0:
		return fmt.Errorf("failed to merge pull request #%d in %s/%s: %w", index, owner, repo, err)
	case http.StatusNotFound:
		return fmt.Errorf("failed to merge pull request #%d in %s/%s (HTTP 404: repository or pull request not found, or token lacks access): %w", index, owner, repo, err)
	case http.StatusMethodNotAllowed:
		return fmt.Errorf("failed to merge pull request #%d in %s/%s (HTTP 405: pull request cannot be merged — it may already be merged/closed, method %q may be disallowed, or branch protection checks/approvals may be unmet): %w", index, owner, repo, style, err)
	case http.StatusConflict:
		return fmt.Errorf("failed to merge pull request #%d in %s/%s (HTTP 409: merge conflict, outdated branch, or head_commit_id mismatch): %w", index, owner, repo, err)
	case http.StatusRequestEntityTooLarge:
		return fmt.Errorf("failed to merge pull request #%d in %s/%s (HTTP 413: repository quota exceeded): %w", index, owner, repo, err)
	case http.StatusLocked:
		return fmt.Errorf("failed to merge pull request #%d in %s/%s (HTTP 423: repository is archived): %w", index, owner, repo, err)
	default:
		return fmt.Errorf("failed to merge pull request #%d in %s/%s (HTTP %d): %w", index, owner, repo, statusCode, err)
	}
}

// Handler implements the logic for merging a pull request. It validates parameters,
// calls `MyMergePullRequest` with `ForceMerge` disabled (preserving HTTP status codes
// and Forgejo error bodies), and returns a concise markdown confirmation or error.
func (impl MergePullRequestImpl) Handler() mcp.ToolHandlerFor[MergePullRequestParams, any] {
	return func(ctx context.Context, req *mcp.CallToolRequest, args MergePullRequestParams) (*mcp.CallToolResult, any, error) {
		owner, repo, opt, err := buildMergeOption(args)
		if err != nil {
			return nil, nil, fmt.Errorf("invalid merge_pull_request arguments: %w", err)
		}

		statusCode, err := impl.Client.MyMergePullRequest(owner, repo, int64(args.Index), opt)
		if err != nil {
			return nil, nil, formatMergeError(statusCode, err, owner, repo, args.Index, opt.Style)
		}

		text := fmt.Sprintf("Pull request #%d in %s/%s merged successfully (method: %s).", args.Index, owner, repo, opt.Style)
		if opt.DeleteBranchAfterMerge {
			text += " Source branch deletion requested."
		}

		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{
					Text: text,
				},
			},
		}, nil, nil
	}
}
