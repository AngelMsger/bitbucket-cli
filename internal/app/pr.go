package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/angelmsger/agent-cli-kit/output"
	"github.com/angelmsger/bitbucket-cli/pkg/apiclient"
	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
	"github.com/spf13/cobra"
)

// newPRCmd builds the `pr` subtree.
func newPRCmd(s *appState) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pr",
		Short: "Drive Bitbucket pull requests (list, review, merge)",
	}
	cmd.AddCommand(
		newPRListCmd(s), newPRInboxCmd(s), newPRGetCmd(s), newPRCreateCmd(s), newPRUpdateCmd(s),
		newPRDiffCmd(s), newPRCommitsCmd(s), newPRActivityCmd(s),
		newPRFilesCmd(s), newPRThreadsCmd(s), newPRStatusCmd(s),
		newPRFetchCmd(s), newPRCheckoutCmd(s),
		newPRApproveCmd(s), newPRUnapproveCmd(s), newPRRequestChangesCmd(s),
		newPRReviewCmd(s),
		newPRDeclineCmd(s), newPRMergeCmd(s),
	)
	return cmd
}

func newPRListCmd(s *appState) *cobra.Command {
	var (
		repoArg, state, author, reviewer, source, target, query, updatedSince string
		limit                                                                 int
		all                                                                   bool
		cursor                                                                string
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List pull requests in a repository",
		Long: "List pull requests in a repository. Cloud applies --author, --reviewer, and\n" +
			"--updated-since server-side. Data Center requires --updated-since (for a\n" +
			"bounded newest-first scan that stops early once older PRs are reached) or\n" +
			"--all when using --author or --reviewer.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if repoArg == "" {
				return cerrors.New(cerrors.CategoryUsage, "PR_NO_REPO",
					"a repository is required").
					WithNextSteps("Pass --repo <workspace>/<repo>")
			}
			sinceTime, err := parseUpdatedSince(updatedSince, time.Time{})
			if err != nil {
				return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_UPDATED_SINCE",
					"invalid --updated-since value")
			}
			ref, err := resolveRepoRef(repoArg, defaultWorkspace(s, ""))
			if err != nil {
				return err
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			fetch := func(c string) (apiclient.ListResult[apiclient.PullRequest], error) {
				return client.ListPRs(ctx, apiclient.PRListOpts{
					ListOpts:     apiclient.ListOpts{Limit: limit, Cursor: c},
					Repo:         ref,
					State:        state,
					Author:       author,
					Reviewer:     reviewer,
					FilterAll:    all,
					UpdatedSince: sinceTime,
					Source:       source,
					Target:       target,
					Query:        query,
				})
			}
			items, info, err := collectPage(fetch, cursor, all)
			if err != nil {
				return err
			}
			return s.emitList(items, info)
		},
	}
	f := cmd.Flags()
	f.StringVar(&repoArg, "repo", "", "<workspace>/<repo> or Bitbucket repo URL")
	f.StringVar(&state, "state", "OPEN", "OPEN | MERGED | DECLINED | ALL")
	f.StringVar(&author, "author", "", "filter by author selector (Data Center requires --updated-since or --all)")
	f.StringVar(&reviewer, "reviewer", "", "filter by reviewer selector (Data Center requires --updated-since or --all)")
	f.StringVar(&updatedSince, "updated-since", "",
		"only PRs updated at or after this duration (e.g. 24h, 7d) or timestamp (RFC3339 / YYYY-MM-DD UTC); early-stops pagination on Data Center")
	f.StringVar(&source, "source", "", "filter by source branch")
	f.StringVar(&target, "target", "", "filter by destination branch")
	f.StringVar(&query, "query", "", "server-side filter (Cloud `q=`)")
	addListFlags(cmd, &limit, &all, &cursor)
	return cmd
}

