# Agent Guide

<!-- fx:begin workspace-context -->
## Workspace context

This repository is a CLI member of the agent-clis family.
Canonical workspace hub: [agent-clis-workspace](https://github.com/AngelMsger/agent-clis-workspace).

If no parent workspace `AGENTS.md` (marked `fx:derived`) is active in this session, discover workspace rules in order:

1. **Sibling hub checkout** (cloud or multi-repo workspace): if `agent-clis-workspace` is mounted alongside this repository (for example `../agent-clis-workspace`), read `AGENTS.md`, `docs/agent-facing-cli-best-practices.md`, `docs/building-an-agent-facing-cli.md` directly from it. If mounted under another name, identify the hub by its Git remote.
2. **Bundled dependency contract** (offline standalone fallback): resolve `agent-cli-kit` (`go list -m -f '{{.Dir}}' github.com/angelmsger/agent-cli-kit`) and read `docs/cli-contract.md` if present. If the pinned version or local cache lacks that file, continue to the next step.
3. **Remote hub or standalone guardrail**: if the local rules are unavailable and network or code-host access is available, consult [agent-clis-workspace](https://github.com/AngelMsger/agent-clis-workspace) (`AGENTS.md`, `docs/agent-facing-cli-best-practices.md`, `docs/building-an-agent-facing-cli.md`) before changing cross-repository contracts; when working offline without sibling repositories, report any unverified cross-repository alignment scope in the handoff.

Standalone invariants:
- Keep maintained documentation, code comments, and commits in English.
- Fix shared kit packages in agent-cli-kit rather than local copies or go.mod replace directives.
- Preserve family stdout/stderr separation, list and error envelopes, exit codes, --dry-run, read-only posture, and Skill sync contracts.
<!-- fx:end workspace-context -->

This file orients coding agents (Claude Code and others) working in this
repository. It is intentionally short — the real guidance lives elsewhere.

## Start here

1. Read [`CONTRIBUTING.md`](CONTRIBUTING.md) first. It covers the project
   structure, the build/test/lint commands, coding and testing conventions, and
   the commit/PR expectations every change must follow.

2. Then read, **only as the task needs them**, the documents under
   [`docs/`](docs/):

   - [`docs/technical-design.md`](docs/technical-design.md) — architecture, the
     package layout, the API-client/flavor abstraction, the config
     and error models, and the rendering pipeline. Read before changing core
     behavior.
   - [`docs/installation.md`](docs/installation.md) — install methods, shell
     completion, and the companion Skill. Read for distribution/UX changes.
   - [`docs/releasing.md`](docs/releasing.md) — versioning, the changelog step,
     tagging, and the release/CI workflows. Read before cutting a release or
     touching `.github/workflows/`.

Pull in a document when the task touches its area; do not read all of `docs/`
up front.

## Ground rules

- Run `make test` and `make e2e` before claiming a change is complete.
- Keep commits scoped to one logical change; follow the commit and PR
  conventions in `CONTRIBUTING.md`.
- Keep PR writing guidance in
  [Writing PR descriptions](skills/bitbucket/references/writing-pr-descriptions.md).
  Link to that source from creation and update workflows; keep repository checks
  in the creation workflow rather than adding routine results to descriptions.
- Keep AI attribution rules in the companion
  [Skill entrypoint](skills/bitbucket/SKILL.md#ai-attribution-agent-writes).
  Link from writing workflows and keep their examples aligned.
- Keep PR review scope, revision/worktree safety, evidence, verdict,
  information-placement, and publication rules in
  [Reviewing a pull request](skills/bitbucket/references/reviewing-locally.md),
  and multi-PR grouping and delegation in
  [Reviewing batches](skills/bitbucket/references/reviewing-batches.md). Bind
  each step to tested output fields, including Cloud participant votes. Guard
  Data Center withdrawal against other states in both preview and execution.
  Route review and commenting workflows there; examples must not imply that
  completing a review requires a
  comment, approval, or merge. Keep project-rule evidence and accepted exceptions
  in that workflow, but leave concrete architecture/style rules in repository or
  team guidance; green tests do not waive them. Design rationale belongs in
  `docs/technical-design.md`, not in the Skill.
- Keep the Skill within `scripts/skill-budget.sh` (run by `make e2e`). Raise a
  budget only with a reason recorded in `test/skill-review/validation.md`.
- Validate changes to review decisions with the
  [offline workflow cases](test/skill-review/expectations.md), including reasonable
  comments and abstractions that should be preserved, revision drift, delegated
  coverage, and evidence versus collaboration holds. Keep one verdict table;
  link to it from vote commands and permission recovery rather than introducing
  separate approval heuristics. Keep creation's incidental quality reminder in
  the creation workflow; do not turn it into a review gate.
- Keep PR permission recovery in
  [PR permissions and recovery](skills/bitbucket/references/pr-permissions.md).
  Distinguish token scope, account rights, host credential access and local
  read-only posture. Browser recovery preserves identity, action scope and
  uncertain-write reconciliation. Never suggest decline as an equivalent of
  requesting changes; decline closes the PR.
- Keep HTTP 409 guidance neutral unless the server identifies the cause.
  Preserve the server's message; a closed PR, merge conflict, or existing
  resource must not be relabelled as a version conflict. Test both error shapes.
- Validate PR Markdown bodies (`comment add|update`, `pr create|update|decline`,
  `pr review`) through `apiclient.ValidateMarkdownMentions` (`CapMarkdownMentions`)
  before writes: Data Center requires double-quoted `@"<username>"` so dotted or
  spaced usernames never split onto shorter prefix accounts, Cloud requires
  `@{<account_id>}`, and errors carry `user list` discovery `next_steps`. Keep
  non-mention text fields (PR titles, merge commit messages, repo descriptions)
  exempt.
- Require an explicit non-negative Data Center comment version in previews
  and writes. Exercise a missing version with a composite review and assert
  that the server receives zero writes. Keep explicit zero valid.
- Never commit `.env`, credentials, tokens, or build artifacts.

## Shared packages — agent-cli-kit

Output rendering, argv correction, the update check, the credential store,
credential resolution and the configuration engine come from
[agent-cli-kit](https://github.com/AngelMsger/agent-cli-kit), shared by every
CLI in the family. Fix bugs in those there, not here.

- `pkg/errors` re-exports the shared `CLIError` model and exit-code map (0–11)
  and installs bitbucket-cli's hints (`hints.go`).
- `pkg/transport` re-exports the shared retrying HTTP client with
  bitbucket-cli's User-Agent.
- `internal/config` registers bitbucket-cli's settings, file location and
  wording with the shared config engine (`schema.go`), and keeps the YAML shape
  of `config.yaml`, the Cloud/Data Center rules, the credential guide and the
  init wizard.
- `internal/auth` declares bitbucket-cli's auth schemes and recovery wording,
  maps config onto the shared resolver, and keeps secrets in the shared
  credential store under the `bitbucket-cli` keychain service.
- The Markdown body flags whose literal `\n` escapes are decoded are listed in
  `bodyFlags` (`internal/app/root.go`).

## Cloud / Data Center parity — touch both branches, always

This CLI targets **two backends** (Bitbucket Cloud and Data Center / Server),
and the same concept is reached through different APIs. The recurring bug class
here is a Cloud branch honouring an input that the DC branch silently drops (or
vice versa): a missing optimistic-lock `version`, a `--close-source-branch` that
no-ops, a feature wrongly hard-coded as "Cloud only".

When you touch any read/write path that branches on `c.flavor`:

1. **Handle both branches or consciously diverge.** Every request field set by
   the command must be consumed by *both* flavor branches, or the divergence
   must be declared — see next point. Compiling proves nothing here: a DC branch
   that never reads `req.Foo` is silently wrong.
2. **Declare divergence in one place.** Asymmetric behaviour lives in the
   capability registry (`pkg/apiclient/capability.go`), never as an inline
   `cerrors.New("...only on Cloud")`. The runtime guard, help/docs, and the
   parity test all read that table, so they cannot drift. Add a `Capability`
   row (with a reason) before you write an "X-only" guard.
3. **Add/extend the parity tests** in `pkg/apiclient/capability_test.go`:
   keep the registry complete (both flavors covered) and snapshot the per-flavor
   wire payload (golden) so a one-sided change shows up as a diff in review.
4. **Never write `flavor-only` without a registry entry.** A mislabelled
   "Cloud-only" that the other flavor actually supports is itself the bug.

## Activity evidence — distinguish humans from automation

Keep the unfiltered PR timeline complete, but mark known server-generated
entries with `Activity.System`. Filtered `pr activity` queries exclude those
entries unless `--include-system` is explicit, so automation cannot count a
Bitbucket action attributed to the PR author as a human review. Keep Data
Center classifiers in the API mapping layer and pin native payload templates
with tests; do not scatter text matching through commands.

## Discoverability — no dead-end inputs

**Every non-trivial identifier a command accepts as input must be discoverable
through another command in this CLI.** Examples of inputs covered by this
rule: workspace slugs, repository slugs, branch / tag names, PR IDs, commit
hashes, user identifiers (UUID on Cloud, username on Data Center), comment
IDs, file paths within a ref.

The rule is symmetric: an input is *only* discoverable if (a) the CLI has a
command that lists / searches values of that kind, **and** (b) that listing
command itself is reachable without already knowing some other value the CLI
can't tell you about. A `repo list` that demands a workspace slug is only
useful if `workspace list` also exists.

When you add a command or flag that takes a new kind of input:

1. Walk every parameter the new surface accepts. For each, answer:
   *"Where does the caller (especially an AI agent) get this value?"*
2. If the answer is **another command in this CLI**, you are done.
3. If the answer is **an existing identifier the user already had in hand**
   (e.g. they pasted a Bitbucket URL), that counts too — `pkg/urlref` already
   parses workspace / repo / PR / commit out of URLs.
4. If the answer is **out-of-band** (a web UI, another tool, the API
   directly), that is a gap. Add the missing discovery command in the same
   PR, or surface it as a follow-up issue and document the dead end in
   `CHANGELOG.md` under *Known gaps*.

The same rule applies to error messages. When a command rejects an
invocation for missing a required identifier, the resulting `CLIError`'s
`next_steps` must include the discovery command — see
`pkg/apiclient/repos.go` (`REPO_NO_WORKSPACE`) and
`pkg/apiclient/pulls_inbox.go` (`INBOX_NO_WORKSPACE`) for the canonical
shape: list the discovery command first, then the flag or environment
variable fallback. Errors that say "Pass `--workspace <name>`" without
showing the user how to find a valid `<name>` are defects.

The e2e harness exercises this contract via `assert_err_contains` — error
paths that should include a discovery hint are asserted on (see
`scripts/e2e.sh`'s `repo list hint` check). New "missing input" errors
should grow a matching assertion.

## Data Center pagination — follow the server cursor

Every Data Center paged response must decode `nextPageStart`. When
`isLastPage` is false, expose that value verbatim as the next cursor; never
infer it from `start + limit`, `start + size`, or the number of decoded items.
Bitbucket explicitly allows non-contiguous page starts. Cover paged endpoints
with a fixture whose `nextPageStart` is deliberately non-contiguous so an
offset inference cannot pass accidentally. The Data Center PR changes endpoint
can cap a single page and ignore `start`. Preserve its coverage warning and
Git recovery path even when the list has no continuation.

## Safety modes — `--dry-run` and read-only posture

Two orthogonal protections guard every operation that mutates remote state
*or* local user state (`pr fetch/checkout --exec`):

1. **`--dry-run`** is a per-command flag on every mutating command. It must
   resolve the request via `Client.DescribeWrite(ctx, op)` and emit the
   resulting `WriteRequestPlan{Method, URL, Payload}` instead of sending the
   HTTP request. Use the shared `emitDryRun(s, client, ctx, op)` helper —
   never re-implement the dispatch inline. Every write request type that
   reaches a command must also have a `DescribeWrite` case; the read path
   (build helper) must be the same code path the live write uses so the
   preview cannot drift from the actual request.
2. **Read-only posture** is a session-level switch: `defaults.read_only`
   in the config file, or `BITBUCKET_CLI_READ_ONLY` in the environment.
   When active, `appState.newClient()` wraps the client in
   `apiclient.NewReadOnly(...)`, which returns a structured
   `READONLY_BLOCKED` (`category=permission`) error from every mutating
   method *before* any HTTP request is sent. `--allow-writes` (root
   persistent flag) overrides the posture for one invocation. Local-only
   side effects that mutate user state outside the CLI's own configuration
   — `pr fetch/checkout --exec` shelling out to `git` — MUST also check
   `appState.readOnly()` before executing.

`Client` is the union of `Reader` and `Writer` (`pkg/apiclient/client.go`).
Declare every new method in exactly one of them: anything that can change
remote state goes in `Writer`, never in `Reader`, because the read-only
wrapper delegates `Reader` unchanged. When you add a method to `Writer`:

- Add its blocking override on `readOnlyClient` in
  `pkg/apiclient/readonly.go`; the build fails until you do.
- Add a `DescribeWrite` case (`pkg/apiclient/pulls_write.go`) + a
  `--dry-run` branch on the calling command.
- Add an e2e assertion for both the `--dry-run` happy path and the
  `READONLY_BLOCKED` rejection inside the read-only block of
  `scripts/e2e.sh`, where the mock server's write log must stay empty.
- Add a row to the wrapper's write table in
  `pkg/apiclient/readonly_test.go`; the test fails until you do.

A method added to `Reader` needs a canned answer on `recordingReader` and a
row in the delegation test in the same file, which also fails until it has
one.

`--dry-run` must *not* be blocked by read-only mode — `DescribeWrite` performs
no mutation, but may read the current version or diff to resolve the request.
It is the right tool to inspect a write under a read-only session. It is a
`Reader` method, so the wrapper passes it through.

CLI self-configuration (`config init`, `auth login|logout`, `skill install`,
`file get --output`) is **out of scope** for read-only mode. Read-only
protects the remote service and the user's working tree; it must not block
the CLI from managing its own state.

## Documentation — keep it current

- **Actively maintain the docs.** When a change affects architecture,
  installation, commands, flags, or the release process, update the relevant
  file under [`docs/`](docs/) in the same commit. Stale docs are a defect.
- **This includes the GitHub Pages site.** [`docs/index.html`](docs/index.html)
  is the published landing page (served at
  <https://angelmsger.github.io/bitbucket-cli/>) and
  `.github/workflows/pages.yml` redeploys it on every push to `main` that
  touches `docs/`. When commands, the feature
  list, or install instructions change, update `docs/index.html` to match — do
  not let the landing page drift from the README and the CLI.
- **Keep the companion Skill in sync — it is the agent-facing source of truth.**
  The embedded Skill under [`skills/bitbucket/`](skills/bitbucket/) (`SKILL.md` +
  `references/`) is what coding agents read *instead of* `--help`, so a
  capability the Skill omits effectively does not exist for them. Any new
  command, subcommand, flag, or alias — and any change to flavor-specific
  behavior (Cloud vs Data Center, e.g. a feature that becomes supported,
  emulated, or rejected on one flavor) — must be reflected in the Skill's
  `## Commands` list and the relevant `references/` file in the *same* commit. In
  particular: a flag whose help text points at another command (e.g. "find IDs
  with `user search`") must have that command documented in the Skill; and never
  leave a Skill claim that contradicts the code (e.g. "the CLI does not set
  resolution" when `comment resolve` exists).
- **Execute every Skill pipeline in tests.** A Skill example that pipes output
  into another command is an interface contract: its referenced fields must be
  emitted by the producer, accepted by the consumer, and covered by an e2e
  assertion. Do not validate examples only by checking that their command names
  exist.

## Changelog & versioning — required

- **Actively maintain [`CHANGELOG.md`](CHANGELOG.md).** Whenever a change is
  user-facing (a flag, command, output, behavior, or bug fix), add an entry to
  the `[Unreleased]` section in the same commit — do not leave it for later.
- **If you bump the version, you must tag the commit.** "Bumping the version"
  means renaming `[Unreleased]` in `CHANGELOG.md` to the new version with
  today's date and updating `build/npm/package.json`. The CLI's own version is
  derived from the git tag via `-ldflags`, so a version bump is not real until
  the commit carrying it is tagged:

  ```bash
  git tag vX.Y.Z <commit>
  git push origin vX.Y.Z
  ```

  See [`docs/releasing.md`](docs/releasing.md) for the full release procedure.

## Team setup contract

Keep service presets separate from personal credentials. `config set-context`
must resolve the named destination (including a new one), ignore personal
variables before scheme inference, remain offline and credential-store-free,
and share one merge for dry-run and execution. Preserve other contexts, personal
usernames and shared defaults. Login must persist its identity as well as its
secret and reject a different complete service URL before credential writes.
Use the common acquisition guide in all prompt styles and missing-credential
recovery; never request a guide URL with credentials. Cover a fresh config reload,
conflict/idempotent setup, and partial persistence failures when changing this
flow. The canonical behavior is in the installation guide's team setup section.

## List output and continuation

Keep the shared renderer's NDJSON stdout item-only. After successfully writing
all rows, an incomplete page emits one compact `_notice.pagination` record on
stderr with `next`, `has_more`, and a continuation hint. Preserve the notice for
empty filtered pages and field projections; omit it on completed pages and
stdout failures. Keep JSON envelopes unchanged. `Options.NoticeWriter` controls
the notice destination (nil means stderr), and `Options.NextFlag` controls the
NDJSON hint and table footer (empty means `--cursor`). The renderer is
agent-cli-kit's `output`: cover its edge cases there, and a real CLI cursor
round trip in the mock end-to-end suite.

## Credential reuse

Keep `auth reuse` separate from public service setup. The decision belongs to
agent-cli-kit's `reuse` package; this repository only describes its contexts,
resolves, verifies and writes. Match complete URLs and the known flavor (`auto`
resolved through the detected flavor) before credential access, never replace a
working login automatically, and retain operational failures. A username is an
identity only under `basic`. Verification reuses the `CurrentUser` call and
reports the canonical account (Cloud UUID, Data Center username) for both
flavors; credentials of one account are one login. Never copy secrets, infer
identity from environment variables or activate a context. Cover dry-run,
ambiguity, scope mismatch, concurrent edits, fresh-load credential resolution and
the account on both flavors. Native self-configuration follows the existing
read-only exception.

## Credential cleanup

The keychain account is `<host>:<scheme>`, so contexts on one host with one
scheme share a secret: a team preset and the personal context whose login it
reuses, or two spellings of one URL. Forget a stored secret only through
`forgetUnusedCredential`, after the config write has succeeded, and only when no
remaining context resolves the same account. Resolve a missing scheme as a
request does (basic on Cloud, pat elsewhere) instead of assuming one. `auth
logout` is the explicit exception. Cover a URL edit that keeps the host, a
shared and an unshared deletion, and a context without a scheme; see
`internal/app/config_credentials_test.go`.
