# Changelog

## [Unreleased]

## [0.33.1] - 2026-12-21

### Fixed

- Upgrade `agent-cli-kit` to `v0.10.1`. A headless session sharing a config
  directory now reports incomplete replacement or logout for credentials
  recorded in an unavailable keychain. Fresh headless accounts still use
  the file fallback without launching D-Bus. Unix file replacement restores
  mode `0600`. Secret Service providers can expose `login` without `ReadAlias`,
  and malformed collection lists cause a storage error.
- Data Center comment edits, resolutions, reopens and deletions require
  a version from the server. A missing or invalid version stops composite
  review preflight before any comment or vote. Explicit zero remains valid.
- Reject login pages and other unrecognized diff responses with
  `DIFF_PARSE_FAILED`. Keep empty diffs and metadata-only changes valid.
  Parse errors omit response bodies.
- Quote PR references and paths in POSIX shell recovery commands after
  truncated diffs or incomplete file listings. The embedded Skill is now
  version 0.22.2.

## [0.33.0] - 2026-12-21

### Added

- `pr update` adds `--description-file` (reading exact bytes without escape
  decoding, mutually exclusive with `--description`; mutual exclusion is also
  enforced on `comment add --content`/`--content-file` and
  `pr create --description`/`--description-file`).

### Fixed

- PR Markdown write paths (`comment add|update`, `pr create|update|decline`, and
  `pr review` Phase 1) now validate user `@` mentions before sending writes
  (`UNQUOTED_MENTION` / `BAD_MENTION_SYNTAX`, exit 2, with `user list` discovery
  `next_steps`). Data Center requires `@"<username>"` so dotted, hyphenated, or
  spaced usernames (such as `@"Thomas.Zhuang"`) are never split onto a shorter
  prefix user (`@Thomas` + `.Zhuang`) or stripped silently by shell double
  quotes; Cloud requires `@{<account_id>}`. CommonMark fenced/indented code
  blocks, inline backtick spans, links, URLs, emails, `\@` escapes, and
  pre-existing mentions in updated Data Center descriptions/comments are
  exempt.

### Skill

- Skill `0.22.1` documents flavor-specific `@` mention syntax (`@"<username>"`
  on Data Center vs `@{<account_id>}` on Cloud), shell quote-stripping pitfalls
  and `--content-file` / `--description-file` / `pr review --input` preservation,
  `pr update --description-file`, and `UNQUOTED_MENTION` / `BAD_MENTION_SYNTAX`
  recovery.

## [0.32.0] - 2026-12-20

### Added

- `pr status` extends `my_review` with `last_reviewed_commit` (Data Center
  participant metadata), `my_threads_replied_after_vote` (traversing the full
  nested reply tree for non-self replies or edits after `voted_at`, updating
  `updated_after_my_vote` accordingly), and `my_comment_count` (caller's
  comment count on the PR).
- `pr files` adds `--limit`, `--cursor`, and `--all` for server-provided
  continuations. Data Center can cap the file inventory and ignore `start`.
  The CLI reports uncertain coverage and directs reviewers to the pinned Git diff.
- `pr diff` (including `--commentable`) and `pr get --scope diff` emit a
  structured stderr `_notice` (`{"_notice":{"truncated":true,"truncated_files":[...],...}}`)
  whenever Data Center truncates a JSON diff at response, file, hunk, segment,
  or line level, keeping stdout clean.
- `pr threads` and `comment list` add `--ai`, `--actor <user|me>`, and
  `--has-human-reply` filters. The human-reply filter requires a known caller.
  On `comment list`, it requires `--all` from the first page. Comment records expose `parent_id`, official
  permalink `url` (Cloud and Data Center, including personal `~user` repos),
  `version` (preserving `0`), `edited`, and stable `task` and `resolved`
  booleans.
- `pr list` and `pr inbox` add `--updated-since <duration|timestamp>` (such as
  `7d`, `24h`, RFC3339, or `YYYY-MM-DD` UTC). On Data Center, `order=NEWEST`
  stops pagination early once older PRs are reached and allows bounded
  `--author` / `--reviewer` queries without `--all`; on Cloud, `updated_on` is
  pushed into BBQL `q=`.
- `comment update` adds `--content-file` (reading exact bytes without escape
  decoding, mutually exclusive with `--content`).
- `pr review` adds `--expected-destination-branch` and
  `--expected-destination-commit` target guards (`PR_TARGET_MOVED`, zero remote
  writes on mismatch), `--verdict withdraw-request-changes` (enforcing the
  confirmed Data Center `NEEDS_WORK` guard in preview and execution) and
  `--verdict unapprove`, plus `resolve_comments` in `--input` for unified
  two-phase submission. On Data Center, a resolution uses the comment version
  read during preflight. An intervening edit stops the resolution and vote.
- `pr commits` adds `--stat` to attach per-commit `files_changed`, `added`,
  `removed`, `truncated`, and file summaries across both Cloud (`/diffstat`)
  and Data Center. A truncated DC result carries partial counts. A failed
  read while reconciling the file inventory is reported as an error.

### Changed

- `PullRequest.CommentCount` now uses `*int` (`omitempty`) so an authoritative
  zero comment count serializes explicitly as `"comment_count": 0` while an
  omitted/unknown count remains absent.

### Fixed

- Upgrade `agent-cli-kit` to `v0.10.0` so Linux and Unix environments without a
  Freedesktop Secret Service daemon or collection automatically fall back to the
  `0600` credentials file instead of failing `auth login` with
  `CREDENTIAL_SAVE_FAILED` (without spawning `dbus-launch`).
- `skill show`, `skill status`, `skill path`, `skill install`, `skill uninstall`,
  `version`, and `completion` now skip site configuration loading so embedded
  Skill inspection works cleanly in unconfigured or restricted environments.

### Skill

- Skill `0.22.0` strengthens review, re-review, and feedback-loop guardrails:
  distinguishes `destination.branch` from shipped/released contracts, requires
  real entry-point reachability for defect reproductions while preserving build
  and non-probing secret-leak direct blockers, refines documented-risk
  handling with incremental attribution and real-impact/fix-soundness checks,
  forbids refusing large PRs on file count alone, hardens pre-write refresh and
  remote read-only large-PR coverage limits, adds nested reply-chain
  verification, offline-waiver isolation, and shared-account vote-ownership
  protection, and documents cross-day `--updated-since` series lookups plus
  incremental pruning safety boundaries.

## [0.31.0] - 2026-11-29

Pin agent-cli-kit v0.9.1 so standalone checkouts can read the shared CLI contract from the Go module cache.

### Added

- `pr inbox` exposes `my_vote` (`unvoted` | `approved` | `needs_work` |
  `changes_requested`) without extra per-PR API calls (using `X-AUSERNAME` on
  Data Center and `fields=+values.participants` on Cloud) and adds
  `--my-vote <value>` filtering across both flavors with pagination preserved.
- `pr status` adds a `my_review` summary object (`vote`, `voted_at`,
  `latest_commit_at`, `updated_after_my_vote`, `unresolved_thread_count`) for
  single-call incremental review pruning.
- `pr get`, `pr status`, and `pr threads` now accept multiple PR references or
  `-` on stdin with bounded concurrency, preserving byte-identical single-target
  output and emitting `{items, has_more}` per-item `ok` / `result` / `error`
  aggregates with non-zero exit codes on partial failure.
- `pr threads` and `comment list` expose projectable read-only authorship and
  AI metadata fields: `is_self` (resolved once per invocation),
  `is_ai_attributed`, and `author_kind` (`human` | `bot` | `unknown`, derived
  from platform `author.type`).
- `pr review <ref>` adds a two-phase composite review command (`--verdict`,
  `--expected-source-commit`, `--input <file|->` JSON/YAML, `--dry-run`). Phase
  1 checks `source.commit` (`PR_HEAD_MOVED`, exit 11) and resolves every inline
  diff anchor (retrying truncated files via per-path diff) before sending any
  write; Phase 2 posts comments sequentially, rechecks `source.commit`
  immediately before voting (and sends `lastReviewedCommit` on Data Center
  participant status updates), and emits partial outcomes (`posted_comments`,
  `failed_item`, `vote_applied`) on stdout before returning non-retryable
  `REVIEW_PARTIAL_FAILURE` on failure or head drift.

### Fixed

- Auto detection recognizes Data Center behind gateways that require login on
  Cloud routes. An ambiguous gateway response leads to an explicit flavor
  choice. A Data Center authorization denial keeps HTTP 401 and reports
  `permission` (exit 5). Ordinary credential rejections still use exit 4.
- Data Center PR merges use the repository strategy when `--strategy` is
  omitted. Branch deletion sends the full ref in JSON, and post-merge cleanup
  checks the merged source commit so a newly advanced branch is preserved.

### Changed

