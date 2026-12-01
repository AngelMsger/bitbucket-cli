# Reviewing several or large pull requests

Use this reference when the request covers more than one PR, or one PR is too
large for a single pass. Every rule in [Reviewing a pull request](reviewing-locally.md)
still applies to each PR: separate findings, coverage record, verdict, and
publication decision per PR.

## Prune and batch-read first

For incremental review, list open inbox PRs **including** previously voted PRs
(reserve `pr inbox --my-vote unvoted` for explicit first-review-only runs, or
you will miss fixes pushed after a prior Needs Work vote). Inspect `my_vote`,
`source.commit`, and `updated_at`, and pipe candidate refs into batch reads
instead of looping per PR:

```sh
bitbucket-cli pr inbox --role reviewer --fields ref \
  | jq -r '.items[].ref' \
  | bitbucket-cli pr status - --format json
```

Use each item's `my_review` and `pr.comment_count` before fetching full threads
or diffs:

- **`last_reviewed_commit` vs `source.commit`** (Data Center): exact SHA match
  checks whether new commits were pushed since your vote.
- **`my_threads_replied_after_vote`**: traverses the complete nested reply tree
  for non-self additions or edits after `voted_at` in threads you started or
  joined.
- **`my_comment_count`** counts comments by the authenticated account. Zero
  rules out an existing comment from that account. With a positive count,
  inspect the relevant thread before attributing a rationale to its vote.
- **`pr.comment_count`**: explicit `0` means confirmed zero comments (safe to
  skip thread reads); omitted means unknown (do not skip).

Skip a previously voted PR only when `updated_after_my_vote` is explicitly
`false` **and** `my_threads_replied_after_vote` is explicitly `false` (treat
omitted/unknown on either field — including older CLIs that lacked nested DC
reply traversal — as needing inspection). Remember remaining pruning limits:
deleted comments, timestamp-less `task`/`resolved` state flips, and
`destination.branch` retargets or destination-commit advances are not guaranteed
to flip `updated_after_my_vote`, so check `pr.destination` and run fresh reads
before any write. Batch `pr get -` or `pr threads -` for remaining targets.

## Group by verified dependencies

Group PRs only by evidence: stacked source/target branches, shared commits, a
changed producer/consumer contract, or an explicit linked requirement. Same
author or a similar title is not a dependency. Review a stack in dependency
order against each PR's actual target (`pr get <ref> --scope full` shows
`destination.branch`), assess combined compatibility, and keep one verdict per
PR. A defect in one PR does not automatically block a related PR.

When reviewing a multi-day PR series by the same author, check recent merged PRs
and their settled discussions before repeating earlier design tradeoffs:

```sh
bitbucket-cli pr list --repo <ws>/<repo> --author <user> \
  --state MERGED --updated-since 7d --all
```

On Data Center, the time bound stops the scan once older PRs are reached.
Omit `--all` for a single page and follow `next` even when a filtered page
is empty. Use a fixed timestamp to keep the same window between invocations.

## Delegate when it pays

When delegation is available and allowed, assign independent PRs or dependency
groups to subagents. Keep a tightly coupled group with one owner; split a large
PR by coherent component, thematic commit (`pr commits <ref> --all --stat`), or
risk, with the coordinator owning cross-component interactions. Avoid one agent
per file and avoid several agents repeating the full review. Without delegation,
use the same grouping sequentially.

Give each worker:

- the PR refs, pinned `source.commit`, `destination.branch`,
  `destination.commit`, and merge-base;
- verified repository or worktree paths (`pr fetch` shares refs across
  worktrees, so the coordinator serializes fetches and workers use pinned
  commits and separate worktrees when tests or tools write files);
- the intended behavior, assigned coverage, and relevant discussion.

Workers return evidence, locations, checks run, uncertainty, and the coverage
they actually completed. They do not post comments, change votes, or switch
shared branches.

## Coordinate before publishing

The coordinator reconciles conflicting findings, checks dependency boundaries
and uncovered code, deduplicates issues across PRs, refreshes revisions and
reviewer states, and owns every publication. Agreement between agents is not
additional evidence. Report each PR's coverage, dependency implications,
verdict with its reason, and the action actually taken.
