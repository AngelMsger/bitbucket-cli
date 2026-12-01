// Package apiclient is a flavor-agnostic Bitbucket REST client. It supports
// Bitbucket Cloud (REST 2.0) and Data Center / Server (REST 1.0) behind a
// single Client interface returning normalized models.
//
// This package backs the bitbucket-cli command layer and is also importable as a
// standalone client library (e.g. by a GUI); see the repository README. Its
// exported surface — the Client interface and its Reader / Writer halves, the
// normalized models, and the read-only / dry-run semantics — is a contract the
// CLI and its companion Skill depend on. Extend it additively and keep
// existing shapes and behavior stable; do not reshape the public API to suit a
// single local call site.
package apiclient

import "time"

// Flavor identifies the Bitbucket backend variant.
type Flavor string

const (
	FlavorCloud      Flavor = "cloud"
	FlavorDataCenter Flavor = "datacenter"
	FlavorAuto       Flavor = "auto"
)

// ServerInfo is the result of a connectivity probe.
type ServerInfo struct {
	Flavor    Flavor `json:"flavor"`
	BaseURL   string `json:"base_url"`
	Reachable bool   `json:"reachable"`
}

// User is a normalized Bitbucket user. Cloud identifies users by AccountID and
// nickname; Data Center by Name/Slug. Whichever the server returns is kept.
type User struct {
	AccountID   string `json:"account_id,omitempty"`
	UUID        string `json:"uuid,omitempty"`
	Name        string `json:"name,omitempty"`
	Slug        string `json:"slug,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Email       string `json:"email,omitempty"`
	Type        string `json:"type,omitempty"`
}

// RepoRef identifies a repository inside its workspace (Cloud) or project (DC).
// Workspace holds the Cloud workspace slug or the DC project key.
type RepoRef struct {
	Workspace string `json:"workspace"`
	Slug      string `json:"slug"`
}

// Workspace is a normalized Bitbucket workspace (Cloud) / project (DC). The
// `Slug` field is the universal identifier `--workspace` flags accept across
// the CLI: a Cloud workspace slug or a DC project key.
type Workspace struct {
	Slug        string `json:"slug"`
	Name        string `json:"name,omitempty"`
	UUID        string `json:"uuid,omitempty"`
	Type        string `json:"type,omitempty"` // PUBLIC | PRIVATE  (DC) or owner type (Cloud)
	Description string `json:"description,omitempty"`
	URL         string `json:"url,omitempty"`
	CreatedAt   string `json:"created_at,omitempty"`
}

// WorkspaceListOpts narrows a workspace listing.
type WorkspaceListOpts struct {
	ListOpts
	// Role (Cloud only): "owner" | "collaborator" | "member".
	Role string
	// Query is a server-side name substring filter.
	Query string
}

// UserListOpts narrows a user listing. Cloud's user listing is workspace-
// scoped (no global user endpoint), so Workspace is required there; Data
// Center has a global `/users` endpoint and Workspace is optional.
type UserListOpts struct {
	ListOpts
	Workspace string
	Query     string
}

// Tag is a normalized repository tag.
type Tag struct {
	Name    string `json:"name"`
	Target  string `json:"target,omitempty"` // commit hash
	Date    string `json:"date,omitempty"`
	Message string `json:"message,omitempty"`
}

// TagListOpts narrows a tag listing.
type TagListOpts struct {
	ListOpts
	Repo  RepoRef
	Query string
	Sort  string
}

// Repository is a normalized Bitbucket repository.
type Repository struct {
	UUID          string   `json:"uuid,omitempty"`
	Slug          string   `json:"slug"`
	Name          string   `json:"name,omitempty"`
	Workspace     string   `json:"workspace"`
	FullName      string   `json:"full_name,omitempty"`
	Description   string   `json:"description,omitempty"`
	Private       bool     `json:"private"`
	DefaultBranch string   `json:"default_branch,omitempty"`
	MainBranch    string   `json:"main_branch,omitempty"`
	Language      string   `json:"language,omitempty"`
	Size          int64    `json:"size,omitempty"`
	URL           string   `json:"url,omitempty"`
	CloneHTTPS    string   `json:"clone_https,omitempty"`
	CloneSSH      string   `json:"clone_ssh,omitempty"`
	CreatedAt     string   `json:"created_at,omitempty"`
	UpdatedAt     string   `json:"updated_at,omitempty"`
	Links         []string `json:"links,omitempty"`
}

// BranchRef identifies a branch (and its target commit).
type BranchRef struct {
	Name   string `json:"name"`
	Target string `json:"target,omitempty"` // commit hash
}

// Branch is a normalized branch listing entry.
type Branch struct {
	Name        string `json:"name"`
	Target      string `json:"target,omitempty"`
	Default     bool   `json:"default,omitempty"`
	LastCommit  string `json:"last_commit,omitempty"`
	LastUpdated string `json:"last_updated,omitempty"`
}

// CommitStat summarizes the file and line churn of a single commit.
type CommitStat struct {
	FilesChanged int        `json:"files_changed"`
	LinesAdded   int        `json:"added"`
	LinesRemoved int        `json:"removed"`
	Truncated    bool       `json:"truncated,omitempty"`
	Files        []Diffstat `json:"files,omitempty"`
}

// Commit is a normalized commit.
type Commit struct {
	Hash    string      `json:"hash"`
	Message string      `json:"message,omitempty"`
	Author  string      `json:"author,omitempty"`
	Date    string      `json:"date,omitempty"`
	Parents []string    `json:"parents,omitempty"`
	URL     string      `json:"url,omitempty"`
	Stat    *CommitStat `json:"stat,omitempty"`
}

// PRRef is the source / destination of a pull request.
type PRRef struct {
	Branch     string `json:"branch"`
	Commit     string `json:"commit,omitempty"`
	Repository string `json:"repository,omitempty"` // for cross-repo PRs (Cloud forks)
}

// Participant is a reviewer / participant on a PR.
type Participant struct {
	User               User   `json:"user"`
	Role               string `json:"role,omitempty"` // REVIEWER / PARTICIPANT
	Approved           bool   `json:"approved,omitempty"`
	State              string `json:"state,omitempty"`                // approved / changes_requested / needs_work / unapproved
	ParticipatedAt     string `json:"participated_at,omitempty"`      // Cloud participated_on timestamp
	LastReviewedCommit string `json:"last_reviewed_commit,omitempty"` // Data Center lastReviewedCommit hash
}

// PullRequest is a normalized Bitbucket pull request.
type PullRequest struct {
	ID           int           `json:"id"`
	Ref          string        `json:"ref,omitempty"`
	Title        string        `json:"title"`
	Description  string        `json:"description,omitempty"`
	State        string        `json:"state"` // OPEN / MERGED / DECLINED / SUPERSEDED
	Author       User          `json:"author"`
	Source       PRRef         `json:"source"`
	Destination  PRRef         `json:"destination"`
	Reviewers    []Participant `json:"reviewers,omitempty"`
	Participants []Participant `json:"participants,omitempty"`
	Repository   RepoRef       `json:"repository"`
	URL          string        `json:"url,omitempty"`
	// CommentCount distinguishes an authoritative server-reported zero (non-nil 0)
	// from a response that omitted the count (nil, omitted from JSON).
	CommentCount *int   `json:"comment_count,omitempty"`
	TaskCount    int    `json:"task_count,omitempty"`
	CreatedAt    string `json:"created_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
	ClosedAt     string `json:"closed_at,omitempty"`
	MergeCommit  string `json:"merge_commit,omitempty"`
	// MyVote is the authenticated user's review vote on this PR when surfaced by
	// a listing that already includes participant state (such as `pr inbox`):
	// "unvoted", "approved", "needs_work" (DC), or "changes_requested" (Cloud).
	MyVote string `json:"my_vote,omitempty"`
}