func newPRInboxCmd(s *appState) *cobra.Command {
	var (
		role, state, workspace, closedSince, updatedSince, myVote string
		limit                                                     int
		all                                                       bool
		cursor                                                    string
	)
	cmd := &cobra.Command{
		Use:   "inbox",
		Short: "List PRs involving me across repositories (--role reviewer by default)",
		Long: "List pull requests involving the authenticated user across every accessible\n" +
			"repository.\n\n" +
			"Data Center uses the dashboard endpoint — a single call covers every project.\n" +
			"Bitbucket Cloud has no global reviewer index, so --role reviewer, participant,\n" +
			"or any require --workspace; --role author works globally via the user's\n" +
			"`/pullrequests/<uuid>` endpoint.\n\n" +
			"Each returned item includes `my_vote` (unvoted | approved | needs_work |\n" +
			"changes_requested) when the platform list payload includes participant status,\n" +
			"allowing `--my-vote` filtering without extra per-PR API calls.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			closedSinceSeconds, err := parseClosedSince(closedSince)
			if err != nil {
				return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_CLOSED_SINCE",
					"invalid --closed-since value")
			}
			sinceTime, err := parseUpdatedSince(updatedSince, time.Time{})
			if err != nil {
				return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_UPDATED_SINCE",
					"invalid --updated-since value")
			}
			if _, err := apiclient.NormalizeMyVoteFilter(myVote); err != nil {
				return err
			}
			ws := defaultWorkspace(s, workspace)
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			fetch := func(c string) (apiclient.ListResult[apiclient.PullRequest], error) {
				return client.ListMyPRs(ctx, apiclient.MyPRListOpts{
					ListOpts:           apiclient.ListOpts{Limit: limit, Cursor: c},
					Role:               role,
					State:              state,
					Workspace:          ws,
					ClosedSinceSeconds: closedSinceSeconds,
					UpdatedSince:       sinceTime,
					MyVote:             myVote,
				})
			}
			items, info, err := collectPage(fetch, cursor, all)
			if err != nil {
				return err
			}
			return s.emitList(items, info)
		},
	}
	f := cmd.Flags()
	f.StringVar(&role, "role", "reviewer", "reviewer | author | participant | any")
	f.StringVar(&state, "state", "OPEN", "OPEN | MERGED | DECLINED | ALL")
	f.StringVar(&myVote, "my-vote", "", "filter by my current vote: unvoted | approved | needs_work | changes_requested")
	f.StringVar(&workspace, "workspace", "",
		"Cloud workspace to scope reviewer / participant queries to (ignored on Data Center)")
	f.StringVar(&closedSince, "closed-since", "",
		"only PRs closed within this duration, such as 24h or 7d (Data Center only)")
	f.StringVar(&updatedSince, "updated-since", "",
		"only PRs updated at or after this duration (e.g. 24h, 7d) or timestamp (RFC3339 / YYYY-MM-DD UTC); early-stops newest-first pagination on Data Center")
	addListFlags(cmd, &limit, &all, &cursor)
	enumComplete(cmd, "role", "reviewer", "author", "participant", "any")
	enumComplete(cmd, "state", "OPEN", "MERGED", "DECLINED", "ALL")
	enumComplete(cmd, "my-vote", "unvoted", "approved", "needs_work", "changes_requested")
	return cmd
}

