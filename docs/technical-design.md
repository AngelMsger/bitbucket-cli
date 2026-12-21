# bitbucket-cli technical design

## 1. Goals and scope

`bitbucket-cli` is a Go command-line tool that lets a coding agent
(Claude Code, Codex, etc.) drive Bitbucket's pull request review and
merge workflow from the terminal, closing the loop between **remote PR
state** and a **local code checkout** for end-to-end code review.

- **Cross-flavor**: works with Bitbucket Cloud (REST 2.0) and Bitbucket
  Data Center / Server (REST 1.0, self-hosted).
- **Agent-first**: JSON output by default, structured errors, per-file
  diff reading (`pr files` → `pr diff --path`), error messages that
  carry actionable next steps.
- **Layered configuration**: CLI flags / environment variables / `.env`
  / config file, with an interactive `init` wizard.
- **Operation surface**:
  - **Full PR lifecycle**: list / inbox (with `my_vote` & `--my-vote`) / get /
    create / update / diff / commits / activity / threads / status (with
    `my_review`) / files / review (two-phase composite comments + verdict) /
    approve / unapprove / request-changes / decline / merge / fetch / checkout
    (with git remote identity verification). `pr get`, `pr status`, and
    `pr threads` share bounded-concurrency batch read support with
    `pr activity`, `pr approve`, and `pr decline`.
  - **Source browsing** at any ref: list / tree / get (with optional
    line-range slicing).
  - **Repos / branches / tags / commits**: list and detail for
    `repo` / `branch` / `tag` / `commit`, plus repository create, fork,
    and delete operations.
  - **Comments**: list (with `is_self`, `is_ai_attributed`, `author_kind`) /
    add (with inline anchor support) / update / resolve / react / delete.
  - **Discovery commands**: `workspace list`, `user list`,
    `user search`, `tag list`, and so on, so every identifier the CLI
    accepts (`--workspace`, `--reviewer`, `--ref`, …) has a CLI-internal
    discovery path.
  - **`whoami` / `user me`** report the user attached to the current
    credentials. Data Center obtains the username from the authenticated
    response's `X-AUSERNAME` header, then resolves the full user record.
  - Every write command accepts `--dry-run` to preview the request;
    delete / merge / decline operations additionally require `--yes`.

Non-goals (out of scope for this cycle): Pipelines (CI/CD trigger and
log reading), webhooks, deploy keys, SSH key management, third-party
OAuth 2.0 authorization, draft PRs, cross-repo code search, and PR
tasks (Cloud todo list).

## 2. API flavor difference matrix

The CLI uses a `Flavor` value to distinguish two backends:

| Flavor | Description | REST base |
|--------|-------------|-----------|
| `cloud` | Bitbucket Cloud (`*.bitbucket.org`) | `/2.0` |
| `datacenter` | Data Center / Server (self-hosted) | `/rest/api/1.0` |

Per-operation differences in endpoint / pagination / body (`{base}` is
the site root):

| Operation | cloud | datacenter |
|-----------|-------|------------|
| List repositories | `GET /2.0/repositories/{ws}` | `GET /rest/api/1.0/projects/{key}/repos` |
| Fork repository | `POST /2.0/repositories/{ws}/{repo}/forks`; body must include target `workspace.slug`, and same-workspace forks also need a new `name` | `POST /rest/api/1.0/projects/{key}/repos/{repo}`; optional `project.key` / `name`, with an omitted project defaulting to the caller's personal project |
| List workspaces | `GET /2.0/workspaces` | `GET /rest/api/1.0/projects` |
| List PRs | `GET /2.0/repositories/{ws}/{repo}/pullrequests?state=&q=`; author/reviewer selectors resolve to UUID predicates | `GET /rest/api/1.0/projects/{key}/repos/{repo}/pull-requests?state=`; author/reviewer filtering applies to each page with `--updated-since`, or to the full scan with `--all` |
| Get PR | `GET .../pullrequests/{id}` | `GET .../pull-requests/{id}` |
| Update PR metadata | `PUT .../pullrequests/{id}` accepts partial metadata; omit `reviewers` to preserve them | `PUT .../pull-requests/{id}` requires the current `version` and treats `reviewers` as a complete replacement set; the client fetches and round-trips both |
| Request changes | `POST` / `DELETE .../pullrequests/{id}/request-changes` | `PUT .../pull-requests/{id}/participants/{userSlug}` with `NEEDS_WORK`; withdrawal reads the caller's current vote and only sets `UNAPPROVED` for a confirmed Needs Work state, otherwise returning `PR_NO_CHANGE_REQUEST`. Preview and execution share the guard and identity lookup |
| Composite review (`pr review`) | Two-phase client orchestration shared across flavors: Phase 1 verifies `--expected-source-commit` (`PR_HEAD_MOVED`) and resolves all inline anchors (retrying file-scoped diffs on truncated aggregate files); Phase 2 posts comments sequentially, rechecks `source.commit` immediately before voting (leaving the vote unapplied on drift), and returns partial results (`posted_comments`, `failed_item`, `vote_applied`) with `REVIEW_PARTIAL_FAILURE` on error or drift (Cloud lacks a commit-pinned vote endpoint) | Same two-phase client orchestration; uses DC anchor shapes and `PUT .../participants/{userSlug}` with `lastReviewedCommit` for both `APPROVED` and `NEEDS_WORK` so the server rejects stale votes |
| Merge PR | Defaults to `merge_commit` | Sends the current PR version and leaves strategy selection to the repository unless requested. Optional source cleanup deletes the fork or origin branch with its full ref and merged tip in the JSON body |
| Decline PR | `POST .../pullrequests/{id}/decline` with `message` | `POST .../pull-requests/{id}/decline?version=N` with `version` and optional `comment`; preview and execution share the version-reading builder |
| PR diff (whole) | `GET .../pullrequests/{id}/diff` (text) | `GET .../pull-requests/{id}/diff` (JSON hunks; `Accept: text/plain` for raw text) |
| PR diff (per file) | `GET .../pullrequests/{id}/diff?path=` | `GET .../pull-requests/{id}/diff/{path}` |
| PR diffstat | `GET .../pullrequests/{id}/diffstat` | `GET .../pull-requests/{id}/changes` |
| PR activity feed | `GET .../pullrequests/{id}/activity`; activity filters interpret merge/decline state updates without reshaping the response | `GET .../pull-requests/{id}/activities`; predefined-reviewer automation is classified as system activity |
| PR merge precheck & `my_review` | Derived from `pullrequests/{id}` + `/statuses` + activity/commits/comments (`my_review` timestamps normalized to UTC RFC 3339) | `GET .../pull-requests/{id}/merge` + commits + activities (reused for both `voted_at` and `unresolved_thread_count`) |
| CI build status | `GET /2.0/repositories/{ws}/{repo}/commit/{hash}/statuses` | `GET /rest/build-status/1.0/commits/{hash}` (not under `/rest/api/1.0`) |
| Inbox (my PRs) | `/2.0/pullrequests/{uuid}` (author) or workspace-scoped fan-out (reviewer/participant/any) with `fields=+values.participants` to stamp `my_vote` without N+1 calls; no cross-repository close-time filter | `GET /rest/api/1.0/dashboard/pull-requests?role=&closedSince=`; reads `X-AUSERNAME` from the list response to stamp `my_vote` and apply `--my-vote` without N+1 calls |
| List branches | `GET .../refs/branches` | `GET .../branches` |
| List tags | `GET .../refs/tags` | `GET .../tags` |
| Source file metadata | `GET .../src/{ref}/{path}?format=meta` | `GET .../files/{path}?at={ref}` |
| Source file raw | `GET .../src/{ref}/{path}` | `GET .../raw/{path}?at={ref}` |
| List users | `GET /2.0/workspaces/{ws}/members` (workspace-scoped) | `GET /rest/api/1.0/users?filter=` |
| Inline comment anchor | `inline:{path,from,to}` | `anchor:{path,line,lineType,fileType}` |
| Markdown `@` mentions | `@{<account_id>}` (REST 2.0 resolves mentions only by Atlassian `account_id`; bare `@name` and `@"name"` render as plain text). Validated before writes (`UNQUOTED_MENTION` / `BAD_MENTION_SYNTAX`) outside CommonMark code spans/blocks, links, URLs, and `\@` escapes | `@"<username>"` (exact `user.name`; unquoted `@Thomas.Zhuang` splits onto a shorter prefix user `@Thomas` + `.Zhuang`). Validated before writes with `user list --query` discovery steps, while tolerating pre-existing unquoted mentions already present in fetched descriptions/comments during `pr update` / `comment update` |
| Comment reaction | Not available (no reaction API) | 7.7+: `PUT` / `DELETE /rest/comment-likes/latest/.../pull-requests/{id}/comments/{commentId}/reactions/{emoticon}`; before 7.7 only `thumbsup`, as `POST` / `DELETE .../comments/{commentId}/likes`. Read from each comment's `properties.reactions` (`[{emoticon:{shortcut,url}, users}]`, no count field); `properties.likedBy` likers are merged into the thumbsup users (7.7+ mirrors them there), each user counted once (by ID, else slug or name); an emoji with no users is omitted, except that thumbsup keeps a positive `likedBy.total` (a lower bound when likers are cut short) |
| Ping | `GET /2.0/user` | `GET /rest/api/1.0/application-properties` |

