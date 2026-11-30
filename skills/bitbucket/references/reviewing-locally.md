# Reviewing a pull request

Review correctness, applicable project rules, and significant maintainability
problems alongside repository/team guidance (where local architecture and style
rules live). Follow [Workflow precedence](../SKILL.md#workflow-precedence):
invariants never bend; default policies yield only to explicit user or
upper-workflow overrides. **A review need not produce a comment or vote.**
Author-side feedback: [Responding to review comments](responding-to-review-comments.md).

## Checklist

1. **Scope and authorization.** Reuse the supplied PR ref/URL; otherwise run a
   bounded `pr inbox` including previously voted PRs for incremental review
   (reserve `--my-vote unvoted` for first-review-only runs; Cloud needs
   `--workspace`). Record separately whether analysis, comments, approval, or
   Needs Work is authorized: "review" alone authorizes a report; "approve if
   ready" does not authorize Needs Work. Reuse existing authorization.
2. **Read context cheaply.** `pr get <ref> --scope full` (description,
   `source`/`destination` branches, commits, repositories, reviewers);
   `pr status <ref>` (merge check, CI, `my_review`; accepts batch refs or `-`);
   `pr files <ref> --all` to budget paths and churn (watch `has_more` if
   unpaged); `pr commits <ref> --all --stat` on large PRs for thematic commits
   and mechanical churn; `pr diff <ref>` (or `--path`; watch stderr
   `_notice.truncated`); `pr threads <ref>` for full discussion including
   resolved threads (`--comment <id>`, `--ai --has-human-reply`, batch refs).
   Read applicable project rules and neighboring code. CI status neither proves
   correctness nor replaces independent review.
3. **Pin revisions.** Record `source.commit`, `destination.branch`, and
   `destination.commit`; review against their merge-base, never a stale local
   default branch. Use a [local checkout](#local-checkout) only when broad
   searches or tests need one.
4. **Verify findings** via [evidence rules](#verify-findings), including
   existing comment claims. Settle uncertainties with callers, contracts, tests,
   history, or requirements; verify mechanical edits with a tool. Cover all
   meaningful changed code before whole-PR approval; a partial review stays a
   partial report. **Never refuse or block a large PR on file count, line count,
   or mechanical churn alone:** follow thematic commits (`pr commits --all
   --stat`) and behavior paths instead; split-PR suggestions are non-blocking
   only and must justify independent verification without broken intermediate
   states. Several PRs or multi-pass splits:
   [Reviewing batches](reviewing-batches.md).
5. **Choose a verdict** from the [verdict table](#choose-a-review-verdict).
6. **Publish** per [publication rules](#decide-what-to-publish), after
   [refreshing revisions and votes](#refresh-execute-and-verify).
7. **Report** to the user: [Report to the user](#report-to-the-user).

## Local checkout

Reuse matching clones; record root, remotes, branch, HEAD, staged and untracked
changes.

- **Verified remote selection.** `pr fetch` / `pr checkout` verify normalized
  `git remote -v` URLs against the destination repo and host, preferring
  `upstream` over `origin` and failing mismatched or fork-only checkouts with
  `GIT_REMOTE_MISMATCH`. Override mirrors/SSH aliases only with `--remote` +
  `--force-remote`.
- **Fetch without switching.** Preview, then fetch when local writes are allowed:

  ```sh
  bitbucket-cli pr fetch <ref> --fields remote,source_ref,base_ref
  bitbucket-cli pr fetch <ref> --exec
  ```

  Resolve `source_ref` and `base_ref` to commit IDs and compare both with
  refreshed PR metadata; an old `pr/<id>` branch or `base_commit` alone does not
  prove what fetch obtained.
- **Preserve user workspace.** Reuse an existing tree only when clean, at the
  verified source commit, and checks will not disturb user work; otherwise
  create a detached worktree at that commit. Never stash, reset, clean, force
  checkout, or move user branches. Reserve `pr checkout --exec` for explicitly
  authorized checkouts.
- **Remote read-only fallback.** Read-only posture blocks `pr fetch/checkout
  --exec`, and an explicit no-local-write scope rules out worktrees and Git
  bypasses. Use remote diffs and `file get` — for cross-fork PRs, read source
  files from `source.repository` (`file get <source.repository> --ref
  <source.commit>`). When `pr diff` emits `_notice.truncated: true`, fetch
  affected paths with `pr diff --path` or reconstruct the truncated old side
  against the `merge-base` rather than guessing. If pagination (`has_more`) or
  truncation prevents full coverage, emit a **partial report only** — never
  Approve or recommend Approve.

### Diff against the right base

Destinations may be release branches or other PRs; use `--base` only for an
intended override and report that scope. On shallow history or non-unique
merge-base, fetch missing history when allowed or use the server diff and state
the limitation; never silently substitute another base. With verified
`source_ref`, `base_ref`, and a fresh `review_dir`:

```sh
source_commit=$(git rev-parse --verify "${source_ref}^{commit}")
destination_commit=$(git rev-parse --verify "${base_ref}^{commit}")
merge_base=$(git merge-base "$destination_commit" "$source_commit")
git diff "$merge_base" "$source_commit" --
git worktree add --detach "$review_dir" "$source_commit"
```

Stop on failure (`git diff "$merge_base" "$source_commit"` equals
`destination_commit...source_commit`; `review_diff` uses mutable refs, so
delegate pinned IDs). Check relevant destination-only contract changes
separately; approval does not assert merge readiness. Test the verified source.
Preserve artifacts before removing only review-created clean worktrees; report
retained trees, never force-remove user work.

## Verify findings

A publishable finding identifies a problem introduced or materially worsened by
the PR, backed by current code, a verified contract, or a project rule, with a
minimal correction preserving required behavior. Material project-rule
violations block without a runtime failure: cite the rule, not personal
preference. Passing tests cannot waive these checks.

- **Target branch vs. released contract.** `destination.branch` (`dev`,
  `feature/*`, or unreleased `main`) is not automatically a shipped production
  baseline. Before blocking on a breaking change, verify via release tags,
  published versions, or deployment records that the contract actually shipped;
  changes confined to dev branches or cross-branch dev integration are not
  production-compatibility blockers (shipped supported contracts remain valid
  baselines).
- **Documented risks, incremental attribution, and real impact.** Disclosed
  risks or design choices are not accepted exceptions by themselves — verify
  their scope and authorization (e.g. an accepted ADR within its scope). Apply
  **incremental attribution** (before vs. after): if unchanged legacy or shared
  code already has the behavior and this PR does not commit to fixing it, do not
  vote Needs Work unless the PR adds callers, widens triggers, or worsens
  impact. Weigh **consequence, recovery path, and fix soundness**: consider
  source-data preservation, rebuildable copies, brief async windows, and
  internal-tool scope; never propose non-atomic check-then-act pseudo-fixes;
  hold the line strictly on real authz bypass, financial mispayment, or
  irreversible source-data loss.
- **Functional defects and direct blockers.** Defect reproductions must trace to
  a real external/business entry point, an upstream writer's data invariant, or
  a released contract — fabricating an impossible internal object by bypassing
  boundaries in a unit test is not a valid defect. Two direct blockers need no
  runtime business entry-point trigger: (1) mandatory repo merge prerequisites
  (build, typecheck, generated-artifact parity); (2) real committed
  credentials/secrets — distinguish real secrets from test placeholders using
  format, context, and non-secret evidence only, and **never probe others'
  credentials online to verify validity**.
- **Maintainability problems** need a significant, avoidable burden (misleading
  future edits, duplicated policy across files, obscured control flow). Explain
  the burden and what simplification must preserve; do not invent a runtime
  failure to justify a code-health finding, and rank by actual impact.

Assess the final artifact regardless of authorship; describe problems rather
than guessing AI authorship. Keep speculative concerns, unruled style
preferences, and unrelated pre-existing defects out of default feedback. On
incomplete evidence, investigate further or report uncertainty to the user;
never post a suspicion as a PR question.

### Maintainability cues

Investigation cues, not automatic findings:

- **Exploration residue:** abandoned approaches, debug paths, obsolete TODOs,
  attempt diaries. Keep current-constraint or shipped-version notes.
- **Comment noise or drift:** obvious narration, repetition hiding constraints,
  claims about deleted code. Apply
  [information placement](#place-information-for-its-reader) first.
- **Repeated policy or needless divergence:** compare with existing helpers and
  conventions; confirm contracts allow reuse and name every file that would
  change together.
- **Unneeded abstraction:** trace real consumers; one production implementation
  can still serve a test or extension boundary.
- **Unsupported defensive paths:** verify input guarantees and error contracts;
  keep trust-boundary validation and distinguish failure-hiding fallbacks from
  useful recovery.
- **Ineffective tests or incidental expansion:** verify what production behavior
  a test exercises and what regression assertions catch; check added docs,
  wrappers, and config serve the change.

Length, novelty, or absent diff callers alone prove nothing. Check necessity;
never extend an accepted exception to unrelated code.

## Place information for its reader

Ask what valid information a maintainer would lose by removing a comment and
whether code already communicates it:

| Information | Destination |
| --- | --- |
| Local invariants, protocol limits, compatibility reasons, or subtle edit boundaries | Concise code comment; link detailed background when useful. |
| API purpose, inputs, outputs, errors, and usage contracts | API docs or doc comments. |
| Problem solved, final behavior, tradeoffs, migration effects | PR description ([Writing PR descriptions](writing-pr-descriptions.md)). |
| Lasting architectural decisions and significant cross-module alternatives | Design doc or ADR, linked from code and PR. |
| Intermediate attempts with no remaining maintenance value | Remove; never relocate the development diary elsewhere. |

If A and B were abandoned before C, remove that chronology but keep the
constraint requiring C (e.g. following a next-page cursor on an empty page).
Supported-release compatibility history, incident lessons, needed algorithm
explanations, license notices, tool directives, and required API docs stay.

## Missing intent or context

If a gap still blocks judgment after checking description, discussion, code,
history, and requirements, report the uncertainty and a concise question to the
user and keep reviewing unaffected changes; a context gap is not a defect. Raise
it on the PR only when asked: anchor to code, reuse a thread, apply the
human-reply gate, and do not poll unless requested. On resuming, incorporate the
answer and revalidate without posting an acknowledgment.

## Choose a review verdict

Separate **confidence** (evidence strength) from **impact** (whether an issue
must block). High confidence requires verified source/base identity, full
coverage of changed behavior and contracts, risk-appropriate verification, and
no material open question. Assess behavior and project acceptability separately;
test counts, worker verdicts, and peer approvals establish neither; never invent
scores.

**Discussion and votes.** Verify comments against current code and contracts
regardless of authorship; classify claims as confirmed, non-blocking, disproved,
fixed, or uncertain (model branding and repeated agreement are not evidence).
Read current votes from `participants[].state` on Cloud and both
`reviewers[].state` and `participants[].state` on Data Center, matching by
stable identity (Cloud `reviewers` omits votes). Votes are `approved`,
`changes_requested` (Cloud), or `needs_work` (DC). Older approvals do not cover
new changes; withdrawn requests are not blockers. If authorship or state is
unclear, make a bounded read and withhold dependent votes. Uncertain authorship
counts as human for the reply gate, not proof of a human vote.

Apply in order, within action scope:

| Evidence | Verdict |
| --- | --- |
| Verified defect, material project-rule violation, or significant maintenance burden | **Needs Work.** Cite concrete trigger/impact or burden; existing comments may already hold evidence. |
| Another verified human reviewer currently has Needs Work | **Needs Work as a collaboration hold.** Inspect and confirm their reasoning; never counter-approve an active human block. If missing, disputed, or disproved, report that distinction instead of inventing a defect or claiming agreement. |
| No verified blocker or active human hold, but coverage, revision identity, or a material question remains open | **No vote yet.** Continue bounded investigation or report the precise gap. Uncertainty is neither approval nor technical Needs Work. |
| Sufficient current evidence supports acceptance; no blocker or active human hold remains | **Approve.** Other approvals corroborate but are not required. Minor non-blocking suggestions may remain. |

Collaboration hold is an overridable default policy (e.g. withhold vote), not
proof of a defect: it follows an active human vote only (never old events,
unresolved comments, or unverified bot votes) and re-evaluates when that human
changes their vote. Keep it distinct from technical findings in the report.
Approve for demonstrated acceptability, not perfection; another reviewer cannot
waive a real defect or cover unreviewed code, and relevant unresolved CI
failures can prevent confidence.

## Decide what to publish

Publish only new, actionable, high-confidence findings when commenting is
authorized. Compare against full discussion (including resolved threads) by root
issue; combine manifestations of one root cause at the best anchor and name
other locations there.

| Situation | Action |
| --- | --- |
| New verified issue with reasonable code anchor | One inline comment at the relevant line. |
| Existing issue, no new evidence | Default: no duplicate comment (upper workflows may require confirming adopted blockers). Justified Needs Work may still apply. |
| Existing issue, new evidence | Reply in original thread (subject to human-reply gate); do not duplicate. |
| New verified issue without reasonable anchor | One concise PR-level finding naming affected locations. |
| User explicitly requests PR summary | Publish, distinguishing findings, coverage limits, and any collaboration hold. |
| No publishable findings | No comment. Independently justified, authorized vote may proceed. |

Completion records, passing summaries, test procedures, environment limits, and
disputed holds belong in the user report; never comment just to record review.
Failed inline writes do not make an issue unanchorable: use
[anchor recovery](commenting.md#inline-line-anchored-comments).

## Refresh, execute, and verify

Immediately before any comment or vote, refresh everything the decision depends on:

```sh
bitbucket-cli pr get <ref> --scope full \
  --fields source.commit,destination.branch,destination.commit,description,reviewers,participants
bitbucket-cli pr threads <ref>
```

Revalidate moved `source.commit`, retargeted `destination.branch`, updated
`destination.commit`, changed descriptions, and affected anchors/coverage. In
`pr threads`, check not only new comment IDs but also edits (`edited`/`version`),
deleted comments, and `task`/`resolved` state flips on existing comments before
deciding; do not repeat unaffected review. A dry run locks nothing.

For replies, classify authorship and apply
[Replying to people](replying-to-people.md) — including human replies in
agent-started threads, offline-waiver isolation, and
[shared-account vote ownership](replying-to-people.md#vote-ownership-on-shared-accounts)
before flipping or withdrawing any active vote. Keep AI attribution on
agent-written text ([Commenting](commenting.md)).

For multi-comment reviews, thread resolutions, or vote changes/withdrawals,
prefer `pr review <ref> --expected-source-commit <sha>
--expected-destination-branch <branch> --verdict <verdict> --input <file|->`
(`--dry-run` previews all planned requests): it checks source commit,
destination branch/commit (`PR_TARGET_MOVED`), inline anchors, resolution plans,
and DC withdrawal guards before writing, rechecks before voting, and emits
`posted_comments`/`resolved_comments` with `vote_applied: false` on partial
failure. Otherwise preview with `--dry-run`, honor
[read-only mode](safety-modes.md), execute once, and verify state. Never repeat
a current vote; approval needs no companion comment, and decline is never Needs
Work ([vote commands](pr-workflows.md#reviewing)). On failures or uncertain
writes, follow [PR permissions and recovery](pr-permissions.md) and reconcile
before retrying. Batch approvals only after each target independently passes
review and authorization.

## Report to the user

Lead with findings or a scoped no-findings conclusion. Include decisive
references, source/base, coverage gaps, checks and limits. Separate
collaboration holds from defects, and verified writes from existing state,
proposals, skipped duplicates, and blockers. Link publications; keep the report
here unless publication is requested.