- `pr fetch` and `pr checkout` now inspect `git remote -v` and verify
  normalized remote URLs against the PR's destination repository and configured
  deployment (host, HTTP(S) port, and Data Center context path), auto-selecting
  a matching `upstream` over `origin`, redacting credentials from displayed
  remote URLs, and failing with `GIT_REMOTE_MISMATCH` inside mismatched or
  fork-only checkouts unless `--remote` is paired with `--force-remote`.
  Print-only mode outside a git worktree is preserved.

### Skill

- Skill `0.21.1` updates PR description AI attribution to link the leading
  `[AI]` marker to the active host coding agent's official homepage via doubled
  brackets (`[[AI]](<host-agent-url>)`, falling back to plain `[AI]` when
  unknown), replaces the fixed Chinese example in `SKILL.md` with an English
  example and explicit natural-language guidance, and keeps `bitbucket-cli`
  linked; comments keep the inline
  `[[AI]](https://angelmsger.github.io/bitbucket-cli/) ` prefix on the opening
  line.
- Skill `0.21.0` adds explicit **Workflow precedence** layering separating
  non-negotiable technical/safety invariants from default policies that users or
  upper-layer team/task Skills may explicitly override, clarifies root-level
  `--allow-writes` placement and boundaries, simplifies remote-matching guidance
  to match automatic verification, and documents `pr inbox --my-vote`,
  `pr status` `my_review`, batch reads, comment authorship/AI metadata, and
  `pr review`.

## [0.30.1] — 2026-11-18

### Skill

- Skill `0.20.1` restores a quoted AI attribution sentence with a linked
  `bitbucket-cli` name for PR descriptions. Comments use the short linked
  `[AI]` prefix. Description bodies default to one short paragraph when the
  user and repository leave the format open.

## [0.30.0] — 2026-11-12

### Added

- `git -- <arguments>` authenticates clone, fetch, ls-remote and push using the
  existing CLI login. SSH remotes use the advertised HTTPS endpoint for the
  invocation; tokens, rewrites and headers are never persisted in Git config.
  Data Center uses PAT Bearer or configured Basic authentication; Cloud uses
  the appropriate static Git token username. Explicit contexts stay pinned,
  ambiguous service matches fail, and rejected credentials never silently fall
  back. Git streams and exit codes are preserved; `--dry-run` and read-only
  posture protect local and remote writes.

## [0.29.0] - 2026-11-10

### Changed

- A redirect the client does not follow is reported with agent-cli-kit
  v0.9.0's family redirect rule (`CLIError.WithRedirect`): its own code
  (`HTTP_<status text>`, server, exit 9), not retryable (the same request is
  redirected again), a hint naming where it points (the scheme and host only)
  and what a redirect usually means (a login page, a single sign-on proxy, or
  a `--base-url` that should use https), and `doctor` as the next step; a 3xx
  without a `Location` (a 300 or 304) gets a hint that the same request gets
  the same answer. A write's redirect keeps the write rule's hint and read
  steps. **Released output that changes for a read:** 0.28.0 reported a 300 or
  304 as retryable with "Retry later", and a read that loops through 10
  redirects as `NETWORK` (exit 8, retryable, a DNS/TLS/timeout hint), although
  nothing retried it; the loop now reports its tenth redirect the same way.
- A file read (`file get`), a pull request diff, or the Data Center identity
  probe (`whoami`, `doctor`, `auth login`) that gets a 3xx back is an error,
  not an empty file, diff or user. 0.28.0 took any status below 400 as the
  answer, so the identity probe failed as `AUTH_IDENTITY_UNAVAILABLE` (exit 4).
- `doctor` reports a check that got a redirect with status `redirected`
  instead of `unreachable`, and its `detail` adds the redirect hint (where it
  points, and to check `--base-url`); 0.28.0 showed only "Bitbucket returned
  HTTP 302". The status and detail rules come from agent-cli-kit's `doctor`
  package, shared by the family.
- `pkg/errors` re-exports agent-cli-kit's `RedirectGuide`, which names the
  setting and next steps a redirect's error gives.
- Update the companion Skill to `0.19.1`: a redirect is not retryable, and
  `doctor`'s `redirected` status.

### Fixed

- `pkg/transport`, for a library caller that passes its own HTTP client
  (`Options.Doer`): a read with a body (a `RetryMethods` verb, or a request
  marked with agent-cli-kit's `transport.AsRead`) that the client turned into
  a GET on a 301, 302 or 303 is answered by that redirect, not by the GET's
  page, and a transient failure of that page no longer retries the read. This
  is agent-cli-kit v0.8.1. The CLI's own client never follows such a redirect,
  so the CLI's behavior is unchanged.
- A write that Bitbucket answers with a 307 or 308 redirect is an unknown
  outcome, like a 301, 302 or 303 since 0.28.0. The HTTP client used to send
  the write again to the new location, so a POST could reach a login page and
  `pr approve` read as approved. agent-cli-kit v0.7.0's transport returns a
  write's redirect instead of following it, so the local check for a followed
  redirect is gone. Every redirected write keeps the code `HTTP_REDIRECTED`,
  with the redirect's status in `http_status`, and its hint says what a
  redirect usually means.
- A library caller that passes its own HTTP client in `Config.Transport` (one
  that follows redirects by Go's policy, or builds responses without the
  request) gets the same answer for a redirected write as the CLI: an unknown
  outcome with `HTTP_REDIRECTED` and the redirect's status, never a login page
  read as approved. This is agent-cli-kit v0.8.0, which answers a write with
  its first response whatever client sends it.

## [0.28.0] - 2026-11-04

### Skill

- Advance the companion Skill to `0.19.0`: comment reactions (adding and
  reading them), the write-outcome rule's recovery steps, and the read-only
  wording.

### Added

- `comment react <comment-id> --pr <ref> --emoji <name>` adds a native emoji
  reaction to a PR comment, and `--remove` takes it back, instead of posting a
  text reply. `--emoji` takes the emoticon's short name (`thumbsup`, `heart`,
  `laughing`; `:thumbsup:` also works). The CLI reads the Data Center version
  first: 7.7 and later use the reaction API with any emoticon; older servers
  only have a like, so `thumbsup` is sent as a like and other emoji fail with
  `REACTION_EMOJI_UNSUPPORTED`. Bitbucket Cloud has no reaction API and fails
  with `REACTION_UNSUPPORTED`. Supports `--dry-run` and read-only mode. Output
  is `{comment_id, pr_id, emoji, value?, user?, removed?}`.
