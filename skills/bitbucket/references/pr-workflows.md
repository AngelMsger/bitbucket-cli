# Pull request workflows

The `pr` and `comment` subtrees cover the entire PR lifecycle.

## Reading a PR

When the user pastes a PR URL or names `<workspace>/<repo>/<id>`:

1. **Merge readiness and incremental pruning first** — `bitbucket-cli pr status <ref>`
   returns mergeable + conflicts + reviewer states + CI builds + `my_review`
   (`vote`, `voted_at`, `latest_commit_at`, `last_reviewed_commit`,
   `my_threads_replied_after_vote`, `my_comment_count`, `updated_after_my_vote`,
   `unresolved_thread_count`) and `pr.comment_count` (`0` = confirmed zero
   comments; omitted = unknown). Accepts multiple refs or `-` from stdin. For
   incremental review, list open `pr inbox` PRs including previously voted ones
   (each item exposes `my_vote`, `source.commit`, and `updated_at`) and skip
   only when both `updated_after_my_vote` and `my_threads_replied_after_vote`
   are explicitly `false`; reserve `--my-vote unvoted` for first-review-only
   runs.
2. **Diffstat (per-file metadata) next** — `bitbucket-cli pr files <ref>`
   returns one row per changed file with `path / status / added / removed`,
   sorted by churn. Follow server cursors with `--cursor` or `--all`. Data
   Center can cap the list without a continuation. If the CLI warns that
   coverage is uncertain, use the pinned Git diff to enumerate changed paths.
3. **Per-file diff & truncation notices** — `bitbucket-cli pr diff <ref> --path <path>`
   returns one file's unified patch. The full `pr diff <ref>` (no `--path`) is
   available when you want the whole patch. When Data Center truncates a JSON
   diff (at response, file, hunk, segment, or line level), stderr emits
   `{"_notice":{"truncated":true,"truncated_files":[...],...}}` after stdout so
   partial output is never mistaken for complete coverage. The suggested
   commands quote PR references and file paths for POSIX shells.
   `DIFF_PARSE_FAILED` on a diff or commit statistics means coverage is
   unknown. Check authentication and the server response before retrying.
4. **Local fetch** — `bitbucket-cli pr fetch <ref>` (or `pr checkout`) inspects
   `git remote -v`, verifies normalized remote URLs against the PR's destination
   repository and deployment (preferring `upstream` over `origin`, or failing
   with `GIT_REMOTE_MISMATCH`; `--force-remote` overrides mirrors or SSH config
   aliases), and prints (or `--exec`s) the `git` commands plus a merge-base
   `review_diff`. Displayed remote URLs are credential-redacted. See
   `reviewing-locally.md` › "Local checkout".
5. **Commits / activity / threads** — `pr commits` (`--stat` attaches
   per-commit `files_changed`, `added`, `removed`, `truncated?`, `files?`),
   `pr activity`, and `pr threads` (`--unresolved`, `--comment`, `--ai`,
   `--actor <user|me>`, `--has-human-reply`) enumerate commits, timeline, and
   grouped review threads. `pr get`, `pr status`, and `pr threads` all accept
   multiple refs or `-` from stdin with bounded concurrency and
   `{items, has_more}` partial-failure reporting.

The PR record itself comes from `pr get <ref> --scope summary|full` (`full`
adds the description and reviewer detail); `--scope diff|commits|activity`
mirror the standalone `pr diff`/`pr commits`/`pr activity` subcommands.

For code review, follow [Reviewing a pull request](reviewing-locally.md),
including its publication rules and checkout preflight.

## Collecting review activity for a worklog

`pr activity` accepts one or more PR refs, or a single `-` to read
newline-delimited refs from stdin. Filter the resulting timelines by the
authenticated user, activity kind and a half-open time window:

```sh
bitbucket-cli pr activity PROJ/repo/42 PROJ/other/7 \
  --actor me \
  --from 2026-09-03T00:00:00+08:00 \
  --to 2026-09-04T00:00:00+08:00 \
  --kind approval,comment,decline
```