// InlineAnchor pins an inline review comment to a path and line.
type InlineAnchor struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
	From int    `json:"from,omitempty"` // origin line for the LHS (old / pre-change) side
	To   int    `json:"to,omitempty"`   // destination line for the RHS (new / post-change) side
	// LineType / FileType carry the diff classification resolved from the unified
	// diff (see ResolveInlineAnchor). They drive Data Center's anchor shape so an
	// added line is posted as ADDED/TO and a removed line as REMOVED/FROM, rather
	// than the old always-CONTEXT/TO guess. Empty on comments read back from the
	// API unless the server supplied them.
	LineType string `json:"line_type,omitempty"` // ADDED | REMOVED | CONTEXT
	FileType string `json:"file_type,omitempty"` // TO | FROM
}

// Comment is a normalized PR or commit comment.
type Comment struct {
	ID        int           `json:"id"`
	Content   string        `json:"content"`
	Author    User          `json:"author"`
	Inline    *InlineAnchor `json:"inline,omitempty"`
	ParentID  int           `json:"parent_id,omitempty"`
	PRID      int           `json:"pr_id,omitempty"`
	CommitID  string        `json:"commit_id,omitempty"`
	URL       string        `json:"url,omitempty"`
	Version   *int          `json:"version,omitempty"`
	Edited    bool          `json:"edited"`
	CreatedAt string        `json:"created_at,omitempty"`
	UpdatedAt string        `json:"updated_at,omitempty"`
	// Resolved is true when the comment's thread has been marked resolved.
	// Cloud: derived from the `resolution` object; DC: state == "RESOLVED".
	// Settable with ResolvePRComment (`comment resolve` / `--unresolve`).
	Resolved bool `json:"resolved"`
	// Task is true for actionable review tasks. DC: severity == "BLOCKER", and
	// completing such a task is the same transition as ResolvePRComment. (Cloud
	// tasks live on a separate endpoint and are not surfaced yet.)
	Task bool `json:"task"`
	// Reactions are the comment's emoji reactions, one entry per emoji (Data
	// Center; on servers before 7.7 a like reads as thumbsup). Bitbucket Cloud
	// has no reactions, so the field is absent there.
	Reactions []CommentReaction `json:"reactions,omitempty"`
	// IsSelf reports whether Author matches the authenticated user. Omitted when
	// the caller's identity was not resolved.
	IsSelf *bool `json:"is_self,omitempty"`
	// IsAIAttributed is true when Content carries a standard AI attribution link
	// marker such as `[[AI]](...)`.
	IsAIAttributed bool `json:"is_ai_attributed"`
	// AuthorKind classifies Author from platform account metadata ("human",
	// "bot", or "unknown"). Never guessed from display names.
	AuthorKind string `json:"author_kind,omitempty"`
}

