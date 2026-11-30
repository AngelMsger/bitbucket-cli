package apiclient

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
)

// ReviewVerdict is the top-level verdict of a composite `pr review` submission.
type ReviewVerdict string

const (
	ReviewVerdictApprove                ReviewVerdict = "approve"
	ReviewVerdictRequestChanges         ReviewVerdict = "request-changes"
	ReviewVerdictWithdrawRequestChanges ReviewVerdict = "withdraw-request-changes"
	ReviewVerdictUnapprove              ReviewVerdict = "unapprove"
	ReviewVerdictCommentOnly            ReviewVerdict = "comment-only"
)

// NormalizeReviewVerdict validates and normalizes a review verdict flag/input.
func NormalizeReviewVerdict(raw string) (ReviewVerdict, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	v = strings.ReplaceAll(v, "_", "-")
	switch ReviewVerdict(v) {
	case ReviewVerdictApprove, ReviewVerdictRequestChanges, ReviewVerdictWithdrawRequestChanges, ReviewVerdictUnapprove, ReviewVerdictCommentOnly:
		return ReviewVerdict(v), nil
	default:
		return "", cerrors.Newf(cerrors.CategoryUsage, "BAD_REVIEW_VERDICT",
			"invalid review verdict %q (expected approve, request-changes, withdraw-request-changes, unapprove, or comment-only)", raw)
	}
}

// ReviewCommentInput describes one comment to publish as part of a composite
// `pr review` submission. A comment is one of:
//   - general: Path == "", Line == 0, ReplyTo == 0
//   - inline:  Path != "" and Line > 0 (Side defaults to "new")
//   - reply:   ReplyTo > 0
type ReviewCommentInput struct {
	Content string `json:"content" yaml:"content"`
	Path    string `json:"path,omitempty" yaml:"path,omitempty"`
	Line    int    `json:"line,omitempty" yaml:"line,omitempty"`
	Side    string `json:"side,omitempty" yaml:"side,omitempty"`
	ReplyTo int    `json:"reply_to,omitempty" yaml:"reply_to,omitempty"`
}

// SubmitPRReviewReq submits zero or more comments, optional comment thread
// resolutions, and an optional verdict in two phases: validate everything up
// front (expected source commit, expected destination branch/commit, all inline
// diff anchors, resolution plans, and vote plan), then execute sequentially and
// apply the verdict only if every prior step succeeds and no target moved.
type SubmitPRReviewReq struct {
	Repo                      RepoRef
	PRID                      int
	Verdict                   ReviewVerdict
	ExpectedSourceCommit      string
	ExpectedDestinationBranch string
	ExpectedDestinationCommit string
	Comments                  []ReviewCommentInput
	ResolveComments           []int
}

// PRReviewCommentPlan is the validated plan for one comment in a composite review.
type PRReviewCommentPlan struct {
	Index   int              `json:"index"`
	Kind    string           `json:"kind"` // general | inline | reply
	Inline  *InlineAnchor    `json:"inline,omitempty"`
	ReplyTo int              `json:"reply_to,omitempty"`
	Request WriteRequestPlan `json:"request"`
}

// PRReviewResolvePlan is the validated plan for resolving one comment thread.
type PRReviewResolvePlan struct {
	CommentID int              `json:"comment_id"`
	Request   WriteRequestPlan `json:"request"`
}

// PRReviewPlan is the full validated dry-run preview of a composite review.
type PRReviewPlan struct {
	PR                string                `json:"pr"`
	SourceCommit      string                `json:"source_commit,omitempty"`
	DestinationBranch string                `json:"destination_branch,omitempty"`
	DestinationCommit string                `json:"destination_commit,omitempty"`
	Verdict           ReviewVerdict         `json:"verdict"`
	Comments          []PRReviewCommentPlan `json:"comments"`
	Resolutions       []PRReviewResolvePlan `json:"resolutions,omitempty"`
	Vote              *WriteRequestPlan     `json:"vote,omitempty"`
	Validated         bool                  `json:"validated"`
}

