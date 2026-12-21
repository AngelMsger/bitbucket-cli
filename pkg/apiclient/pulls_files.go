package apiclient

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
)

// ListPRFiles returns the first page of the per-file diffstat of a PR — purely
// metadata, no patch bytes. Use ListPRFilesPage to supply explicit pagination
// options (--limit / --cursor / --all).
//
//	Cloud: GET /2.0/repositories/{ws}/{slug}/pullrequests/{id}/diffstat
//	DC:    GET /rest/api/1.0/projects/{key}/repos/{slug}/pull-requests/{id}/changes
func (c *apiClient) ListPRFiles(ctx context.Context, repo RepoRef, id int) (ListResult[Diffstat], error) {
	return c.ListPRFilesPage(ctx, ListPRFilesOpts{Repo: repo, PRID: id})
}

// ListPRFilesPage returns one page of per-file diffstat entries for a PR,
// following Cloud's next URL or a server-supplied DC continuation. Data
// Center's /changes may cap a single page without reporting truncation. The
// warning sink reports this coverage limit even when isLastPage is true.
func (c *apiClient) ListPRFilesPage(ctx context.Context, opt ListPRFilesOpts) (ListResult[Diffstat], error) {
	if err := checkRepoRef(opt.Repo); err != nil {
		return ListResult[Diffstat]{}, err
	}
	if opt.PRID <= 0 {
		return ListResult[Diffstat]{}, cerrors.New(cerrors.CategoryUsage, "PR_NO_ID", "a positive PR ID is required")
	}
	if c.flavor == FlavorCloud {
		path := c.prDiffstatPath(opt.Repo, opt.PRID)
		var q url.Values
		if cloudFollowURL(opt.Cursor) {
			path = opt.Cursor
		} else if opt.Limit > 0 {
			q = c.queryWithLimit(opt.Cursor, c.limitOf(opt.ListOpts))
		}
		return c.cloudDiffstatPage(ctx, path, q)
	}
	start := 0
	if opt.Cursor != "" {
		offset, err := strconv.Atoi(opt.Cursor)
		if err != nil || offset < 0 {
			return ListResult[Diffstat]{}, cerrors.New(cerrors.CategoryUsage, "BAD_CURSOR",
				"the Data Center file-list cursor must be a nonnegative offset").
				WithHint("Use the next cursor from the previous pr files result.")
		}
		start = offset
	}
	limit := 1000
	if opt.Limit > 0 {
		limit = opt.Limit
		if limit > 1000 {
			limit = 1000
		}
	}
	q := c.queryWithLimit(opt.Cursor, limit)
	var raw dcChangePage
	if err := c.getJSON(ctx, c.prChangesPath(opt.Repo, opt.PRID), q, &raw); err != nil {
		return ListResult[Diffstat]{}, err
	}
	ref := cerrors.ShellArg(normalizedPRRef(opt.Repo, opt.PRID))
	gitHint := "Fetch the PR with bitbucket-cli pr fetch " + ref + " --exec and compare its pinned base and source with git diff --name-status <base>...<source>."
	if raw.Start != start {
		return ListResult[Diffstat]{}, cerrors.Newf(cerrors.CategoryUsage, "PR_FILES_CURSOR_UNAVAILABLE",
			"Data Center returned offset %d for requested file-list offset %d", raw.Start, start).
			WithNextSteps(gitHint)
	}
	res := ListResult[Diffstat]{}
	if !raw.IsLastPage && raw.NextPageStart > start {
		res.Next = nextOffsetToken(raw.dcPage)
	} else if !raw.IsLastPage || (start == 0 && len(raw.Values) > 0) {
		// DC can return a capped first page with isLastPage=true, even when
		// its internal cap is smaller than the requested limit.
		c.warn(Warning{
			Code:      "PR_FILES_COVERAGE_UNVERIFIED",
			Message:   "Data Center supplied no usable continuation. Its changed-file list may be capped.",
			NextSteps: []string{gitHint},
		})
	}
	res.Items = raw.diffstats()
	SortDiffstat(res.Items)
	return res, nil
}

func (c *apiClient) cloudDiffstatPage(ctx context.Context, path string, q url.Values) (ListResult[Diffstat], error) {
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
	SortDiffstat(res.Items)
	return res, nil
}

type dcChangePage struct {
	Values []struct {
		Path    *dcDiffPath `json:"path"`
		SrcPath *dcDiffPath `json:"srcPath"`
		Type    string      `json:"type"`
	} `json:"values"`
	dcPage
}