// CommentReaction is one emoji on a comment and the users who reacted with
// it. Emoji is the short name that `comment react --emoji` takes.
type CommentReaction struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
	Users []User `json:"users"`
}

// Reaction is the caller's emoji reaction on a PR comment, as just added or
// removed by ReactPRComment.
type Reaction struct {
	CommentID int    `json:"comment_id"`
	PRID      int    `json:"pr_id"`
	Emoji     string `json:"emoji"`
	// Value is the emoji character, when the server reports it.
	Value   string `json:"value,omitempty"`
	User    *User  `json:"user,omitempty"`
	Removed bool   `json:"removed,omitempty"`
}

// Activity is one entry in a PR's activity stream.
type Activity struct {
	Kind        string                  `json:"kind"` // comment / approval / update / merge / decline
	Actor       User                    `json:"actor"`
	When        string                  `json:"when,omitempty"`
	PullRequest *ActivityPullRequestRef `json:"pull_request,omitempty"`
	Comment     *Comment                `json:"comment,omitempty"`
	Approved    bool                    `json:"approved,omitempty"`
	State       string                  `json:"state,omitempty"`
	// System marks an activity generated by Bitbucket rather than a human review action.
	System bool `json:"system,omitempty"`
}

// ActivityPullRequestRef identifies the PR that produced an activity entry.
type ActivityPullRequestRef struct {
	ID         int     `json:"id"`
	Ref        string  `json:"ref"`
	Repository RepoRef `json:"repository"`
}

// ListResult is one page of a paginated listing. Next is an opaque cursor for
// the following page, empty when the listing is exhausted.
type ListResult[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next,omitempty"`
}

// ListOpts controls a paginated listing.
type ListOpts struct {
	Limit  int
	Cursor string
}

// RepoListOpts narrows a repository listing.
type RepoListOpts struct {
	ListOpts
	Workspace string // Cloud workspace slug / DC project key
	Role      string // owner / contributor / member (Cloud only)
	Query     string // server-side query (Cloud "q=")
	Sort      string // Cloud sort key
}