Batch queries require `--since` or `--from`, preventing an automation from
accidentally walking every candidate PR's full history. Each activity carries
`pull_request.id`, `pull_request.ref`, and `pull_request.repository`, so the
result can be associated with an issue or deduplicated by PR without another
lookup. `--from` is inclusive and `--to` is exclusive. Date-only values are UTC;
use RFC 3339 with an explicit offset for a local calendar day. Filtered queries
exclude recognized system-generated comments by default. Those records remain
available in an unfiltered single-PR timeline, where `system: true` distinguishes
them, or with `--include-system` on a filtered query. Do not count them as human
review evidence.

On Data Center, avoid listing years of merged or declined PRs by using its
native close-time filter before reading the activity streams:

```sh
bitbucket-cli pr inbox --role any --state MERGED --closed-since 48h --all \
  --fields ref \
  | jq -r '.items[].ref' \
  | bitbucket-cli pr activity - --actor me --since 24h \
      --kind approval,comment,decline
```

Run the inbox query separately for `OPEN`, `MERGED`, and `DECLINED` when all
three states matter; `--closed-since` describes the PR's close time and is not
an update-time filter. Bitbucket Cloud has no equivalent cross-repository
close-time filter, so it rejects `--closed-since` rather than silently treating
`updated_on` as the same concept. Both `pr inbox` and `pr list` also accept
`--updated-since <duration|timestamp>` (e.g. `7d`, `24h`, RFC3339, or
`YYYY-MM-DD` UTC), which filters by `updated_on` on Cloud and uses newest-first
early-stopping pagination on Data Center. On Cloud, feed known PR refs (for
example, refs retained by the scheduled agent while they were in its inbox) to
`pr activity`.

`pr inbox` is always scoped to the authenticated user. `pr activity --actor
<user>` can filter timelines for another user after the PR refs are known, but
it does not widen the candidate set. For each known repository, `pr list --repo
<project>/<repo> --author <user> --updated-since 7d` (or `--reviewer <user>`)
returns one filtered page on Data Center. Follow its cursor, including after
an empty page, or add `--all` to collect the time window. An unbounded user
filter requires `--all` because Data Center has no native user predicate. Cloud resolves the selector
and filters natively. Narrow `--state` whenever possible. Data Center's
dashboard endpoint still has no arbitrary-user selector, and a complete
substitute would require an unbounded scan across accessible projects and
repositories. The CLI deliberately does not present such a scan as complete.
Treat cross-repository results for another user as partial coverage.

## Reviewing

