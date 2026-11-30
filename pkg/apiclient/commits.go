package apiclient

import (
	"context"
	"net/url"
)

// GetCommit fetches a single commit by hash.
func (c *apiClient) GetCommit(ctx context.Context, repo RepoRef, hash string) (*Commit, error) {
	if err := checkRepoRef(repo); err != nil {
		return nil, err
	}
	path := c.commitsPath(repo) + "/" + url.PathEscape(hash)
	if c.flavor == FlavorCloud {
		var raw cloudCommit
		if err := c.getJSON(ctx, path, nil, &raw); err != nil {
			return nil, err
		}
		cm := mapCloudCommit(raw)
		return &cm, nil
	}
	// Data Center commit endpoint: .../commits/{hash}
	var raw dcCommit
	if err := c.getJSON(ctx, path, nil, &raw); err != nil {
		return nil, err
	}
	cm := mapDCCommit(raw)
	return &cm, nil
}

// ListCommits lists commits, optionally filtered by branch / path / date range.
func (c *apiClient) ListCommits(ctx context.Context, opt ListCommitsOpts) (ListResult[Commit], error) {
	if err := checkRepoRef(opt.Repo); err != nil {
		return ListResult[Commit]{}, err
	}
	limit := c.limitOf(opt.ListOpts)
	q := c.queryWithLimit(opt.Cursor, limit)
	path := c.commitsPath(opt.Repo)

	if c.flavor == FlavorCloud {
		if cloudFollowURL(opt.Cursor) {
			path = opt.Cursor
			q = nil
		}
		if opt.Branch != "" {
			path += "/" + url.PathEscape(opt.Branch)
		}
		if opt.Path != "" {
			if q == nil {
				q = url.Values{}
			}
			q.Set("path", opt.Path)
		}
		var raw cloudCommitList
		if err := c.getJSON(ctx, path, q, &raw); err != nil {
			return ListResult[Commit]{}, err
		}
		res := ListResult[Commit]{Next: cloudNextCursor(raw.Next)}
		for _, cm := range raw.Values {
			res.Items = append(res.Items, mapCloudCommit(cm))
		}
		return res, nil
	}
	if opt.Branch != "" {
		q.Set("until", opt.Branch)
	}
	if opt.Path != "" {
		q.Set("path", opt.Path)
	}
	var raw dcCommitList
	if err := c.getJSON(ctx, path, q, &raw); err != nil {
		return ListResult[Commit]{}, err
	}
	res := ListResult[Commit]{Next: nextOffsetToken(raw.dcPage)}
	for _, cm := range raw.Values {
		res.Items = append(res.Items, mapDCCommit(cm))
	}
	return res, nil
}

// CompareCommits returns the commits reachable from To but not From.
func (c *apiClient) CompareCommits(ctx context.Context, req CompareCommitsReq) (ListResult[Commit], error) {
	if err := checkRepoRef(req.Repo); err != nil {
		return ListResult[Commit]{}, err
	}
	limit := c.limitOf(req.ListOpts)
	q := c.queryWithLimit(req.Cursor, limit)
	path := c.commitsPath(req.Repo)
	if c.flavor == FlavorCloud {
		// Cloud: GET /repositories/{ws}/{repo}/commits?include=<to>&exclude=<from>
		if cloudFollowURL(req.Cursor) {
			path = req.Cursor
			q = nil
		} else {
			q.Set("include", req.To)
			q.Set("exclude", req.From)
		}
		var raw cloudCommitList
		if err := c.getJSON(ctx, path, q, &raw); err != nil {
			return ListResult[Commit]{}, err
		}
		res := ListResult[Commit]{Next: cloudNextCursor(raw.Next)}
		for _, cm := range raw.Values {
			res.Items = append(res.Items, mapCloudCommit(cm))
		}
		return res, nil
	}
	// DC: GET /repos/{slug}/commits?until=<to>&since=<from>
	q.Set("until", req.To)
	q.Set("since", req.From)
	var raw dcCommitList
	if err := c.getJSON(ctx, path, q, &raw); err != nil {
		return ListResult[Commit]{}, err
	}
	res := ListResult[Commit]{Next: nextOffsetToken(raw.dcPage)}
	for _, cm := range raw.Values {
		res.Items = append(res.Items, mapDCCommit(cm))
	}
	return res, nil
}

// GetCommitStat returns per-commit file counts and line churn across both
// flavors. Cloud walks `/diffstat/{hash}`; Data Center parses
// `/commits/{hash}/diff` (both unified-diff text and JSON hunk models) and
// reconciles the file inventory via `/commits/{hash}/changes` when the diff is
// truncated by the server.
func (c *apiClient) GetCommitStat(ctx context.Context, repo RepoRef, hash string) (*CommitStat, error) {
	if err := checkRepoRef(repo); err != nil {
		return nil, err
	}
	if c.flavor == FlavorCloud {
		return c.cloudCommitStat(ctx, repo, hash)
	}
	return c.dcCommitStat(ctx, repo, hash)
}

