package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/angelmsger/bitbucket-cli/pkg/apiclient"
	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
	"github.com/spf13/cobra"
)

// newPRFilesCmd lists changed files (diffstat) on a PR — pure metadata for
// budgeting context before pulling per-file diffs.
func newPRFilesCmd(s *appState) *cobra.Command {
	var (
		limit  int
		all    bool
		cursor string
	)
	cmd := &cobra.Command{
		Use:   "files <workspace>/<repo>/<id>",
		Short: "List changed files in a PR (diffstat: path / status / added / removed)",
		Long: "List changed files in a pull request (diffstat metadata without patch bytes).\n" +
			"Use --cursor or --all to follow a server continuation. Data Center requests\n" +
			"up to 1,000 files by default and can cap the list at one page even with --all.\n" +
			"A warning on stderr identifies unverifiable coverage.",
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
			fetch := func(c string) (apiclient.ListResult[apiclient.Diffstat], error) {
				return client.ListPRFilesPage(ctx, apiclient.ListPRFilesOpts{
					ListOpts: apiclient.ListOpts{Limit: limit, Cursor: c},
					Repo:     ref,
					PRID:     id,
				})
			}
			items, info, err := collectPage(fetch, cursor, all)
			if err != nil {
				return err
			}
			if all && len(items) > 1 {
				apiclient.SortDiffstat(items)
			}
			return s.emitList(items, info)
		},
	}
	addListFlags(cmd, &limit, &all, &cursor)
	cmd.Flags().Lookup("limit").Usage = "page size (default: Cloud server setting or 1,000 on Data Center)"
	return cmd
}

// newPRThreadsCmd regroups PR comments into per-file inline threads.
func newPRThreadsCmd(s *appState) *cobra.Command {
	var (
		unresolved    bool
		commentID     int
		aiOnly        bool
		actor         string
		hasHumanReply bool
	)
	cmd := &cobra.Command{
		Use:   "threads <workspace>/<repo>/<id>...",
		Short: "List PR review threads grouped by file and anchor",
		Long: "List PR review threads grouped by file and anchor. Pass several PR references\n" +
			"or a single '-' to read newline-separated references from stdin. With more\n" +
			"than one reference, output is a {items, has_more} aggregate with per-PR\n" +
			"ok / result / error entries and a non-zero exit code if any lookup failed.\n\n" +
			"Filter threads with --unresolved, --ai (threads with at least one\n" +
			"is_ai_attributed comment), --actor <user|me> (threads containing a comment\n" +
			"by that user), and --has-human-reply (threads containing a non-self human\n" +
			"reply).",
		Example: "  bitbucket-cli pr threads myws/myrepo/7 --unresolved\n" +
			"  bitbucket-cli pr threads myws/myrepo/7 --ai --has-human-reply\n" +
			"  bitbucket-cli pr threads myws/myrepo/7 myws/myrepo/8 --unresolved\n" +
			"  bitbucket-cli pr inbox --fields ref | jq -r '.items[].ref' | bitbucket-cli pr threads - --unresolved",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			refs, err := collectBatchArgs(args, cmd.InOrStdin())
			if err != nil {
				return err
			}
			if len(refs) > 1 && commentID != 0 {
				return cerrors.New(cerrors.CategoryUsage, "PR_THREADS_BATCH_COMMENT",
					"--comment cannot be combined with multiple PR references").
					WithNextSteps("Pass a single PR reference when using --comment")
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			me, targetActor, err := resolveCommentIdentityAndActor(ctx, client, actor, hasHumanReply && commentID == 0)
			if err != nil {
				return err
			}

			applyThreadFilters := func(items []apiclient.Thread) []apiclient.Thread {
				if !unresolved && !aiOnly && targetActor == nil && !hasHumanReply {
					return items
				}
				filtered := make([]apiclient.Thread, 0, len(items))
				for _, t := range items {
					if threadMatchesFilters(t, unresolved, aiOnly, hasHumanReply, targetActor) {
						filtered = append(filtered, t)
					}
				}
				return filtered
			}

			fetchThreads := func(rawRef string) ([]apiclient.Thread, error) {
				ref, id, err := resolvePRRef(rawRef, apiclient.RepoRef{})
				if err != nil {
					return nil, err
				}
				res, err := client.ListPRThreads(ctx, ref, id)
				if err != nil {
					return nil, err
				}
				items := res.Items
				apiclient.EnrichThreadsWithSelf(items, me)
				items = applyThreadFilters(items)
				if items == nil {
					items = []apiclient.Thread{}
				}
				return items, nil
			}

			if len(refs) == 1 {
				ref, id, err := resolvePRRef(refs[0], apiclient.RepoRef{})
				if err != nil {
					return err
				}
				res, err := client.ListPRThreads(ctx, ref, id)
				if err != nil {
					return err
				}
				items := res.Items
				apiclient.EnrichThreadsWithSelf(items, me)
				// --comment selects the single thread containing that comment id
				// (root or any reply); it takes precedence over other filters.
				if commentID != 0 {
					for _, t := range items {
						if threadHasComment(t, commentID) {
							return s.emitList([]apiclient.Thread{t}, pageInfo{})
						}
					}
					return cerrors.New(cerrors.CategoryNotFound, "COMMENT_NOT_FOUND",
						fmt.Sprintf("no thread on this PR contains comment %d", commentID)).
						WithNextSteps("bitbucket-cli pr threads " + refs[0])
				}
				items = applyThreadFilters(items)
				return s.emitList(items, pageInfo{})
			}

			return runBatchRead(s, refs, func(arg string) (any, error) {
				return fetchThreads(arg)
			})
		},
	}
	cmd.Flags().BoolVar(&unresolved, "unresolved", false, "only threads that are not resolved")
	cmd.Flags().IntVar(&commentID, "comment", 0, "only the thread containing this comment id (root or reply)")
	cmd.Flags().BoolVar(&aiOnly, "ai", false, "only threads containing an AI-attributed comment (is_ai_attributed)")
	cmd.Flags().StringVar(&actor, "actor", "", "only threads containing a comment by this user selector; use 'me' for the authenticated user")
	cmd.Flags().BoolVar(&hasHumanReply, "has-human-reply", false, "only threads containing a non-self human reply")
	return cmd
}