Apply the [review verdict rules](reviewing-locally.md#choose-a-review-verdict)
and [publication rules](reviewing-locally.md#decide-what-to-publish) before changing
PR state. An authorized approval needs no companion comment. For
permission failures, use [PR permissions and recovery](pr-permissions.md).

- Composite review: `bitbucket-cli pr review <ref> --verdict <approve|request-changes|withdraw-request-changes|unapprove|comment-only> --expected-source-commit <sha> --expected-destination-branch <branch> --input <file|->`
  (`--dry-run` previews all planned requests; `--expected-destination-commit`
  guards base-branch advances too, and `--input` also supports
  `resolve_comments: [<id>, ...]`). Phase 1 checks `source.commit`
  (`PR_HEAD_MOVED`), `destination.branch`/`destination.commit`
  (`PR_TARGET_MOVED`), Markdown `@` mentions (`@"<username>"` on Data Center,
  `@{<account_id>}` on Cloud), inline anchors (retrying truncated files via
  per-path diff), resolution plans, and the Data Center `NEEDS_WORK` withdrawal
  guard before sending any write. Missing Data Center comment versions stop
  the whole review with `COMMENT_VERSION_MISSING`. Phase 2 posts comments and
  resolves threads
  sequentially, rechecks source/destination targets and withdrawal state
  immediately before voting, and on Data Center sends `lastReviewedCommit` on
  `PUT /participants/{user}` for approve/request-changes; a mid-flight failure
  or drift prints `posted_comments`, `resolved_comments`, `failed_item`, and
  `vote_applied` on stdout and exits with `REVIEW_PARTIAL_FAILURE` for
  idempotent recovery.
- Approve: `bitbucket-cli pr approve <ref>`
- Withdraw: `bitbucket-cli pr unapprove <ref>`
- Request changes: `bitbucket-cli pr request-changes <ref>` (aliases:
  `need-work`, `needs-work`; `--withdraw` removes the vote). Cloud calls the
  request-changes endpoint; Data Center updates the caller's own participant
  status to `NEEDS_WORK` (`UNAPPROVED` on withdraw) after resolving the current
  user. Withdrawal requires a confirmed Needs Work vote; otherwise
  `PR_NO_CHANGE_REQUEST` preserves the current state, including in `--dry-run`.
  The PR author cannot vote on their own PR. Publish only verified findings;
  decline closes the PR and is never a substitute.
- Decline: `bitbucket-cli pr decline <ref> --yes` (destructive — requires `--yes`).
  An explicitly requested reason can be supplied with `--message`; Data Center
  maps it to the optional decline comment. Its `--dry-run` reads the current PR
  version and previews the same versioned request shape used by execution.
- Merge: `bitbucket-cli pr merge <ref> --strategy <merge_commit|squash|fast_forward> --yes`.
  Omit `--strategy` for the repository default on Data Center or `merge_commit` on Cloud. Preview with `--dry-run`. Add
  `--close-source-branch` to delete the source branch on merge — native on
  Cloud, emulated on Data Center via a follow-up branch delete after the merge.
  If only that delete fails, the PR is merged: `PR_MERGED_BRANCH_KEPT` means
  the branch is still there, `PR_MERGED_BRANCH_DELETE_UNKNOWN` that it may or
  may not be. Never merge again; run the `branch get` in `next_steps`.

## Creating

Before drafting, read [Writing PR descriptions](writing-pr-descriptions.md).
Use the final changes and the target repository's conventions to write the body.

### Resolve the target first

Settle *which* PR before writing anything. Each step is one cheap command;
stop at the first one that answers the question, and ask the user only when a
step is genuinely ambiguous.

1. **Repository.** Derive `<workspace>/<repo>` from the git remote — strip a
   trailing `.git`, and on Data Center take the project key and slug out of the
   `.../scm/<KEY>/<repo>.git` or `.../projects/<KEY>/repos/<repo>` path. A clone
   URL is not a browse URL: pass the derived shorthand to `--repo`, not the
   remote URL itself.
2. **Source and target branches.** The source is the current branch. The target
   is the repository's default branch unless the user, the repository's agent or
   contribution guide, or an existing convention names another.
3. **Existing PR.** Check before creating a second one:

   ```sh
   bitbucket-cli pr list --repo myws/myrepo --source feature/x \
     --state OPEN --fields id,title,state
   ```

   A hit means this task is [Updating descriptions](#updating-descriptions),
   not `pr create`.
4. **Pushed branch.** `git status --short --branch` must show an upstream and no
   unpushed commits; `pr create` opens against the remote ref, so unpushed work
   is silently absent from the PR. Push (or ask the user to) before creating.

### Budget the diff before drafting

Read the shape of the change before its contents, the same way
[Reading a PR](#reading-a-pr) does:

```sh
git diff --stat origin/main...HEAD      # or the resolved target branch
```

Read the full diff only for the files that carry the behavior change. A
generated file, a lockfile, or a mass rename is described from its diffstat
row; it does not need to be read line by line. For a change small enough that
the diffstat already names every file, just read the whole diff — the budget
step costs more than it saves.

### Run the repository's checks

Check the target repository's agent guide, contribution guide, build scripts,
and CI configuration for the checks appropriate to the changed scope. Where
applicable, run its build, formatting, lint, and test checks and address failures
within the task's scope. Follow the project's requirements; do not assume a
particular toolchain or impose a universal command list.

Report the results, skipped checks and their reasons, and any blockers to the
user as part of the creation workflow. Do not claim success for checks that did
not run, or silently proceed past a required check that failed. Keep this report
out of the PR description by default; it is not a testing section or a routine
"all checks passed" sentence to append to every PR.

### Incidental quality reminder

If the context already read to prepare this PR clearly reveals a significant
maintainability concern, give the user one concise reminder with its location
and a concrete improvement. Keep it out of the PR description. Continue the
authorized creation workflow; this reminder adds no approval or submission gate.
Do not start a quality review, read more source or history for it, or modify code
as part of this reminder. When there is no clear concern, omit the reminder.
Repository-required checks above still apply.

### Create the request

```sh
bitbucket-cli pr create \
  --repo myws/myrepo \
  --source feature/x \
  --target main \
  --title "Add X" \
  --description-file PR.md
```

When `--reviewer` is omitted, `pr create` adds the target repository's effective
default reviewers, as the web UI does: inherited project defaults on Cloud and
branch-conditional rules on Data Center. Explicit `--reviewer` values replace
that list; Cloud takes UUIDs and Data Center takes usernames. `--dry-run` shows
the resolved reviewers. If the lookup fails, the CLI warns
`PR_DEFAULT_REVIEWERS_UNAVAILABLE` on stderr and continues without them; add
reviewers afterwards or rerun with `--reviewer`. `--default-reviewers=false`
skips the lookup for one command; `defaults.skip_default_reviewers: true` or
`BITBUCKET_CLI_SKIP_DEFAULT_REVIEWERS=true` skips it persistently, and
`--default-reviewers=true` overrides that.

**Cross-fork PRs (from a fork into upstream).** When the source branch lives in a
fork rather than the target repo, name the fork with `--source-repo <ws>/<repo>`;
`--repo` stays the upstream repo the PR opens against (the PR's `fromRef` points
at the fork, `toRef` at upstream):

```sh
bitbucket-cli pr create \
  --repo UPSTREAM/repo \        # upstream — where the PR opens
  --source-repo MYFORK/repo \   # the fork that holds the source branch
  --source feature/x \
  --target dev \                # the upstream destination branch
  --title "Add X"
```

Works on both flavors. On Bitbucket Cloud `--target` may be omitted (defaults to
the upstream default branch); on **Data Center a cross-fork PR requires an
explicit `--target`** — omitting it is a usage error, not a guess.

`pr create` also accepts `--close-source-branch` (delete the source branch when
the PR later merges). This is a Cloud-only property at creation time — on Data
Center it is rejected with a usage error; pass `--close-source-branch` to
`pr merge` instead.

### AI attribution

Follow the [shared attribution rule](../SKILL.md#ai-attribution-agent-writes).
See the [description example](writing-pr-descriptions.md#small-fix).

## Updating descriptions

Before using `pr update` to edit a description, read
[Writing PR descriptions](writing-pr-descriptions.md), including its guidance on
existing text. Read the current body with `pr get <ref> --scope full` and compare
it with the final PR changes. Pass `--description-file <file>` (mutually
exclusive with `--description`) so exact bytes, code blocks, and double quotes in
`@"<username>"` mentions are preserved without escape decoding. Preserve useful
context and links, remove stale claims within the requested edit, and apply the
shared attribution rule above. Do not rewrite an existing description when the
task only changes reviewers or other metadata.

## Editing reviewers

`bitbucket-cli pr update <ref> --reviewer alice --reviewer carol` replaces the
reviewer list. Omit the flag to keep existing reviewers.

## Exit codes

The same category-coded exit codes the rest of the tool uses apply here —
see `errors-and-exit-codes.md`.
