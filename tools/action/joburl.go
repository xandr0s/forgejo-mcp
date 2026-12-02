// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
//
// Copyright © 2025 Ronmi Ren <ronmi.ren@gmail.com>

package action

import (
	"cmp"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"

	"github.com/raohwork/forgejo-mcp/tools"
	"github.com/raohwork/forgejo-mcp/types"
)

// jobURLPattern matches the path of a job page in the web UI:
// /{owner}/{repo}/actions/runs/{run_number}/jobs/{job_index}[/attempt/{n}][/logs]
// The prefix before {owner} is free so that instances served under a subpath
// work too.
var jobURLPattern = regexp.MustCompile(`([^/]+)/([^/]+)/actions/runs/(\d+)/jobs/(\d+)(?:/attempt/(\d+))?(?:/logs)?/?$`)

// jobRef identifies a job the way the web UI does: by run number and the
// job's position in that run, not by the global IDs the API uses.
type jobRef struct {
	Owner     string
	Repo      string
	RunNumber int64
	JobIndex  int
	Attempt   int64 // 0 when the URL names no attempt
}

// parseJobURL extracts a jobRef from a web UI job URL such as
// https://git.example.com/org/repo/actions/runs/992/jobs/3/attempt/1
func parseJobURL(raw string) (jobRef, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return jobRef{}, fmt.Errorf("invalid job URL %q: %w", raw, err)
	}

	m := jobURLPattern.FindStringSubmatch(u.Path)
	if m == nil {
		return jobRef{}, fmt.Errorf("not a job URL: %q (expected .../{owner}/{repo}/actions/runs/{run}/jobs/{job}[/attempt/{n}])", raw)
	}

	// The pattern only admits digit runs; ParseInt can still fail on overflow.
	runNumber, err := strconv.ParseInt(m[3], 10, 64)
	if err != nil {
		return jobRef{}, fmt.Errorf("invalid run number in %q: %w", raw, err)
	}
	jobIndex, err := strconv.Atoi(m[4])
	if err != nil {
		return jobRef{}, fmt.Errorf("invalid job index in %q: %w", raw, err)
	}
	var attempt int64
	if m[5] != "" {
		if attempt, err = strconv.ParseInt(m[5], 10, 64); err != nil {
			return jobRef{}, fmt.Errorf("invalid attempt in %q: %w", raw, err)
		}
	}

	return jobRef{
		Owner:     m[1],
		Repo:      m[2],
		RunNumber: runNumber,
		JobIndex:  jobIndex,
		Attempt:   attempt,
	}, nil
}

// jobAtIndex returns the job the web UI shows at position index (0-based).
// The UI orders the jobs of a run by ID, so the same order is applied here
// rather than trusting the order of the API response.
func jobAtIndex(jobs []*types.MyActionRunJob, index int) (*types.MyActionRunJob, error) {
	if index < 0 || index >= len(jobs) {
		return nil, fmt.Errorf("job index %d is out of range: the run has %d jobs", index, len(jobs))
	}

	sorted := slices.Clone(jobs)
	slices.SortFunc(sorted, func(a, b *types.MyActionRunJob) int { return cmp.Compare(a.ID, b.ID) })

	return sorted[index], nil
}

// resolveJobRef turns a web UI job reference into the job's API record.
func resolveJobRef(cl *tools.Client, ref jobRef) (*types.MyActionRunJob, error) {
	run, err := cl.MyGetActionRunByNumber(ref.Owner, ref.Repo, ref.RunNumber)
	if err != nil {
		return nil, err
	}

	jobs, err := cl.MyListActionRunJobs(ref.Owner, ref.Repo, run.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to list jobs of run #%d: %w", ref.RunNumber, err)
	}

	return jobAtIndex(jobs, ref.JobIndex)
}