// PRReviewFailure records the exact step where Phase 2 execution stopped.
type PRReviewFailure struct {
	Kind      string               `json:"kind"` // comment | resolve | vote
	Index     int                  `json:"index,omitempty"`
	Comment   *ReviewCommentInput  `json:"comment,omitempty"`
	CommentID int                  `json:"comment_id,omitempty"`
	Verdict   ReviewVerdict        `json:"verdict,omitempty"`
	Error     *cerrors.PayloadBody `json:"error"`
}

// PRReviewResult is the execution outcome of SubmitPRReview. When a mid-flight
// write fails, SubmitPRReview returns both the partial PRReviewResult (so the
// caller can see every posted/resolved comment ID and whether the vote ran) and
// a non-retryable structured error.
type PRReviewResult struct {
	PR                string           `json:"pr"`
	SourceCommit      string           `json:"source_commit,omitempty"`
	DestinationBranch string           `json:"destination_branch,omitempty"`
	DestinationCommit string           `json:"destination_commit,omitempty"`
	Verdict           ReviewVerdict    `json:"verdict"`
	PostedComments    []Comment        `json:"posted_comments"`
	ResolvedComments  []Comment        `json:"resolved_comments,omitempty"`
	FailedItem        *PRReviewFailure `json:"failed_item,omitempty"`
	VoteApplied       bool             `json:"vote_applied"`
}

type preparedPRReview struct {
	plan        *PRReviewPlan
	commentReqs []AddPRCommentReq
	resolveReqs []ResolvePRCommentReq
	vote        *preparedVote
}

type preparedVote struct {
	method   string
	path     string
	payload  any
	userSlug string
}

// PlanPRReview runs Phase 1 validation and builds every planned HTTP request
// without mutating Bitbucket. Usable in read-only mode and for `--dry-run`.
func (c *apiClient) PlanPRReview(ctx context.Context, req SubmitPRReviewReq) (*PRReviewPlan, error) {
	prep, err := c.preparePRReview(ctx, req)
	if err != nil {
		return nil, err
	}
	return prep.plan, nil
}