// Caller identity is optional for display and required by filters that compare it.
func resolveCommentIdentityAndActor(ctx context.Context, client apiclient.Client, actor string, requireSelf bool) (me *apiclient.User, targetActor *apiclient.User, err error) {
	actor = strings.TrimSpace(actor)
	me, err = client.CurrentUser(ctx)
	if err == nil && (me == nil || !me.HasIdentity() || (me.Type == "dc" && strings.EqualFold(me.Name, "anonymous"))) {
		err = cerrors.New(cerrors.CategoryAuth, "AUTH_IDENTITY_UNAVAILABLE", "Bitbucket did not identify the authenticated user").
			WithNextSteps("bitbucket-cli whoami")
	}
	if err != nil {
		if requireSelf || strings.EqualFold(actor, "me") {
			return nil, nil, err
		}
		me = nil
	}
	if actor == "" {
		return me, nil, nil
	}
	if strings.EqualFold(actor, "me") {
		return me, me, nil
	}
	targetActor, err = client.GetUser(ctx, actor)
	return me, targetActor, err
}

// isNonSelfHumanReply reports whether c is a reply (ParentID != 0) written by a
// non-self, non-AI, non-bot author (uncertain/unknown author_kind counts as
// human, matching the companion Skill's counterpart classification rule).
func isNonSelfHumanReply(c apiclient.Comment) bool {
	if c.ParentID == 0 {
		return false
	}
	if c.IsAIAttributed || c.AuthorKind == apiclient.AuthorKindBot {
		return false
	}
	return c.IsSelf != nil && !*c.IsSelf
}