func newPRGetCmd(s *appState) *cobra.Command {
	var scope string
	cmd := &cobra.Command{
		Use:   "get <workspace>/<repo>/<id>...",
		Short: "Show one or more pull requests",
		Long: "Show one or more pull requests. Pass several PR references or a single '-'\n" +
			"to read newline-separated references from stdin. With more than one\n" +
			"reference, output is a {items, has_more} aggregate with per-PR ok / result /\n" +
			"error entries; `--scope diff` is only available for a single PR.",
		Example: "  bitbucket-cli pr get myws/myrepo/7\n" +
			"  bitbucket-cli pr get myws/myrepo/7 myws/myrepo/8\n" +
			"  bitbucket-cli pr inbox --fields ref | jq -r '.items[].ref' | bitbucket-cli pr get -",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			refs, err := collectBatchArgs(args, cmd.InOrStdin())
			if err != nil {
				return err
			}
			if len(refs) > 1 && apiclient.PRScope(scope) == apiclient.PRScopeDiff {
				return cerrors.New(cerrors.CategoryUsage, "PR_GET_BATCH_DIFF",
					"--scope diff cannot be combined with multiple PR references").
					WithNextSteps("Pass a single PR reference when using --scope diff, or use `pr diff`")
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			if len(refs) == 1 {
				ref, id, err := resolvePRRef(refs[0], apiclient.RepoRef{})
				if err != nil {
					return err
				}
				switch apiclient.PRScope(scope) {
				case apiclient.PRScopeDiff:
					diff, err := client.GetPRDiffDetail(ctx, ref, id, "")
					if err != nil {
						return err
					}
					if _, werr := fmt.Fprint(os.Stdout, diff.Text); werr != nil {
						return werr
					}
					if diff.Truncated {
						emitDiffTruncationNotice(refs[0], "", diff.TruncatedFiles)
					}
					return nil
				case apiclient.PRScopeCommits:
					items, info, err := collectPage(func(c string) (apiclient.ListResult[apiclient.Commit], error) {
						return client.ListPRCommits(ctx, apiclient.PRListOpts{
							Repo: ref, ListOpts: apiclient.ListOpts{Cursor: c}, Query: strconv.Itoa(id),
						})
					}, "", false)
					if err != nil {
						return err
					}
					return s.emitList(items, info)
				case apiclient.PRScopeActivity:
					items, info, err := collectPage(func(c string) (apiclient.ListResult[apiclient.Activity], error) {
						return client.ListPRActivity(ctx, apiclient.PRListOpts{
							Repo: ref, ListOpts: apiclient.ListOpts{Cursor: c}, Query: strconv.Itoa(id),
						})
					}, "", false)
					if err != nil {
						return err
					}
					return s.emitList(items, info)
				}
				pr, err := client.GetPR(ctx, apiclient.GetPROpts{Repo: ref, ID: id, Scope: apiclient.PRScope(scope)})
				if err != nil {
					return err
				}
				return s.emit(pr)
			}

			return runBatchRead(s, refs, func(arg string) (any, error) {
				ref, id, err := resolvePRRef(arg, apiclient.RepoRef{})
				if err != nil {
					return nil, err
				}
				switch apiclient.PRScope(scope) {
				case apiclient.PRScopeCommits:
					items, info, err := collectPage(func(c string) (apiclient.ListResult[apiclient.Commit], error) {
						return client.ListPRCommits(ctx, apiclient.PRListOpts{
							Repo: ref, ListOpts: apiclient.ListOpts{Cursor: c}, Query: strconv.Itoa(id),
						})
					}, "", false)
					if err != nil {
						return nil, err
					}
					if items == nil {
						items = []apiclient.Commit{}
					}
					return batchListPage[apiclient.Commit]{
						Items:   items,
						Next:    info.Next,
						HasMore: info.HasMore,
					}, nil
				case apiclient.PRScopeActivity:
					items, info, err := collectPage(func(c string) (apiclient.ListResult[apiclient.Activity], error) {
						return client.ListPRActivity(ctx, apiclient.PRListOpts{
							Repo: ref, ListOpts: apiclient.ListOpts{Cursor: c}, Query: strconv.Itoa(id),
						})
					}, "", false)
					if err != nil {
						return nil, err
					}
					if items == nil {
						items = []apiclient.Activity{}
					}
					return batchListPage[apiclient.Activity]{
						Items:   items,
						Next:    info.Next,
						HasMore: info.HasMore,
					}, nil
				default:
					return client.GetPR(ctx, apiclient.GetPROpts{Repo: ref, ID: id, Scope: apiclient.PRScope(scope)})
				}
			})
		},
	}
	cmd.Flags().StringVar(&scope, "scope", "summary",
		"summary | full | diff | commits | activity")
	return cmd
}

// batchListPage mirrors the family {items, next, has_more} list envelope for
// paginated per-PR scopes inside a batch `pr get` response so callers see
// truncation and continuation cursors for each PR.
type batchListPage[T any] struct {
	Items   []T    `json:"items"`
	Next    string `json:"next,omitempty"`
	HasMore bool   `json:"has_more"`
}