// SubmitPRReview validates the entire review up front (zero remote writes on
// any validation error), then posts comments and resolves threads sequentially
// and casts/withdraws the verdict only after every prior step succeeds. On Data
// Center, approve/request-changes votes use the participant status endpoint
// with `lastReviewedCommit` so the server rejects votes if the PR head advanced
// before the request landed; withdraw-request-changes enforces the confirmed
// NEEDS_WORK guard in both preview and execution.
func (c *apiClient) SubmitPRReview(ctx context.Context, req SubmitPRReviewReq) (*PRReviewResult, error) {
	prep, err := c.preparePRReview(ctx, req)
	if err != nil {
		return nil, err
	}

	res := &PRReviewResult{
		PR:                prep.plan.PR,
		SourceCommit:      prep.plan.SourceCommit,
		DestinationBranch: prep.plan.DestinationBranch,
		DestinationCommit: prep.plan.DestinationCommit,
		Verdict:           prep.plan.Verdict,
		PostedComments:    []Comment{},
	}

	for i, creq := range prep.commentReqs {
		cm, cerr := c.AddPRComment(ctx, creq)
		if cerr != nil {
			ce := cerrors.AsCLIError(cerr)
			body := ce.Payload().Error
			itemCopy := req.Comments[i]
			res.FailedItem = &PRReviewFailure{
				Kind:    "comment",
				Index:   i,
				Comment: &itemCopy,
				Error:   &body,
			}
			return res, reviewPartialFailure(ce.Category, ce.HTTPStatus, res)
		}
		res.PostedComments = append(res.PostedComments, *cm)
	}

	for i, rreq := range prep.resolveReqs {
		cm, rerr := c.ResolvePRComment(ctx, rreq)
		if rerr != nil {
			ce := cerrors.AsCLIError(rerr)
			body := ce.Payload().Error
			res.FailedItem = &PRReviewFailure{
				Kind:      "resolve",
				Index:     i,
				CommentID: rreq.ID,
				Error:     &body,
			}
			return res, reviewPartialFailure(ce.Category, ce.HTTPStatus, res)
		}
		res.ResolvedComments = append(res.ResolvedComments, *cm)
	}

	if prep.vote != nil {
		if len(prep.commentReqs) > 0 || len(prep.resolveReqs) > 0 {
			expectedHead := prep.plan.SourceCommit
			if expectedHead == "" {
				expectedHead = strings.TrimSpace(req.ExpectedSourceCommit)
			}
			expectedDestBranch := strings.TrimSpace(req.ExpectedDestinationBranch)
			if expectedDestBranch == "" {
				expectedDestBranch = prep.plan.DestinationBranch
			}
			expectedDestCommit := strings.TrimSpace(req.ExpectedDestinationCommit)
			needsDCWithdrawRecheck := c.flavor == FlavorDataCenter && prep.plan.Verdict == ReviewVerdictWithdrawRequestChanges

			if expectedHead != "" || expectedDestBranch != "" || expectedDestCommit != "" || needsDCWithdrawRecheck {
				scope := PRScopeSummary
				if needsDCWithdrawRecheck {
					scope = PRScopeFull
				}
				freshPR, gerr := c.GetPR(ctx, GetPROpts{Repo: req.Repo, ID: req.PRID, Scope: scope})
				if gerr != nil {
					ce := cerrors.AsCLIError(gerr)
					body := ce.Payload().Error
					res.FailedItem = &PRReviewFailure{
						Kind:    "vote",
						Verdict: prep.plan.Verdict,
						Error:   &body,
					}
					return res, reviewPartialFailure(ce.Category, ce.HTTPStatus, res)
				}
				if expectedHead != "" && !commitsMatch(freshPR.Source.Commit, expectedHead) {
					ce := prHeadMovedError(prep.plan.PR, freshPR.Source.Commit, expectedHead)
					body := ce.Payload().Error
					res.FailedItem = &PRReviewFailure{
						Kind:    "vote",
						Verdict: prep.plan.Verdict,
						Error:   &body,
					}
					return res, reviewPartialFailure(cerrors.CategoryConflict, 0, res)
				}
				if expectedDestBranch != "" && (strings.TrimSpace(req.ExpectedDestinationBranch) != "" || freshPR.Destination.Branch != "") &&
					!branchesMatch(freshPR.Destination.Branch, expectedDestBranch) {
					ce := prTargetBranchMovedError(prep.plan.PR, freshPR.Destination.Branch, expectedDestBranch)
					body := ce.Payload().Error
					res.FailedItem = &PRReviewFailure{
						Kind:    "vote",
						Verdict: prep.plan.Verdict,
						Error:   &body,
					}
					return res, reviewPartialFailure(cerrors.CategoryConflict, 0, res)
				}
				if expectedDestCommit != "" && !commitsMatch(freshPR.Destination.Commit, expectedDestCommit) {
					ce := prTargetCommitMovedError(prep.plan.PR, freshPR.Destination.Commit, expectedDestCommit)
					body := ce.Payload().Error
					res.FailedItem = &PRReviewFailure{
						Kind:    "vote",
						Verdict: prep.plan.Verdict,
						Error:   &body,
					}
					return res, reviewPartialFailure(cerrors.CategoryConflict, 0, res)
				}
				if needsDCWithdrawRecheck {
					if werr := checkDCChangeRequest(freshPR, req.Repo, req.PRID, prep.vote.userSlug); werr != nil {
						ce := cerrors.AsCLIError(werr)
						body := ce.Payload().Error
						res.FailedItem = &PRReviewFailure{
							Kind:    "vote",
							Verdict: prep.plan.Verdict,
							Error:   &body,
						}
						return res, reviewPartialFailure(ce.Category, ce.HTTPStatus, res)
					}
				}
			}
		}

		if verr := c.doWriteJSON(ctx, prep.vote.method, prep.vote.path, nil, prep.vote.payload, nil, prReviewWriteTarget(req.Repo, req.PRID)); verr != nil {
			ce := cerrors.AsCLIError(verr)
			body := ce.Payload().Error
			res.FailedItem = &PRReviewFailure{
				Kind:    "vote",
				Verdict: prep.plan.Verdict,
				Error:   &body,
			}
			return res, reviewPartialFailure(ce.Category, ce.HTTPStatus, res)
		}
		res.VoteApplied = true
	}

	return res, nil
}