func threadMatchesFilters(t apiclient.Thread, unresolved, aiOnly, hasHumanReply bool, actor *apiclient.User) bool {
	if unresolved && t.Resolved {
		return false
	}
	var hasAI, hasActor, hasHuman bool
	for _, c := range t.Comments {
		if c.IsAIAttributed {
			hasAI = true
		}
		if actor != nil && apiclient.SameUser(*actor, c.Author) {
			hasActor = true
		}
		if isNonSelfHumanReply(c) {
			hasHuman = true
		}
	}
	if aiOnly && !hasAI {
		return false
	}
	if actor != nil && !hasActor {
		return false
	}
	if hasHumanReply && !hasHuman {
		return false
	}
	return true
}

// filterComments applies `comment list` predicates while preserving order. When
// hasHumanReply is true, replies are grouped to their thread root across items
// so comments belonging to threads with a non-self human reply are retained.
func filterComments(items []apiclient.Comment, unresolved, tasks, aiOnly, hasHumanReply bool, actor *apiclient.User) []apiclient.Comment {
	if !unresolved && !tasks && !aiOnly && !hasHumanReply && actor == nil {
		return items
	}
	var rootsWithHumanReply map[int]bool
	var rootOf func(int) int
	if hasHumanReply {
		parentOf := make(map[int]int, len(items))
		for _, c := range items {
			if c.ID != 0 && c.ParentID != 0 {
				parentOf[c.ID] = c.ParentID
			}
		}
		rootOf = func(id int) int {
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
		rootsWithHumanReply = make(map[int]bool)
		for _, c := range items {
			if !isNonSelfHumanReply(c) {
				continue
			}
			if c.ID != 0 {
				rootsWithHumanReply[rootOf(c.ID)] = true
			} else if c.ParentID != 0 {
				rootsWithHumanReply[rootOf(c.ParentID)] = true
			}
		}
	}

	filtered := make([]apiclient.Comment, 0, len(items))
	for _, c := range items {
		if unresolved && c.Resolved {
			continue
		}
		if tasks && !c.Task {
			continue
		}
		if aiOnly && !c.IsAIAttributed {
			continue
		}
		if actor != nil && !apiclient.SameUser(*actor, c.Author) {
			continue
		}
		if hasHumanReply {
			rootID := 0
			if c.ID != 0 {
				rootID = rootOf(c.ID)
			} else if c.ParentID != 0 {
				rootID = rootOf(c.ParentID)
			}
			if !rootsWithHumanReply[rootID] {
				continue
			}
		}
		filtered = append(filtered, c)
	}
	return filtered
}

// threadHasComment reports whether thread t contains a comment with the given id
// anywhere in its reply tree.
func threadHasComment(t apiclient.Thread, id int) bool {
	for _, c := range t.Comments {
		if c.ID == id {
			return true
		}
	}
	return false
}

// newPRStatusCmd aggregates "is this PR ready to merge?": PR detail + merge
// check + reviewer states + CI build statuses + caller review summary.
func newPRStatusCmd(s *appState) *cobra.Command {
	return &cobra.Command{
		Use:   "status <workspace>/<repo>/<id>...",
		Short: "Show merge readiness: mergeable, conflicts, reviewers, CI builds, my_review",
		Long: "Show merge readiness and incremental review summary for one or more PRs.\n" +
			"Pass several PR references or a single '-' to read newline-separated\n" +
			"references from stdin. With more than one reference, output is a\n" +
			"{items, has_more} aggregate with per-PR ok / result / error entries.",
		Example: "  bitbucket-cli pr status myws/myrepo/7\n" +
			"  bitbucket-cli pr inbox --fields ref | jq -r '.items[].ref' | bitbucket-cli pr status -",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			refs, err := collectBatchArgs(args, cmd.InOrStdin())
			if err != nil {
				return err
			}
			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			return runBatchRead(s, refs, func(arg string) (any, error) {
				ref, id, err := resolvePRRef(arg, apiclient.RepoRef{})
				if err != nil {
					return nil, err
				}
				return client.GetPRStatus(ctx, ref, id)
			})
		},
	}
}