func newPRCreateCmd(s *appState) *cobra.Command {
	var (
		repoArg, title, description, descriptionFile string
		source, sourceRepo, destination              string
		reviewers                                    []string
		defaultReviewers                             bool
		closeSourceBranch                            bool
		dryRun                                       bool
	)
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Open a new pull request",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ref, err := resolveRepoRef(repoArg, defaultWorkspace(s, ""))
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("description") && descriptionFile != "" {
				return cerrors.New(cerrors.CategoryUsage, "BAD_PR_FLAGS",
					"--description and --description-file cannot be combined").
					WithHint("Pass either --description or --description-file (use --description-file for exact bytes).")
			}
			if descriptionFile != "" {
				b, err := os.ReadFile(descriptionFile)
				if err != nil {
					return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_FILE",
						"could not read --description-file")
				}
				description = string(b)
			}
			useDefaultReviewers := !s.cfg().Defaults.SkipDefaultReviewers
			if cmd.Flags().Changed("default-reviewers") {
				useDefaultReviewers = defaultReviewers
			}
			if !useDefaultReviewers && reviewers == nil {
				reviewers = []string{}
			}
			req := apiclient.CreatePRReq{
				Repo: ref, Title: title, Description: description,
				Source: source, SourceRepo: sourceRepo, Destination: destination,
				Reviewers: reviewers, CloseSourceBranch: closeSourceBranch,
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			if dryRun {
				return emitDryRun(s, client, ctx, req)
			}
			pr, err := client.CreatePR(ctx, req)
			if err != nil {
				return err
			}
			return s.emit(pr)
		},
	}
	f := cmd.Flags()
	f.StringVar(&repoArg, "repo", "", "<workspace>/<repo>")
	f.StringVar(&title, "title", "", "PR title")
	f.StringVar(&description, "description", "", "PR description (Markdown; mention users as @\"<username>\" on Data Center or @{<account_id>} on Cloud); literal \\n \\t \\r are decoded to real newlines/tabs (use --description-file for exact bytes)")
	f.StringVar(&descriptionFile, "description-file", "", "read description from this file (sent as exact bytes, preserving quotes in @\"<username>\" mentions)")
	f.StringVar(&source, "source", "", "source branch")
	f.StringVar(&sourceRepo, "source-repo", "", "cross-repo source fork: <ws>/<repo> (DC also needs --target)")
	f.StringVar(&destination, "target", "", "destination branch (default: repo default)")
	f.StringSliceVar(&reviewers, "reviewer", nil, "reviewer UUID (Cloud) or username (DC); repeatable; omit to use effective defaults")
	f.BoolVar(&defaultReviewers, "default-reviewers", true, "resolve effective default reviewers when --reviewer is omitted; use --default-reviewers=false to skip")
	f.BoolVar(&closeSourceBranch, "close-source-branch", false, "close the source branch on merge")
	f.BoolVar(&dryRun, "dry-run", false, "preview the HTTP request without sending it")
	return cmd
}

func newPRUpdateCmd(s *appState) *cobra.Command {
	var (
		title, description, descriptionFile string
		reviewers                           []string
		dryRun                              bool
	)
	cmd := &cobra.Command{
		Use:   "update <workspace>/<repo>/<id>",
		Short: "Edit a PR's title, description, or reviewers",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, id, err := resolvePRRef(args[0], apiclient.RepoRef{})
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("description") && descriptionFile != "" {
				return cerrors.New(cerrors.CategoryUsage, "BAD_PR_FLAGS",
					"--description and --description-file cannot be combined").
					WithHint("Pass either --description or --description-file (use --description-file for exact bytes).")
			}
			if descriptionFile != "" {
				b, err := os.ReadFile(descriptionFile)
				if err != nil {
					return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_FILE",
						"could not read --description-file")
				}
				description = string(b)
			}
			req := apiclient.UpdatePRReq{Repo: ref, ID: id, Title: title, Description: description}
			if cmd.Flags().Changed("reviewer") {
				req.Reviewers = reviewers
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			if dryRun {
				return emitDryRun(s, client, ctx, req)
			}
			pr, err := client.UpdatePR(ctx, req)
			if err != nil {
				return err
			}
			return s.emit(pr)
		},
	}
	f := cmd.Flags()
	f.StringVar(&title, "title", "", "new title")
	f.StringVar(&description, "description", "", "new description (Markdown; mention users as @\"<username>\" on Data Center or @{<account_id>} on Cloud); literal \\n \\t \\r are decoded to real newlines/tabs (use --description-file for exact bytes)")
	f.StringVar(&descriptionFile, "description-file", "", "read new description from this file (sent as exact bytes, preserving quotes in @\"<username>\" mentions)")
	f.StringSliceVar(&reviewers, "reviewer", nil, "replace reviewer list (repeatable)")
	f.BoolVar(&dryRun, "dry-run", false, "preview the HTTP request without sending it")
	return cmd
}

