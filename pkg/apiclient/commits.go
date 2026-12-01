package apiclient

import (
	"context"
	"net/url"
	"strconv"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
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
// uses `/commits/{hash}/changes` for truncated inventories and for move/copy
// metadata that the JSON diff omits.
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
		if cloudFollowURL(cursor) {
			path = cursor
		}
		return c.cloudDiffstatPage(ctx, path, nil)
	}, 0)
	if err != nil {
		return nil, err
	}
	return summarizeCommitFiles(files, false), nil
}

func (c *apiClient) dcCommitStat(ctx context.Context, repo RepoRef, hash string) (*CommitStat, error) {
	body, ct, err := c.getDiffBody(ctx, c.commitDiffPath(repo, hash), nil, "application/json, text/plain;q=0.5")
	if err != nil {
		return nil, err
	}
	fileDiffs, respTruncated, err := parseDiffDetail(body, ct)
	if err != nil {
		return nil, err
	}
	anyTruncated := respTruncated
	jsonDiff := isJSONDiff(ct, body)
	needsChangeType := false
	files := make([]Diffstat, 0, len(fileDiffs))
	for _, fd := range fileDiffs {
		if fd.Truncated {
			anyTruncated = true
		}
		file := diffstatFromFileDiff(fd)
		if jsonDiff && file.Status == "renamed" {
			// The JSON diff names both paths for moves and copies. Only the
			// commit changes endpoint distinguishes these two types.
			file.Status = "unknown"
			needsChangeType = true
		}
		files = append(files, file)
	}
	if anyTruncated || needsChangeType {
		changes, err := c.dcCommitChanges(ctx, repo, hash)
		if err != nil {
			return nil, err
		}
		// The changes endpoint can also be capped. Keep every known file
		// from either response and use diff lines only where available.
		byPath := make(map[string]int, len(files))
		for i := range files {
			byPath[files[i].Path] = i
		}
		for _, change := range changes {
			if index, ok := byPath[change.Path]; ok {
				files[index].OldPath = change.OldPath
				files[index].Status = change.Status
			} else {
				anyTruncated = true
				byPath[change.Path] = len(files)
				files = append(files, change)
			}
		}
	}
	return summarizeCommitFiles(files, anyTruncated), nil
}

func summarizeCommitFiles(files []Diffstat, truncated bool) *CommitStat {
	SortDiffstat(files)
	stat := &CommitStat{
		FilesChanged: len(files),
		Truncated:    truncated,
		Files:        files,
	}
	for _, f := range files {
		stat.LinesAdded += f.LinesAdded
		stat.LinesRemoved += f.LinesRemoved
	}
	return stat
}

func (c *apiClient) dcCommitChanges(ctx context.Context, repo RepoRef, hash string) ([]Diffstat, error) {
	return CollectAll(func(cursor string) (ListResult[Diffstat], error) {
		q := c.queryWithLimit(cursor, 1000)
		var raw dcChangePage
		if err := c.getJSON(ctx, c.commitChangesPath(repo, hash), q, &raw); err != nil {
			return ListResult[Diffstat]{}, err
		}
		start, _ := strconv.Atoi(cursor)
		if !raw.IsLastPage && raw.NextPageStart <= start {
			return ListResult[Diffstat]{}, cerrors.New(cerrors.CategoryParse, "COMMIT_CHANGES_CURSOR_UNAVAILABLE",
				"Data Center returned an incomplete commit change page without a usable continuation").
				WithHint("Inspect the pinned commit with git show --stat " + hash)
		}
		return ListResult[Diffstat]{Items: raw.diffstats(), Next: nextOffsetToken(raw.dcPage)}, nil
	}, 0)
}

func diffstatFromFileDiff(fd FileDiff) Diffstat {
	d := Diffstat{
		Path:    fd.NewPath,
		OldPath: fd.OldPath,
		Binary:  fd.Binary,
	}
	switch {
	case fd.Copied:
		d.Status = "copied"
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