**Pagination**: Cloud is cursor-based (the `next` field is an absolute
URL; follow it as-is). Data Center accepts `start` / `limit`; when
`isLastPage` is false, clients must reuse the response's `nextPageStart`
verbatim because the next offset is not guaranteed to equal `start + limit`
or `start + size`. `pagination.go`'s `FetchPage[T]` plus `CollectAll` abstract
both behind one callback.

An explicit flavor selects the API. In auto mode, the CLI reuses a cached Data
Center result for the same service and recognizes Bitbucket Cloud hosts. On
other hosts it checks for Data Center application properties or a Cloud user
record. Older Cloud detections on custom hosts are rechecked because gateways
can deny every path. When neither probe identifies the service, set
`--flavor datacenter` or `--flavor cloud`.

**Feature support differences live in one table**:
`pkg/apiclient/capability.go` lists every capability whose support differs
between Cloud and Data Center, with a reason for anything not native. A row can
also set a version floor inside a flavor: `Since` is the first server release
with that support and `Before` is the support on older servers. Only such a row
reads the Data Center release from `application-properties`, once per request
build, so `--dry-run` previews the request for that server version. An
unreadable version counts as current. Comment reactions are the first such row
(native since 7.7, a thumbsup-only like before).

**Endpoint differences are isolated to two files**:
`pkg/apiclient/dialect.go` (path helpers — `repoPath`, `prPath`,
`branchesPath`, `commitStatusesPath`, `srcPath`, `filesPath`, …) and
`pkg/apiclient/mapping.go` (raw two-flavor responses → unified
models).

## 3. Normalized data model

Every API method returns flavor-agnostic models
(`pkg/apiclient/models.go`):

```
ServerInfo  { Flavor, BaseURL, Reachable }
Workspace   { Slug, Name, UUID, Type, Description, URL, CreatedAt }
Repository  { UUID, Slug, Name, Workspace, FullName, Description, Private,
              DefaultBranch, Language, Size, URL, CloneHTTPS, CloneSSH, ... }
Branch      { Name, Target, Default, LastCommit, LastUpdated }
Tag         { Name, Target, Date, Message }
Commit      { Hash, Message, Author, Date, Parents, URL }
User        { AccountID, UUID, Name, Slug, DisplayName, Email, Type }
PRRef       { Branch, Commit, Repository }
Participant { User, Role, Approved, State }
PullRequest { ID, Ref, Title, Description, State, Author, Source, Destination,
              Reviewers, Participants, Repository, URL, CommentCount,
              MergeCommit, CreatedAt, UpdatedAt, ClosedAt }
InlineAnchor{ Path, Line, From, To }
Comment     { ID, Content, Author, Inline, ParentID, PRID, CommitID,
              URL, CreatedAt, UpdatedAt, Resolved, Task, Reactions[] }
CommentReaction { Emoji, Count, Users[] }       // DC properties.reactions
Activity    { Kind, Actor, When, PullRequest, Comment, Approved, State, System }
Diffstat    { Path, OldPath, Status, LinesAdded, LinesRemoved, Binary }
Thread      { File, Anchor, Comments[] }              // inline threads grouped by file
MergeCheck  { CanMerge, Conflicted, Outcome, Vetoes }
BuildStatus { Key, Name, State, URL, Description, CommitHash, ... }
PRStatus    { PR *PullRequest, MergeCheck, Reviewers, Builds }  // `pr status` aggregate
FileEntry   { Path, Name, Type, Size, Hash, Commit }
FileContent { Path, Ref, Bytes []byte, Size, Encoding, Truncated }
```