// PRListOpts narrows a PR listing.
type PRListOpts struct {
	ListOpts
	Repo         RepoRef
	State        string // OPEN (default) / MERGED / DECLINED / ALL
	Author       string
	Reviewer     string
	FilterAll    bool      // permit an explicit full-repository scan for emulated filters
	UpdatedSince time.Time // keep PRs updated at or after this instant (early-stops newest-first pages on DC)
	Source       string    // source branch
	Target       string    // destination branch
	Query        string
}

// PRScope controls how much detail to fetch when getting a single PR.
type PRScope string

const (
	PRScopeSummary  PRScope = "summary"
	PRScopeFull     PRScope = "full"
	PRScopeDiff     PRScope = "diff"
	PRScopeCommits  PRScope = "commits"
	PRScopeActivity PRScope = "activity"
)

// GetPROpts controls a PR fetch.
type GetPROpts struct {
	Repo  RepoRef
	ID    int
	Scope PRScope
}

// CreatePRReq is a request to open a new PR.
type CreatePRReq struct {
	Repo              RepoRef
	Title             string
	Description       string
	Source            string   // source branch
	SourceRepo        string   // optional, defaults to Repo for non-fork PRs
	Destination       string   // target branch; empty -> repo default branch
	Reviewers         []string // nil resolves effective defaults; non-nil is an explicit list
	CloseSourceBranch bool
}

// UpdatePRReq edits an existing PR's title / description / reviewers.
type UpdatePRReq struct {
	Repo        RepoRef
	ID          int
	Title       string
	Description string
	Reviewers   []string // when non-nil, replaces the reviewer list
}

// DeclinePRReq closes an open PR without merging.
type DeclinePRReq struct {
	Repo    RepoRef
	ID      int
	Message string
}

// MergePRReq merges a PR. Strategy values:
//   - empty: use the repository default on Data Center and merge_commit on Cloud
//   - merge_commit: --no-ff merge commit (Cloud "merge_commit", DC "no-ff")
//   - squash:       single squashed commit
//   - fast_forward: fast-forward when possible (Cloud "fast_forward", DC "ff-only")
type MergePRReq struct {
	Repo              RepoRef
	ID                int
	Strategy          string
	Message           string
	CloseSourceBranch bool
}

// ApprovePRReq toggles an approval on a PR.
type ApprovePRReq struct {
	Repo    RepoRef
	ID      int
	Approve bool // false = withdraw approval
}

// RequestChangesReq toggles a "request changes" (Cloud) / "needs work" (Data
// Center) vote for the authenticated user.
type RequestChangesReq struct {
	Repo    RepoRef
	ID      int
	Request bool // false = withdraw
}

// ListPRCommentsOpts narrows a PR comment listing.
type ListPRCommentsOpts struct {
	ListOpts
	Repo RepoRef
	PRID int
}

// ListPRFilesOpts narrows a PR changed-files (diffstat) listing.
type ListPRFilesOpts struct {
	ListOpts
	Repo RepoRef
	PRID int
}

// AddPRCommentReq creates a comment (general or inline) on a PR.
type AddPRCommentReq struct {
	Repo    RepoRef
	PRID    int
	Content string
	Inline  *InlineAnchor // nil = general comment
	ReplyTo int           // 0 = top-level comment
}

// UpdatePRCommentReq edits a comment's content.
type UpdatePRCommentReq struct {
	Repo    RepoRef
	PRID    int
	ID      int
	Content string
}

// DeletePRCommentReq removes a comment.
type DeletePRCommentReq struct {
	Repo RepoRef
	PRID int
	ID   int
}

// ResolvePRCommentReq toggles a comment thread's resolution state. Resolve=true
// marks the thread resolved; false reopens it. On Data Center this is the same
// transition that completes/reopens a task comment (severity == BLOCKER).
type ResolvePRCommentReq struct {
	Repo    RepoRef
	PRID    int
	ID      int
	Resolve bool
}

// ReactPRCommentReq adds the caller's emoji reaction to a PR comment, or takes
// it back when Remove is set. Emoji is the server's short name for the
// emoticon (thumbsup, heart, laughing), not the emoji character; surrounding
// colons (":thumbsup:") are accepted.
type ReactPRCommentReq struct {
	Repo   RepoRef
	PRID   int
	ID     int
	Emoji  string
	Remove bool
}