func newPRDiffCmd(s *appState) *cobra.Command {
	var path string
	var lineNumbers bool
	var commentable bool
	cmd := &cobra.Command{
		Use:   "diff <workspace>/<repo>/<id>",
		Short: "Print the unified diff of a PR (use --path to scope to one file)",
		Long: "Print the unified diff of a pull request (optionally scoped to one file with\n" +
			"--path). When the server truncates a Data Center JSON diff, a structured\n" +
			"`_notice` record with `truncated: true` and `truncated_files` is emitted on\n" +
			"stderr after stdout so callers never mistake partial output for full coverage.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, id, err := resolvePRRef(args[0], apiclient.RepoRef{})
			if err != nil {
				return err
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			detail, err := client.GetPRDiffDetail(ctx, ref, id, path)
			if err != nil {
				return err
			}
			if commentable {
				err = s.emit(commentableRanges(detail.FileDiffs()))
			} else {
				diff := detail.Text
				if lineNumbers {
					diff = apiclient.AnnotateDiffWithLineNumbers(diff)
				}
				_, err = fmt.Fprint(os.Stdout, diff)
			}
			if err != nil {
				return err
			}
			if detail.Truncated {
				emitDiffTruncationNotice(args[0], path, detail.TruncatedFiles)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&path, "path", "", "restrict the diff to a single file path")
	cmd.Flags().BoolVar(&lineNumbers, "line-numbers", false, "prefix each line with its old/new file line numbers (for picking --inline lines)")
	cmd.Flags().BoolVar(&commentable, "commentable", false, "list the new/old-side line numbers each file can carry an inline comment on")
	return cmd
}

func emitDiffTruncationNotice(prRef, requestedPath string, truncatedFiles []string) {
	prRef = cerrors.ShellArg(prRef)
	files := truncatedFiles
	if files == nil {
		files = []string{}
	}
	hint := "The server truncated part of this diff. Do not treat the output as complete coverage."
	steps := []string{
		fmt.Sprintf("bitbucket-cli pr files %s --all", prRef),
	}
	if requestedPath == "" {
		if len(files) > 0 {
			steps = append([]string{fmt.Sprintf("bitbucket-cli pr diff %s --path %s", prRef, cerrors.ShellArg(files[0]))}, steps...)
		} else {
			steps = append([]string{fmt.Sprintf("bitbucket-cli pr diff %s --path <path>", prRef)}, steps...)
		}
	} else {
		steps = append(steps, fmt.Sprintf("bitbucket-cli pr fetch %s   # inspect full diff locally", prRef))
	}
	output.EmitNotice(os.Stderr, map[string]any{
		"_notice": map[string]any{
			"truncated":       true,
			"truncated_files": files,
			"hint":            hint,
			"next_steps":      steps,
		},
	})
}

// fileCommentable reports the inline-commentable line ranges for one file.
type fileCommentable struct {
	Path string `json:"path"`
	New  string `json:"new_side"` // commentable new/post-change line ranges
	Old  string `json:"old_side"` // commentable old/pre-change line ranges
}

func commentableRanges(files []apiclient.FileDiff) []fileCommentable {
	out := make([]fileCommentable, 0, len(files))
	for i := range files {
		f := &files[i]
		p := f.NewPath
		if p == "" {
			p = f.OldPath
		}
		out = append(out, fileCommentable{
			Path: p,
			New:  apiclient.FormatLineRanges(apiclient.CommentableLines(f, apiclient.DiffSideNew)),
			Old:  apiclient.FormatLineRanges(apiclient.CommentableLines(f, apiclient.DiffSideOld)),
		})
	}
	return out
}

func newPRCommitsCmd(s *appState) *cobra.Command {
	var (
		limit  int
		all    bool
		cursor string
		stat   bool
	)
	cmd := &cobra.Command{
		Use:   "commits <workspace>/<repo>/<id>",
		Short: "List commits included in a PR",
		Long: "List commits included in a pull request. Pass --stat to attach per-commit\n" +
			"file counts, line additions/deletions, and changed file summaries (compatible\n" +
			"with both Cloud and Data Center).",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, id, err := resolvePRRef(args[0], apiclient.RepoRef{})
			if err != nil {
				return err
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			fetch := func(c string) (apiclient.ListResult[apiclient.Commit], error) {
				return client.ListPRCommits(ctx, apiclient.PRListOpts{
					Repo: ref, ListOpts: apiclient.ListOpts{Limit: limit, Cursor: c},
					Query: strconv.Itoa(id),
				})
			}
			items, info, err := collectPage(fetch, cursor, all)
			if err != nil {
				return err
			}
			if stat && len(items) > 0 {
				errs := make([]error, len(items))
				sem := make(chan struct{}, batchReadConcurrency)
				var wg sync.WaitGroup
				for i := range items {
					wg.Add(1)
					go func(idx int) {
						defer wg.Done()
						sem <- struct{}{}
						defer func() { <-sem }()
						st, serr := client.GetCommitStat(ctx, ref, items[idx].Hash)
						if serr != nil {
							errs[idx] = serr
							return
						}
						items[idx].Stat = st
					}(i)
				}
				wg.Wait()
				for _, serr := range errs {
					if serr != nil {
						return serr
					}
				}
			}
			return s.emitList(items, info)
		},
	}
	cmd.Flags().BoolVar(&stat, "stat", false, "include per-commit file counts and line additions/deletions")
	addListFlags(cmd, &limit, &all, &cursor)
	return cmd
}

func newPRActivityCmd(s *appState) *cobra.Command {
	var (
		actor, since, from, to string
		kinds                  []string
		limit                  int
		all                    bool
		includeSystem          bool
		cursor                 string
	)
	cmd := &cobra.Command{
		Use:   "activity <workspace>/<repo>/<id>...",
		Short: "List and filter the activity timeline of one or more PRs",
		Long: "List pull-request activity. Pass several PR references, or a single '-' to\n" +
			"read newline-separated references from stdin. Batch mode requires --since or\n" +
			"--from so an automation cannot accidentally scan unbounded history.",
		Example: "  bitbucket-cli pr activity myws/myrepo/7\n" +
			"  bitbucket-cli pr activity myws/myrepo/7 --actor me --since 24h --kind approval,comment\n" +
			"  bitbucket-cli pr inbox --state MERGED --closed-since 48h --fields ref | jq -r '.items[].ref' | bitbucket-cli pr activity - --actor me --since 24h --kind approval,comment,decline",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			stdinMode := len(args) == 1 && args[0] == "-"
			refs, err := collectBatchArgs(args, cmd.InOrStdin())
			if err != nil {
				return err
			}
			refs = uniqueActivityRefs(refs)
			if (stdinMode || len(refs) > 1) && since == "" && from == "" {
				return cerrors.New(cerrors.CategoryUsage, "ACTIVITY_TIME_REQUIRED",
					"batch activity queries require --since or --from").
					WithHint("Bound the activity window so the command does not scan every PR's full history.")
			}
			if (stdinMode || len(refs) > 1) && cursor != "" {
				return cerrors.New(cerrors.CategoryUsage, "ACTIVITY_BATCH_CURSOR",
					"--cursor cannot be used with batch or stdin activity queries")
			}
			window, err := resolveActivityWindow(since, from, to, time.Time{})
			if err != nil {
				return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_TIME_RANGE",
					"invalid activity time range")
			}
			kindSet, err := normalizeActivityKinds(kinds)
			if err != nil {
				return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_ACTIVITY_KIND",
					"invalid --kind value")
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			var targetActor *apiclient.User
			if actor != "" {
				if strings.EqualFold(actor, "me") {
					targetActor, err = client.CurrentUser(ctx)
				} else {
					targetActor, err = client.GetUser(ctx, actor)
				}
				if err != nil {
					return err
				}
			}

			filteredMode := len(refs) > 1 || window.set || targetActor != nil || len(kindSet) > 0
			var activities []apiclient.Activity
			for _, arg := range refs {
				ref, id, err := resolvePRRef(arg, apiclient.RepoRef{})
				if err != nil {
					return err
				}
				fetch := func(c string) (apiclient.ListResult[apiclient.Activity], error) {
					return client.ListPRActivity(ctx, apiclient.PRListOpts{
						Repo: ref, ListOpts: apiclient.ListOpts{Limit: limit, Cursor: c},
						Query: strconv.Itoa(id),
					})
				}
				items, info, err := collectPage(fetch, cursor, all || filteredMode)
				if err != nil {
					return err
				}
				if !filteredMode {
					return s.emitList(items, info)
				}
				items, err = filterActivities(items, window, targetActor, kindSet, includeSystem)
				if err != nil {
					return cerrors.Wrap(err, cerrors.CategoryParse, "ACTIVITY_TIME_INVALID",
						"could not interpret an activity timestamp")
				}
				activities = append(activities, items...)
			}
			sortActivitiesNewestFirst(activities)
			return s.emitList(activities, pageInfo{})
		},
	}
	f := cmd.Flags()
	f.StringVar(&actor, "actor", "", "only activity by this user selector; use 'me' for the authenticated user")
	f.StringVar(&since, "since", "", "only activity within this recent duration, such as 24h or 7d")
	f.StringVar(&from, "from", "", "activity at or after this RFC3339 timestamp or UTC date")
	f.StringVar(&to, "to", "", "activity before this RFC3339 timestamp or UTC date (defaults to now)")
	f.StringSliceVar(&kinds, "kind", nil, "activity kinds to include (comma-separated or repeatable)")
	f.BoolVar(&includeSystem, "include-system", false, "include system-generated comments in filtered activity results")
	addListFlags(cmd, &limit, &all, &cursor)
	return cmd
}