// buildPRReviewVote constructs the HTTP vote request shared by dry-run preview
// and live execution. On Data Center, approve and request-changes use
// PUT /participants/{userSlug} carrying `lastReviewedCommit` so the server can
// reject votes against a stale PR head atomically; withdraw-request-changes
// enforces the confirmed NEEDS_WORK participant-state guard before setting
// UNAPPROVED; unapprove uses DELETE /approve on both flavors.
func (c *apiClient) buildPRReviewVote(ctx context.Context, pr *PullRequest, repo RepoRef, prID int, verdict ReviewVerdict, reviewedCommit string) (*preparedVote, error) {
	if verdict == ReviewVerdictCommentOnly {
		return nil, nil
	}
	if verdict == ReviewVerdictUnapprove {
		return &preparedVote{
			method: "DELETE",
			path:   c.prPath(repo, prID) + "/approve",
		}, nil
	}
	if c.flavor == FlavorDataCenter {
		me, err := c.CurrentUser(ctx)
		if err != nil {
			return nil, err
		}
		if verdict == ReviewVerdictWithdrawRequestChanges {
			if err := checkDCChangeRequest(pr, repo, prID, me.Slug); err != nil {
				return nil, err
			}
			return &preparedVote{
				method:   "PUT",
				path:     c.prPath(repo, prID) + "/participants/" + url.PathEscape(me.Slug),
				payload:  map[string]any{"status": "UNAPPROVED"},
				userSlug: me.Slug,
			}, nil
		}
		status := "APPROVED"
		if verdict == ReviewVerdictRequestChanges {
			status = "NEEDS_WORK"
		}
		payload := map[string]any{"status": status}
		if commit := strings.TrimSpace(reviewedCommit); commit != "" {
			payload["lastReviewedCommit"] = commit
		}
		return &preparedVote{
			method:   "PUT",
			path:     c.prPath(repo, prID) + "/participants/" + url.PathEscape(me.Slug),
			payload:  payload,
			userSlug: me.Slug,
		}, nil
	}
	switch verdict {
	case ReviewVerdictApprove:
		return &preparedVote{
			method: "POST",
			path:   c.prPath(repo, prID) + "/approve",
		}, nil
	case ReviewVerdictRequestChanges:
		return &preparedVote{
			method: "POST",
			path:   c.prPath(repo, prID) + "/request-changes",
		}, nil
	case ReviewVerdictWithdrawRequestChanges:
		return &preparedVote{
			method: "DELETE",
			path:   c.prPath(repo, prID) + "/request-changes",
		}, nil
	default:
		return nil, nil
	}
}

func branchesMatch(actual, expected string) bool {
	a := strings.TrimPrefix(strings.TrimSpace(actual), "refs/heads/")
	e := strings.TrimPrefix(strings.TrimSpace(expected), "refs/heads/")
	return a != "" && e != "" && a == e
}

func prHeadMovedError(prRefStr, actual, expected string) *cerrors.CLIError {
	e := cerrors.Newf(cerrors.CategoryConflict, "PR_HEAD_MOVED",
		"PR %s source commit is now %q, expected %q; aborting without applying verdict",
		prRefStr, actual, expected).
		WithHint("New commits were pushed to the PR since you inspected it. Refresh the PR and diff before submitting your review.").
		WithNextSteps(
			"bitbucket-cli pr status "+prRefStr,
			"bitbucket-cli pr diff "+prRefStr,
		)
	e.Retryable = false
	return e
}

func prTargetBranchMovedError(prRefStr, actual, expected string) *cerrors.CLIError {
	e := cerrors.Newf(cerrors.CategoryConflict, "PR_TARGET_MOVED",
		"PR %s destination branch is now %q, expected %q; aborting without applying verdict",
		prRefStr, actual, expected).
		WithHint("The PR was retargeted to a different destination branch since you inspected it. Refresh the PR and review against the new base before submitting.").
		WithNextSteps(
			"bitbucket-cli pr get "+prRefStr+" --scope full",
			"bitbucket-cli pr diff "+prRefStr,
		)
	e.Retryable = false
	return e
}