func (page dcChangePage) diffstats() []Diffstat {
	var files []Diffstat
	for _, v := range page.Values {
		d := Diffstat{
			Path:    pathOf(v.Path),
			OldPath: pathOf(v.SrcPath),
			Status:  normalizeDiffstatStatus(v.Type),
		}
		files = append(files, d)
	}
	return files
}

// GetPRDiffByPath returns the unified-diff text for a single file in a PR,
// normalizing a JSON hunk model into text when the server returns one.
//
//	Cloud: GET /2.0/.../pullrequests/{id}/diff?path=<path>
//	DC:    GET /rest/api/1.0/.../pull-requests/{id}/diff/{path}
func (c *apiClient) GetPRDiffByPath(ctx context.Context, repo RepoRef, id int, p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", cerrors.New(cerrors.CategoryUsage, "DIFF_NO_PATH",
			"--path is required for per-file diff")
	}
	detail, err := c.GetPRDiffDetail(ctx, repo, id, p)
	if err != nil {
		return "", err
	}
	return detail.Text, nil
}

// ListPRThreads groups all PR comments into review threads — one thread per
// top-level comment plus its reply tree, mirroring how Bitbucket itself models
// a discussion (two independent comments on the same line are two threads, not
// one). No new API call — the inner ListPRComments is walked to completion and
// the result reshuffled in Go, then sorted by file and anchor line with general
// (non-inline) threads last.
func (c *apiClient) ListPRThreads(ctx context.Context, repo RepoRef, id int) (ListResult[Thread], error) {
	if err := checkRepoRef(repo); err != nil {
		return ListResult[Thread]{}, err
	}
	all, err := CollectAll(func(cursor string) (ListResult[Comment], error) {
		return c.ListPRComments(ctx, ListPRCommentsOpts{
			ListOpts: ListOpts{Cursor: cursor},
			Repo:     repo, PRID: id,
		})
	}, 0)
	if err != nil {
		return ListResult[Thread]{}, err
	}

	// Split into top-level comments and replies keyed by their parent.
	children := map[int][]Comment{}
	var roots []Comment
	for _, c := range all {
		if c.ParentID == 0 {
			roots = append(roots, c)
		} else {
			children[c.ParentID] = append(children[c.ParentID], c)
		}
	}

	// One thread per root: append the root, then its reply tree depth-first in
	// arrival order. seen guards against a comment surfacing twice (e.g. an edit
	// re-emitted as a second activity) so it cannot be double-counted.
	seen := map[int]bool{}
	var threads []*Thread
	for _, root := range roots {
		if seen[root.ID] {
			continue
		}
		seen[root.ID] = true
		t := &Thread{Resolved: root.Resolved}
		if root.Inline != nil {
			t.File = root.Inline.Path
			a := *root.Inline
			t.Anchor = &a
		}
		t.Comments = append(t.Comments, root)
		var walk func(parentID int)
		walk = func(parentID int) {
			for _, kid := range children[parentID] {
				if seen[kid.ID] {
					continue
				}
				seen[kid.ID] = true
				t.Comments = append(t.Comments, kid)
				walk(kid.ID)
			}
		}
		walk(root.ID)
		threads = append(threads, t)
	}

	// Sort: inline threads first, grouped by file then anchor line; general
	// (non-inline) threads last. Stable, so same-anchor threads keep arrival
	// order.
	lineOf := func(t *Thread) int {
		if t.Anchor != nil {
			return t.Anchor.Line
		}
		return 0
	}
	sort.SliceStable(threads, func(i, j int) bool {
		a, b := threads[i], threads[j]
		if (a.File == "") != (b.File == "") {
			return a.File != "" // inline before general
		}
		if a.File != b.File {
			return a.File < b.File
		}
		return lineOf(a) < lineOf(b)
	})
	out := ListResult[Thread]{}
	for _, t := range threads {
		out.Items = append(out.Items, *t)
	}
	return out, nil
}

// normalizeDiffstatStatus folds the Cloud and DC status enums into one set.
func normalizeDiffstatStatus(s string) string {
	switch strings.ToLower(s) {
	case "added", "add":
		return "added"
	case "removed", "delete":
		return "removed"
	case "modified", "modify":
		return "modified"
	case "renamed", "rename", "move":
		return "renamed"
	case "copied", "copy":
		return "copied"
	}
	return strings.ToLower(s)
}

// SortDiffstat orders entries so the biggest changes surface first; ties keep
// path order for stability.
func SortDiffstat(ds []Diffstat) {
	sort.SliceStable(ds, func(i, j int) bool {
		si := ds[i].LinesAdded + ds[i].LinesRemoved
		sj := ds[j].LinesAdded + ds[j].LinesRemoved
		if si != sj {
			return si > sj
		}
		return ds[i].Path < ds[j].Path
	})
}