// ListCommitsOpts narrows a commit listing.
type ListCommitsOpts struct {
	ListOpts
	Repo   RepoRef
	Branch string
	Path   string
	Since  string
	Until  string
}

// CompareCommitsReq compares two refs (branches or hashes).
type CompareCommitsReq struct {
	ListOpts
	Repo RepoRef
	From string
	To   string
}

// BranchListOpts narrows a branch listing.
type BranchListOpts struct {
	ListOpts
	Repo  RepoRef
	Query string
	Sort  string
}

// CreateBranchReq creates a branch from a ref.
type CreateBranchReq struct {
	Repo    RepoRef
	Name    string
	FromRef string
}

// DeleteBranchReq removes a branch.
type DeleteBranchReq struct {
	Repo RepoRef
	Name string
}

// CreateRepoReq creates a repository.
type CreateRepoReq struct {
	Workspace   string
	Slug        string
	Name        string
	Description string
	Private     bool
}

// ForkRepoReq forks an existing repository.
//
// Source is always required. Data Center may omit Workspace to use the caller's
// personal project. Cloud requires Workspace, and a same-workspace Cloud fork
// also requires Name so the generated repository slug is distinct.
type ForkRepoReq struct {
	// Source is the repository being forked.
	Source RepoRef
	// Workspace is where the fork is created: a project key on Data Center
	// (personal projects look like ~username) or a workspace slug on Cloud.
	// Empty means the caller's personal project on Data Center and is rejected
	// on Cloud.
	Workspace string
	// Name names the fork. Empty keeps the source repository's name.
	Name string
}

// DeleteRepoReq removes a repository.
type DeleteRepoReq struct {
	Repo RepoRef
}

// WriteRequestPlan describes the HTTP request a write operation would send,
// without sending it. It is used to render --dry-run previews.
type WriteRequestPlan struct {
	Method  string `json:"method"`
	URL     string `json:"url"`
	Payload any    `json:"payload,omitempty"`
}

// Warning describes a recoverable API-client problem that did not prevent the
// requested operation from continuing.
type Warning struct {
	Code      string   `json:"code"`
	Message   string   `json:"message"`
	Detail    string   `json:"detail,omitempty"`
	NextSteps []string `json:"next_steps,omitempty"`
}

// WarningSink receives recoverable warnings without changing method results.
type WarningSink func(Warning)

// --- v0.2 file browsing + PR review aggregation models ---

// FileEntry is one entry from a repository file listing.
type FileEntry struct {
	Path   string `json:"path"`
	Name   string `json:"name,omitempty"`
	Type   string `json:"type"` // "file" | "dir" | "link" | "submodule"
	Size   int64  `json:"size,omitempty"`
	Hash   string `json:"hash,omitempty"`   // git blob hash if exposed
	Commit string `json:"commit,omitempty"` // commit that last touched this entry (Cloud only)
}

// FileContent is the raw byte content of a file at a given ref.
type FileContent struct {
	Path      string `json:"path"`
	Ref       string `json:"ref,omitempty"`
	Bytes     []byte `json:"-"` // raw bytes; not JSON-marshalled (callers stream directly)
	Size      int64  `json:"size"`
	Encoding  string `json:"encoding,omitempty"` // "utf-8" | "binary"
	Truncated bool   `json:"truncated,omitempty"`
}

// Diffstat is one row of a PR's per-file change summary.
type Diffstat struct {
	Path         string `json:"path"`
	OldPath      string `json:"old_path,omitempty"`
	Status       string `json:"status"` // "added" | "modified" | "removed" | "renamed" | "copied" | "unknown"
	LinesAdded   int    `json:"added"`
	LinesRemoved int    `json:"removed"`
	Binary       bool   `json:"binary,omitempty"`
}

// PRDiffResult holds a PR diff's rendered unified-diff text alongside
// server-reported truncation metadata (for example Data Center's JSON diff
// `truncated: true` markers).
type PRDiffResult struct {
	Text           string   `json:"text"`
	Truncated      bool     `json:"truncated"`
	TruncatedFiles []string `json:"truncated_files,omitempty"`
	fileDiffs      []FileDiff
}