func prTargetCommitMovedError(prRefStr, actual, expected string) *cerrors.CLIError {
	e := cerrors.Newf(cerrors.CategoryConflict, "PR_TARGET_MOVED",
		"PR %s destination commit is now %q, expected %q; aborting without applying verdict",
		prRefStr, actual, expected).
		WithHint("The PR destination branch advanced since you inspected it. Refresh the PR and re-verify against the updated base before submitting.").
		WithNextSteps(
			"bitbucket-cli pr get "+prRefStr+" --scope full",
			"bitbucket-cli pr diff "+prRefStr,
		)
	e.Retryable = false
	return e
}

func (c *apiClient) preparePRReview(ctx context.Context, req SubmitPRReviewReq) (*preparedPRReview, error) {
	if err := checkRepoRef(req.Repo); err != nil {
		return nil, err
	}
	if req.PRID <= 0 {
		return nil, cerrors.New(cerrors.CategoryUsage, "PR_NO_ID", "a positive PR ID is required")
	}
	verdict, err := NormalizeReviewVerdict(string(req.Verdict))
	if err != nil {
		return nil, err
	}
	if verdict == ReviewVerdictCommentOnly && len(req.Comments) == 0 && len(req.ResolveComments) == 0 {
		return nil, cerrors.New(cerrors.CategoryUsage, "REVIEW_EMPTY",
			"a comment-only review requires at least one comment or resolve_comments entry").
			WithHint("Provide comments or resolve_comments via --input, or pass --verdict approve|request-changes|withdraw-request-changes|unapprove.")
	}

	needsDiff := false
	for i, item := range req.Comments {
		if strings.TrimSpace(item.Content) == "" {
			return nil, cerrors.Newf(cerrors.CategoryUsage, "COMMENT_NO_BODY",
				"review comment[%d]: content must not be empty", i)
		}
		if item.ReplyTo < 0 {
			return nil, cerrors.Newf(cerrors.CategoryUsage, "BAD_REVIEW_COMMENT",
				"review comment[%d]: reply_to must be positive", i)
		}
		hasInline := item.Path != "" || item.Line != 0 || item.Side != ""
		if item.ReplyTo > 0 && hasInline {
			return nil, cerrors.Newf(cerrors.CategoryUsage, "BAD_REVIEW_COMMENT",
				"review comment[%d]: cannot combine reply_to with inline path/line/side", i)
		}
		if hasInline {
			if strings.TrimSpace(item.Path) == "" || item.Line <= 0 {
				return nil, cerrors.Newf(cerrors.CategoryUsage, "BAD_INLINE",
					"review comment[%d]: inline comment requires both path and a positive line number", i)
			}
			if item.Side != "" && item.Side != DiffSideNew && item.Side != DiffSideOld {
				return nil, cerrors.Newf(cerrors.CategoryUsage, "BAD_SIDE",
					"review comment[%d]: side must be %q or %q, got %q", i, DiffSideNew, DiffSideOld, item.Side)
			}
			needsDiff = true
		}
	}

	seenResolve := make(map[int]bool, len(req.ResolveComments))
	uniqueResolveIDs := make([]int, 0, len(req.ResolveComments))
	for i, cid := range req.ResolveComments {
		if cid <= 0 {
			return nil, cerrors.Newf(cerrors.CategoryUsage, "BAD_REVIEW_COMMENT",
				"resolve_comments[%d]: comment ID must be positive, got %d", i, cid)
		}
		if seenResolve[cid] {
			continue
		}
		seenResolve[cid] = true
		uniqueResolveIDs = append(uniqueResolveIDs, cid)
	}

	prRefStr := normalizedPRRef(req.Repo, req.PRID)
	prScope := PRScopeSummary
	if c.flavor == FlavorDataCenter && verdict == ReviewVerdictWithdrawRequestChanges {
		prScope = PRScopeFull
	}
	pr, err := c.GetPR(ctx, GetPROpts{Repo: req.Repo, ID: req.PRID, Scope: prScope})
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.ExpectedSourceCommit) != "" && !commitsMatch(pr.Source.Commit, req.ExpectedSourceCommit) {
		return nil, prHeadMovedError(prRefStr, pr.Source.Commit, req.ExpectedSourceCommit)
	}
	if strings.TrimSpace(req.ExpectedDestinationBranch) != "" && !branchesMatch(pr.Destination.Branch, req.ExpectedDestinationBranch) {
		return nil, prTargetBranchMovedError(prRefStr, pr.Destination.Branch, req.ExpectedDestinationBranch)
	}
	if strings.TrimSpace(req.ExpectedDestinationCommit) != "" && !commitsMatch(pr.Destination.Commit, req.ExpectedDestinationCommit) {
		return nil, prTargetCommitMovedError(prRefStr, pr.Destination.Commit, req.ExpectedDestinationCommit)
	}

	type cachedFileDiff struct {
		fd  *FileDiff
		err error
	}
	var diffFiles []FileDiff
	perPathCache := map[string]cachedFileDiff{}
	if needsDiff {
		diffFiles, err = c.GetPRFileDiffs(ctx, req.Repo, req.PRID, "")
		if err != nil {
			return nil, err
		}
	}
	fetchScopedFileDiff := func(path string) (*FileDiff, error) {
		if cached, ok := perPathCache[path]; ok {
			return cached.fd, cached.err
		}
		pfiles, perr := c.GetPRFileDiffs(ctx, req.Repo, req.PRID, path)
		if perr != nil {
			perPathCache[path] = cachedFileDiff{err: perr}
			return nil, perr
		}
		sfd := findExactFileDiff(pfiles, path)
		perPathCache[path] = cachedFileDiff{fd: sfd}
		return sfd, nil
	}

	plan := &PRReviewPlan{
		PR:                prRefStr,
		SourceCommit:      pr.Source.Commit,
		DestinationBranch: pr.Destination.Branch,
		DestinationCommit: pr.Destination.Commit,
		Verdict:           verdict,
		Comments:          make([]PRReviewCommentPlan, 0, len(req.Comments)),
		Validated:         true,
	}
	commentReqs := make([]AddPRCommentReq, 0, len(req.Comments))

	for i, item := range req.Comments {
		var (
			anchor *InlineAnchor
			kind   = "general"
		)
		if item.ReplyTo > 0 {
			kind = "reply"
		} else if item.Path != "" {
			kind = "inline"
			fd := findExactFileDiff(diffFiles, item.Path)
			if fd == nil {
				fd, err = fetchScopedFileDiff(item.Path)
				if err != nil {
					return nil, err
				}
			}
			if fd == nil {
				return nil, cerrors.Newf(cerrors.CategoryUsage, "INLINE_FILE_NOT_IN_DIFF",
					"review comment[%d]: file %s is not part of this PR's diff", i, item.Path).
					WithHint("Check the path against `pr files`, or omit path/line to post a general comment.")
			}
			anchor, err = ResolveInlineAnchor(fd, item.Line, item.Side)
			if err != nil && fd.Truncated {
				// Aggregate PR diffs on Data Center may truncate large files;
				// retry against the file-scoped diff before rejecting the line.
				sfd, serr := fetchScopedFileDiff(item.Path)
				if serr != nil {
					return nil, serr
				}
				if sfd != nil {
					anchor, err = ResolveInlineAnchor(sfd, item.Line, item.Side)
				}
			}
			if err != nil {
				ce := cerrors.AsCLIError(err)
				wrapped := cerrors.Newf(ce.Category, ce.Code, "review comment[%d]: %s", i, ce.Message)
				wrapped.Hint = ce.Hint
				wrapped.NextSteps = ce.NextSteps
				return nil, wrapped
			}
		}
		creq := AddPRCommentReq{
			Repo:    req.Repo,
			PRID:    req.PRID,
			Content: item.Content,
			Inline:  anchor,
			ReplyTo: item.ReplyTo,
		}
		m, p, payload := c.buildAddPRComment(creq)
		commentReqs = append(commentReqs, creq)
		plan.Comments = append(plan.Comments, PRReviewCommentPlan{
			Index:   i,
			Kind:    kind,
			Inline:  anchor,
			ReplyTo: item.ReplyTo,
			Request: WriteRequestPlan{Method: m, URL: c.baseURL + p, Payload: payload},
		})
	}

	resolveReqs := make([]ResolvePRCommentReq, 0, len(uniqueResolveIDs))
	for _, cid := range uniqueResolveIDs {
		rreq := ResolvePRCommentReq{Repo: req.Repo, PRID: req.PRID, ID: cid, Resolve: true}
		m, p, payload, rerr := c.buildResolvePRComment(ctx, rreq)
		if rerr != nil {
			return nil, rerr
		}
		resolveReqs = append(resolveReqs, rreq)
		plan.Resolutions = append(plan.Resolutions, PRReviewResolvePlan{
			CommentID: cid,
			Request:   WriteRequestPlan{Method: m, URL: c.baseURL + p, Payload: payload},
		})
	}

	reviewedCommit := pr.Source.Commit
	if reviewedCommit == "" {
		reviewedCommit = strings.TrimSpace(req.ExpectedSourceCommit)
	}
	vote, verr := c.buildPRReviewVote(ctx, pr, req.Repo, req.PRID, verdict, reviewedCommit)
	if verr != nil {
		return nil, verr
	}
	if vote != nil {
		plan.Vote = &WriteRequestPlan{
			Method:  vote.method,
			URL:     c.baseURL + vote.path,
			Payload: vote.payload,
		}
	}

	return &preparedPRReview{plan: plan, commentReqs: commentReqs, resolveReqs: resolveReqs, vote: vote}, nil
}