JSON output fields use snake_case. Timestamps are RFC 3339 on Cloud and
epoch milliseconds on DC (normalized via `epochToISO`).
`FileContent.Bytes` is not base64-wrapped, so `file get --output -`
writes raw bytes straight to stdout.

## 4. Configuration and authentication

### 4.1 Config structure

```
Config   { BaseURL, Flavor, Auth, Defaults, DetectedFlavor }
AuthConfig { Scheme: pat | basic, Username }
Defaults { Format, PageSize, Timeout, MaxRetries, Workspace, ReadOnly,
           SkipDefaultReviewers }
                                              # ↑ default workspace; overridable via --workspace
                                              # ↑ ReadOnly is the session-level write block
```

### 4.2 Sources and precedence

Highest → lowest: CLI flags > environment variables (`BITBUCKET_*`) >
`.env` file > `~/.angelmsger/bitbucket/config.yaml` (or the legacy
`~/.bitbucket/config.yaml` when only that exists) > built-in defaults. Each
layer is a sparse `Config`; non-zero fields override lower layers.
Provenance is recorded per-field so `config show --explain` can report
it.

`internal/config` registers the settings (keys, `BITBUCKET_*` variables,
defaults), the file location with its legacy directory, the command wording
and the Atlassian rules with agent-cli-kit's `config` package, which owns the
layering, context selection, the atomic file write and set-context planning.
The rules are hooks on that engine: a detected flavor is dropped when the
server or flavor changes, Cloud defaults to basic auth, and the flavor is
validated with the service fields. bitbucket-cli keeps the YAML shape structs
that define the file format, including the legacy flat file, and the init
wizard.

Environment variable mapping:

| Variable | Field |
|----------|-------|
| `BITBUCKET_SERVER` | `BaseURL` |
| `BITBUCKET_FLAVOR` | `Flavor` |
| `BITBUCKET_TOKEN` / `BITBUCKET_PERSONAL_ACCESS_TOKEN` | PAT secret (scheme=pat) |
| `BITBUCKET_USERNAME` | `Auth.Username` |
| `BITBUCKET_PASSWORD` | basic secret (DC) |
| `BITBUCKET_API_TOKEN` | basic secret (Cloud, paired with email) |
| `BITBUCKET_DEFAULT_WORKSPACE` | `Defaults.Workspace` |
| `BITBUCKET_FORMAT` | `Defaults.Format` |
| `BITBUCKET_CONTEXT` | currently selected context name |
| `BITBUCKET_CLI_READ_ONLY` | `Defaults.ReadOnly` |
| `BITBUCKET_CLI_SKIP_DEFAULT_REVIEWERS` | `Defaults.SkipDefaultReviewers` |

### 4.3 Authentication

- **pat**: `Authorization: Bearer <token>`.
  - Cloud: Workspace / Repository / Project Access Token.
  - DC: HTTP Access Token.
- **basic**: `Authorization: Basic base64(user:secret)`.
  - Cloud: email + API token (issued from id.atlassian.com) or App
    Password (kept for backward compatibility).
  - DC: username + password.

Secrets are never persisted to `config.yaml`. `config init` stores them
in the OS keychain (`go-keyring`, service `bitbucket-cli`, account
`<host>:<scheme>`); on failure it falls back to a `credentials` file
inside the resolved config directory (per-user DPAPI on Windows; file 0600 and
dir 0700 on macOS/Linux) —
`~/.angelmsger/bitbucket/credentials` by default, or
`~/.bitbucket/credentials` when the CLI is running against the legacy
location. The store is agent-cli-kit's `credstore` under the `bitbucket-cli`
keychain service. On macOS it first checks for a default keychain, so a
sandbox without one never raises the "Reset To Defaults" dialog.

`internal/auth` registers the two schemes with agent-cli-kit's `auth` package,
which owns the credential model, the header encoding and the recovery errors.
`Resolve` maps config and the supplied secrets onto it: basic sends the
password when one is set, otherwise the API token.

The account ignores the context name, the deployment path and the username,
so every context on one host with one scheme shares a secret: a team preset and
the personal context whose login it reuses, or two spellings of one URL.
`config init` and `config delete-context` therefore forget a secret only after
the config file is written, and only when no remaining context resolves the
same account (`forgetUnusedCredential`). A context stored without a scheme
resolves the one a request would use — basic on Cloud, pat elsewhere. `auth
logout` is explicit and removes the active context's secret unconditionally.

Credential reads distinguish "not found" from "store inaccessible". When a
sandbox cannot inspect the host keychain/file, resolution returns
`CREDENTIAL_STORE_INACCESSIBLE`; an ambiguous absence returns
`CREDENTIAL_NOT_VISIBLE_OR_MISSING`. Both carry an optional structured
`recovery` action requesting one retry in host scope, without marking the error
normally retryable or allowing the CLI to elevate itself.

### 4.4 The `init` wizard

Enter base URL → detect and confirm the flavor → pick the auth scheme
(Cloud defaults to basic, DC defaults to pat) → enter credentials →
live `Ping` validation → choose where to store the secret → write
non-secret fields to `config.yaml`, secret to keychain / file → print
suggested next commands.

## 5. Command surface

Global persistent flags: `--base-url`, `--flavor`,
`--format` (json|table|ndjson), `--fields`, `--timeout`, `--config`,
`--use-context`, `--verbose`, `--pretty`, `--allow-writes`.

Commands group by resource: `repo`, `workspace`, `pr`, `file`,
`comment`, `branch`, `tag`, `commit`, `user`, `config`, `auth`,
`doctor`, `whoami`, `skill`, `version`. Cross-command conventions:

- **Identifier parsing**: `pkg/urlref` accepts PR / repo URLs and
  unpacks workspace / slug / PR id / commit; commands also accept the
  `<ws>/<repo>` and `<ws>/<repo>/<id>` short forms.
- **Writes**: every create / fork / update / delete / merge / decline /
  comment / branch-mutation is a write. Each accepts `--dry-run` to
  preview the request; delete / merge / decline additionally require
  `--yes`.
- **Pagination**: list commands accept `--limit/--all/--cursor` and
  emit `{items, next, has_more}`. Cloud's `next` is an absolute URL —
  follow it directly.
- **Discoverability** (see [AGENTS.md](../AGENTS.md) "Discoverability —
  no dead-end inputs"): every `--workspace` / `--reviewer` /
  `--author` / `--ref` identifier has a CLI-internal discovery path,
  and "required `--workspace`" style errors put the discovery command
  at `next_steps[0]`.

The full command / flag / example reference is auto-generated from the
command tree — see [docs/cli/](cli/) (`make docs` produces it, CI
checks for drift). This section deliberately does not maintain a
parallel command list.

## 6. PR review loop (the v0.2 core addition)

Design goal: let a coding agent flip between the remote PR view and a
local checkout with the smallest number of remote round-trips and the
least context-token waste.

### 6.1 Review workflow

The companion Skill's [review guide](../skills/bitbucket/references/reviewing-locally.md)
owns the decision rules as a command-bound checklist: establish scope and
immutable source/destination revisions, isolate local work when needed, verify
findings independently of comment authorship, then apply one verdict table
separating technical blockers, human collaboration holds, incomplete evidence,
and approval. Refresh revisions and reviewer state before authorized
publication; approval has no companion comment. CI and conflicts inform review
without preventing independent analysis. Grouping related PRs and delegating
coverage live in [Reviewing batches](../skills/bitbucket/references/reviewing-batches.md)
so the single-PR path stays short. Use
[PR permission recovery](../skills/bitbucket/references/pr-permissions.md)
when the CLI cannot complete an authorized action.

The guide's design draws on
[Google's review standard](https://google.github.io/eng-practices/review/reviewer/standard.html)
(evidence-based judgment; accept improvements without demanding perfection;
peer approval corroborates rather than replaces judgment),
[Google's coverage guidance](https://google.github.io/eng-practices/review/reviewer/looking-for.html)
(context, tests, maintainability), and
[Atlassian's review workflow](https://support.atlassian.com/bitbucket-cloud/docs/review-code-in-a-pull-request/)
(discussion, tasks, and reviewer status are distinct). Deliberate departures:
routine positive summaries stay in the user report rather than on the PR, and
an active human Needs Work is followed as a collaboration policy instead of
counting threads or votes. Isolation and revision semantics follow
[git worktree](https://git-scm.com/docs/git-worktree) and
[merge-base diffs](https://git-scm.com/docs/git-diff); a worktree does not
isolate shared refs from concurrent fetches. The Skill's word budget is
enforced by `scripts/skill-budget.sh` from the e2e suite.

The agent applies the guide's evidence standards to functional correctness and
significant maintainability concerns, using the final diff and bounded context
reads. The CLI supplies existing PR, source, and discussion data; it does not
run a model, assign a quality score, or add a review command. PR creation uses
only the [incidental quality reminder](../skills/bitbucket/references/pr-workflows.md#incidental-quality-reminder)
from context already read. The [offline cases](../test/skill-review/expectations.md)
exercise these decisions separately from CLI packaging and transport tests.

The review refresh includes both `reviewers` and `participants`. Cloud's
reviewers are the assigned roster; current votes live in participants. Data
Center exposes states on both collections. Vote withdrawal rejects missing,
unknown, or conflicting state rather than clearing an approval. Execution
rechecks after preview; the server provides no conditional participant update,
so this client-side check is not an atomic compare-and-set.

### 6.2 `pr status` — parallel aggregation

`pkg/apiclient/merge_check.go::GetPRStatus` fetches `GetPR` first (including
`PullRequest.CommentCount *int`, distinguishing authoritative `0` from omitted),
then uses `sync.WaitGroup` to fire in parallel:

1. `CheckPRMerge` — DC calls `/merge` directly; Cloud derives the verdict from
   `PR.state`.
2. `ListPRStatuses` — Cloud calls `/pullrequests/{id}/statuses`; DC queries
   `/rest/build-status/1.0/commits/{hash}`.
3. `CurrentUser`, `ListPRCommits` (first page, newest first), and activities /
   comments — on Data Center, `listDCActivitiesAndComments` decodes both the
   activity stream and the flattened nested reply tree in one `/activities`
   pass (zero extra requests); on Cloud, `/comments` is fetched in parallel.

From these, `buildMyReview` assembles `my_review` (`vote`, `voted_at`,
`latest_commit_at`, `last_reviewed_commit` from Data Center participant
metadata, `my_threads_replied_after_vote` walking the full nested reply tree
for non-self additions or edits after `voted_at`, `my_comment_count`,
`updated_after_my_vote`, and `unresolved_thread_count`). If any sub-request
fails, the response degrades cleanly without emitting a false `false` on
pruning booleans.

### 6.3 `pr fetch` / `pr checkout` — dual-mode

Default is **print-only**: returns JSON

```json
{ "commands": ["git fetch origin refs/pull-requests/42/from:refs/remotes/origin/pr/42"],
  "executed": false,
  "hint": "re-run with --exec to actually run these (must be inside a git checkout)." }
```

With `--exec`: first `git rev-parse --is-inside-work-tree` checks the
cwd is inside a git work tree (otherwise a `usage` error with a clear
hint); on success `exec.Command("git", ...)` runs the commands in
sequence with stderr passed through. The PR refspec
(`refs/pull-requests/<id>/from`) is the same on Cloud and DC, so
**no flavor branching is needed**.

`--exec` is also gated by read-only mode: if `defaults.read_only` or
`BITBUCKET_CLI_READ_ONLY=1` is in effect, the exec branch returns
`READONLY_BLOCKED`, since this is the only command that mutates local
state outside the CLI's own config. Print-only mode is always safe.

### 6.4 `pr threads` and comment metadata

After `ListPRComments` walks pagination to completion, comments are regrouped
in Go into `Thread{File, Anchor, Comments[]}` (inline threads sorted by file
and line, general threads last). Every `Comment` carries `parent_id`, official
permalink `url` (synthesized on Data Center for both `/projects/{KEY}` and
personal `/users/{slug}` repos when absent), `version *int` (preserving `0`),
`edited`, and always-emitted `task` and `resolved` booleans alongside
`is_self`, `is_ai_attributed`, and `author_kind`. Both `pr threads` and
`comment list` filter via `--ai`, `--actor <user|me>`, and `--has-human-reply`.
The human-reply filter requires a resolved caller identity. On `comment list`,
it requires `--all` starting at the first page to recover cross-page ancestry.

### 6.5 Large PRs, bounded scans, review closure, and config-free meta commands

- **`pr files` pagination & `pr diff` truncation:** `ListPRFilesPage` follows
  server-provided cursors. The Data Center PR changes endpoint can return a
  single capped page and ignore `start`. A coverage warning directs callers
  to the pinned Git diff when completeness is uncertain. `GetPRDiffDetail`
  preserves response, file, hunk, segment and line truncation flags. Both
  `pr diff` (including `--commentable`) and `pr get --scope diff` emit
  `_notice.truncated` on stderr, even if the server omitted every file.
  Recovery commands quote each PR reference and path for POSIX shells.
  The structured parser and raw display path reject unrecognized nonempty
  text or unrelated JSON with `DIFF_PARSE_FAILED`. A truncated response
  may omit the file list. Empty text and an empty `diffs` array remain valid.
- **`--updated-since` bounded early-stop:** `pr list` and `pr inbox` accept
  `--updated-since <duration|timestamp>`. On Data Center, `order=NEWEST` allows
  stopping pagination immediately once `updatedDate < since` (except when
  paired with `pr inbox --closed-since`, which orders by `CLOSED_DATE`),
  enabling bounded `--author`/`--reviewer` queries without `--all`. On Cloud,
  `updated_on >= <RFC3339>` is pushed into BBQL `q=` alongside a client-side
  guard.
- **Two-phase `pr review` & exact-byte `comment update`:** `pr review` guards
  both `source.commit` (`PR_HEAD_MOVED`) and `destination.branch` /
  `destination.commit` (`PR_TARGET_MOVED`) in Phase 1 and before voting in
  Phase 2, supports `withdraw-request-changes` (enforcing the confirmed Data
  Center `NEEDS_WORK` guard in preview and execution), `unapprove`, and
  `resolve_comments` in `--input`. Data Center comment updates, resolutions,
  reopens and deletions share a read-only check for a non-negative version.
  An explicit zero is valid. A missing, null or negative version returns
  `COMMENT_VERSION_MISSING` before the first review write. Resolution requests
  retain the preflight version so a concurrent comment edit causes a conflict. The partial
  result identifies earlier successful writes. `comment update --content-file` reads exact
  bytes without escape decoding.
- **`pr commits --stat`:** `GetCommitStat` aggregates Cloud `/diffstat/{hash}`
  and Data Center commit diff metadata. A login page returned with HTTP 200
  fails diff parsing before the client can report zero churn.
  With a truncated DC diff, the client
  reconciles the inventory against `/commits/{hash}/changes`. That endpoint
  has its own server cap, so truncated counts are lower bounds. A failed
  reconciliation read returns an error.
- **Config-free meta commands:** `root.go::skipConfigLoad` bypasses site
  configuration loading for `skill`, `version`, `completion`, and `help` so
  embedded Skill inspection works in unconfigured or restricted environments.

## 7. Output and error model

### 7.1 Output

Rendering is agent-cli-kit's `output` package. Three `Formatter`
implementations: `json` (default, agent-oriented, stdout), `table`
(human-readable), and `ndjson` (streaming for large result sets).
`--fields a,b.c` projects by dot-path relative to each record.
For list commands, omit the envelope prefix (`--fields id`, not `--fields
items.id`); nested projections retain the full dotted path as a literal output
key (`{"b.c": ...}`). Selecting the containing object preserves nested access
for downstream `jq`. List commands emit `{items, next, has_more}`; `--cursor`
continues from a prior page's `next`.

NDJSON stdout contains only the projected item rows. If `has_more` is true,
`EmitList` sends a compact stderr notice after all rows are written:
`{"_notice":{"pagination":{"next":"<opaque>","has_more":true},"next_steps":["Pass next as --cursor to retrieve the next page."]}}`.
This also applies to an empty filtered page. Completed pages, including `--all`
results, emit no pagination notice. A failed stdout write suppresses the notice;
a failed notice write does not change success. `Options.NoticeWriter` defaults
to stderr and `Options.NextFlag` defaults to `--cursor`, shared with the table
footer. Field projection affects rows only; JSON envelopes remain unchanged.

Successful output is unified as JSON on stdout, with these exceptions:

- `version` prints a plain text version line.
- `pr diff` / `pr diff --path` print unified diff text.
- `file get --output -` writes raw bytes to stdout.
- `file get --output <path>` writes raw bytes to disk.
- `pr fetch` / `pr checkout` with `--exec` pass the git subprocess's
  stdout / stderr through to the parent process's stderr.
- `skill show` prints the embedded `SKILL.md` verbatim.

Prompts from interactive wizards (`config init`, `auth login`) and all
errors go to stderr.

### 7.2 Errors

Errors are JSON on **stderr**:

```json
{"error":{"category":"config","code":"CREDENTIAL_STORE_INACCESSIBLE",
  "message":"stored Bitbucket credentials cannot be read in this execution environment",
  "hint":"The configured credential store is inaccessible from the current process.",
  "next_steps":["Retry the same command with access to the host user environment."],
  "retryable":false,
  "recovery":{"action":"retry_current_command","scope":"host",
    "requires":["user_home","os_keychain"]}}}
```

`recovery` is optional and describes an environment change; `retryable` still
means the same invocation may succeed in the current environment. `doctor`
mirrors this distinction with per-check `status` and optional
`recovery_scope` fields.

Categories: `usage config auth permission not_found conflict rate_limit
network server parse internal`. The client extracts the human
message from both Cloud's `{"error":{"message":"..."}}` and DC's
`{"errors":[{"message":"..."}]}` shapes.

On Data Center, HTTP 401 with `com.atlassian.bitbucket.AuthorisationException`
reports a permission denial and preserves the HTTP status and server message.
An explicitly anonymous response or an ordinary HTTP 401 uses the auth category.

HTTP 409 retains that server message with `code=HTTP_Conflict`,
`category=conflict`, and `retryable=false`. Default guidance asks callers to
inspect the current state and resolve the reported cause before retrying;
it does not assume an optimistic-lock failure. For example, approval of a
closed PR reports the server's explanation that the PR is not open. If the
server supplies no usable message, the CLI does not invent a cause.

Writes follow the family's write-outcome rule from agent-cli-kit
(`errors.FromWrite`). Every write goes through `doWriteJSON` with a write target
(`pkg/apiclient/write_targets.go`): what it changes and a bounded read-only
command that shows it; for a comment reaction that read is `comment list`,
which shows each comment's reactions. A definite refusal (usage, config, auth, permission, not found,
conflict) is returned unchanged. Any other failure, including a network error,
429, 5xx, a non-2xx redirect or an internal error, becomes "Write outcome is
unknown for …" with `retryable=false`, the original code, category and HTTP
status, and the target's read as next steps. The kit's transport follows a
redirect only for a GET or HEAD, so a write's 3xx reaches `doJSON` as is and
becomes an unknown outcome with that status, under the code 0.28.0 gave a
redirected write, `HTTP_REDIRECTED`. Following it would answer a
different request: a GET to the redirect's target (often a login page) after
a 301, 302 or 303, or the write sent again after a 307 or 308. Every 3xx
that comes back (a write's, a 304, or a read's tenth hop) is built with the
kit's redirect rule (`CLIError.WithRedirect`): not retryable, with a hint
naming where it points (scheme and host) and `--base-url`; the write rule
then puts its own hint on a write. Every request path treats only a 2xx as
an answer, the raw file, diff and identity reads included, and `doctor`
reports a redirected check as `redirected` (agent-cli-kit's `doctor`
package). A 2xx response that cannot be decoded reports
`WRITE_SUCCEEDED_RESPONSE_INVALID`, and Cloud's resolve, which reads the
comment back, reports `WRITE_SUCCEEDED_READ_FAILED` when only that read fails.
Data Center's `pr merge --close-source-branch` deletes the branch after the
merge; when only that delete fails, the merge is reported as done with the
kit's `WriteSucceeded` and the branch read: `PR_MERGED_BRANCH_KEPT` for a
refused delete, `PR_MERGED_BRANCH_DELETE_UNKNOWN` when its outcome is unknown.
A batch with failed items returns a non-retryable `BATCH_PARTIAL_FAILURE`: the
items marked `ok` were applied (for `--dry-run`, previewed; nothing was sent).

### 7.3 Exit codes

| Code | Category | Code | Category |
|------|----------|------|----------|
| 0 | success | 6 | not_found |
| 1 | internal | 7 | rate_limit |
| 2 | usage | 8 | network |
| 3 | config | 9 | server |
| 4 | auth | 10 | parse |
| 5 | permission | 11 | conflict |

`pkg/errors` re-exports agent-cli-kit's error model and exit-code map;
its `hints.go` holds bitbucket-cli's default guidance, installed with
`SetGuidance` when the package loads, and maps each category to
`next_steps`, guiding agents to self-correct. **Discoverability rule**:
any "missing input" error must put the discovery command at
`next_steps[0]` (see the AGENTS.md Discoverability section).

## 8. Safety modes

Two orthogonal write-protections, layered on top of `--yes`:

1. **`--dry-run`** is wired on every mutating command. It resolves the
   operation via `Client.DescribeWrite(ctx, op)` and emits the resulting
   `WriteRequestPlan{Method, URL, Payload}` instead of sending the
   HTTP request. The build helper is shared with the live write so the
   preview cannot drift from the actual call. Even Data Center routes
   that depend on a version number (PR decline / merge, comment
   update / delete) reflect the right `?version=N` in the preview,
   because the helper still performs the read-only GET that fetches it.
2. **Read-only mode** is session-level. `defaults.read_only: true` in
   `config.yaml` or `BITBUCKET_CLI_READ_ONLY=1` in the environment
   makes `appState.newClient()` wrap the client in
   `apiclient.NewReadOnly(...)`, which returns a structured
   `READONLY_BLOCKED` (`category=permission`, exit code 5) from every
   mutating client method before any HTTP request is sent. The same
   posture also gates `pr fetch/checkout --exec`. The root persistent
   flag `--allow-writes` overrides the posture for a single
   invocation. `Client` is the union of two interfaces: `Reader`
   (lookups, listings, probes and `DescribeWrite`) and `Writer` (every
   mutation). The wrapper keeps the inner client only as a `Reader` and
   blocks each `Writer` method itself, so a new write without a blocking
   override does not compile, and no write can be forwarded.
   `DescribeWrite` (used by `--dry-run`) is a `Reader` method, so
   previews still work under a locked session.

`CreatePR` also uses a read-before-write preparation step when the caller omits
`Reviewers`. Cloud follows every page of the repository's
`effective-default-reviewers` endpoint. Data Center resolves source and target
repository IDs plus full branch refs, then queries the `default-reviewers`
plugin so branch-conditional rules match. Data Center versions have returned
both flat users and condition objects from that endpoint, so the decoder accepts
both and deduplicates usernames. `DescribeWrite` uses the same preparation step,
making `--dry-run` show the reviewer payload that the live POST would send. A
failed optional lookup emits `PR_DEFAULT_REVIEWERS_UNAVAILABLE` through the
client's warning sink and falls back to the previous reviewer-less payload;
validation and context cancellation errors still stop the operation.
The behavior is on by default and can be turned off persistently with
`defaults.skip_default_reviewers: true` or
`BITBUCKET_CLI_SKIP_DEFAULT_REVIEWERS=true`; the setting is phrased as an
opt-out because the shared config codec treats an unset boolean as false. The
`pr create --default-reviewers=<bool>` flag overrides it for one invocation.
Skipping sets an explicit empty reviewer list in `CreatePRReq`, which bypasses
the lookup without changing the public API's nil-versus-explicit-list contract.

Out of scope: `config init`, `auth login|logout`, `skill install`, and
`file get --output` are CLI self-configuration / local IO, not remote
mutations and not local-worktree mutations — they remain available
under read-only.

## 9. Skill outline

`skills/bitbucket/SKILL.md` (YAML frontmatter: `name: bitbucket`,
trigger description, `metadata.requires.bins: ["bitbucket-cli"]`) +
`references/`:

- `getting-started.md` — configuration / auth / `doctor` /
  `workspace list` discovery and Data Center `whoami` identity validation.
- `pr-workflows.md` — `pr status` → `pr files` → `pr diff --path` flow.
- `reviewing-locally.md` — end-to-end "remote + local" review, including
  `pr fetch --exec`.
- `commenting.md` — inline vs general / `--reply-to`.
- `reading-repos.md` — repo create / fork / delete plus branch / commit browsing.
- `files.md` — the `file` subtree's ref semantics and `--range` usage.
- `safety-modes.md` — `--dry-run` and read-only mode for agents.
- `errors-and-exit-codes.md` — exit codes plus per-category recovery
  steps.

The Skill ships in lock-step with the CLI: bump `version:` in
`SKILL.md` whenever the Skill or its `references/` change. The `skill
show` assertion in `make e2e` smoke-tests that the embedded file is
readable.

`skill install` uses the agent path table in agent-cli-kit's
`skill` package, mapping each agent to its global / project
skills directory: Claude Code uses `~/.claude/skills` and `./.claude/skills`; Codex uses `~/.codex/skills` and `./.agents/skills`; Cursor uses `~/.cursor/skills` and `./.cursor/skills`; the shared Agents tree uses `~/.agents/skills` and `./.agents/skills`; Gemini CLI uses `~/.gemini/skills` and `./.gemini/skills`; GitHub Copilot uses `~/.copilot/skills` and `./.agents/skills`; OpenCode uses `~/.config/opencode/skills` and `./.opencode/skills`; Continue uses `~/.continue/skills` and `./.continue/skills`; Windsurf uses `~/.codeium/windsurf/skills` and `./.windsurf/skills`; Grok Build uses `~/.grok/skills` and `./.grok/skills`; Pi uses `~/.pi/agent/skills` and `./.pi/skills`; Kilo Code uses `~/.kilocode/skills` and `./.kilocode/skills`; Roo Code uses `~/.roo/skills` and `./.roo/skills`.
With no flag it probes which directories exist and installs / removes
for each hit; `--agent` selects explicitly; `--dir` is the
agent-agnostic explicit path.

The Skill handshake carries its version, not a boolean. Runtime hints compare
the loaded version with the embedded copy; `skill status` also reads deployed
`SKILL.md` frontmatter and classifies each installation as current, outdated,
or unknown. Update notices return ordered steps to upgrade the CLI, refresh the
Skill, and reload the agent context. `doctor` reports Skill state as an
informational check that does not change connectivity health.

## 10. Testing strategy

- **Unit tests**: stdlib `testing`, table-driven, `t.Parallel()`.
  Coverage includes the config file format and settings table, auth
  resolution, offset / cursor pagination, two-flavor mapping
  normalization, urlref, and the read-only wrapper (every mutating
  method is asserted to return a uniform `READONLY_BLOCKED`, and every
  read to pass through unchanged; both tables are checked against the
  `Writer` and `Reader` method sets). Output
  formats and `--fields`, the error model, argv correction, the release
  check, the retrying transport, config precedence and context
  selection, the credential store's file fallback and secret masking
  are tested in agent-cli-kit.
- **HTTP-layer tests**: `httptest.Server` drives every client method;
  assertions cover path / parameters / auth header.
- **End-to-end**: `scripts/e2e.sh` builds the binary against an
  in-process mock Bitbucket (DC REST 1.0 coverage plus Cloud-shaped
  routes) and exercises every command, asserting stdout contract and
  exit codes — **including the discoverability rule** (e.g.
  `repo list` without `--workspace` must include `workspace list` in
  stderr). The dry-run and read-only safety modes are covered here as
  well: every write command is run under read-only, the mock server's
  write log (`MOCK_WRITE_LOG`) must show that none reached it, and
  `--allow-writes` and `--dry-run` counter-tests follow. Current coverage exceeds 100
  assertions, including live mock fork execution, Cloud fork validation,
  Data Center `whoami`, dry-run, and read-only rejection.
- **Read-only live verification**: `BITBUCKET_E2E_LIVE=1
  ./scripts/e2e.sh` runs only `doctor` / `whoami`-style read-only
  commands against a real server.

## 11. Key design points worth remembering

1. **`FileContent.Bytes` is not base64-wrapped** — Cloud and DC raw
   endpoints both return original bytes, `file get --output -` writes
   straight to stdout, and `--range L1:L2` performs the client-side
   slice via `bytes.Split(b, '\n')[L1-1:L2]`.
2. **`pr files` returns diffstat, not patch** — sorted by
   `LinesAdded+LinesRemoved` descending so the agent can decide which
   files merit a follow-up `pr diff --path`.
3. **`pr status` runs in parallel** — uses `sync.WaitGroup` plus a
   mutex rather than `golang.org/x/sync/errgroup`, keeping the
   dependency footprint zero.
4. **`pr fetch` print-only by default, `--exec` opt-in** — agents
   normally take the print-only output and run it inside their own
   Bash; humans use `--exec`. `--exec` is also gated by read-only
   mode, since it is the only command that mutates the local worktree.
5. **`pr threads` makes no extra request** — reuses the full result of
   `ListPRComments` and regroups in memory, avoiding an extra
   round-trip.
6. **Cloud `pr inbox --role reviewer` fan-out** — Cloud has no global
   reviewer index, so the command requires `--workspace`, iterates
   repos under that workspace, applies server-side
   `q=reviewers.uuid="..."`, and swallows per-repo errors so a single
   bad repo cannot block the aggregate response.
7. **Safety modes are uniform across the surface** — every new
   mutating method must be declared in `Writer` and blocked on
   `readOnlyClient` (the build fails otherwise), get a
   `DescribeWrite` case, and have e2e assertions for both the
   `READONLY_BLOCKED` rejection and the `--dry-run` preview. AGENTS.md
   codifies this contract.
8. **Filtered activity is evidence-oriented** — the unfiltered single-PR
   timeline remains complete, while filtered queries omit entries marked
   `system` unless `--include-system` is explicit. Data Center's predefined
   reviewer event arrives as an ordinary comment attributed to the PR author,
   so the mapping layer recognizes the server's native template before the
   command layer applies evidence filters.
9. **Another user's cross-repository inbox is not available on Data Center** —
   the dashboard endpoint is bound to the authenticated user. `pr list
   --repo ... --author/--reviewer ... --all` can filter one known repository,
   following the server's page cursors before applying the user predicate, but
   enumerating every accessible project and repository would be unbounded and
   still could not prove completeness. `--actor <user>` therefore filters known
   PR refs; it does not claim to discover them.
10. **Shared packages live in agent-cli-kit** — output rendering,
   argv correction (`cliflags`), the release check (`update`), the
   credential store (`credstore`), credential resolution (`auth`), the
   configuration engine (`config`), and the code behind `pkg/errors` and
   `pkg/transport` come from
   [agent-cli-kit](https://github.com/AngelMsger/agent-cli-kit), shared by
   every CLI in the family. bitbucket-cli supplies its own hints, User-Agent,
   keychain service name, auth schemes, settings table, release
   repository, and the Markdown body flags whose literal `\n` escapes are
   decoded (`bodyFlags` in `internal/app/root.go`). Fix bugs in the shared
   code there, not here.

## Team service setup and login persistence

`internal/config/setup.go` owns the acquisition links and wraps the shared
offline service-field validation and the pure `PlanServiceContext` merge used by
execution and dry-run.
`LoadOptions.Setup` selects the requested destination even when it is new and
filters personal environment fields before credential-based scheme inference.
Ordinary runtime precedence and transient environment secrets remain supported.
`AuthConfig.CredentialURL` is additive, non-secret, and serialized through every
config shape.

`internal/app/setup.go` wires `config set-context`, `auth guide`, and wizard
prefill. `internal/app/auth_login.go` checks the complete normalized service URL,
verifies authentication, stores the secret, and persists the associated identity.
Expected storage failures preserve their causes and distinguish a stored secret
from a completed login. Error payloads may include optional non-secret `details`;
context conflicts use field-level `before`/`after` values. Setup does not access a
credential store and is available under the remote read-only posture.

The end-to-end setup harness (`scripts/e2e-setup.sh`, part of `make e2e`) runs
without a service or user credentials. Unit tests cover target-specific
precedence, persistence failures, guide URLs, and reloading a stored login.
See [installation](installation.md#team-distribution-and-personal-login) for the
canonical user-facing contract and product-specific authentication guidance.

### Existing credential reuse

The decision is agent-cli-kit's `reuse` package, shared by the family.
`internal/app/auth_reuse.go` describes the stored contexts to it
(`config.ReuseContexts`: service identity = normalized URL plus the flavor the
context is known to have, an `auto` context's detected flavor standing for it;
credential-key spelling; effective scheme; username), and supplies native
resolution (`auth.ResolveLookup`, which also reports what the keychain and file
answered), verification and the write, which rereads and compares the config
before replacing it. Verification (`verifyCredentialWithin`) is the same
`CurrentUser` call login makes, bounded by the reuse deadline, run against the
destination's configuration with its known flavor pinned; it returns the
canonical account (`reuseAccount`: Cloud UUID, else account ID; Data Center
username) without an extra request, which reuse reports and uses to count
credentials of one account as one login. It never writes the credential store,
consumes environment secrets or changes current_context. Public `config
set-context` remains offline and credential-free. `config.Load` computes the
runtime-only `Config.ReuseStep` offline, which the guide, the setup plan,
credential errors, `doctor` and HTTP 401 errors (in `root.Execute`) list before
sign-in. See the installation guide for the result and recovery contract.

Equivalent service URL overrides preserve the persisted native credential lookup
key without redirecting requests or copying secrets. Logout removes that same
entry. A different complete deployment URL cannot use the retained lookup key.

## Review rule ownership

The Bitbucket companion Skill owns generic evidence, verdict, authorization,
and publication rules. Repository and team guidance own concrete engineering
conventions. Review combines both: material violations of applicable project
rules need not be disguised as runtime defects, while personal preferences and
unrelated historical examples are not binding rules. Passing tests or a design
proposal cannot substitute for checking the rule or an accepted exception.

Before publication, description and acceptance-context changes are reconsidered
even when source and destination commits are unchanged. This is an agent workflow
contract, not automatic loading of other Skills by the CLI.

## Git credential bridge

`internal/gittransport` accepts one explicit clone/fetch/ls-remote/push target,
reads raw named-remote configuration and preserves the caller's Git arguments.
`internal/app/git.go` matches the target to a configured service before credential
access, resolves its repository through the API, validates the advertised HTTPS
endpoint against the complete deployment and delegates execution. Automatic
context matching uses persisted credentials only; explicit flags and account
selection do not fall through to another identity. The CLI's credential resolver
and store remain the sole source of secrets.

Git receives repository-scoped authorization and an exact source-URL rewrite via
`GIT_CONFIG_COUNT` entries in its process environment. Nothing is installed in
Git's global or repository configuration. Redirects, credential helpers, askpass
and trace output are disabled during authenticated execution; line-buffered output
redacts token/header values across writes. Git exit statuses bypass the CLI error
category mapping, while pre-execution errors retain the normal structured model.
The read-only gate covers matched Bitbucket operations except ls-remote; unmatched
fallback retains ordinary Git behavior. Dry-run performs only API reads. Local and unrelated remotes retain normal Git with explicit fallback.

`go test ./internal/gittransport ./internal/app` exercises real HTTPS smart-Git
clone and fetch with SSH disabled. Set `FX_GIT_TEST_ENTRY` to a built fx `bin/fx.js`
when running those tests to also exercise manifest init, business checkout cloning
and subsequent fx sync against the same TLS fixture. These checks do not establish
live-server or native Windows acceptance.