func newPRApproveCmd(s *appState) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "approve <workspace>/<repo>/<id>...",
		Short: "Approve one or more PRs",
		Long: "Approve a PR. Pass several PR references to approve them in one run, or\n" +
			"a single '-' to read newline-separated references from stdin. With more\n" +
			"than one, output is a {items, has_more} aggregate with a per-PR ok/error\n" +
			"and the exit code is non-zero if any approval failed.",
		Example: "  bitbucket-cli pr approve myws/myrepo/7\n" +
			"  bitbucket-cli pr approve myws/myrepo/7 myws/myrepo/8\n" +
			"  bitbucket-cli pr approve - < reviewed-prs.txt",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			items, err := collectBatchArgs(args, cmd.InOrStdin())
			if err != nil {
				return err
			}
			return runBatch(s, items, dryRun, func(arg string) (any, error) {
				return doPRApproval(s, arg, true, dryRun)
			})
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "preview the HTTP request without sending it")
	return cmd
}

func newPRUnapproveCmd(s *appState) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "unapprove <workspace>/<repo>/<id>",
		Short: "Withdraw an approval",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return togglePRApproval(s, args[0], false, dryRun)
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "preview the HTTP request without sending it")
	return cmd
}

// togglePRApproval approves/unapproves a single PR and emits the result. It
// backs the single-only `unapprove` command; `approve` goes through doPRApproval
// + runBatch so it can take several PRs.
func togglePRApproval(s *appState, arg string, approve, dryRun bool) error {
	res, err := doPRApproval(s, arg, approve, dryRun)
	if err != nil {
		return err
	}
	return s.emit(res)
}