- The capability table can declare a server version floor (`Since`, with the
  older servers' support in `Before`), so a Data Center feature that depends
  on the server version is declared in one place.
- Data Center comments now show their emoji reactions in `comment list`,
  `pr threads`, `pr activity` and the comment write commands' output, as
  `reactions: [{emoji, count, users}]` (omitted when a comment has none), so an
  agent can see a reaction before adding it. `emoji` is the name
  `comment react --emoji` takes. A like reads as `thumbsup`, and someone who
  both liked and reacted `thumbsup` counts once. Bitbucket Cloud has no
  reactions.
- `apiclient.Reader` and `apiclient.Writer`, the read and write halves of
  `apiclient.Client`, for library callers. `Client` keeps exactly the same
  methods and signatures.

### Changed

- The read-only wrapper (`apiclient.NewReadOnly`) now holds the inner client
  only as a `Reader` and blocks every `Writer` method itself, so a write added
  to the client without a blocking override fails to compile instead of
  passing through read-only mode. CLI behavior, output and errors are
  unchanged.
- `READONLY_BLOCKED` uses the family's wording from agent-cli-kit. The hint
  says nothing was sent and that read-only mode is the user's setting, naming
  `BITBUCKET_CLI_READ_ONLY` and `defaults.read_only`. The next steps are
  `--dry-run` (for `pr fetch|checkout --exec`, re-running without `--exec`)
  and, only for a write the user authorized, `--allow-writes`; they no longer
  suggest unsetting the variable or editing the config. Code, category and
  exit code are unchanged.
- `pkg/errors` re-exports agent-cli-kit's `WriteTarget`, `FromWrite`,
  `WriteSucceeded`, `MissingWriteIdentity`, `ShellArg`, `ReadOnlyBlocked` and
  their codes.

### Known gaps

- No command lists the emoticon short names a server accepts. Bitbucket Data
  Center has no public REST endpoint for them; an unknown name returns the
  server's HTTP 400.

### Fixed

- A write that fails after it may have reached Bitbucket (network error, 429,
  5xx, unexpected redirect) no longer reports `retryable: true`. It says
  "Write outcome is unknown for …", keeps its code, category and status, and
  names the read that shows the result (`pr get`, `comment list --pr`,
  `branch get`, `repo get`), following agent-cli-kit's shared write rule. This
  covers `comment react` too, whose read is `comment list --pr` (it shows each
  comment's reactions). A 2xx response that cannot be decoded reports
  `WRITE_SUCCEEDED_RESPONSE_INVALID`, and Cloud's `comment resolve` reports
  `WRITE_SUCCEEDED_READ_FAILED` when only the read-back fails.
- `BATCH_PARTIAL_FAILURE` (several items to `pr approve|decline` or
  `comment delete`) is no longer retryable: the items marked `ok` were applied,
  and its hint says to retry only failed items whose own error allows it. Its
  next step now points at each item's own `next_steps` instead of "retry". With
  `--dry-run` it says nothing was sent, instead of claiming the items were
  applied.
- A write that Bitbucket answered with a redirect (a login page or single
  sign-on proxy, or `http` to `https`) is an unknown outcome caused by
  `HTTP_REDIRECTED`. The HTTP client follows the redirect with a GET, and the
  page it landed on used to confirm the write: `pr approve` read as approved.
- `pr merge --close-source-branch` on Data Center, when the merge worked but
  the branch delete did not, says the PR was merged ("Write succeeded for pull
  request …") with `retryable: false` and a `branch get` as next step. The
  delete's own category and status are kept. A refused delete is still
  `PR_MERGED_BRANCH_KEPT`; a delete with an unknown outcome (network error,
  5xx) is the new `PR_MERGED_BRANCH_DELETE_UNKNOWN`. Before, every delete
  failure read as a retryable server error that kept the branch.
- The read suggested after an uncertain `pr create` lists PRs in every state
  (`--state ALL`), so a PR merged or declined in the meantime still shows. For
  a cross-fork PR on Data Center it lists the fork's PRs from the source
  branch, where Data Center files them, instead of the target repository's.
- `pr list --source` and `--target` now filter on Bitbucket Cloud
  (`source.branch.name` / `destination.branch.name`); Cloud used to ignore
  both flags and list every PR.
- `branch get` follows every page of substring matches before it reports
  `BRANCH_NOT_FOUND`. It used to stop after the first 50, so a branch with many
  similarly named siblings could read as missing, including in the read after
  an uncertain branch create or delete.
- `config init`'s plain prompts read through agent-cli-kit's `terminal`
  package: an answer cut short by a failed read (not the end of input) is an
  error, not an answer, so a broken stdin can no longer confirm a save.
- A command started with stdin on `/dev/null` (cron, CI, agent runners) no
  longer counts it as a terminal, so `auth login` and `config init --pretty`
  refuse to prompt instead of reading an empty answer. Terminal checks and
  prompts use agent-cli-kit's `terminal` package.
- Mask passwords embedded in the server URL in `--verbose` request logs, with
  agent-cli-kit v0.6.0's transport.
- `--verbose` now logs each request to the server (method, URL and status) on
  stderr, for every command as well as `doctor`, the login check and flavor
  detection. The flag was accepted but logged nothing, although the error
  guidance points at it. It uses agent-cli-kit's transport log, which never
  writes headers or bodies, so the parse-error guidance no longer says it shows
  the raw response. The release check, which asks for a newer version, is not
  logged.

## [0.27.1] - 2026-10-27

### Fixed

- HTTP 409 guidance no longer assumes a version conflict or suggests a blind
  retry after refreshing. The server's actual reason remains in `message`,
  including a PR being closed, merge conflicts, or an existing resource.
  Conflict recovery now directs callers to resolve the reported cause first.

### Skill

- Update the companion Skill to `0.18.8` for cause-based conflict recovery.

## [0.27.0] - 2026-10-27

### Skill

- Advance the companion Skill to `0.18.7`: combine generic review with local
  project guidance, assess material project-rule violations independently of
  runtime defects, and refresh changed descriptions and acceptance contracts.
- Unify AI attribution for PR descriptions and comments under one rule with a
  clickable `[AI]` marker; preserve human-written text without a marker.

### Changed

- `auth reuse` crosses schemes. A context without a working login adopts a
  `pat` or `basic` login already verified for the same service (complete URL
  and deployment flavor): another context's, or a secret stored for this
  service that no context points at any more, paired with the usernames the
  service's contexts record. Contexts under the destination's own scheme still
  come first. A working login is never replaced automatically. A username under
  `pat` is now only a label: such a context is checked instead of being
  reported `unchanged`, adopts a password only for that username, and a
  labelled context sharing the destination's token no longer makes the command
  fail when the keychain shows that token is gone. A `basic` context without a
  username is no longer a source. Checks the command did not make before run
  within ten seconds (or `--timeout`), adopt only when the keychain itself
  showed that the destination has no working login, and otherwise leave the
  earlier answer. A scheme supplied by flag, environment, `.env` or a
  credential variable keeps reuse within it. The decision now comes from
  agent-cli-kit's shared `reuse` package.
- `auth reuse` reports the account a login acts as, which decides who later
  comments, approvals and merges belong to: `account` is the Cloud account
  UUID (the Atlassian account ID without one) or the Data Center username,
  with `account_name` for display. Two credentials of one account count as one
  login rather than an ambiguity. The result also adds `scheme`, `username`
  and `next_steps` (`whoami` once a login is in place);
  `AUTH_REUSE_AMBIGUOUS` adds `details.candidates`.
- `auth reuse --from-context` naming a context of the other scheme selects it
  instead of returning `AUTH_REUSE_SOURCE_MISMATCH` (unless the invocation
  supplies a scheme). Adopting `pat` keeps the destination's own label instead
  of copying the source's username. A change to the destination's own stored
  credential during verification stops the write with
  `AUTH_REUSE_CREDENTIAL_CHANGED`.
- `config set-context`, `auth guide`, missing-credential errors, `doctor` and
  HTTP 401 errors list `auth reuse` before any sign-in step when the
  configuration file shows that a stored login could apply.

### Added

- `auth reuse --from-scheme <scheme>` selects the credential stored for the
  service under that scheme; with `--from-context`, paired with that
  context's username.

## [0.26.0] - 2026-10-19

### Changed

- The `skill` commands, the Skill notice and `doctor` read the Skill version,
  load state, installed copies and agent directories through agent-cli-kit's
  `skill` package instead of a private copy. Output is unchanged.

### Fixed

- `pr create` now adds the target repository's effective default reviewers when
  `--reviewer` is omitted, as the Bitbucket web UI does; the REST API does not
  add them on its own. Cloud includes inherited project defaults; Data Center
  matches branch-conditional rules. Explicit `--reviewer` values still replace
  the list, and `--dry-run` shows the resolved reviewers. When the lookup fails,
  a `PR_DEFAULT_REVIEWERS_UNAVAILABLE` warning goes to stderr and the PR is
  created without them. Skip the lookup with `--default-reviewers=false`, or
  persistently with `defaults.skip_default_reviewers: true` or
  `BITBUCKET_CLI_SKIP_DEFAULT_REVIEWERS=true`. Contributed by @hoplux (#3).
- Credential storage failures retain host recovery instructions and distinguish
  a saved credential with incomplete cleanup from a credential not saved;
  neither failure changes the login identity configuration.

### Skill

- Document default reviewers on `pr create` and bump the companion Skill to
  `0.18.5`.

## [0.25.1] - 2026-10-12

### Fixed

- `pr approve` failed with HTTP 403 on Bitbucket Data Center even with a token
  allowed to approve. Writes without a body, such as approve, sent no
  `Content-Type`, and Data Center's XSRF check refuses a POST like that. Every
  write now declares `Content-Type: application/json`. The e2e mock server now
  applies the same check.

## [0.25.0] - 2026-10-12

### Changed

- Layered configuration, context selection, the config file write and
  `config set-context` planning now come from agent-cli-kit's `config`
  package. Commands, output, error codes, hints and the `config.yaml` format
  (including the legacy flat file and the legacy `~/.bitbucket` directory) are
  unchanged, with two exceptions:
  - `UNKNOWN_CONTEXT` errors, from `--use-context`, `BITBUCKET_CONTEXT`, a
    stale `current_context`, `config use-context` and `config delete-context`,
    now carry `next_steps: ["bitbucket-cli config get-contexts"]` in place of
    the generic `config init` and `config show --explain` steps.
  - When `BITBUCKET_TOKEN` and its legacy alias
    `BITBUCKET_PERSONAL_ACCESS_TOKEN` are both set to different values,
    `BITBUCKET_TOKEN` is used. Before, either one could win from one run to the
    next.
- Credential validation, header encoding, keychain lookup and the credential
  recovery errors now come from agent-cli-kit's `auth` package. Messages, error
  codes and stored credentials are unchanged.
- Output rendering, argv correction, the release check, the credential store,
  and the code behind `pkg/errors` and `pkg/transport` now come from the shared
  [agent-cli-kit](https://github.com/AngelMsger/agent-cli-kit) module. Commands,
  output, exit codes, hints and stored credentials are unchanged, and
  `pkg/errors` and `pkg/transport` keep their exported names.

### Fixed

- The `auth reuse --from-context` help named `config contexts`, which this CLI
  does not have; it now names `config get-contexts`.
- Never raise the macOS "Reset To Defaults" keychain dialog. When the user's
  HOME had no default keychain (common in agent sandboxes), saving a credential
  made macOS offer to reset the default keychain, then failed with `exit status
  154`. The credential store now checks for a default keychain first, once per
  store, and uses its protected file fallback when none exists. Ported from
  `openobserve-cli`.

## [0.24.2] - 2026-10-06

### Fixed

- Point `auth reuse` source-selection errors, the installation guide and the
  Skill at `config get-contexts`; they named a `config contexts` command this
  CLI does not have.

### Skill

- Bump the companion Skill to `0.18.4` for the corrected recovery command.

## [0.24.1] - 2026-10-06

### Fixed

- Keep a stored credential that is still in use. `config init` deleted the
  secret it had just saved when an edit changed only the spelling or deployment
  path of a server URL, and `config delete-context` deleted the secret that
  other contexts on the same host and authentication scheme — such as a team
  preset beside a personal context — still resolved. A secret is now forgotten
  only when no remaining context uses it, and `delete-context` forgets it after
  the config file is written.
- Forget the right credential for a context stored without an authentication
  scheme. Cleanup assumed `pat`; on Cloud, where such a context resolves `basic`,
  `config delete-context` removed another context's access token and left the
  real secret behind.

### Skill

- State that contexts on one host and authentication scheme share a stored
  secret, and how `config delete-context` and `auth logout` treat it. Bump the
  companion Skill to `0.18.3`.

## [0.24.0] - 2026-09-24

### Added

- Add `auth reuse` to verify and associate an existing matching login with a team
  context without another login or copying secrets; include dry-run and explicit
  source selection for ambiguous identities.

## [0.23.0] - 2026-09-23

### Added

- Support Data Center `pr request-changes` and its `needs-work` aliases through
  the authenticated user's participant status. Share identity resolution and
  request construction between dry runs and execution.

### Skill

- Organize review around verified source/base commits, isolated worktrees,
  dependency-aware delegation, evidence, and one verdict table. Distinguish
  confirmed defects, current human Needs Work holds, incomplete coverage, and
  approval; verify automated feedback independently and allow non-blocking nits.
- Refresh commits and reviewer states before publication, preserve action scope,
  and reconcile existing or uncertain votes. Read Cloud votes from participants.
- Keep single-PR review concise, load batch guidance when needed, and enforce
  Skill context budgets. Expand offline workflow cases and publish Skill `0.18.1`.

### Fixed

- Preserve approvals when withdrawing Data Center change requests. Require a
  confirmed Needs Work vote in both preview and execution; return
  `PR_NO_CHANGE_REQUEST` without writing for other, missing, or conflicting states.
- Preserve NDJSON continuation on stderr as `_notice.pagination`, including
  projected and empty filtered pages. Keep stdout item-only and JSON envelopes
  unchanged; omit notices for completed pages and `--all` results.

## [0.22.0] - 2026-09-21

### Skill

- Include significant maintainability problems in default PR review alongside
  functional defects, with concrete evidence, maintenance impact, and a minimal
  correction. Check exploration residue, misleading comments, repeated policy,
  unnecessary layers, unsupported fallbacks, and ineffective tests in context.
- Define where current constraints, API contracts, PR rationale, and lasting
  design decisions belong. Remove development diaries without relocating them
  into PR descriptions, while preserving useful compatibility and algorithm notes.
- Keep PR creation lightweight: give one incidental quality reminder only when
  existing context warrants it, without extra review, edits, or submission gates.
  Add offline behavior cases and bump the companion Skill to `0.16.0`.

## [0.21.1] - 2026-09-21

### Skill

- Explain Data Center PAT scope versus account rights and distinguish server
  rejections, local read-only mode, and host credential failures. Guide authorized
  PR actions through an existing browser session when available, with identity
  checks and state reconciliation before retrying.
- Make clean approvals explicitly comment-free and group repeated manifestations
  of one defect into one finding. Keep batch approvals limited to reviewed,
  authorized targets. Bump the companion Skill to `0.15.1`.

### Fixed

- Stop recommending decline as a fallback for Data Center request-changes;
  declining closes the PR rather than casting a needs-work vote.
- Share the decline request builder between preview and execution. Data Center
  dry runs now include the current PR version, and `--message` reaches its
  optional decline comment instead of being silently discarded.

## [0.21.0] - 2026-09-18

### Skill

- Give PR creation a deterministic preparation sequence: derive the repository
  from the git remote, take the source from the current branch, check
  `pr list --source <branch>` for an existing PR before opening a second one,
  and confirm the branch is pushed. Read the diffstat before the diff so a large
  change does not pull the whole patch into context.
- Add an optional "change outline" to PR descriptions — one compact structural
  sketch (file tree, call or data flow, schema or endpoint contract, pseudocode,
  key type) for changes whose shape a reviewer would otherwise reconstruct from
  several files. Small changes stay a single paragraph. Bump the companion
  Skill to `0.15.0`.

## [0.20.1] - 2026-09-17

### Skill

- Streamline PR review guidance around verified changes and existing discussion.
  Publish only new, actionable, high-confidence findings by default; add new
  evidence to the original thread and keep routine review reports with the user.
  Reserve PR-level comments for findings without a reasonable code anchor or
  explicitly requested summaries; completing a review need not leave a comment.
  Bump the companion Skill to `0.14.3`.

## [0.20.0] - 2026-09-17

### Added

- Add offline `config set-context` with target-specific presets, explicit conflict
  handling, activation, and dry-run; add `--auth-scheme`, `--credential-url`, and
  matching environment variables.
- Add `auth guide` with display-only credential pages, navigation fallbacks, and
  product-aware guidance shared by login, setup wizards, and missing credentials.

### Fixed

- Persist the personal username and authentication scheme after login; verify
  authentication and reject a mismatched service before storing credentials.
- Preserve credential-page metadata and replace configuration files atomically.
- Hide secret input in terminal prompts while retaining the plain setup pipe flow.
- Preserve the default workspace through configuration read/modify/write.

## [0.19.1] - 2026-09-16

### Fixed

- Make the companion-Skill doctor test use both Unix `HOME` and Windows
  `USERPROFILE`, so native Windows CI validates version alignment against the
  isolated test home instead of the runner account.

## [0.19.0] - 2026-09-16

### Added

- Close the CLI/Skill upgrade loop: update notices provide ordered CLI upgrade,
  Skill refresh and agent-reload steps; versioned handshakes detect stale or
  legacy loaded Skills; `skill status` compares loaded, installed and embedded
  versions; and `doctor` reports companion-Skill state without changing its
  connectivity verdict. npm setup text now treats Skill refresh as an explicit
  post-install/post-upgrade step. Skill bumped to `0.14.1`.

## [0.18.0] - 2026-09-16

### Skill

- Guide PR descriptions with a short explanation of the problem and resulting
  behavior, plus review focus only where it helps. Add examples and editing
  guidance that respect repository templates and preserve useful existing text.
  Keep build, formatting, lint, and test checks in the creation workflow and
  report them to the user instead of appending routine results to descriptions.
  Skill bumped to `0.14.0`.

## [0.17.0] - 2026-09-09

### Skill

- **Keep a person in the loop when replying to review feedback.** The Skill now
  requires an agent to classify each thread's root author before drafting a reply
  (the `[[AI]]` attribution marker or an app `author.type` means a machine wrote
  it; anything unclassifiable is a person), and to gate human-authored threads
  behind a per-thread confirmation: state the reason once per session, then quote
  the reviewer's point, show the reasoning, and hand over a labeled draft for the
  author to approve or rewrite. One approval covers one thread; a reply the human
  writes is posted verbatim without the `[AI]` marker. The agent no longer
  resolves a person's thread, batches `comment add --reply-to` across threads, or
  pushes fixes on its own. Bot and agent counterparts keep the lighter path. New
  `references/replying-to-people.md`, wired into `SKILL.md`,
  `responding-to-review-comments.md` (author classification step, an **Author**
  column in the triage table), `commenting.md` › "Replies", and
  `reviewing-locally.md`.
- **The Skill now carries the `## Commands` list its own maintenance rule
  requires.** `SKILL.md` documented workflows but never enumerated the command
  tree, so agents reading the Skill instead of `--help` had no index of what
  exists. Added a verified list of every command group with its primary flags,
  plus the `metadata.cliHelp` frontmatter key every sibling Skill already had.
  Skill bumped to `0.13.0`.

## [0.16.1] - 2026-09-08

### Fixed

- Filtered `pr activity` queries no longer treat Data Center's automatic
  predefined-reviewer comments as human review evidence. The complete
  single-PR timeline marks recognized entries with `system: true`, filtered
  queries omit them by default, and `--include-system` opts back into them.
- `pr list --author` and `--reviewer` now apply the requested user filters
  instead of silently ignoring them. Cloud resolves selectors to stable UUIDs
  and filters server-side. Data Center requires explicit `--all`, scans only
  the named repository using server-provided cursors, then filters locally; a
  paginated invocation fails with `PR_USER_FILTER_REQUIRES_ALL`.

### Known limitations

- `pr inbox` remains scoped to the authenticated user. Bitbucket Data Center's
  dashboard API has no arbitrary-user selector. Repository-scoped discovery is
  available through `pr list --repo ... --author/--reviewer ... --all`, but the
  caller must already know and enumerate each repository. `pr activity --actor
  <user>` therefore cannot discover a complete cross-repository candidate set,
  and the CLI does not emulate this with an unbounded repository scan.

## [0.16.0] - 2026-09-04

### Added

- **Time-bounded review activity for worklog automation.** `pr inbox` accepts
  `--role any` on both flavors and `--closed-since 24h|7d` on Data Center, using
  the dashboard API's native close-time filter instead of paging through every
  historical merged or declined PR. `pr activity` now accepts several PR refs
  or newline-delimited refs from stdin and filters by `--actor`, `--kind`,
  `--since`, or `--from` / `--to`; batch queries require a time bound. Activity
  records include their canonical `pull_request.ref`; `--kind merge|decline`
  matches Cloud state-update records without changing their historical JSON
  shape. Cloud rejects `--closed-since` explicitly because it has no equivalent
  cross-repository close-time filter.

## [0.15.0] - 2026-08-12

### Added

- **Repository forks on Cloud and Data Center.** `repo fork <workspace>/<repo>`
  supports `--into`, `--name`, and `--dry-run`; live forks are blocked by
  read-only mode. Data Center can omit `--into` to use the authenticated user's
  personal project. Cloud requires an explicit destination workspace and also
  requires a new name when source and destination are the same workspace; both
  usage errors point to `workspace list` or a corrected command.
- **Data Center `whoami` now reports the username.** The client reads
  `X-AUSERNAME` from an authenticated REST response, resolves the full user
  record when possible, and returns a structured auth error instead of a
  successful identity-less result when the header is unavailable.

### Changed

- The Data Center `pr request-changes` limitation now reports the remaining
  unimplemented participant-status write path instead of incorrectly claiming
  that the caller's username cannot be resolved.

## [0.14.2] - 2026-08-12

### Added

- **Broader skill install agent matrix.** `skill install` now treats Cursor,
  the shared Agents tree, Gemini CLI, GitHub Copilot, OpenCode, Continue,
  Windsurf, Kilo Code, and Roo Code as first-class targets alongside Claude
  Code, Codex, Grok Build, and Pi (13 agents total). Auto-detection probes
  each product's home and project markers; `--agent` accepts the full id
  list. Installation guides, generated CLI docs, and help text stay in sync.

## [0.14.1] - 2026-08-11

### Added

- **Pi skill install target.** `skill install` now deploys the companion Skill
  for Pi (`--agent pi`) to `~/.pi/agent/skills/<name>` globally and
  `./.pi/skills/<name>` with `--project`. Auto-detection probes `~/.pi` /
  `./.pi` alongside Claude Code, Codex, and Grok Build. Installation guides,
  generated CLI docs, and agent help text list the new target.

## [0.14.0] - 2026-08-11

### Added

- **Grok Build skill install target.** `skill install` now deploys the companion
  Skill for Grok Build (`--agent grok`) to `~/.grok/skills/<name>` globally and
  `./.grok/skills/<name>` with `--project`. Auto-detection probes `~/.grok` /
  `./.grok` alongside Claude Code and Codex. Installation guides, generated CLI
  docs, and agent help text list the new target.

## [0.13.3] - 2026-08-05

### Fixed

- `commit compare` now supports the standard `--limit`, `--cursor`, and `--all`
  pagination flags on both Cloud and Data Center instead of silently stopping
  after the first page. All Data Center list cursors now use the server's
  `nextPageStart` value rather than inferring the next offset from page size,
  so non-contiguous server cursors are preserved and `has_more` stays truthful.
- `pr update` now preserves existing reviewers on Bitbucket Data Center when
  `--reviewer` is omitted. Data Center treats the reviewer field as a complete
  replacement set, so the client now fetches and round-trips the current set
  together with the optimistic-lock version; an explicit `--reviewer` still
  replaces the list as documented.

## [0.13.2] - 2026-08-04

### Fixed

- Pull request output now includes the normalized `ref` accepted by PR write
  commands, so the companion Skill's inbox-to-batch pipelines no longer emit
  `null`. The Skill and `--fields` help now explain that list projections are
  relative to each item, omit the `items.` envelope prefix, and emit nested
  selections as literal dotted keys.

## [0.13.1] - 2026-07-19

### Fixed

- `pr list --state ALL` now returns every state on Cloud and Data Center, and
  `pr inbox --state ALL` now does the same on Cloud. Cloud enumerates
  OPEN/MERGED/DECLINED/SUPERSEDED as repeated `state` params; the Data Center
  repository endpoint receives `state=ALL` natively. Data Center inbox already
  returns every state by omitting `state`, as required by its dashboard API.

## [0.13.0] - 2026-07-16

### Added

- Windows is now exercised on a native CI runner, including the Go test suite,
  PowerShell completion generation, npm platform mapping and the npm launcher.
- Windows credential-file fallback is encrypted with per-user DPAPI. Existing
  plaintext fallback files remain readable and migrate on the next write.

### Changed

- Installation documentation now includes native PowerShell setup, checksum,
  `PATH`, environment-variable and persistent completion examples.
- README and the docs-site footer now list all five sibling CLIs, including
  the new [jira-cli](https://github.com/AngelMsger/jira-cli).
- README now follows the family-canonical section order and gained an
  "Errors and exit codes" section; the npm package README links the
  installation guide; the docs-site "Go deeper" cards now follow the
  family-canonical set (installation, technical design, releasing, Skill).

## [0.12.0] - 2026-07-14

### Added

- Credential-resolution failures now include an optional machine-readable
  `recovery` action for Agent hosts. When the user's home or OS keychain is not
  visible, the CLI requests one retry in host scope; `doctor` also reports a
  per-check `status` and `recovery_scope`.

### Fixed

- Keychain access failures are no longer collapsed into `AUTH_NO_TOKEN` and no
  longer steer sandboxed agents toward re-running `config init`. The CLI now
  distinguishes an inaccessible store from a credential that is missing or not
  visible in the current environment.

## [0.11.0] - 2026-06-29

### Added

- **The CLI now flags which context your commands will hit when several are
  configured.** A config can hold multiple named contexts, but an agent shelling
  out usually has no idea more than one exists — when none is selected
  explicitly it silently uses the saved `current_context` and can query the
  wrong Bitbucket instance. Now, gated on `>1` context (single-context setups see
  nothing): `--help` ends with the active context, the full list, and how it was
  selected; and a real command run emits a structured `_notice` on stderr when
  the active context was chosen implicitly, so the ambiguity is visible before
  results are trusted. The notice self-silences once a context is selected
  explicitly (`--use-context` or `BITBUCKET_CONTEXT`); opt out entirely with
  `BITBUCKET_CLI_NO_CONTEXT_HINT=1`.

## [0.10.1] - 2026-06-28

### Fixed

- **An unknown subcommand of a command group no longer looks like success.** A
  typo such as `config use-contexts` (for `config use-context`) printed the group
  help to stdout and exited `0`, so an agent or script read it as a successful
  no-op. Cobra flags unknown commands only at the root; a nested non-runnable
  group instead falls through to help-and-exit-0. Every command group (`config`,
  `auth`, `repo`, `pr`, `workspace`, `skill`, …) now returns a structured
  `UNKNOWN_COMMAND` usage error on stderr with exit code 2 and a "Did you mean"
  suggestion; a bare group invocation still prints help.

## [0.10.0] - 2026-06-25

### Added

- **The API client is now an importable Go library.** The HTTP client that
  powers the CLI moved out of `internal/` into `pkg/` (`pkg/apiclient`, `pkg/transport` and `pkg/errors`), so external
  Go projects — e.g. a GUI — can import and reuse it: the `Client` interface, the
  `Build` factory, the normalized models and the structured `*errors.CLIError`
  values. See the "Use as a Go library" section in the README. No CLI behavior
  change — a package-path move plus documentation.

## [0.9.6] - 2026-06-25

### Fixed

- **The companion Skill drifted out of sync with the CLI.** The agent-facing
  Skill (`skills/bitbucket/`) — which coding agents read instead of `--help` —
  omitted or misdescribed several shipping capabilities, so agents missed them.
  Corrected: `comment resolve` / `--unresolve` (the Skill wrongly claimed
  resolving threads "stays manual in the UI"); documented the
  `need-work` / `needs-work` aliases for `pr request-changes`, cross-fork
  `pr create --source-repo`, `pr merge --close-source-branch` (emulated on Data
  Center) and its rejection on `pr create` for DC, `repo create` / `repo delete`,
  and the `pr get --scope full|diff|commits|activity` variants. Added an AGENTS.md
  rule requiring the Skill to be updated in lockstep with the CLI. (Skill content
  only — no behavior change.)

## [0.9.5] - 2026-06-24

### Fixed

- **The "update available" notice was suppressed on failed commands.** It was
  emitted from a `PersistentPostRunE`, which cobra runs only after a command
  succeeds — so a command that errored (auth/API failure, a missing `--yes`,
  etc.) never surfaced the notice, even when a newer release existed. It now
  fires from `Execute` after the command runs, on success and failure alike, so
  a failure-heavy (agent) workflow still learns an upgrade is available. The
  stderr-only delivery, the skip list, and the `BITBUCKET_CLI_NO_UPDATE_NOTIFIER`
  opt-out are unchanged.

## [0.9.4] - 2026-06-24

### Added

- **Companion-Skill discovery for agents.** Agents sometimes shell out to this
  CLI without loading the `bitbucket` Skill, bypassing the usage recipes and
  safety guidance it maintains. Three nudges now close that gap: the root
  `--help` carries an `AGENT NOTE` pointing at the Skill; a new
  `bitbucket-cli skill status` reports whether the Skill is loaded (via the
  `BITBUCKET_CLI_SKILL` handshake) and installed, with the single next action;
  and any real command run non-interactively without that handshake prints a
  one-line `{"_notice":{"skill":…}}` hint to **stderr** (stdout stays clean).
  The hint is silent for humans (TTY), self-silences once the Skill sets
  `BITBUCKET_CLI_SKILL=1`, and can be turned off with `BITBUCKET_CLI_NO_SKILL_HINT=1`.
- **Cloud/Data-Center capability registry** (`internal/apiclient/capability.go`).
  Features that differ between flavors (request-changes, close-source-branch,
  cross-fork create) are declared once with a support level + reason; the
  runtime guard, help, and a new parity test all read that single table instead
  of hard-coded inline checks, so an "X-only" claim can no longer drift from
  reality. Backed by parity tests that keep the table complete and snapshot the
  per-flavor create-PR wire payload.

### Fixed

- **`pr update` failed on Bitbucket Data Center (missing optimistic-lock
  version).** DC guards a PR update with a version: the `PUT
  .../pull-requests/{id}` must echo the PR's current `version` or the server
  rejects it (400/409). The builder sent title/description/reviewers without it,
  so every DC `pr update` (e.g. editing a description) failed. It now fetches the
  current version first and includes it, matching how `pr merge` / `pr decline`
  and the comment writers already handle DC's lock. `--dry-run` resolves the
  version too, so the previewed PUT is the real one.
- **Cross-fork `pr create` was impossible on Data Center.** `--source-repo`
  pointed the PR's `fromRef` at the fork only on Cloud; the DC branch hard-coded
  `fromRef.repository` to the target repo and ignored the flag, so a
  fork → upstream PR could not be opened from the CLI. The DC builder now points
  `fromRef` at the fork named by `--source-repo`. Because DC distinguishes a
  cross-fork PR by comparing the from/to repositories, a fork PR also requires an
  explicit `--target` (the upstream destination branch) — omitting it is now a
  clear usage error instead of a malformed request.

### Changed

- **`pr request-changes` gained `need-work` / `needs-work` aliases.** Bitbucket
  Data Center labels this verdict "Needs work" in the UI, so the alias matches
  what reviewers actually call it. `bitbucket-cli pr need-work <ref>` is now
  equivalent to `pr request-changes <ref>` (the same Cloud-only caveat applies).
- **`pr merge --close-source-branch` now works on Data Center.** Cloud deletes
  the source branch atomically via a body flag; DC has no such flag, so the CLI
  used to silently drop the opt-in. It now deletes the source branch after a
  successful DC merge, resolving the (possibly forked) source repository from the
  PR's own `fromRef`. If the merge succeeds but the branch delete fails, the
  merge is reported as done with a distinct `PR_MERGED_BRANCH_KEPT` error so the
  residual cleanup is visible. The flag remains strictly opt-in — nothing is
  deleted unless you pass it. DC has no equivalent at PR *creation*, so
  `pr create --close-source-branch` is now rejected on DC (use it on `pr merge`)
  rather than silently dropped.

### Known limitations

- **`pr request-changes` is still Data Center-only-unimplemented.** DC models a
  "needs work" vote through the participant-status API
  (`PUT .../participants/{userSlug}`), which needs the caller's user slug; the DC
  client has no working whoami yet, so the command returns a clear "not yet
  implemented" error pointing at decline / comment instead. (Was previously
  mislabelled "only available on Bitbucket Cloud".)

## [0.9.3] - 2026-06-18

### Fixed

- **Literal `\n` in comment/PR bodies rendered as `\n` instead of a line
  break.** A shell does not expand `\n` inside double quotes, so
  `comment add --content "para 1\n\npara 2"` sent a literal backslash-n that
  Bitbucket rendered verbatim on one line. The free-text body flags — `comment
  add/update --content`, `pr create/update --description`, `pr decline/merge
  --message`, and `repo --description` — now decode a small escape whitelist
  (`\n`, `\r`, `\t`, `\\`) into the real characters before sending, echoing a
  `{"_notice":{"corrections":[{"kind":"escape",…}]}}` line to **stderr** so the
  rewrite is visible and stdout stays clean. `\\` stays expressible (`\\n` →
  literal `\n`) and any other escape (a regex `\d`, a Windows path) passes
  through untouched; the `--content-file` / `--description-file` flags are read
  verbatim, never decoded, and remain the exact-bytes path.

## [0.9.2] - 2026-06-16

### Fixed

- **Data Center inline comments lost their anchor when read back, and review
  threads were grouped too coarsely.** Two activities-stream bugs on Bitbucket
  Data Center, both follow-ups to the reply fix in 0.9.1:
  - **Anchors.** DC hoists an inline comment's anchor onto the activity
    (`activity.commentAnchor`), a sibling of `comment` — not into
    `comment.anchor`, which is only populated on the single-comment and
    create-comment responses. The activities parser read only the latter, so
    every inline comment came back unanchored and collapsed into the general
    bucket. It now reads `commentAnchor` and applies it to the thread root.
  - **Thread scope.** `pr threads` keyed threads by `{file, line}`, which merged
    every non-inline comment into one "general discussion" thread, so
    `pr threads --comment <id>` returned that whole bucket instead of the one
    discussion. Threads are now one-per-root-comment (matching how Bitbucket
    models a discussion), so `--comment` scopes to exactly that root and its
    replies, and same-line comments stay distinct.

## [0.9.1] - 2026-06-16

### Fixed

- **Data Center replies were invisible to every read command.** A reply posted
  with `comment add --reply-to` returned a real comment id but never showed up
  again — `comment list` and `pr threads` omitted it, and `pr threads --comment
  <id>` failed with `COMMENT_NOT_FOUND` — so an agent could not see its own
  reply and was misled into posting duplicates. Bitbucket Data Center nests a
  comment's replies inside the parent's `comments` array rather than emitting
  them as separate activity entries, and the activity-stream parser only read
  top-level comments. It now walks the full reply tree and stamps each reply's
  `parentId`, so replies surface in listings and thread lookups. Bitbucket Cloud
  (a flat comment list carrying `parent`) was unaffected.

## [0.9.0] - 2026-06-14

### Added

- **Runtime update notice.** Every command — except setup/meta commands like
  `doctor` (which already reports it), `config` and `auth` — now emits a one-line
  `{"_notice":{"update":{…}}}` to **stderr** when a newer release is available,
  backed by a 24h on-disk cache (so at most one command per day touches the
  network, with an ~800ms bound). stdout data is byte-identical; silence it with
  `BITBUCKET_CLI_NO_UPDATE_NOTIFIER=1`.
- **Batch writes.** `pr approve`, `pr decline` and `comment delete` accept
  several references/IDs at once, or a single `-` to read newline-separated items
  from stdin. A single argument behaves exactly as before; with more than one the
  output is an `{items, has_more}` aggregate carrying a per-item `ok`/`error`,
  every item runs even if some fail, and the exit code is non-zero on any failure
  (`--yes` / `--dry-run` apply to the whole batch).
- **`comment resolve` (resolve / reopen a thread).** Mark a PR comment thread
  resolved, or reopen it with `--unresolve` — the `resolved` status surfaced by
  `comment list` / `pr threads` was previously read-only. Works on Bitbucket
  Cloud (dedicated resolve endpoint) and Data Center (comment state), where it is
  also how a task (a BLOCKER-severity comment) is completed or reopened. Bitbucket
  Cloud's separate task objects remain out of scope.
- **Forgiving flag input.** Common argv slips are now corrected before cobra
  parses — camelCase / snake_case flag names (`--userId` → `--user-id`) and a
  flag stuck to its value (`--limit100` → `--limit 100`) — but only when the
  result is a flag the command actually defines, so unknown flags still error as
  usual. Each fix is echoed as a `{"_notice":{"corrections":[…]}}` line on stderr.
- **The skill (0.11.0) now tells reviewing agents to ask the PR author when
  context is missing.** When a gap in intent or background genuinely blocks the
  review, the agent posts a clarifying comment (inline or general, batched,
  AI-attributed), keeps reviewing the unaffected files, defers only the blocked
  items, and on resume checks the thread for the author's reply before
  finishing — instead of guessing or giving up. See
  `references/reviewing-locally.md` › "When you don't understand the PR".

## [0.8.1] - 2026-06-08

### Changed

- **The getting-started banner now prints only at `npm install` (postinstall), not
  on first CLI run.** The first-run banner shipped in 0.8.0 could surface during an
  agent/script invocation (e.g. inside a PTY) and intrude on a command's output, so
  it was removed — the CLI now emits nothing beyond a command's own output. The
  welcome moved to the postinstall script. (Heads-up: npm v7+ hides postinstall
  output by default; run `npm install --foreground-scripts` to see it.)

## [0.8.0] - 2026-06-08

### Fixed

- **Inline comments and `pr diff` now work against Data Center instances that
  return a JSON diff.** Some Bitbucket Data Center deployments serve the PR diff
  endpoint as a JSON hunk model even when the CLI asks for `text/plain`. The diff
  pipeline only understood unified-diff text, so against those servers every
  `comment add --inline` failed with a misleading `INLINE_LINE_NOT_IN_DIFF` /
  "no new-side lines are part of the diff", and `pr diff --line-numbers` printed
  raw JSON. The CLI now parses whichever format the server returns into one
  structured diff model (the segment type gives Data Center the authoritative
  ADDED/REMOVED/CONTEXT classification, retiring the old CONTEXT guess), so inline
  anchors resolve and `pr diff` renders readable text regardless of the wire
  format.
- **A diff the CLI cannot parse now fails as `DIFF_PARSE_FAILED`**, a
  parse/compatibility error carrying a snippet of the response, instead of
  masquerading as a bad inline line number — so an agent stops probing anchors and
  falls back to a general comment.

### Added

- **`pr diff --commentable`** lists, per file, the new-side and old-side line
  numbers that accept an inline comment, so valid `--inline <path>:<line>` anchors
  can be picked up front instead of probed one at a time.
- **First-run getting-started banner (npm).** The first time `bitbucket-cli` runs
  in an interactive terminal, it prints a one-time banner pointing at
  `config init --pretty` and `skill install` plus a couple of everyday commands. It
  writes only to stderr, is shown once (recorded by a marker file), and is skipped
  for non-TTY / CI / agent use, so it never pollutes JSON output or scripted runs.
  (A `postinstall` banner was avoided: npm hides postinstall stdout by default.)

### Skill

- **AI attribution now renders the `[AI]` tag with its brackets visible.** Comments
  are CommonMark, where the previous single-bracket `[AI](url)` has its brackets eaten
  by the link syntax and renders as a plain `AI`. The guidance now uses the
  double-bracket form `[[AI]](url)`, whose link text is literally `[AI]`, so the tag
  renders as a clickable **[AI]** with the brackets intact.
- **The PR-description attribution banner no longer uses the 🤖 emoji.** Its prefix
  is now the plain-ASCII `[AI]` marker. A leading 4-byte emoji could be rejected or
  silently truncated by Data Center databases that aren't `utf8mb4` (e.g. MySQL
  `utf8mb3`), potentially dropping the description body that followed it.
- `commenting.md` corrects the line-number gutter example, documents
  `--commentable`, and adds a fallback rule: when anchoring fails with
  `DIFF_PARSE_FAILED` (a server/format incompatibility, not a bad number), stop
  probing and post a general comment naming `path:line`. `reviewing-locally.md`
  points at the same guidance.
- Skill bumped to `0.9.0`.

## [0.7.0] - 2026-06-05

### Added

- **`pr fetch` / `pr checkout` now fetch the PR's base branch too.** Alongside the
  source ref they bring the PR's destination branch up to date (looked up via the
  API, or `--base <branch>` to override / run offline), so a local review diffs
  against the correct merge-base instead of a stale local branch. The output gains
  `remote`, `source_ref`, `base_branch`, `base_ref`, `base_commit`, and a
  ready-to-run `review_diff` (`git diff <remote>/<base>...<remote>/pr/<id>`).
- **Remote auto-selection.** When `--remote` is not given, the commands prefer an
  `upstream` remote over `origin` (in a fork workflow `upstream` is the canonical
  repo carrying the authoritative base branch and PR refs); pass `--remote` to force
  one.

### Skill

- `reviewing-locally.md` gains a "Reviewing against the right base" section, and the
  decision tree / `pr-workflows.md` now point the agent at the fetched base and the
  `review_diff` instead of diffing against a possibly-stale local branch. Skill
  bumped to `0.8.0`.

## [0.6.0] - 2026-06-05

### Added

- **`pr diff --line-numbers`.** Annotates each diff line with its old/new file
  line numbers in a gutter, so the exact NEW-file line for an inline comment can be
  read off instead of counted from hunk offsets.
- **`comment add --side new|old`.** Selects which diff side the `--inline` line
  refers to (default `new` = post-change); `old` anchors a comment on a removed /
  pre-change line.

### Fixed

- **Inline comments could land on the wrong line.** `comment add --inline
  <path>:<line>` now resolves the line against the file's own diff: it classifies it
  as added / removed / context and emits the correct anchor for both flavors, and
  **errors with the commentable line ranges** when the number isn't on that side
  instead of silently mis-placing the comment. This removes the old/new line-number
  mix-up where a comment meant for new-file line N landed on old-file line N.
- **Data Center inline `lineType` was always `CONTEXT`.** Comments on added or
  removed lines now send `ADDED` / `REMOVED` with the matching `fileType`, so Data
  Center anchors them correctly (added-line comments were previously mis-anchored).

### Changed

- **`auth login` fails fast without a TTY.** Rather than blocking on the secret
  prompt when stdin is not an interactive terminal (a sandboxed agent, CI without a
  PTY), it now returns a structured `AUTH_LOGIN_NEEDS_TTY` error that points at the
  non-interactive paths — run it in a real terminal, or supply `BITBUCKET_*`
  credentials via the environment.
- **`--pretty` clarified as human-only.** The flag help now states it is for
  interactive terminal use and that agents/scripts should omit it, and error
  `next_steps` / hints no longer suggest `config init --pretty` — plain
  `config init` is the non-TTY-safe form.

### Skill

- AI attribution guidance for agent writes: mark AI-authored PR comments (general,
  inline, reply) and PR descriptions with a `[AI](…)` link back to `bitbucket-cli`,
  written in the user's language.
- New "For agents and sandboxes" guidance: reuse the user's existing config and
  credentials, request elevation rather than giving up or re-initializing inside a
  sandbox, and never run interactive `config init` / `auth login` or pass
  `--pretty`.
- Inline-comment guidance rewritten around new-file line numbers: `--inline` line is
  the NEW (post-change) file line; read it from `pr diff --line-numbers`; use
  `--side old` for removed lines; wrong numbers now fail with the commentable ranges.
  Skill bumped to `0.7.0`.

## [0.5.0] - 2026-06-04

### Added

- **Comment resolution & task status.** PR comments now carry `resolved` and
  `task` fields. Cloud derives `resolved` from the comment's `resolution`
  object; Data Center from `state == "RESOLVED"`, and `task` from
  `severity == "BLOCKER"` (Cloud tasks live on a separate endpoint and are not
  surfaced yet). `comment list` gains `--unresolved` and `--tasks` filters.
- **Single-thread targeting on `pr threads`.** `pr threads <ref>` gains
  `--unresolved` (drop resolved threads) and `--comment <id>` (return only the
  thread containing that comment, whether it is the root or a reply; unknown ids
  return a `not_found` error with a discovery hint). Threads now expose a
  `resolved` field mirroring their root comment.

### Skill

- New `responding-to-review-comments.md` reference: a triage workflow for PR
  authors addressing received feedback — start from a specified PR (ref/URL) or a
  single comment id (inbox as discovery fallback), locate the code (local
  checkout preferred for real verification), judge whether the comment is valid,
  propose a fix + verification, and draft a reply. Read-only analysis by default;
  post replies only after confirmation. Wired into `SKILL.md`; skill bumped to
  `0.5.0`.

## [0.4.0] - 2026-05-28

### Changed

- **Default config location moved to `~/.angelmsger/bitbucket/`.** New
  installs and `config init` now write `config.yaml` (and the
  credentials fallback file) under `~/.angelmsger/bitbucket/`, grouping
  every angelmsger CLI under one shared dotfile root. The legacy
  `~/.bitbucket/` directory is still honored — if it has a `config.yaml`
  and the new location does not, the CLI reads and writes there as
  before, so existing installations keep working without a migration
  step. To migrate manually:
  `mkdir -p ~/.angelmsger && mv ~/.bitbucket ~/.angelmsger/bitbucket`.
  Keychain entries are unaffected (the service key has not changed).

## [0.3.0] - 2026-05-27

### Added

- **`--dry-run` on every mutating command.** `bitbucket-cli pr update`,
  `pr approve`, `pr unapprove`, `pr request-changes`, `pr decline`,
  `comment add`, `comment update`, `comment delete`, `branch delete`, and
  `repo delete` now accept `--dry-run` (the existing `pr create`,
  `pr merge`, `branch create`, `repo create` flags are unchanged). Every
  preview goes through a single `Client.DescribeWrite(ctx, op)` path that
  shares the same build helper as the live write, so the previewed HTTP
  request can never diverge from the one that would be sent. Four new
  `DescribeWrite` cases — `DeleteRepoReq`, `RequestChangesReq`,
  `UpdatePRCommentReq`, `DeletePRCommentReq` — round out coverage of the
  full mutating surface.
- **Read-only mode.** A session-level safety switch that blocks every
  mutating client method before any HTTP request is sent, and also gates
  `pr fetch/checkout --exec` (which mutates the local git worktree).
  Enable it via `defaults.read_only: true` in `~/.bitbucket/config.yaml`
  or `BITBUCKET_CLI_READ_ONLY=1` in the environment. Blocked operations
  return a structured `READONLY_BLOCKED` error (`category=permission`,
  exit code 5) whose `next_steps[0]` is `--allow-writes`. The new
  root-level `--allow-writes` persistent flag overrides the posture for
  a single invocation, so
  `BITBUCKET_CLI_READ_ONLY=1 bitbucket-cli --allow-writes pr approve <ref>`
  is the documented escape hatch. `--dry-run` remains usable under
  read-only — `DescribeWrite` sends no HTTP, so the wrapper passes it
  through unchanged. CLI self-configuration (`config init`, `auth login`,
  `skill install`, `file get --output`) is intentionally out of scope.

## [0.2.0] - 2026-05-27

### Features

- `bitbucket-cli user list` / `user get` / `user me` close the
  discoverability gap for `--reviewer` and `--author` identifiers. Cloud
  uses workspace membership (`GET /2.0/workspaces/{ws}/members`, requires
  `--workspace`); Data Center uses the global `/rest/api/1.0/users`
  endpoint and ignores `--workspace`. `--query` filters by display-name
  substring. `user me` is an in-subtree alias for the top-level `whoami`.
- `bitbucket-cli tag list` / `tag get` enumerate repository tags. Tags
  were already silently accepted by any `--ref`-bearing command (`file
  get --ref v1.2.3`, `commit get <hash>`), but the CLI previously had
  no listing path for them. Cloud uses `/2.0/repositories/{ws}/{slug}/refs/tags`;
  DC uses `/rest/api/1.0/projects/{key}/repos/{slug}/tags`.
- `bitbucket-cli workspace list` / `workspace get` enumerate the Bitbucket
  workspaces (Cloud) / projects (Data Center) the current credentials can see
  — the universe of values every other command's `--workspace` flag accepts.
  Error messages that previously told users to "Pass --workspace <name>" now
  also point at `bitbucket-cli workspace list`.
- `bitbucket-cli pr inbox` lists PRs involving the authenticated user across
  repositories. Data Center uses the `/dashboard/pull-requests` endpoint in
  a single call; Bitbucket Cloud uses `/2.0/pullrequests/<uuid>` for
  `--role author` and fans out across the repos under `--workspace` for
  `--role reviewer` / `--role participant` (Cloud has no global reviewer
  index). `--state OPEN | MERGED | DECLINED | ALL` filters the results.

## v0.2.0 — PR review closure with local codebase

Adds the four capabilities a coding agent (Claude Code etc.) needs to drive
end-to-end PR review while also reading a local checkout of the repo.

### New: `file` subtree — browse and read source at any ref

- `bitbucket-cli file list <ws>/<repo> --ref <ref> --path <dir>` lists entries
- `bitbucket-cli file get <ws>/<repo> --ref <ref> --path <file> [--range L1:L2] [--output -|<file>]`
  reads raw file bytes; `--range` slices line range client-side
- `bitbucket-cli file tree <ws>/<repo> --ref <ref> --path <dir> [--depth N]`
  recursively walks the tree

### New: PR file-level operations

- `bitbucket-cli pr files <ref>` — diffstat (per-file path / status /
  added / removed), sorted by churn. Use this before pulling diff payloads
  on large PRs.
- `bitbucket-cli pr diff <ref> --path <file>` — single-file unified diff
- `bitbucket-cli pr threads <ref>` — PR comments regrouped into inline
  threads (by file + anchor), with general discussion in a separate bucket

### New: PR merge readiness aggregation

- `bitbucket-cli pr status <ref>` — single command, single JSON object that
  combines the PR detail, mergeable / conflicts verdict, reviewer states, and
  CI build statuses. Parallel calls under the hood.

### New: PR ↔ local git bridge

- `bitbucket-cli pr fetch <ref>` and `bitbucket-cli pr checkout <ref>` —
  default behaviour is **print-only**: emit the equivalent
  `git fetch refs/pull-requests/<id>/from:refs/remotes/origin/pr/<id>`
  command for the agent / user to run. Pass `--exec` to shell out to `git`
  in the current checkout (CLI verifies it is inside a git worktree first).

### Companion Skill (0.2.0)

- `skills/bitbucket/SKILL.md` description expanded to surface the new
  capabilities for agent triggering.
- New references: `files.md`, `reviewing-locally.md` (the diffstat-first
  review decision tree).
- `pr-workflows.md` updated to put `pr status` and `pr files` ahead of `pr diff`.
- `errors-and-exit-codes.md` notes the `NOT_A_GIT_WORKTREE` failure mode for
  `--exec`.

### Other

- `internal/apiclient/dialect.go` adds path helpers for src / files / raw /
  diffstat / changes / merge / commit statuses.
- `test/mockserver/main.go` extended with DC routes for `/files`, `/raw`,
  `/changes`, `/diff/{path}`, `/merge`, and `/rest/build-status/1.0/commits`.
- `scripts/e2e.sh` covers the 11 new v0.2 commands; **47/47** assertions
  green.

## v0.1.0 — Initial release

PR-centric MVP supporting Bitbucket Cloud (REST 2.0) and Data Center (REST
1.0) behind a flavor-agnostic client. Includes the `repo`, `pr`, `comment`,
`branch`, `commit`, `config`, `auth`, `doctor`, `whoami`, `skill`, `version`
subtrees; layered configuration with keychain-backed auth; structured error
model; and an embedded companion Skill.

[Unreleased]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.33.1...HEAD
[0.33.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.33.0...v0.33.1
[0.33.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.32.0...v0.33.0
[0.32.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.31.0...v0.32.0
[0.31.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.30.1...v0.31.0
[0.30.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.30.0...v0.30.1
[0.30.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.29.0...v0.30.0
[0.29.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.28.0...v0.29.0
[0.28.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.27.1...v0.28.0
[0.27.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.27.0...v0.27.1
[0.27.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.26.0...v0.27.0
[0.26.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.25.1...v0.26.0
[0.25.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.25.0...v0.25.1
[0.25.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.24.2...v0.25.0
[0.24.2]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.24.1...v0.24.2
[0.24.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.24.0...v0.24.1
[0.24.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.23.0...v0.24.0
[0.23.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.22.0...v0.23.0
[0.22.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.21.1...v0.22.0
[0.21.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.21.0...v0.21.1
[0.21.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.20.1...v0.21.0
[0.20.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.20.0...v0.20.1
[0.20.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.19.1...v0.20.0
[0.19.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.19.0...v0.19.1
[0.19.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.18.0...v0.19.0
[0.18.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.17.0...v0.18.0
[0.17.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.16.1...v0.17.0
[0.16.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.16.0...v0.16.1
[0.16.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.15.0...v0.16.0
[0.15.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.14.2...v0.15.0
[0.14.2]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.14.1...v0.14.2
[0.14.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.13.3...v0.14.0
[0.13.3]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.13.2...v0.13.3
[0.13.2]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.13.1...v0.13.2
[0.13.1]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.13.0...v0.13.1
[0.13.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/AngelMsger/bitbucket-cli/compare/v0.11.0...v0.12.0
