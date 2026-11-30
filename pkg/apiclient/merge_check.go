package apiclient

import (
	"context"
	"strings"
	"sync"
	"time"
)

// CheckPRMerge returns the server-side pre-merge verdict.
//
//	DC:    direct endpoint, GET /pull-requests/{id}/merge
//	Cloud: no dedicated endpoint; derived from the PR's state, conflict flag
//	       on the PR detail, and reviewer required-approvals (best-effort).
func (c *apiClient) CheckPRMerge(ctx context.Context, repo RepoRef, id int) (*MergeCheck, error) {
	if err := checkRepoRef(repo); err != nil {
		return nil, err
	}
	if c.flavor != FlavorCloud {
		var raw struct {
			CanMerge   bool   `json:"canMerge"`
			Conflicted bool   `json:"conflicted"`
			Outcome    string `json:"outcome"`
			Vetoes     []struct {
				SummaryMessage  string `json:"summaryMessage"`
				DetailedMessage string `json:"detailedMessage"`
			} `json:"vetoes"`
		}
		if err := c.getJSON(ctx, c.prMergePath(repo, id), nil, &raw); err != nil {
			return nil, err
		}
		mc := &MergeCheck{
			CanMerge:   raw.CanMerge,
			Conflicted: raw.Conflicted,
			Outcome:    raw.Outcome,
		}
		for _, v := range raw.Vetoes {
			if v.SummaryMessage != "" {
				mc.Vetoes = append(mc.Vetoes, v.SummaryMessage)
			}
		}
		return mc, nil
	}
	// Cloud: derive from PR detail. A PR with state OPEN that returns a
	// merge_commit on GET is considered mergeable; an explicit `reason` of
	// `merge_conflict` flags conflicts.
	pr, err := c.GetPR(ctx, GetPROpts{Repo: repo, ID: id})
	if err != nil {
		return nil, err
	}
	mc := &MergeCheck{}
	switch strings.ToUpper(pr.State) {
	case "OPEN":
		mc.CanMerge = true
	case "MERGED":
		mc.Outcome = "merged"
	case "DECLINED", "SUPERSEDED":
		mc.Outcome = strings.ToLower(pr.State)
	}
	return mc, nil
}

// ListCommitStatuses returns CI / build statuses attached to a commit.
//
//	Cloud: GET /2.0/repositories/{ws}/{slug}/commit/{hash}/statuses
//	DC:    GET /rest/build-status/1.0/commits/{hash}
func (c *apiClient) ListCommitStatuses(ctx context.Context, repo RepoRef, hash string) (ListResult[BuildStatus], error) {
	if err := checkRepoRef(repo); err != nil {
		return ListResult[BuildStatus]{}, err
	}
	if hash == "" {
		return ListResult[BuildStatus]{}, nil
	}
	endpoint := c.commitStatusesPath(repo, hash)
	if c.flavor == FlavorCloud {
		var raw struct {
			Values []struct {
				Key         string `json:"key"`
				Name        string `json:"name"`
				State       string `json:"state"`
				URL         string `json:"url"`
				Description string `json:"description"`
				CreatedOn   string `json:"created_on"`
				UpdatedOn   string `json:"updated_on"`
			} `json:"values"`
			Next string `json:"next"`
		}
		if err := c.getJSON(ctx, endpoint, nil, &raw); err != nil {
			return ListResult[BuildStatus]{}, err
		}
		res := ListResult[BuildStatus]{Next: cloudNextCursor(raw.Next)}
		for _, v := range raw.Values {
			res.Items = append(res.Items, BuildStatus{
				Key: v.Key, Name: v.Name, State: v.State, URL: v.URL,
				Description: v.Description,
				CommitHash:  hash, CreatedAt: v.CreatedOn, UpdatedAt: v.UpdatedOn,
			})
		}
		return res, nil
	}
	var raw struct {
		Values []struct {
			Key         string `json:"key"`
			Name        string `json:"name"`
			State       string `json:"state"`
			URL         string `json:"url"`
			Description string `json:"description"`
			DateAdded   int64  `json:"dateAdded"`
		} `json:"values"`
		IsLastPage bool `json:"isLastPage"`
	}
	if err := c.getJSON(ctx, endpoint, nil, &raw); err != nil {
		return ListResult[BuildStatus]{}, err
	}
	res := ListResult[BuildStatus]{}
	for _, v := range raw.Values {
		res.Items = append(res.Items, BuildStatus{
			Key: v.Key, Name: v.Name, State: v.State, URL: v.URL,
			Description: v.Description, CommitHash: hash,
			CreatedAt: epochToISO(v.DateAdded),
		})
	}
	return res, nil
}