// FileDiffs returns the parsed diff for anchor and range inspection. Text-only
// responses are parsed on demand so printing a large patch does no extra work.
func (r *PRDiffResult) FileDiffs() []FileDiff {
	if r.fileDiffs != nil {
		return r.fileDiffs
	}
	return parseUnifiedToFiles(r.Text)
}

// Thread is an inline review thread, grouped by file (and anchor).
// File is "" for general (non-inline) discussions.
type Thread struct {
	File     string        `json:"file,omitempty"`
	Anchor   *InlineAnchor `json:"anchor,omitempty"`
	Comments []Comment     `json:"comments"`
	// Resolved mirrors the root comment's Resolved status for the thread.
	Resolved bool `json:"resolved"`
}

// MergeCheck is the server-side pre-merge verdict for a PR.
type MergeCheck struct {
	CanMerge   bool     `json:"can_merge"`
	Conflicted bool     `json:"conflicted"`
	Outcome    string   `json:"outcome,omitempty"`
	Vetoes     []string `json:"vetoes,omitempty"`
}

// BuildStatus is one CI / build report attached to a commit.
type BuildStatus struct {
	Key         string `json:"key"`
	Name        string `json:"name,omitempty"`
	State       string `json:"state"` // SUCCESSFUL | INPROGRESS | FAILED | STOPPED
	URL         string `json:"url,omitempty"`
	Description string `json:"description,omitempty"`
	CommitHash  string `json:"commit_hash,omitempty"`
	CreatedAt   string `json:"created_at,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

// MyReview summarizes the authenticated user's review state on a PR so a single
// `pr status` call can answer when they last voted, which commit they reviewed,
// and whether new commits, edits, or nested replies appeared afterward.
type MyReview struct {
	Vote                      string `json:"vote"`
	VotedAt                   string `json:"voted_at,omitempty"`
	LastReviewedCommit        string `json:"last_reviewed_commit,omitempty"`
	LatestCommitAt            string `json:"latest_commit_at,omitempty"`
	UpdatedAfterMyVote        *bool  `json:"updated_after_my_vote,omitempty"`
	MyThreadsRepliedAfterVote *bool  `json:"my_threads_replied_after_vote,omitempty"`
	UnresolvedThreadCount     *int   `json:"unresolved_thread_count,omitempty"`
	MyCommentCount            *int   `json:"my_comment_count,omitempty"`
}

// PRStatus is the aggregated "is this PR ready to merge?" view returned by
// the `pr status` command. Each field is independently fetched and may be nil
// if the server omits / errors on that piece.
type PRStatus struct {
	PR         *PullRequest  `json:"pr"`
	MergeCheck *MergeCheck   `json:"merge_check,omitempty"`
	Reviewers  []Participant `json:"reviewers,omitempty"`
	Builds     []BuildStatus `json:"builds,omitempty"`
	MyReview   *MyReview     `json:"my_review,omitempty"`
}

// FileListOpts narrows a directory listing.
type FileListOpts struct {
	ListOpts
	Repo RepoRef
	Ref  string // branch / tag / commit hash; empty = repo default branch
	Path string // "" = repo root
}

// FileGetOpts controls a single file fetch.
type FileGetOpts struct {
	Repo RepoRef
	Ref  string
	Path string
}

// TreeOpts controls a recursive tree walk.
type TreeOpts struct {
	Repo  RepoRef
	Ref   string
	Path  string
	Depth int // 0 = unlimited
}

// MyPRListOpts narrows a cross-repo "PRs involving me" listing.
//
// Role values: "REVIEWER" (default) | "AUTHOR" | "PARTICIPANT" | "ANY".
// State values: "OPEN" (default) | "MERGED" | "DECLINED" | "ALL".
// MyVote values: "" (all) | "unvoted" | "approved" | "needs_work" | "changes_requested".
//
// Workspace is optional on Data Center (the dashboard endpoint searches every
// project the user can see) and required on Cloud when Role == "REVIEWER" —
// Cloud has no global reviewer index, so the CLI fans out across the repos
// in the named workspace.
type MyPRListOpts struct {
	ListOpts
	Role               string
	State              string
	Workspace          string
	ClosedSinceSeconds int64     // DC only: keep PRs closed within this many seconds
	UpdatedSince       time.Time // keep PRs updated at or after this instant
	MyVote             string    // optional filter on authenticated user's review vote
}
