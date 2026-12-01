# Replying to people

A reply appears under the user's name. Help them understand the other person's
point and decide what to say. Apply this protocol when responding to received
feedback or continuing a discussion while reviewing someone else's PR.

## Classify the counterpart and reply chain

Use `pr threads <ref>` (or `pr threads <ref> --ai --has-human-reply`) and
`comment list --pr <ref> --all` (`--ai`, `--actor <user|me>`, `--has-human-reply`),
which expose `is_self`, `is_ai_attributed`, `author_kind` (`human` | `bot` |
`unknown`), `parent_id`, `url`, `version`, `edited`, `task`, and `resolved`.
Check both the root comment and the exact message being answered: a thread
started by an agent often contains nested human replies.

- `is_ai_attributed: true` (the `[[AI]](https://angelmsger.github.io/bitbucket-cli/)`
  marker) identifies agent-written text.
- `author_kind: "bot"` (or a known automation account) identifies automation.
- Treat `author_kind: "unknown"` or uncertain authorship as human. Do not infer
  automation from an account name alone unless its role is known.
- **Verify nested reply chains.** Trace `parent_id` across multi-level threads
  (for example AI → author → another reviewer) to verify which finding,
  scenario, and sub-points each reply actually addresses, and check `edited` /
  `version` for post-reply edits before deciding whether a concern is resolved.

## Human replies

This per-item confirmation gate is the **interactive default**. If the user or
an upper-layer workflow explicitly authorizes automated replies for specific
thread types, follow that explicit boundary (still keeping AI attribution
truthful and never fabricating unverified outcomes).

Otherwise, explain once per session that the reply is posted under the user's
name and that their colleague expects their own judgment. For each proposed
reply, show:

- the person's point in their own words and the relevant code;
- your assessment and decisive evidence;
- any proposed change and verification relevant to that point;
- the concrete reply, clearly labeled as a draft.

Obtain approval for that specific reply and reuse it once given. Do not treat
approval of one reply as permission for other threads. If the user explicitly
chooses bulk replies after the explanation, honor that scope. Post user-written
or rewritten text verbatim without the AI marker; an approved agent draft still
needs attribution.

Do not resolve a human's thread without authorization: resolution asserts that
the concern is handled and also completes the associated task on Data Center.
Code fixes and pushes follow the user's requested scope; permission to reply
does not itself authorize pushing code.

### Isolate offline-waiver claims

When a human replies that a finding was "confirmed offline to ignore" (or
similar) without providing technical refutation or an authorized ADR/exception,
**isolate only that disputed item for human confirmation** — neither
auto-waiving the concern nor arguing repeatedly in the thread. Continue
evaluating and blocking independently on any other verified defects in the PR.

## Vote ownership on shared accounts

When a human and an AI agent share the same Bitbucket account, treat active
votes carefully before flipping (`Needs Work` ↔ `Approve`) or withdrawing them
(`pr unapprove`, `pr request-changes --withdraw`, or
`pr review --verdict withdraw-request-changes|unapprove`):

- **Confirm AI ownership first.** Check `my_review`, `pr threads --actor me`,
  and `pr activity <ref> --actor me` to verify the active vote corresponds to an
  AI-attributed review rather than an independent human review cast under the
  same account.
- **Preserve unclear or human-cast votes.** If ownership is unclear or points to
  a human reviewer on the shared account, keep the current vote untouched and
  escalate the decision to the user instead of overwriting or withdrawing it.
- **Do not re-cast a matching vote.** If the account already holds the target
  vote state, post any required rationale or correction comment without
  re-submitting the same vote.

## Bot and agent replies

Replies to automation do not need per-item human approval. Continue within
existing authorization, keep AI attribution, and report material decisions to
the user. Do not send acknowledgments or repeat an issue merely because a bot
thread permits a reply.

## Publication and write safety

Apply the [review publication rules](reviewing-locally.md#decide-what-to-publish):
an existing issue gets a reply only when there is new evidence or the user
explicitly requests a response. New evidence belongs in the original thread,
including when it was resolved; reopening it is a separate action.

Preview writes and respect [read-only mode](safety-modes.md). A dry run checks
the target and payload; it does not require a second approval for an already
approved reply. Reconcile an uncertain write by reading the thread before
retrying so the same reply is not posted twice.