// doPRApproval performs one approve/unapprove and returns its result payload
// (or the --dry-run plan) without emitting, so it can be driven by runBatch.
func doPRApproval(s *appState, arg string, approve, dryRun bool) (any, error) {
	ref, id, err := resolvePRRef(arg, apiclient.RepoRef{})
	if err != nil {
		return nil, err
	}
	ctx, cancel := cmdContext(s)
	defer cancel()
	client, err := s.newClient(ctx)
	if err != nil {
		return nil, err
	}
	req := apiclient.ApprovePRReq{Repo: ref, ID: id, Approve: approve}
	if dryRun {
		return client.DescribeWrite(ctx, req)
	}
	if err := client.ApprovePR(ctx, req); err != nil {
		return nil, err
	}
	return map[string]any{"approved": approve, "pr": map[string]any{"repo": ref, "id": id}}, nil
}

func newPRRequestChangesCmd(s *appState) *cobra.Command {
	var withdraw, dryRun bool
	cmd := &cobra.Command{
		Use:     "request-changes <workspace>/<repo>/<id>",
		Aliases: []string{"need-work", "needs-work"},
		Short:   "Cast (or withdraw) a request-changes / needs-work vote",
		Long: "Cast a request-changes (Cloud) / needs-work (Data Center) vote as the\n" +
			"authenticated user, or withdraw one with --withdraw.\n\n" +
			"On Data Center the vote is a participant-status update addressed to the\n" +
			"caller's own user slug, so the command resolves the current user first;\n" +
			"--dry-run shows the resolved target. Withdrawal requires a current Needs Work\n" +
			"vote; other or unknown states return PR_NO_CHANGE_REQUEST without writing.\n" +
			"The PR author cannot vote on their own PR.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, id, err := resolvePRRef(args[0], apiclient.RepoRef{})
			if err != nil {
				return err
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			req := apiclient.RequestChangesReq{Repo: ref, ID: id, Request: !withdraw}
			if dryRun {
				return emitDryRun(s, client, ctx, req)
			}
			if err := client.RequestPRChanges(ctx, req); err != nil {
				return err
			}
			return s.emit(map[string]any{"requested_changes": !withdraw, "pr": map[string]any{"repo": ref, "id": id}})
		},
	}
	cmd.Flags().BoolVar(&withdraw, "withdraw", false, "withdraw a previous request-changes vote")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "preview the HTTP request without sending it")
	return cmd
}

