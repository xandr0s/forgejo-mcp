// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Copyright © 2025 Ronmi Ren <ronmi.ren@gmail.com>

package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v2"
)

const maxErrorBodyBytes = 4096

// MyMergePullRequest merges a pull request directly via POST /repos/{owner}/{repo}/pulls/{index}/merge.
// Unlike forgejo-sdk's MergePullRequest (which calls getStatusCode and closes resp.Body without
// checking HTTP >= 400), this method preserves the HTTP status code and reads Forgejo's error message.
func (c *Client) MyMergePullRequest(owner, repo string, index int64, opt forgejo.MergePullRequestOption) (int, error) {
	endpoint := fmt.Sprintf(
		"/api/v1/repos/%s/%s/pulls/%d/merge",
		url.PathEscape(owner),
		url.PathEscape(repo),
		index,
	)

	u, err := url.Parse(c.base + endpoint)
	if err != nil {
		return 0, fmt.Errorf("invalid URL: %w", err)
	}

	payload, err := json.Marshal(&opt)
	if err != nil {
		return 0, fmt.Errorf("failed to marshal request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return 0, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", UserAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "token "+c.token)
	}

	resp, err := c.cl.Do(req)
	if err != nil {
		return 0, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		return resp.StatusCode, nil
	}

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	if readErr != nil {
		return resp.StatusCode, fmt.Errorf("%s (failed to read error body: %w)", resp.Status, readErr)
	}

	if msg := extractAPIErrorMessage(body); msg != "" {
		return resp.StatusCode, fmt.Errorf("%s", msg)
	}

	return resp.StatusCode, fmt.Errorf("%s", resp.Status)
}

func extractAPIErrorMessage(body []byte) string {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ""
	}
	var errResp struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(trimmed, &errResp); err == nil && strings.TrimSpace(errResp.Message) != "" {
		return strings.TrimSpace(errResp.Message)
	}
	return string(trimmed)
}