// ListPRStatuses returns the build statuses associated with a PR. Cloud has a
// dedicated endpoint; DC requires walking via the PR's destination commit.
func (c *apiClient) ListPRStatuses(ctx context.Context, repo RepoRef, id int) (ListResult[BuildStatus], error) {
	if err := checkRepoRef(repo); err != nil {
		return ListResult[BuildStatus]{}, err
	}
	if c.flavor == FlavorCloud {
		var raw struct {
			Values []struct {
				Key         string `json:"key"`
				Name        string `json:"name"`
				State       string `json:"state"`
				URL         string `json:"url"`
				Description string `json:"description"`
				Commit      struct {
					Hash string `json:"hash"`
				} `json:"commit"`
				CreatedOn string `json:"created_on"`
				UpdatedOn string `json:"updated_on"`
			} `json:"values"`
			Next string `json:"next"`
		}
		if err := c.getJSON(ctx, c.prStatusesPath(repo, id), nil, &raw); err != nil {
			return ListResult[BuildStatus]{}, err
		}
		res := ListResult[BuildStatus]{Next: cloudNextCursor(raw.Next)}
		for _, v := range raw.Values {
			res.Items = append(res.Items, BuildStatus{
				Key: v.Key, Name: v.Name, State: v.State, URL: v.URL,
				Description: v.Description, CommitHash: v.Commit.Hash,
				CreatedAt: v.CreatedOn, UpdatedAt: v.UpdatedOn,
			})
		}
		return res, nil
	}
	pr, err := c.GetPR(ctx, GetPROpts{Repo: repo, ID: id})
	if err != nil {
		return ListResult[BuildStatus]{}, err
	}
	hash := pr.Source.Commit
	if hash == "" {
		hash = pr.Destination.Commit
	}
	return c.ListCommitStatuses(ctx, repo, hash)
}