// findExactFileDiff matches a path strictly against a diff entry's old or new
// path (ignoring leading "./" or "/"). Unlike FindFileDiff, it never treats a
// single unrelated file entry as a match for another requested path.
func findExactFileDiff(files []FileDiff, path string) *FileDiff {
	want := cleanDiffPath(path)
	if want == "" {
		return nil
	}
	for i := range files {
		if cleanDiffPath(files[i].NewPath) == want || cleanDiffPath(files[i].OldPath) == want {
			return &files[i]
		}
	}
	return nil
}

func cleanDiffPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	return p
}

func reviewPartialFailure(cat cerrors.Category, httpStatus int, res *PRReviewResult) error {
	var msg string
	switch {
	case res.FailedItem != nil && res.FailedItem.Kind == "vote":
		code := ""
		if res.FailedItem.Error != nil {
			code = res.FailedItem.Error.Code
		}
		switch code {
		case "PR_HEAD_MOVED":
			msg = fmt.Sprintf("posted %d comment(s), but PR head moved before applying verdict %q; vote was not applied; see partial result on stdout",
				len(res.PostedComments), res.FailedItem.Verdict)
		case "PR_TARGET_MOVED":
			msg = fmt.Sprintf("posted %d comment(s), but PR destination branch/commit changed before applying verdict %q; vote was not applied; see partial result on stdout",
				len(res.PostedComments), res.FailedItem.Verdict)
		default:
			msg = fmt.Sprintf("posted %d comment(s), but submitting verdict %q failed; see partial result on stdout",
				len(res.PostedComments), res.FailedItem.Verdict)
		}
	case res.FailedItem != nil && res.FailedItem.Kind == "resolve":
		msg = fmt.Sprintf("review stopped while resolving comment %d after posting %d comment(s) and resolving %d thread(s); vote was not applied; see partial result on stdout",
			res.FailedItem.CommentID, len(res.PostedComments), len(res.ResolvedComments))
	default:
		idx := 0
		if res.FailedItem != nil {
			idx = res.FailedItem.Index
		}
		msg = fmt.Sprintf("review stopped at comment[%d] after posting %d comment(s); vote was not applied; see partial result on stdout",
			idx, len(res.PostedComments))
	}
	e := cerrors.New(cat, "REVIEW_PARTIAL_FAILURE", msg).
		WithHint("Do not rerun the full review blindly: comments listed in posted_comments (and resolved_comments) were already applied. Reconcile the PR state and submit only the remaining items.").
		WithNextSteps(
			"bitbucket-cli pr threads "+res.PR,
			"bitbucket-cli pr status "+res.PR,
		)
	if httpStatus > 0 {
		e = e.WithHTTPStatus(httpStatus)
	}
	e.Retryable = false
	return e
}