func (c *apiClient) cloudCommitStat(ctx context.Context, repo RepoRef, hash string) (*CommitStat, error) {
	files, err := CollectAll(func(cursor string) (ListResult[Diffstat], error) {
		path := c.commitDiffstatPath(repo, hash)
		var q url.Values
		if cloudFollowURL(cursor) {
			path = cursor
		}
		var raw struct {
			Values []struct {
				Status       string `json:"status"`
				LinesAdded   int    `json:"lines_added"`
				LinesRemoved int    `json:"lines_removed"`
				Old          *struct {
					Path string `json:"path"`
				} `json:"old"`
				New *struct {
					Path string `json:"path"`
				} `json:"new"`
			} `json:"values"`
			Next string `json:"next"`
		}
		if err := c.getJSON(ctx, path, q, &raw); err != nil {
			return ListResult[Diffstat]{}, err
		}
		res := ListResult[Diffstat]{Next: cloudNextCursor(raw.Next)}
		for _, v := range raw.Values {
			d := Diffstat{
				Status:       normalizeDiffstatStatus(v.Status),
				LinesAdded:   v.LinesAdded,
				LinesRemoved: v.LinesRemoved,
			}
			if v.New != nil {
				d.Path = v.New.Path
			}
			if v.Old != nil {
				d.OldPath = v.Old.Path
			}
			if d.Path == "" && d.OldPath != "" {
				d.Path = d.OldPath
			}
			res.Items = append(res.Items, d)
		}
		return res, nil
	}, 0)
	if err != nil {
		return nil, err
	}
	SortDiffstat(files)
	stat := &CommitStat{
		FilesChanged: len(files),
		Files:        files,
	}
	for _, f := range files {
		stat.LinesAdded += f.LinesAdded
		stat.LinesRemoved += f.LinesRemoved
	}
	return stat, nil
}

func (c *apiClient) dcCommitStat(ctx context.Context, repo RepoRef, hash string) (*CommitStat, error) {
	body, ct, err := c.getDiffBody(ctx, c.commitDiffPath(repo, hash), nil)
	if err != nil {
		return nil, err
	}
	fileDiffs, respTruncated, err := parseDiffDetail(body, ct)
	if err != nil {
		return nil, err
	}
	anyTruncated := respTruncated
	files := make([]Diffstat, 0, len(fileDiffs))
	byPath := make(map[string]Diffstat, len(fileDiffs))
	for _, fd := range fileDiffs {
		if fd.Truncated {
			anyTruncated = true
		}
		d := diffstatFromFileDiff(fd)
		files = append(files, d)
		byPath[d.Path] = d
	}

	// When the server truncated the commit diff, fetch /changes across pages so
	// files_changed and the file inventory stay complete while keeping
	// truncated=true to signal incomplete line counts.
	if anyTruncated {
		if changes, cerr := c.dcCommitChanges(ctx, repo, hash); cerr == nil && len(changes) > 0 {
			merged := make([]Diffstat, 0, len(changes))
			for _, ch := range changes {
				if d, ok := byPath[ch.Path]; ok {
					ch.LinesAdded = d.LinesAdded
					ch.LinesRemoved = d.LinesRemoved
					ch.Binary = d.Binary
				}
				merged = append(merged, ch)
			}
			files = merged
		}
	}

	SortDiffstat(files)
	stat := &CommitStat{
		FilesChanged: len(files),
		Truncated:    anyTruncated,
		Files:        files,
	}
	for _, f := range files {
		stat.LinesAdded += f.LinesAdded
		stat.LinesRemoved += f.LinesRemoved
	}
	return stat, nil
}

func (c *apiClient) dcCommitChanges(ctx context.Context, repo RepoRef, hash string) ([]Diffstat, error) {
	return CollectAll(func(cursor string) (ListResult[Diffstat], error) {
		q := c.queryWithLimit(cursor, 1000)
		var raw struct {
			Values []struct {
				Path struct {
					ToString string `json:"toString"`
				} `json:"path"`
				SrcPath *struct {
					ToString string `json:"toString"`
				} `json:"srcPath"`
				Type string `json:"type"`
			} `json:"values"`
			dcPage
		}
		if err := c.getJSON(ctx, c.commitChangesPath(repo, hash), q, &raw); err != nil {
			return ListResult[Diffstat]{}, err
		}
		res := ListResult[Diffstat]{Next: nextOffsetToken(raw.dcPage)}
		for _, v := range raw.Values {
			d := Diffstat{
				Path:   v.Path.ToString,
				Status: normalizeDiffstatStatus(v.Type),
			}
			if v.SrcPath != nil {
				d.OldPath = v.SrcPath.ToString
			}
			res.Items = append(res.Items, d)
		}
		return res, nil
	}, 0)
}

func diffstatFromFileDiff(fd FileDiff) Diffstat {
	d := Diffstat{
		Path:    fd.NewPath,
		OldPath: fd.OldPath,
		Binary:  fd.Binary,
	}
	switch {
	case fd.OldPath == "" && fd.NewPath != "":
		d.Status = "added"
		d.OldPath = ""
	case fd.NewPath == "" && fd.OldPath != "":
		d.Status = "removed"
		d.Path = fd.OldPath
		d.OldPath = ""
	case fd.OldPath != "" && fd.NewPath != "" && fd.OldPath != fd.NewPath:
		d.Status = "renamed"
	default:
		d.Status = "modified"
		d.OldPath = ""
	}
	for _, h := range fd.Hunks {
		for _, ln := range h.Lines {
			switch ln.Kind {
			case "ADDED":
				d.LinesAdded++
			case "REMOVED":
				d.LinesRemoved++
			}
		}
	}
	return d
}
