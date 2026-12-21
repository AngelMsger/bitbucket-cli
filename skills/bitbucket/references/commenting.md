# Posting PR comments

The `comment` subtree writes pull-request comments. All commands target a PR
identified by `--pr <workspace>/<repo>/<id>` or a PR URL.

## Choose the comment type

For PR review, apply the [publication rules](reviewing-locally.md#decide-what-to-publish)
first. Use an inline comment for a new finding, a reply for new evidence on an
existing issue, and a PR-level comment only for a finding without a reasonable
code anchor or an overall summary the user explicitly asked to publish.

For an authorized PR-level comment, read the prepared body from a file:

```sh
bitbucket-cli comment add --pr myws/myrepo/42 --content-file review.md --dry-run
bitbucket-cli comment add --pr myws/myrepo/42 --content-file review.md
```

The examples below illustrate syntax; they are not instructions to publish at
the end of every review. Include AI attribution on agent-written bodies.

## Multi-line bodies (newlines)

A shell does **not** expand `\n` inside double quotes, so a naive
`--content "para 1\n\npara 2"` would send a literal backslash-n and Bitbucket
would render `para 1\n\npara 2` on one line. To remove that footgun, `--content`
(and the other free-text body flags — `pr create/update --description`,
`pr decline/merge --message`, `repo --description`) **decode a small escape
whitelist** — `\n`, `\r`, `\t`, and `\\` — into the real characters before
sending, echoing a one-line `{"_notice":{"corrections":[{"kind":"escape",…}]}}`
to **stderr** so the rewrite is visible and stdout stays clean:

```sh
bitbucket-cli comment add --pr myws/myrepo/42 --content "para 1\n\npara 2"
# stderr: {"_notice":{"corrections":[{"kind":"escape","flag":"--content","detail":"\\n→newline"}]}}
# posted: two paragraphs, rendered with a real blank line between them
```

`\\` is honored so a **literal** backslash sequence is still expressible
(`\\n` → `\n`), and any other escape — a regex `\d`, a Windows path — passes
through untouched. For exact bytes with **no** decoding at all (e.g. a body that
must keep a literal `\n`), use `--content-file` / `--description-file`; those
flags are read verbatim and never rewritten. You can also keep using a real
shell newline (`$'a\nb'`, a heredoc) — that already contains a newline, so
there's nothing to decode.

## Mentioning users (`@` mentions)

Bitbucket Data Center and Cloud resolve `@` mentions differently, and unquoted
mentions fail silently or notify the wrong person:

- **Data Center — always wrap usernames in double quotes (`@"<username>"`).**
  Use the user's exact `.name` from `bitbucket-cli user list --query <name>`
  (not `.display_name` or `.slug`). Without quotes, Bitbucket splits
  `@Thomas.Zhuang` at punctuation or spaces whenever a shorter prefix user
  (`@Thomas`) exists, mentioning `@Thomas` and leaving `.Zhuang` as plain text.
  Bitbucket strips the quotes when rendering a valid mention.
- **Cloud — use Atlassian account IDs (`@{<account_id>}`).** Look up
  `.items[].account_id` via
  `bitbucket-cli user list --workspace <ws> --query <name>`. Bare `@name` and
  Data Center `@"name"` render as plain text on Cloud without notifying anyone.
- **Avoid shell quote-stripping.** In `sh`/`bash`, `--content "cc @"Thomas.Zhuang""`
  concatenates quoted segments and strips the inner `"` before the CLI runs,
  while `'cc @\"Thomas.Zhuang\"'` sends literal backslashes that break mention
  parsing. Prefer `--content-file`, `--description-file`, or `pr review --input`,
  or single-quote `'cc @"Thomas.Zhuang"'` without escaping `"`.
- **Code tokens vs mentions.** Wrap annotations, decorators, and npm scopes in
  backticks (`` `@Override` ``, `` `@angelmsger/cli` ``) or fenced code blocks,
  or escape a literal `@` as `\@`.

The CLI validates PR Markdown writes (`comment add|update`,
`pr create|update|decline`, `pr review`) before sending requests and exits 2
with `UNQUOTED_MENTION` or `BAD_MENTION_SYNTAX` when a prose `@` mention is
unquoted or uses the wrong flavor's syntax.

```sh
bitbucket-cli user list --query Thomas.Zhuang --fields name,display_name
cat > comment.md <<'EOF'
[[AI]](https://angelmsger.github.io/bitbucket-cli/) cc @"Thomas.Zhuang" — `@Transactional` on the outer method still swallows rollback here.
EOF
bitbucket-cli comment add --pr PROJ/myrepo/42 --content-file comment.md
```

## AI attribution (agent writes)

Follow the [shared attribution rule](../SKILL.md#ai-attribution-agent-writes):
prefix agent-written comments inline on the opening line (not on a separate
line) with `[[AI]](https://angelmsger.github.io/bitbucket-cli/) `. The examples
below show this comment form.

## Inline (line-anchored) comments

Pass `--inline <path>:<line>`. **`<line>` is the line number in the NEW (post-change,
right-hand) file** — the number you'd see in the file *after* the PR is merged. This
is the single most common mistake: a unified diff carries two independent line
counters (old/left from the `@@ -old` side, new/right from the `+new` side), and a
bare number anchored to the wrong counter lands the comment on the wrong line.

```sh
bitbucket-cli comment add --pr myws/myrepo/42 \
  --inline src/server.go:142 \
  --content "[[AI]](https://angelmsger.github.io/bitbucket-cli/) An empty request reaches items[0] and panics; handle empty input before indexing."
```

**Get the number right — read it, don't count it.** Use the line-numbered diff and
copy the value from the **new** (right) gutter. Each line is prefixed with two
right-aligned columns, `old` then `new` (blank where the line is absent on that
side), followed by the original diff line:

```sh
bitbucket-cli pr diff myws/myrepo/42 --path src/server.go --line-numbers
#    old    new   (the diff line follows, with its +/-/space prefix intact)
   141    141  	items := req.Items
          142 +	first := items[0]     ← new-file line 142 (an added line)
   142    143  	return handler(first)
```

Or skip the gutter entirely and ask for the commentable lines directly — this lists,
per file, exactly which new-side and old-side numbers accept an inline comment:

```sh
bitbucket-cli pr diff myws/myrepo/42 --path src/server.go --commentable
# {"path":"src/server.go","new_side":"258-263","old_side":"258-260, 262"}
```

The CLI then **resolves the anchor against that file's diff** and validates it:

- It classifies the line as added / removed / context and sends the correct anchor
  shape for both Cloud (`inline.to` / `inline.from`) and Data Center
  (`fileType` + `lineType`) — you don't pick those. This works whether the server
  returns a unified-diff text or a Data Center JSON hunk model; you never see or
  handle that difference.
- If the number isn't a commentable line on that side, it **fails with the
  commentable ranges** instead of silently mis-placing the comment, e.g.
  `line 261 is not part of the diff for src/server.go on the new side; commentable
  new-side lines: 258-264`. Re-read with `--line-numbers` (or `--commentable`) and
  correct the number.

**When inline anchoring fails — don't keep probing.** Two failure codes need
different responses:

- `INLINE_LINE_NOT_IN_DIFF` with a non-empty `commentable … lines:` range — you used
  the wrong number. Re-read the diff and choose a relevant line in the range;
  do not select an unrelated line merely because it is accepted.
- `DIFF_PARSE_FAILED`, or `INLINE_LINE_NOT_IN_DIFF` whose hint says *no … lines are
  part of the diff* for a file you can plainly see changed — this is a CLI/server
  format incompatibility, **not** a bad number, and retrying other anchors will not
  help. Report the posting limitation to the user and retain the finding with
  its intended `path:line`. A tooling failure does not make a code-specific
  finding PR-wide; do not automatically turn it into a general comment. Apply
  the publication rules above before choosing another destination.

Before posting several inline comments, validate every anchor together with
`bitbucket-cli pr review <ref> --input <file|-> --dry-run` (or `--dry-run` on
each `comment add`) — it resolves every anchor against the diff without sending,
so a bad or unsupported anchor surfaces before any write occurs.

**Commenting on a removed/deleted line** — that line has no new-file number, so anchor
it on the old (left) side with `--side old` and the **old**-gutter number:

```sh
bitbucket-cli comment add --pr myws/myrepo/42 \
  --inline src/legacy.go:88 --side old \
  --content "[[AI]](https://angelmsger.github.io/bitbucket-cli/) Removing this retry makes transient connection resets abort the upload; retain retry handling."
```

`--side` defaults to `new`; you only set `old` for a line that exists solely on the
pre-change side. (`--dry-run` works here too, but note it now fetches the file diff to
resolve the anchor, so it needs network access — it previews the real, resolved
payload.)

## Replies

```sh
bitbucket-cli comment add --pr myws/myrepo/42 \
  --reply-to 9876 \
  --content "[[AI]](https://angelmsger.github.io/bitbucket-cli/) New evidence: the empty-input test reproduces the same panic through the batch endpoint."
```

**Check who you are replying to first.** If comment `9876` or the message you
are answering in that thread was written by a person,
the reply belongs to the human whose name it will carry: draft it, show them the
reviewer's point and your reasoning, and post only that reply once they approve it.
Threads opened by a bot or another agent (recognizable by the `[[AI]](…)` marker or
an app `author.type`) take a lighter path. See `replying-to-people.md`.

## Listing, editing, deleting

```sh
bitbucket-cli comment list   --pr myws/myrepo/42
bitbucket-cli comment update --pr myws/myrepo/42 9876 --content "[[AI]](https://angelmsger.github.io/bitbucket-cli/) Revised: looks good now."
bitbucket-cli comment update --pr myws/myrepo/42 9876 --content-file revised.md   # exact bytes, no escape decoding
bitbucket-cli comment delete --pr myws/myrepo/42 9876 --yes
bitbucket-cli comment delete --pr myws/myrepo/42 9876 9877 9878 --yes   # batch
```

On Data Center, editing, deleting, resolving and reopening a comment require
an explicit version, including zero. If `COMMENT_VERSION_MISSING` appears,
check the comment endpoint before retrying. The corresponding write was
never sent. This check also applies to previews and review resolutions.

Use `--content-file` on `comment update` (just like `comment add`) whenever a
revised comment contains code blocks, backslashes, or literal `\n` sequences so
no escape decoding runs; `--content` and `--content-file` are mutually
exclusive.

`comment delete` accepts several IDs (or a single `-` to read newline-separated
IDs from stdin). With more than one it prints an `{items, has_more}` aggregate
with a per-comment `ok`/`error`, deletes every one even if some fail, and exits
non-zero on any failure. `--yes` / `--dry-run` cover the whole batch.

## Resolution, task & authorship metadata

Each listed comment (`comment list` and `pr threads`) carries triage, reply
tree, and authorship signals projectable via `--fields`:

- `parent_id` — direct parent comment ID for nested replies (omitted on root
  comments).
- `url` — official comment permalink on both Cloud and Data Center.
- `version` and `edited` — server comment version (including `0` on Data
  Center) and whether the comment was edited (`version > 0` or
  `updated_at > created_at`).
- `resolved` — always emitted (`true` / `false`). Cloud derives it from the
  comment's `resolution` object; Data Center from `state == "RESOLVED"`.
- `task` — always emitted (`true` / `false`). `true` for an actionable review
  task (Data Center `severity == "BLOCKER"`). Cloud tasks live on a separate
  endpoint and are not surfaced yet.
- `is_self` — `true` when the comment's author matches the authenticated user
  (omitted when identity cannot be resolved).
- `is_ai_attributed` — `true` when the body begins with the standard
  `[[AI]](...)` attribution marker.
- `author_kind` — `human`, `bot`, or `unknown` derived from the platform's
  `author.type` metadata (never guessed from display names).

Filter comments or threads directly:

```sh
bitbucket-cli comment list --pr myws/myrepo/42 --unresolved              # drop resolved threads
bitbucket-cli comment list --pr myws/myrepo/42 --tasks                   # only actionable tasks
bitbucket-cli comment list --pr myws/myrepo/42 --all --ai --has-human-reply  # AI comments in threads with human replies
bitbucket-cli comment list --pr myws/myrepo/42 --actor me                # comments by me (or a user selector)
bitbucket-cli pr threads myws/myrepo/42 --ai --has-human-reply           # grouped threads with AI + human reply
bitbucket-cli comment list --pr myws/myrepo/42 --fields id,parent_id,url,version,edited,resolved,task,is_self,is_ai_attributed,author_kind
```

`--has-human-reply` needs the current account identity. On `comment list`,
pass `--all` from the first page so roots and replies can be matched across
page boundaries. `pr threads` already reads the full discussion.

`pr threads` supports `--unresolved`, `--comment <id>`, `--ai`, `--actor
<user|me>`, and `--has-human-reply`, making it the recommended entry point for
both triaging *received* feedback (`references/responding-to-review-comments.md`)
and re-reviewing human replies to AI comments.

Set the resolution too, not just read it:

```sh
bitbucket-cli comment resolve   --pr myws/myrepo/42 9876            # mark resolved
bitbucket-cli comment resolve   --pr myws/myrepo/42 9876 --unresolve # reopen
```

On Cloud this hits the dedicated resolve endpoint; on Data Center it sets the
comment's `state`, which is also how a task (a BLOCKER-severity comment) is
completed or reopened. Both honor `--dry-run` and read-only mode.

> Note: this resolves comment *threads* (the `resolved` field). Bitbucket
> Cloud's separate task objects are still not covered.

## Reactions

React with a native emoji instead of posting a reply. A reaction carries the
user's name like a reply does, so add one only when the user asked for it.

```sh
bitbucket-cli comment react 9876 --pr myws/myrepo/42 --emoji thumbsup
bitbucket-cli comment react 9876 --pr myws/myrepo/42 --emoji heart --remove
```

`--emoji` takes the server's short name (`thumbsup`, `heart`, `smile`,
`laughing`; `:thumbsup:` also works), never the emoji character
(`REACTION_BAD_EMOJI`). The CLI cannot list the names; an unknown one returns
the server's HTTP 400 with its reason. Output is
`{comment_id, pr_id, emoji, value?, user?, removed?}`. Support depends on the server:

| Server | Behavior |
|---|---|
| Data Center 7.7+ | any emoticon the server knows |
| Data Center before 7.7 | `thumbsup` only, sent as a like; other emoji fail with `REACTION_EMOJI_UNSUPPORTED` (exit 2) |
| Cloud | no reaction API: `REACTION_UNSUPPORTED` (exit 2); ask before replying in text instead |

`--dry-run` reads the server version and previews the exact endpoint; read-only
mode blocks the write.

Read existing reactions before adding one: on Data Center, each comment in
`comment list`, `pr threads` and `pr activity` carries
`reactions: [{emoji, count, users}]`, omitted when there are none. On servers
before 7.7 a like reads as `thumbsup`. Cloud comments have no `reactions`.

```sh
bitbucket-cli comment list --pr myws/myrepo/42 --fields id,reactions
```

## Cloud vs Data Center

Both flavors are supported. The CLI hides the inline anchor shape difference
(`inline.{path,from,to}` on Cloud, `anchor.{path,line,lineType,fileType}` on
DC): you pass `--inline <path>:<line>` (plus `--side` if needed) and the client
resolves the line against the file's diff, then emits the correct shape —
including Data Center's `lineType` (`ADDED` / `REMOVED` / `CONTEXT`), which it now
derives from the diff rather than always sending `CONTEXT`.