func newPRDeclineCmd(s *appState) *cobra.Command {
	var message string
	var yes, dryRun bool
	cmd := &cobra.Command{
		Use:   "decline <workspace>/<repo>/<id>...",
		Short: "Decline (close without merging) one or more PRs",
		Long: "Decline a PR. Pass several PR references to decline them in one run, or a\n" +
			"single '-' to read newline-separated references from stdin. --yes (or\n" +
			"--dry-run) is required and applies to the whole batch.\n\n" +
			"On Data Center, the preview reads the current PR version and --message\n" +
			"sets the optional decline comment.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			items, err := collectBatchArgs(args, cmd.InOrStdin())
			if err != nil {
				return err
			}
			if !dryRun && !yes {
				return cerrors.New(cerrors.CategoryUsage, "NEEDS_YES",
					"pass --yes to confirm declining (or --dry-run to preview)")
			}
			return runBatch(s, items, dryRun, func(arg string) (any, error) {
				ref, id, err := resolvePRRef(arg, apiclient.RepoRef{})
				if err != nil {
					return nil, err
				}
				ctx, cancel := cmdContext(s)
				defer cancel()
				client, err := s.newClient(ctx)
				if err != nil {
					return nil, err
				}
				req := apiclient.DeclinePRReq{Repo: ref, ID: id, Message: message}
				if dryRun {
					return client.DescribeWrite(ctx, req)
				}
				return client.DeclinePR(ctx, req)
			})
		},
	}
	cmd.Flags().StringVar(&message, "message", "", "decline message (Markdown; mention users as @\"<username>\" on Data Center or @{<account_id>} on Cloud); literal \\n \\t \\r are decoded to real newlines/tabs")
	cmd.Flags().BoolVar(&yes, "yes", false, "confirm declining")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "preview the HTTP request without sending it")
	return cmd
}

func newPRMergeCmd(s *appState) *cobra.Command {
	var (
		strategy, message string
		closeSourceBranch bool
		dryRun, yes       bool
	)
	cmd := &cobra.Command{
		Use:   "merge <workspace>/<repo>/<id>",
		Short: "Merge a PR",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, id, err := resolvePRRef(args[0], apiclient.RepoRef{})
			if err != nil {
				return err
			}
			req := apiclient.MergePRReq{
				Repo: ref, ID: id, Strategy: strategy, Message: message,
				CloseSourceBranch: closeSourceBranch,
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			if dryRun {
				return emitDryRun(s, client, ctx, req)
			}
			if !yes {
				return cerrors.New(cerrors.CategoryUsage, "NEEDS_YES",
					"pass --yes to confirm the merge (or --dry-run to preview)")
			}
			pr, err := client.MergePR(ctx, req)
			if err != nil {
				return err
			}
			return s.emit(pr)
		},
	}
	f := cmd.Flags()
	f.StringVar(&strategy, "strategy", "", "merge_commit | squash | fast_forward (default: repository strategy on Data Center, merge_commit on Cloud)")
	f.StringVar(&message, "message", "", "merge commit message; literal \\n \\t \\r are decoded to real newlines/tabs")
	f.BoolVar(&closeSourceBranch, "close-source-branch", false, "close the source branch after merging")
	f.BoolVar(&dryRun, "dry-run", false, "preview the HTTP request without sending it")
	f.BoolVar(&yes, "yes", false, "confirm the merge")
	return cmd
}