// GetPRStatus assembles the aggregated review-readiness view: PR detail +
// merge check + reviewer states + CI build statuses + caller's incremental
// review summary (`my_review`). Secondary fetches run in parallel; partial
// failures degrade gracefully (the field is left nil / empty so the caller
// still sees the rest).
func (c *apiClient) GetPRStatus(ctx context.Context, repo RepoRef, id int) (*PRStatus, error) {
	pr, err := c.GetPR(ctx, GetPROpts{Repo: repo, ID: id})
	if err != nil {
		return nil, err
	}
	out := &PRStatus{PR: pr, Reviewers: pr.Reviewers}

	var (
		wg           sync.WaitGroup
		mu           sync.Mutex
		me           *User
		activities   []Activity
		activitiesOK bool
		comments     []Comment
		commentsOK   bool
		commits      []Commit
		commitsOK    bool
	)
	wg.Add(5)

	go func() {
		defer wg.Done()
		mc, err := c.CheckPRMerge(ctx, repo, id)
		if err == nil {
			mu.Lock()
			out.MergeCheck = mc
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		builds, err := c.ListPRStatuses(ctx, repo, id)
		if err == nil {
			mu.Lock()
			out.Builds = builds.Items
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		u, err := c.CurrentUser(ctx)
		if err == nil && u != nil {
			mu.Lock()
			me = u
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		if c.flavor != FlavorCloud {
			// On Data Center, /activities already embeds every root comment's
			// complete nested reply tree, so decode both activities and flattened
			// comments in one pass with zero extra HTTP requests.
			acts, cms, err := c.listDCActivitiesAndComments(ctx, repo, id)
			if err == nil {
				mu.Lock()
				activities = acts
				activitiesOK = true
				comments = cms
				commentsOK = true
				mu.Unlock()
			}
			return
		}
		acts, err := CollectAll(func(cursor string) (ListResult[Activity], error) {
			return c.ListPRActivity(ctx, PRListOpts{
				Repo:     repo,
				ListOpts: ListOpts{Limit: 100, Cursor: cursor},
				Query:    itoa(id),
			})
		}, 0)
		if err == nil {
			mu.Lock()
			activities = acts
			activitiesOK = true
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		// First page of commits (newest first on both Cloud and DC) gives
		// latest_commit_at without walking unbounded history.
		page, err := c.ListPRCommits(ctx, PRListOpts{
			Repo:     repo,
			ListOpts: ListOpts{Limit: 25},
			Query:    itoa(id),
		})
		if err == nil {
			mu.Lock()
			commits = page.Items
			commitsOK = true
			mu.Unlock()
		}
	}()

	// Cloud does not include comment resolution status or full reply edits in
	// /activity, so fetch /comments in parallel on Cloud.
	if c.flavor == FlavorCloud {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cms, err := CollectAll(func(cursor string) (ListResult[Comment], error) {
				return c.ListPRComments(ctx, ListPRCommentsOpts{
					ListOpts: ListOpts{Limit: 100, Cursor: cursor},
					Repo:     repo,
					PRID:     id,
				})
			}, 0)
			if err == nil {
				mu.Lock()
				comments = cms
				commentsOK = true
				mu.Unlock()
			}
		}()
	}

	wg.Wait()

	out.MyReview = buildMyReview(c.flavor, pr, me, activities, activitiesOK, comments, commentsOK, commits, commitsOK)
	return out, nil
}

// listDCActivitiesAndComments walks Data Center's /activities stream once and
// produces both the normalized activity timeline and the flattened non-system
// comment tree (including every nested reply).
func (c *apiClient) listDCActivitiesAndComments(ctx context.Context, repo RepoRef, prID int) ([]Activity, []Comment, error) {
	prRef := &ActivityPullRequestRef{
		ID: prID, Ref: normalizedPRRef(repo, prID), Repository: repo,
	}
	path := c.prPath(repo, prID) + "/activities"
	var (
		activities []Activity
		comments   []Comment
		cursor     string
	)
	for {
		q := c.queryWithLimit(cursor, 100)
		var raw dcActivityList
		if err := c.getJSON(ctx, path, q, &raw); err != nil {
			return nil, nil, err
		}
		for _, a := range raw.Values {
			entry := Activity{
				Kind:        strings.ToLower(a.Action),
				Actor:       mapDCUser(a.User),
				When:        epochToISO(a.CreatedDate),
				PullRequest: prRef,
			}
			if a.Comment != nil {
				cm := mapDCCommentWithURL(c.baseURL, repo, prID, *a.Comment)
				if cm.Inline == nil {
					cm.Inline = inlineFromDCAnchor(a.CommentAnchor)
				}
				entry.Kind = "comment"
				entry.Comment = &cm
				entry.System = isDCSystemComment(a.CommentAction, a.Comment.Text)
				if !entry.System {
					flattenDCCommentWithURL(c.baseURL, repo, prID, 0, a.CommentAnchor, *a.Comment, &comments)
				}
			}
			switch strings.ToUpper(a.Action) {
			case "APPROVED":
				entry.Kind = "approval"
				entry.Approved = true
			case "MERGED":
				entry.Kind = "merge"
			case "DECLINED":
				entry.Kind = "decline"
			}
			activities = append(activities, entry)
		}
		next := nextOffsetToken(raw.dcPage)
		if next == "" {
			break
		}
		cursor = next
	}
	return activities, dedupeCommentsLatest(comments), nil
}

// dedupeCommentsLatest collapses duplicate comment records by ID (for example
// when DC emits multiple activity entries for an edited root comment), keeping
// the copy with the highest version or newest update timestamp.
func dedupeCommentsLatest(comments []Comment) []Comment {
	if len(comments) <= 1 {
		return comments
	}
	idxByID := make(map[int]int, len(comments))
	out := make([]Comment, 0, len(comments))
	for _, cm := range comments {
		if cm.ID == 0 {
			out = append(out, cm)
			continue
		}
		prevIdx, ok := idxByID[cm.ID]
		if !ok {
			idxByID[cm.ID] = len(out)
			out = append(out, cm)
			continue
		}
		if commentNewerThan(cm, out[prevIdx]) {
			out[prevIdx] = cm
		}
	}
	return out
}

func commentNewerThan(candidate, existing Comment) bool {
	if candidate.Version != nil && existing.Version != nil && *candidate.Version != *existing.Version {
		return *candidate.Version > *existing.Version
	}
	ct, cOK := parseBitbucketTime(candidate.UpdatedAt)
	et, eOK := parseBitbucketTime(existing.UpdatedAt)
	if cOK && eOK && !ct.Equal(et) {
		return ct.After(et)
	}
	return cOK && !eOK
}

func countUnresolvedRootComments(comments []Comment) int {
	seen := map[int]bool{}
	n := 0
	for _, cm := range comments {
		if cm.ParentID != 0 || seen[cm.ID] {
			continue
		}
		seen[cm.ID] = true
		if !cm.Resolved {
			n++
		}
	}
	return n
}

func countUserComments(comments []Comment, me User) int {
	seen := map[int]bool{}
	n := 0
	for _, cm := range comments {
		if cm.ID != 0 {
			if seen[cm.ID] {
				continue
			}
			seen[cm.ID] = true
		}
		if userMatchesUser(cm.Author, me) {
			n++
		}
	}
	return n
}

// analyzeCommentsAfterVote inspects the complete flattened comment tree to
// answer two questions relative to votedAt:
//   - myThreadsReplied: whether any thread initiated or participated in by me
//     received a non-self added or edited comment/reply strictly after votedAt;
//   - anyCommentAfterVote: whether any comment/reply on the PR was created or
//     edited strictly after votedAt.
func analyzeCommentsAfterVote(comments []Comment, me User, votedAt time.Time) (myThreadsReplied, anyCommentAfterVote bool) {
	parentOf := make(map[int]int, len(comments))
	for _, cm := range comments {
		if cm.ID != 0 && cm.ParentID != 0 {
			parentOf[cm.ID] = cm.ParentID
		}
	}
	rootOf := func(id int) int {
		cur := id
		seen := make(map[int]bool)
		for {
			if seen[cur] {
				return cur
			}
			seen[cur] = true
			p := parentOf[cur]
			if p == 0 {
				return cur
			}
			cur = p
		}
	}
	myRoots := make(map[int]bool)
	for _, cm := range comments {
		if userMatchesUser(cm.Author, me) {
			if cm.ID != 0 {
				myRoots[rootOf(cm.ID)] = true
			} else if cm.ParentID != 0 {
				myRoots[rootOf(cm.ParentID)] = true
			}
		}
	}
	for _, cm := range comments {
		created, hasCreated := parseBitbucketTime(cm.CreatedAt)
		updated, hasUpdated := parseBitbucketTime(cm.UpdatedAt)
		afterVote := (hasCreated && created.After(votedAt)) || (hasUpdated && updated.After(votedAt))
		if !afterVote {
			continue
		}
		anyCommentAfterVote = true
		if userMatchesUser(cm.Author, me) {
			continue
		}
		rootID := 0
		if cm.ID != 0 {
			rootID = rootOf(cm.ID)
		} else if cm.ParentID != 0 {
			rootID = rootOf(cm.ParentID)
		}
		if rootID != 0 && myRoots[rootID] {
			myThreadsReplied = true
		}
	}
	return myThreadsReplied, anyCommentAfterVote
}

func buildMyReview(flavor Flavor, pr *PullRequest, me *User, activities []Activity, activitiesOK bool, comments []Comment, commentsOK bool, commits []Commit, commitsOK bool) *MyReview {
	if pr == nil || me == nil {
		return nil
	}
	vote, participatedAt, lastReviewedCommit := resolveUserVote(pr, me)
	mr := &MyReview{
		Vote:               vote,
		LastReviewedCommit: lastReviewedCommit,
	}

	// Latest commit timestamp across returned PR commits.
	var latestCommitTime time.Time
	for _, cm := range commits {
		if t, ok := parseBitbucketTime(cm.Date); ok && t.After(latestCommitTime) {
			latestCommitTime = t
		}
	}
	if !latestCommitTime.IsZero() {
		mr.LatestCommitAt = formatRFC3339UTC(latestCommitTime)
	}

	// Unresolved thread count and caller's own comment count across the full
	// non-system comment tree (reused from /activities on DC, /comments on Cloud).
	if commentsOK {
		unresolved := countUnresolvedRootComments(comments)
		mr.UnresolvedThreadCount = &unresolved
		myCount := countUserComments(comments, *me)
		mr.MyCommentCount = &myCount
	}

	if vote == VoteUnvoted {
		return mr
	}

	// Find the caller's most recent matching vote event in the activity stream.
	var votedAt time.Time
	for _, a := range activities {
		if !userMatchesUser(a.Actor, *me) {
			continue
		}
		if !activityMatchesVote(a, vote) {
			continue
		}
		if t, ok := parseBitbucketTime(a.When); ok && t.After(votedAt) {
			votedAt = t
		}
	}
	// Fall back to Cloud's participant.participated_on if activity did not have a
	// matching vote timestamp (for example, Cloud change-request timestamps).
	if votedAt.IsZero() && participatedAt != "" {
		if t, ok := parseBitbucketTime(participatedAt); ok {
			votedAt = t
		}
	}
	if !votedAt.IsZero() {
		mr.VotedAt = formatRFC3339UTC(votedAt)
	}

	// Determine whether new commits, edits, nested replies, or non-system review
	// activity occurred after the caller's last vote. Positive evidence of an
	// update always yields true; reporting false requires activity, comment, and
	// commit state to have been read cleanly so a failed source never causes
	// incremental pruning to skip a PR.
	if !votedAt.IsZero() {
		updated := false
		if !latestCommitTime.IsZero() && latestCommitTime.After(votedAt) {
			updated = true
		}
		if lastReviewedCommit != "" && pr.Source.Commit != "" && !commitsMatch(pr.Source.Commit, lastReviewedCommit) {
			updated = true
		}
		if commentsOK {
			replied, anyCommentAfter := analyzeCommentsAfterVote(comments, *me, votedAt)
			mr.MyThreadsRepliedAfterVote = &replied
			if replied || anyCommentAfter {
				updated = true
			}
		}
		if !updated && activitiesOK {
			for _, a := range activities {
				if a.System {
					continue
				}
				t, ok := parseBitbucketTime(a.When)
				if !ok || !t.After(votedAt) {
					continue
				}
				switch strings.ToLower(a.Kind) {
				case "comment", "update", "updated", "rescoped", "changes_requested", "needs_work", "reviewed":
					updated = true
				}
				if updated {
					break
				}
			}
		}
		if !updated {
			for _, group := range [][]Participant{pr.Participants, pr.Reviewers} {
				for _, p := range group {
					if userMatchesUser(p.User, *me) || !isChangeRequestVote(participantVote(p)) {
						continue
					}
					if t, ok := parseBitbucketTime(p.ParticipatedAt); ok && t.After(votedAt) {
						updated = true
						break
					}
				}
				if updated {
					break
				}
			}
		}
		if updated {
			mr.UpdatedAfterMyVote = &updated
		} else if activitiesOK && commentsOK && (commitsOK || lastReviewedCommit != "") {
			mr.UpdatedAfterMyVote = &updated
		}
	} else if lastReviewedCommit != "" && pr.Source.Commit != "" {
		if !commitsMatch(pr.Source.Commit, lastReviewedCommit) {
			updated := true
			mr.UpdatedAfterMyVote = &updated
		}
	}

	return mr
}

func activityMatchesVote(a Activity, vote string) bool {
	kind := strings.ToLower(strings.TrimSpace(a.Kind))
	switch vote {
	case VoteApproved:
		return kind == "approval" || kind == "approved" || a.Approved
	case VoteNeedsWork, VoteChangesRequested:
		return kind == "reviewed" || kind == "changes_requested" || kind == "needs_work" ||
			strings.EqualFold(a.State, "changes_requested") || strings.EqualFold(a.State, "needs_work")
	default:
		return false
	}
}
