#!/usr/bin/env bash
# End-to-end test for bitbucket-cli.
#
# Default mode: start an in-repo mock Bitbucket server and run the CLI against
# it, asserting output and exit codes.
#
# Live mode (BITBUCKET_E2E_LIVE=1): additionally run READ-ONLY commands against
# the real server configured in .env. No write commands are issued.
set -uo pipefail

cd "$(dirname "$0")/.."
ROOT="$(pwd)"
BIN="$ROOT/bin/bitbucket-cli"
# Read the Skill version from the embedded SKILL.md so bumping it does not
# silently stale the handshake assertions below.
SKILL_VERSION="$(sed -n 's/^version: *//p' "$ROOT/skills/bitbucket/SKILL.md" | head -1)"
if [ -z "$SKILL_VERSION" ]; then
  echo "could not read version: from skills/bitbucket/SKILL.md" >&2
  exit 1
fi

PASS=0
FAIL=0
pass() { echo "  PASS: $1"; PASS=$((PASS + 1)); }
fail() { echo "  FAIL: $1"; FAIL=$((FAIL + 1)); }

# assert_ok <description> <command...>
assert_ok() {
  local desc="$1"; shift
  if out="$("$@" 2>/dev/null)"; then
    pass "$desc"
  else
    fail "$desc (exit $?)"
  fi
}

# assert_contains <description> <needle> <command...>
assert_contains() {
  local desc="$1" needle="$2"; shift 2
  out="$("$@" 2>/dev/null)"
  if [[ "$out" == *"$needle"* ]]; then
    pass "$desc"
  else
    fail "$desc (output did not contain '$needle')"
  fi
}

# assert_not_contains <description> <needle> <command...>
assert_not_contains() {
  local desc="$1" needle="$2"; shift 2
  out="$("$@" 2>/dev/null)"
  if [[ "$out" != *"$needle"* ]]; then
    pass "$desc"
  else
    fail "$desc (output unexpectedly contained '$needle')"
  fi
}

# assert_err_contains <description> <needle> <command...>  (captures stderr too)
assert_err_contains() {
  local desc="$1" needle="$2"; shift 2
  out="$("$@" 2>&1)"
  if [[ "$out" == *"$needle"* ]]; then
    pass "$desc"
  else
    fail "$desc (combined output did not contain '$needle')"
  fi
}

# assert_exit <description> <expected-code> <command...>
assert_exit() {
  local desc="$1" want="$2"; shift 2
  "$@" >/dev/null 2>&1
  local got=$?
  if [[ "$got" -eq "$want" ]]; then
    pass "$desc"
  else
    fail "$desc (exit $got, want $want)"
  fi
}

echo "==> building bitbucket-cli"
# Pin a release-like version so the update check exercises real comparison.
LDFLAGS="-X github.com/angelmsger/bitbucket-cli/pkg/constants.Version=0.0.1"
go build -ldflags "$LDFLAGS" -o "$BIN" ./cmd/bitbucket-cli || { echo "build failed"; exit 1; }

echo "==> starting mock Bitbucket server"
MOCK_DIR="$(mktemp -d)"
MOCK_LOG="$MOCK_DIR/server.log"
trap '[[ -z "${MOCK_PID:-}" ]] || kill "$MOCK_PID" 2>/dev/null || true; rm -rf "$MOCK_DIR"' EXIT
# Build explicitly so cleanup owns the server PID rather than a go-run wrapper.
go build -o "$MOCK_DIR/mockserver" ./test/mockserver || exit 1
WRITE_LOG="$MOCK_DIR/writes.log"
MOCK_WRITE_LOG="$WRITE_LOG" "$MOCK_DIR/mockserver" >"$MOCK_LOG" 2>/dev/null &
MOCK_PID=$!

MOCK_URL=""
for _ in $(seq 1 50); do
  MOCK_URL="$(head -n1 "$MOCK_LOG" 2>/dev/null)"
  [[ -n "$MOCK_URL" ]] && break
  sleep 0.1
done
if [[ -z "$MOCK_URL" ]]; then
  echo "mock server did not start"; exit 1
fi
echo "    mock server at $MOCK_URL"

export BITBUCKET_SERVER="$MOCK_URL"
export BITBUCKET_FLAVOR="datacenter"
export BITBUCKET_PERSONAL_ACCESS_TOKEN="e2e-token"
export BITBUCKET_DEFAULT_WORKSPACE="PROJ"
# Point the release-update check at the mock server, not the real GitHub API.
export BITBUCKET_RELEASE_API="$MOCK_URL/releases/latest"
TMPCFG="$(mktemp -d)"
CLI=("$BIN" --config "$TMPCFG")

echo "==> mock e2e checks"
if python3 "$ROOT/scripts/e2e-pagination.py" "${CLI[@]}"; then
  pass "NDJSON projected rows, cursor continuation, completion, and --all"
else
  fail "NDJSON pagination contract"
fi
assert_contains  "version"                   "bitbucket-cli"  "${CLI[@]}" version
assert_contains  "doctor healthy"            '"healthy": true' "${CLI[@]}" doctor
assert_contains  "doctor reports update"     '"available": true' "${CLI[@]}" doctor
assert_contains  "doctor reports Skill"      '"companion-skill"' "${CLI[@]}" doctor --no-update-check
assert_contains  "doctor --no-update-check"  '"healthy": true' \
                                             "${CLI[@]}" doctor --no-update-check
assert_contains  "repo list"                 "demo"           "${CLI[@]}" repo list --workspace PROJ
assert_contains  "repo get"                  "demo"           "${CLI[@]}" repo get PROJ/demo
assert_contains  "repo clone-url https"      "bitbucket.example.com/scm" \
                                             "${CLI[@]}" repo clone-url PROJ/demo --protocol https
assert_contains  "repo fork (DC personal default)" '"workspace": "~alice"' \
                                             "${CLI[@]}" repo fork PROJ/demo
assert_contains  "repo fork --into / --name" "demo-fork" \
                                             "${CLI[@]}" repo fork PROJ/demo --into '~alice' --name demo-fork
assert_err_contains "repo fork Cloud requires --into" "workspace list" \
                                             "${CLI[@]}" --flavor cloud repo fork team/repo --dry-run
assert_exit      "repo fork Cloud missing --into -> 2" 2 \
                                             "${CLI[@]}" --flavor cloud repo fork team/repo --dry-run
assert_err_contains "repo fork Cloud same workspace requires --name" "--name" \
                                             "${CLI[@]}" --flavor cloud repo fork team/repo --into team --dry-run
assert_contains  "repo fork Cloud --into dry-run" '"slug": "target"' \
                                             "${CLI[@]}" --flavor cloud repo fork team/repo --into target --dry-run
assert_contains  "pr list"                   "Add login flow" "${CLI[@]}" pr list --repo PROJ/demo
assert_err_contains "pr list DC user filter requires --all" "PR_USER_FILTER_REQUIRES_ALL" \
                                             "${CLI[@]}" pr list --repo PROJ/demo --author alice
assert_contains  "pr list DC --author --all" "Add login flow" "${CLI[@]}" pr list --repo PROJ/demo --author alice --all
assert_not_contains "pr list DC --author filters" "Bob cache change" \
                                             "${CLI[@]}" pr list --repo PROJ/demo --author alice --all
assert_contains  "pr list DC --reviewer --all" "Add login flow" "${CLI[@]}" pr list --repo PROJ/demo --reviewer alice --all
assert_not_contains "pr list DC --reviewer filters" "Bob cache change" \
                                             "${CLI[@]}" pr list --repo PROJ/demo --reviewer alice --all
assert_contains  "pr get summary"            "Add login flow" "${CLI[@]}" pr get PROJ/demo/1
# --verbose logs one line per request (method, URL, status) on stderr: never on
# stdout, which stays data, and never a credential.
VERBOSE_ERR="$MOCK_DIR/verbose.err"
VERBOSE_OUT="$(BITBUCKET_SERVER="http://verbose-user:e2e-url-secret@${MOCK_URL#http://}" "${CLI[@]}" --verbose pr get PROJ/demo/1 2>"$VERBOSE_ERR")"
if grep -Eq '^GET http://verbose-user:xxxxx@[^ ]+ -> 200$' "$VERBOSE_ERR" &&
  [[ "$VERBOSE_OUT" == *"Add login flow"* && "$VERBOSE_OUT" != *" -> 200"* ]] &&
  ! grep -qF 'e2e-url-secret' "$VERBOSE_ERR" &&
  [[ "$VERBOSE_OUT" != *e2e-url-secret* ]] &&
  ! grep -qF "$BITBUCKET_PERSONAL_ACCESS_TOKEN" "$VERBOSE_ERR"; then
  pass "--verbose logs on stderr only and masks the URL password"
else
  fail "--verbose logs on stderr only and masks the URL password"; head -5 "$VERBOSE_ERR"
fi
if "${CLI[@]}" --verbose doctor --no-update-check >/dev/null 2>"$MOCK_DIR/verbose-doctor.err" &&
  grep -Eq '^GET http://[^ ]+ -> 200$' "$MOCK_DIR/verbose-doctor.err"; then
  pass "--verbose doctor logs its requests on stderr"
else
  fail "--verbose doctor logs its requests on stderr"; head -5 "$MOCK_DIR/verbose-doctor.err"
fi
assert_contains  "pr get diff"               "@@ -1 +1 @@"    "${CLI[@]}" pr get PROJ/demo/1 --scope diff
assert_contains  "pr diff command"           "@@ -1 +1 @@"    "${CLI[@]}" pr diff PROJ/demo/1
assert_contains  "pr commits"                "aaaa111"        "${CLI[@]}" pr commits PROJ/demo/1
assert_contains  "pr activity"               "Looks good"     "${CLI[@]}" pr activity PROJ/demo/1
assert_not_contains "pr activity evidence excludes system comments" "predefined branch reviewers" \
                                             "${CLI[@]}" pr activity PROJ/demo/1 --actor me --from 1970-01-01 --to 1970-01-02 --kind comment
assert_contains  "pr activity --include-system" "predefined branch reviewers" \
                                             "${CLI[@]}" pr activity PROJ/demo/1 --actor me --from 1970-01-01 --to 1970-01-02 --kind comment --include-system
assert_contains  "comment list"              "Looks good"     "${CLI[@]}" comment list --pr PROJ/demo/1
assert_contains  "comment add"               "added"          "${CLI[@]}" comment add --pr PROJ/demo/1 --content "added"
assert_contains  "pr approve"                '"approved": true' "${CLI[@]}" pr approve PROJ/demo/1
if python3 - "${CLI[@]}" <<'PY'
import json
import os
import subprocess
import sys

env = dict(os.environ, BITBUCKET_CLI_NO_UPDATE_NOTIFIER="1", BITBUCKET_CLI_NO_SKILL_HINT="1")
result = subprocess.run(sys.argv[1:] + ["pr", "approve", "PROJ/demo/409"], env=env, capture_output=True, text=True, timeout=30)
assert result.returncode == 11, result
assert result.stdout == "", result.stdout
error = json.loads(result.stderr)["error"]
assert error["code"] == "HTTP_Conflict" and error["category"] == "conflict", error
assert error["http_status"] == 409 and error["retryable"] is False, error
assert error["message"] == "Bitbucket returned HTTP 409: The pull request is not open.", error
guidance = error["hint"] + " " + " ".join(error["next_steps"])
assert "version" not in guidance.lower(), error
PY
then
  pass "closed PR approval preserves the server reason without a version-conflict hint"
else
  fail "closed PR approval conflict diagnostics"
fi
assert_contains  "pr unapprove"              '"approved": false' "${CLI[@]}" pr unapprove PROJ/demo/1
assert_contains  "pr request-changes (DC)"    '"requested_changes": true' "${CLI[@]}" pr request-changes PROJ/demo/1
assert_contains  "pr needs-work --withdraw"   '"requested_changes": false' "${CLI[@]}" pr needs-work PROJ/demo/3 --withdraw
assert_err_contains "withdraw preserves approval" "PR_NO_CHANGE_REQUEST" \
                                             "${CLI[@]}" pr request-changes PROJ/demo/4 --withdraw
assert_err_contains "withdraw preview preserves approval" "PR_NO_CHANGE_REQUEST" \
                                             "${CLI[@]}" pr request-changes PROJ/demo/4 --withdraw --dry-run
assert_contains  "Skill Cloud refresh includes votes" '"state": "changes_requested"' \
                                             "${CLI[@]}" --flavor cloud pr get PROJ/demo/1 --scope full --fields source.commit,destination.commit,reviewers,participants
assert_contains  "branch list"               "main"           "${CLI[@]}" branch list --repo PROJ/demo
assert_contains  "commit list"               "aaaa111"        "${CLI[@]}" commit list --repo PROJ/demo
assert_contains  "commit get"                "aaaa111"        "${CLI[@]}" commit get --repo PROJ/demo aaaa111
assert_contains  "commit compare has next"   '"has_more": true' "${CLI[@]}" commit compare --repo PROJ/demo --from main --to dev
assert_contains  "commit compare cursor"     "compare page two" "${CLI[@]}" commit compare --repo PROJ/demo --from main --to dev --cursor 37
assert_contains  "commit compare --all"       "compare page two" "${CLI[@]}" commit compare --repo PROJ/demo --from main --to dev --all
assert_contains  "pr create dry-run"         '"method": "POST"' \
                                             "${CLI[@]}" pr create --repo PROJ/demo --source feature/x --target main --title "X" --dry-run
assert_contains  "pr create default reviewer" '"name": "alice"' \
                                             "${CLI[@]}" pr create --repo PROJ/demo --source feature/x --target main --title "X" --dry-run
assert_not_contains "pr create defaults disabled" '"name": "alice"' \
                                             env BITBUCKET_CLI_SKIP_DEFAULT_REVIEWERS=true "${CLI[@]}" pr create --repo PROJ/demo --source feature/x --target main --title "X" --dry-run
assert_contains  "pr create defaults disabled still previews" '"method": "POST"' \
                                             env BITBUCKET_CLI_SKIP_DEFAULT_REVIEWERS=true "${CLI[@]}" pr create --repo PROJ/demo --source feature/x --target main --title "X" --dry-run
assert_contains  "pr create defaults re-enabled" '"name": "alice"' \
                                             env BITBUCKET_CLI_SKIP_DEFAULT_REVIEWERS=true "${CLI[@]}" pr create --repo PROJ/demo --source feature/x --target main --title "X" --default-reviewers=true --dry-run
assert_contains  "pr create reviewer fallback" '"method": "POST"' \
                                             "${CLI[@]}" pr create --repo PROJ/demo --source feature/defaults-unavailable --target main --title "X" --dry-run
assert_err_contains "pr create reviewer warning" "PR_DEFAULT_REVIEWERS_UNAVAILABLE" \
                                             "${CLI[@]}" pr create --repo PROJ/demo --source feature/defaults-unavailable --target main --title "X" --dry-run
# v0.2 — file browsing + PR review aggregation
assert_contains  "file list"                 "README.md"      "${CLI[@]}" file list PROJ/demo --ref main
assert_contains  "file get full"             "line 1"         "${CLI[@]}" file get PROJ/demo --ref main --path README.md
assert_contains  "file get --range"          "line 2"         "${CLI[@]}" file get PROJ/demo --ref main --path README.md --range 2:3
assert_contains  "file tree"                 "src/server.go"  "${CLI[@]}" file tree PROJ/demo --ref main
assert_contains  "pr files (diffstat)"       "src/server.go"  "${CLI[@]}" pr files PROJ/demo/1
assert_contains  "pr diff --path"            "+new"           "${CLI[@]}" pr diff PROJ/demo/1 --path src/server.go
# PR 2 returns a Data Center JSON hunk model at the diff endpoint (Accept ignored).
# The CLI must render it as readable unified-diff text, annotate it, expose the
# commentable lines, and resolve an inline anchor against it.
assert_contains  "pr diff JSON renders text"   "@@ -10,2 +10,3 @@" "${CLI[@]}" pr diff PROJ/demo/2
assert_not_contains "pr diff JSON not raw"     '"destination"'     "${CLI[@]}" pr diff PROJ/demo/2
assert_contains  "pr diff JSON --line-numbers" "11 +"              "${CLI[@]}" pr diff PROJ/demo/2 --path src/server.go --line-numbers
assert_contains  "pr diff --commentable"       '"new_side"'        "${CLI[@]}" pr diff PROJ/demo/2 --path src/server.go --commentable
assert_contains  "inline anchor on JSON diff"  '"method": "POST"' \
                                             "${CLI[@]}" comment add --pr PROJ/demo/2 --inline src/server.go:11 --content "x" --dry-run
assert_contains  "pr status mergeable=false" '"can_merge": false' "${CLI[@]}" pr status PROJ/demo/1
assert_contains  "pr status has builds"      "SUCCESSFUL"     "${CLI[@]}" pr status PROJ/demo/1
assert_contains  "pr status has my_review"   '"my_review"'    "${CLI[@]}" pr status PROJ/demo/1
assert_contains  "pr status unresolved count" '"unresolved_thread_count": 2' "${CLI[@]}" pr status PROJ/demo/1
assert_contains  "pr threads"                "Looks good"     "${CLI[@]}" pr threads PROJ/demo/1
# v0.4 — comment resolution / task status surfacing + filters
assert_contains      "comment list shows reactions" '"emoji": "white_check_mark"' "${CLI[@]}" comment list --pr PROJ/demo/1
assert_contains      "pr threads shows reactions"   '"emoji": "thumbsup"'         "${CLI[@]}" pr threads PROJ/demo/1
assert_contains      "comment list resolved field" '"resolved": true'  "${CLI[@]}" comment list --pr PROJ/demo/1
assert_contains      "comment list task field"     '"task": true'      "${CLI[@]}" comment list --pr PROJ/demo/1
assert_contains      "comment list is_self field"  '"is_self": true'   "${CLI[@]}" comment list --pr PROJ/demo/1
assert_contains      "comment list is_ai_attributed" '"is_ai_attributed": true' "${CLI[@]}" comment list --pr PROJ/demo/1
assert_contains      "comment list author_kind bot"  '"author_kind": "bot"'     "${CLI[@]}" comment list --pr PROJ/demo/1
assert_contains      "pr threads is_ai_attributed"   '"is_ai_attributed": true' "${CLI[@]}" pr threads PROJ/demo/1
assert_not_contains  "comment list --unresolved drops resolved" "Already fixed" "${CLI[@]}" comment list --pr PROJ/demo/1 --unresolved
assert_contains      "comment list --unresolved keeps open"     "Looks good"    "${CLI[@]}" comment list --pr PROJ/demo/1 --unresolved
assert_contains      "comment list --tasks keeps task"          "Please rename" "${CLI[@]}" comment list --pr PROJ/demo/1 --tasks
assert_not_contains  "comment list --tasks drops non-task"      "Looks good"    "${CLI[@]}" comment list --pr PROJ/demo/1 --tasks
assert_not_contains  "pr threads --unresolved drops resolved"   "Already fixed" "${CLI[@]}" pr threads PROJ/demo/1 --unresolved
assert_contains      "pr threads --unresolved keeps task thread" "Please rename" "${CLI[@]}" pr threads PROJ/demo/1 --unresolved
assert_contains      "pr threads --comment selects thread"       "Please rename" "${CLI[@]}" pr threads PROJ/demo/1 --comment 9003
assert_not_contains  "pr threads --comment excludes others"      "Looks good"    "${CLI[@]}" pr threads PROJ/demo/1 --comment 9003
assert_exit          "pr threads --comment unknown -> 6" 6                        "${CLI[@]}" pr threads PROJ/demo/1 --comment 999999
assert_err_contains  "pr threads --comment unknown hint" "pr threads"            "${CLI[@]}" pr threads PROJ/demo/1 --comment 999999
# pr fetch / pr checkout verify git remote identity against the PR repository.
assert_err_contains  "pr fetch rejects mismatched repo" "GIT_REMOTE_MISMATCH"    "${CLI[@]}" pr fetch PROJ/demo/1
TMPGIT="$(mktemp -d)"
git -C "$TMPGIT" init -q
git -C "$TMPGIT" remote add origin "$MOCK_URL/scm/~alice/demo.git"
git -C "$TMPGIT" remote add upstream "$MOCK_URL/scm/proj/demo.git"
assert_contains  "pr fetch auto-selects matching upstream" '"remote": "upstream"' bash -c "cd '$TMPGIT' && \"\$@\"" _ "${CLI[@]}" pr fetch PROJ/demo/1
assert_contains  "pr checkout print-only in matching repo" "git checkout"         bash -c "cd '$TMPGIT' && \"\$@\"" _ "${CLI[@]}" pr checkout PROJ/demo/1
assert_err_contains "pr fetch explicit wrong remote rejected" "GIT_REMOTE_MISMATCH" bash -c "cd '$TMPGIT' && \"\$@\"" _ "${CLI[@]}" pr fetch PROJ/demo/1 --remote origin
assert_contains  "pr fetch --force-remote overrides mismatch" '"remote": "origin"' bash -c "cd '$TMPGIT' && \"\$@\"" _ "${CLI[@]}" pr fetch PROJ/demo/1 --remote origin --force-remote
assert_contains  "pr fetch print-only outside git repo"    "git fetch"            bash -c "cd '$TMPCFG' && \"\$@\"" _ "${CLI[@]}" pr fetch PROJ/demo/1
rm -rf "$TMPGIT"
assert_contains  "pr inbox (DC dashboard)"   "Wire payment retry" "${CLI[@]}" pr inbox --role reviewer
assert_contains  "pr inbox exposes batch ref" '"ref": "PROJ/demo/7"' "${CLI[@]}" pr inbox --role reviewer
assert_contains  "pr inbox exposes my_vote"   '"my_vote": "unvoted"' "${CLI[@]}" pr inbox --role reviewer
assert_contains  "pr inbox --my-vote unvoted keeps #7"  "Wire payment retry" "${CLI[@]}" pr inbox --role reviewer --my-vote unvoted
assert_not_contains "pr inbox --my-vote unvoted drops #8" "Already approved PR" "${CLI[@]}" pr inbox --role reviewer --my-vote unvoted
assert_contains  "pr inbox --my-vote approved keeps #8" "Already approved PR" "${CLI[@]}" pr inbox --role reviewer --my-vote approved
assert_not_contains "pr inbox --my-vote approved drops #7" "Wire payment retry" "${CLI[@]}" pr inbox --role reviewer --my-vote approved
assert_contains  "pr inbox closed-since"      "Wire payment retry" "${CLI[@]}" pr inbox --role any --state ALL --closed-since 48h
assert_err_contains "pr inbox Cloud closed-since rejected" "INBOX_CLOSED_SINCE_UNSUPPORTED" \
                                             "${CLI[@]}" --flavor cloud pr inbox --workspace team --closed-since 48h
assert_contains  "fields projection is item-relative" '"repository.workspace": "PROJ"' \
                                             "${CLI[@]}" pr inbox --role reviewer --fields id,repository.workspace
assert_contains  "fields help explains list scope" "omit the items envelope prefix" \
                                             "${CLI[@]}" pr inbox --help
# Batch reads: pr get, pr status, pr threads accept multiple refs or stdin '-'.
assert_contains  "pr get batch multi-ref"     '"ref": "PROJ/demo/2"' "${CLI[@]}" pr get PROJ/demo/1 PROJ/demo/2
assert_exit      "pr get batch partial failure -> 6" 6 "${CLI[@]}" pr get PROJ/demo/1 PROJ/demo/404
assert_contains  "pr threads batch multi-ref" '"ref": "PROJ/demo/2"' "${CLI[@]}" pr threads PROJ/demo/1 PROJ/demo/2 --unresolved
out="$("${CLI[@]}" pr inbox --role reviewer --fields ref 2>/dev/null \
  | jq -r '.items[].ref' \
  | "${CLI[@]}" pr status - 2>/dev/null)"
if [[ "$out" == *'"ref": "PROJ/demo/7"'* && "$out" == *'"my_review"'* ]]; then
  pass "inbox refs piped to batch pr status -"
else
  fail "inbox refs piped to batch pr status - (missing ref or my_review)"
fi
out="$("${CLI[@]}" pr inbox --role reviewer --format json 2>/dev/null \
  | jq -r '.items[].ref' \
  | "${CLI[@]}" pr approve - 2>/dev/null)"
if [[ "$out" == *'"approved": true'* ]]; then
  pass "inbox refs accepted by approval stdin"
else
  fail "inbox refs accepted by approval stdin (output did not contain an approval result)"
fi
out="$("${CLI[@]}" pr inbox --role any --state ALL --closed-since 48h --fields ref 2>/dev/null \
  | jq -r '.items[].ref' \
  | "${CLI[@]}" pr activity - --actor me --from 1970-01-01 --to 1970-01-02 --kind approval 2>/dev/null)"
if [[ "$out" == *'"kind": "approval"'* && "$out" == *'"ref": "PROJ/demo/7"'* && "$out" != *'Looks good'* ]]; then
  pass "Skill inbox-to-activity pipeline"
else
  fail "Skill inbox-to-activity pipeline (output did not contain only the matching activity)"
fi
assert_contains  "workspace list"            "PROJ"           "${CLI[@]}" workspace list
assert_contains  "workspace get"             "Demo project"   "${CLI[@]}" workspace get PROJ
assert_contains  "user list (DC global)"     "alice"          "${CLI[@]}" user list
assert_contains  "user get"                  "Alice"          "${CLI[@]}" user get alice
assert_contains  "whoami (DC username)"      '"slug": "alice"' "${CLI[@]}" whoami
assert_contains  "tag list"                  "v1.2.3"         "${CLI[@]}" tag list --repo PROJ/demo
assert_contains  "tag get"                   "aaaa111"        "${CLI[@]}" tag get --repo PROJ/demo v1.2.3
# Hint surfaces workspace discovery when --workspace is missing.
assert_err_contains "repo list hint"         "workspace list" \
                                             env -u BITBUCKET_DEFAULT_WORKSPACE "${CLI[@]}" repo list
assert_contains  "fields projection"         '"id"'           "${CLI[@]}" pr get PROJ/demo/1 --fields id,title
if "$ROOT/scripts/skill-budget.sh" >/dev/null; then
  pass "Skill context budget"
else
  fail "Skill context budget (scripts/skill-budget.sh reported an oversized file)"
fi
SKILL_DIR="$(mktemp -d)"
assert_contains  "skill install"             '"installed"' \
                                             "${CLI[@]}" skill install --dir "$SKILL_DIR"
assert_contains  "skill install alignment"   '"alignment": "current"' \
                                             "${CLI[@]}" skill install --dir "$SKILL_DIR"
assert_contains  "skill uninstall"           '"removed"' \
                                             "${CLI[@]}" skill uninstall --dir "$SKILL_DIR"
assert_contains  "skill show"                "name: bitbucket" "${CLI[@]}" skill show
SKILL_HOME="$(mktemp -d)"
assert_contains  "skill install for Codex"    '"alignment": "current"' \
                                             env HOME="$SKILL_HOME" "${CLI[@]}" skill install --agent codex
assert_contains  "skill status version aligned" '"loaded_status": "current"' \
                                             env HOME="$SKILL_HOME" BITBUCKET_CLI_SKILL="$SKILL_VERSION" "${CLI[@]}" skill status
assert_err_contains "legacy Skill handshake is detected" '"status":"unknown"' \
                                             env HOME="$SKILL_HOME" BITBUCKET_CLI_SKILL=1 BITBUCKET_CLI_NO_UPDATE_NOTIFIER=1 "${CLI[@]}" pr get PROJ/demo/1
assert_exit      "missing PR -> 6"           6                "${CLI[@]}" pr get PROJ/demo/404
assert_exit      "bad flag -> 2"             2                "${CLI[@]}" pr get PROJ/demo/1 --bogus
assert_exit      "pr merge needs --yes -> 2" 2                "${CLI[@]}" pr merge PROJ/demo/1 </dev/null
# The update notice must surface even when the command fails (it is emitted from
# Execute after ExecuteC, not a success-only PostRunE).
assert_err_contains "update notice survives a failed command" '"update"' \
                                             "${CLI[@]}" pr merge PROJ/demo/1 </dev/null
assert_err_contains "update notice includes Skill refresh" '"next_steps"' \
                                             env BITBUCKET_CLI_SKILL="$SKILL_VERSION" "${CLI[@]}" pr merge PROJ/demo/1 </dev/null

# --dry-run additions for v0.3 (every mutating command must accept --dry-run).
assert_contains  "pr update --dry-run"       '"method": "PUT"' \
                                             "${CLI[@]}" pr update PROJ/demo/1 --title "new title" --dry-run
assert_contains  "pr approve --dry-run"      '"method": "POST"' \
                                             "${CLI[@]}" pr approve PROJ/demo/1 --dry-run
assert_contains  "pr unapprove --dry-run"    '"method": "DELETE"' \
                                             "${CLI[@]}" pr unapprove PROJ/demo/1 --dry-run
assert_contains  "pr request-changes --dry-run resolves DC participant" 'participants/alice' \
                                             "${CLI[@]}" pr request-changes PROJ/demo/1 --dry-run
assert_contains  "pr request-changes --dry-run DC status" '"status": "NEEDS_WORK"' \
                                             "${CLI[@]}" pr request-changes PROJ/demo/1 --dry-run
assert_contains  "pr request-changes --withdraw --dry-run DC status" '"status": "UNAPPROVED"' \
                                             "${CLI[@]}" pr request-changes PROJ/demo/3 --withdraw --dry-run
assert_contains  "pr decline --dry-run"      '"method": "POST"' \
                                             "${CLI[@]}" pr decline PROJ/demo/1 --dry-run
assert_contains  "pr decline preview resolves DC version" '?version=0' \
                                             "${CLI[@]}" pr decline PROJ/demo/1 --dry-run
assert_contains  "pr decline message maps to DC comment" '"comment": "Superseded"' \
                                             "${CLI[@]}" pr decline PROJ/demo/1 --message Superseded --dry-run
assert_exit      "pr decline needs --yes -> 2" 2 \
                                             "${CLI[@]}" pr decline PROJ/demo/1 </dev/null
assert_contains  "pr merge --dry-run"        '"method": "POST"' \
                                             "${CLI[@]}" pr merge PROJ/demo/1 --dry-run
assert_contains  "auto merge uses Data Center behind a gateway" '/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/merge?version=' \
                                             "${CLI[@]}" --flavor auto pr merge PROJ/demo/1 --dry-run
assert_not_contains "DC merge uses repository strategy by default" 'strategyId' \
                                             "${CLI[@]}" pr merge PROJ/demo/1 --dry-run
assert_contains  "comment add --dry-run"     '"method": "POST"' \
                                             "${CLI[@]}" comment add --pr PROJ/demo/1 --content "x" --dry-run
assert_contains  "comment react --dry-run (DC 7.7+ reaction)" 'comment-likes/latest/projects/PROJ/repos/demo/pull-requests/1/comments/101/reactions/thumbsup' \
                                             "${CLI[@]}" comment react 101 --pr PROJ/demo/1 --emoji thumbsup --dry-run
assert_contains  "comment react adds a reaction" '"emoji": "thumbsup"' \
                                             "${CLI[@]}" comment react 101 --pr PROJ/demo/1 --emoji :thumbsup:
assert_contains  "comment react --remove"    '"removed": true' \
                                             "${CLI[@]}" comment react 101 --pr PROJ/demo/1 --emoji heart --remove
assert_exit      "comment react emoji character -> 2" 2 \
                                             "${CLI[@]}" comment react 101 --pr PROJ/demo/1 --emoji "👍"
assert_err_contains "comment react emoji character code" "REACTION_BAD_EMOJI" \
                                             "${CLI[@]}" comment react 101 --pr PROJ/demo/1 --emoji "👍"
assert_err_contains "comment react unknown emoticon keeps server reason" "No emoticon found" \
                                             "${CLI[@]}" comment react 101 --pr PROJ/demo/1 --emoji laugh
assert_err_contains "comment react refusal points at comment list" "comment list --pr PROJ/demo/1" \
                                             "${CLI[@]}" comment react 101 --pr PROJ/demo/1 --emoji laugh
assert_contains  "branch create --dry-run"   '"method"'        \
                                             "${CLI[@]}" branch create feat-x --repo PROJ/demo --from-ref main --dry-run
assert_contains  "branch delete --dry-run"   '"method": "DELETE"' \
                                             "${CLI[@]}" branch delete feat-x --repo PROJ/demo --dry-run
assert_contains  "repo delete --dry-run"     '"method": "DELETE"' \
                                             "${CLI[@]}" repo delete PROJ/demo --dry-run
assert_contains  "repo fork --dry-run"       '"method": "POST"' \
                                             "${CLI[@]}" repo fork PROJ/demo --into '~alice' --name preview-fork --dry-run

# Read-only mode: env BITBUCKET_CLI_READ_ONLY blocks every write command before
# any request is sent; --dry-run remains usable; --allow-writes overrides it.
# The mock server's write log must stay empty until the first --allow-writes call.
RO_ENV=(env BITBUCKET_CLI_READ_ONLY=1)
: >"$WRITE_LOG"
assert_err_contains "read-only blocks pr approve"    "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr approve PROJ/demo/1
assert_err_contains "read-only error names --allow-writes" "--allow-writes" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr approve PROJ/demo/1
# Turning read-only mode off is the user's call: the error offers --allow-writes
# only for an authorized write and never tells an agent to unset the switch.
RO_ERR="$("${RO_ENV[@]}" "${CLI[@]}" pr approve PROJ/demo/1 2>&1 >/dev/null)"
if [[ "$RO_ERR" == *"Only if the user authorized this write"* && "$RO_ERR" != *"unset BITBUCKET_CLI_READ_ONLY"* ]]; then
  pass "read-only error leaves the switch to the user"
else
  fail "read-only error leaves the switch to the user"; printf '%s\n' "$RO_ERR" | head -5
fi
# /dev/null is a character device but not a terminal, so login refuses to prompt.
assert_err_contains "auth login with stdin on /dev/null needs a terminal" "AUTH_LOGIN_NEEDS_TTY" \
                                                     "${CLI[@]}" auth login </dev/null
assert_exit         "read-only exit category=permission -> 5" 5 \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr approve PROJ/demo/1
assert_contains     "read-only + --dry-run still previews" '"method": "POST"' \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr approve PROJ/demo/1 --dry-run
assert_err_contains "read-only blocks pr request-changes" "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr request-changes PROJ/demo/1
assert_contains     "read-only request-changes preview resolves participant" 'participants/alice' \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr request-changes PROJ/demo/1 --dry-run
assert_err_contains "read-only blocks pr decline" "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr decline PROJ/demo/1 --yes
assert_contains     "read-only decline preview resolves version" '?version=0' \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr decline PROJ/demo/1 --dry-run
assert_err_contains "read-only blocks pr unapprove"  "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr unapprove PROJ/demo/1
assert_err_contains "read-only blocks pr create"     "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr create --repo PROJ/demo --source feature/x --target main --title "X"
assert_err_contains "read-only blocks pr update"     "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr update PROJ/demo/1 --title "new title"
assert_err_contains "read-only blocks pr merge"      "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr merge PROJ/demo/1 --yes
assert_err_contains "read-only blocks comment add"   "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" comment add --pr PROJ/demo/1 --content "x"
assert_err_contains "read-only blocks comment update" "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" comment update --pr PROJ/demo/1 101 --content "edited"
assert_err_contains "read-only blocks comment resolve" "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" comment resolve --pr PROJ/demo/1 101
assert_err_contains "read-only blocks comment delete" "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" comment delete --pr PROJ/demo/1 101 --yes
assert_err_contains "read-only blocks comment react" "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" comment react 101 --pr PROJ/demo/1 --emoji thumbsup
assert_contains     "read-only comment react dry-run previews" '"method": "PUT"' \
                                                     "${RO_ENV[@]}" "${CLI[@]}" comment react 101 --pr PROJ/demo/1 --emoji thumbsup --dry-run
assert_err_contains "read-only blocks branch create" "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" branch create feat-x --repo PROJ/demo --from-ref main
assert_err_contains "read-only blocks branch delete" "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" branch delete feat-x --repo PROJ/demo --yes
assert_err_contains "read-only blocks repo create"   "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" repo create new-repo --workspace PROJ
assert_err_contains "read-only blocks repo delete"   "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" repo delete PROJ/demo --yes
assert_err_contains "read-only blocks repo fork"            "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" repo fork PROJ/demo
assert_contains     "read-only repo fork dry-run previews"  '"method": "POST"' \
                                                     "${RO_ENV[@]}" "${CLI[@]}" repo fork PROJ/demo --dry-run
assert_err_contains "read-only blocks pr fetch --exec"     "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr fetch PROJ/demo/1 --exec
assert_contains     "read-only allows pr fetch (print-only)" "git fetch" \
                                                     bash -c "cd '$TMPCFG' && \"\$@\"" _ "${RO_ENV[@]}" "${CLI[@]}" pr fetch PROJ/demo/1
assert_err_contains "read-only blocks pr review"            "READONLY_BLOCKED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr review PROJ/demo/1 --verdict approve
REVIEW_IN="$(mktemp)"
cat >"$REVIEW_IN" <<'EOF'
{"expected_source_commit":"bbbb222","comments":[{"path":"src/server.go","line":11,"content":"Looks clean"}]}
EOF
assert_contains     "read-only pr review dry-run previews"  '"validated": true' \
                                                     "${RO_ENV[@]}" "${CLI[@]}" pr review PROJ/demo/2 --verdict approve --input "$REVIEW_IN" --dry-run
assert_err_contains "pr review stale head -> PR_HEAD_MOVED" "PR_HEAD_MOVED" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" --allow-writes pr review PROJ/demo/2 --verdict approve --expected-source-commit deadbeef --input "$REVIEW_IN"
REVIEW_BAD="$(mktemp)"
cat >"$REVIEW_BAD" <<'EOF'
{"expected_source_commit":"bbbb222","comments":[{"path":"src/server.go","line":11,"content":"ok"},{"path":"src/server.go","line":999,"content":"bad line"}]}
EOF
assert_err_contains "pr review invalid inline aborts before writes" "INLINE_LINE_NOT_IN_DIFF" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" --allow-writes pr review PROJ/demo/2 --verdict approve --input "$REVIEW_BAD"
if [[ -s "$WRITE_LOG" ]]; then
  fail "read-only and pre-validated aborts sent no write request (server saw: $(tr '\n' ';' <"$WRITE_LOG"))"
else
  pass "read-only and pre-validated aborts sent no write request"
fi
assert_contains     "--allow-writes permits pr review"      '"vote_applied": true' \
                                                     "${RO_ENV[@]}" "${CLI[@]}" --allow-writes pr review PROJ/demo/2 --verdict approve --input "$REVIEW_IN"
rm -f "$REVIEW_IN" "$REVIEW_BAD"
assert_contains     "--allow-writes overrides read-only"   '"approved": true' \
                                                     "${RO_ENV[@]}" "${CLI[@]}" --allow-writes pr approve PROJ/demo/1
assert_contains     "--allow-writes permits repo fork"      "allowed-fork" \
                                                     "${RO_ENV[@]}" "${CLI[@]}" --allow-writes repo fork PROJ/demo --into '~alice' --name allowed-fork
if grep -qx "POST /rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/approve" "$WRITE_LOG"; then
  pass "write log records --allow-writes requests"
else
  fail "write log records --allow-writes requests"
fi

echo "==> multi-context checks"
TMPCFG2="$(mktemp -d)"
cat >"$TMPCFG2/config.yaml" <<EOF
current_context: default
contexts:
  - name: default
    server: $MOCK_URL
    flavor: datacenter
    auth: {scheme: pat}
  - name: alt
    server: $MOCK_URL
    flavor: datacenter
    auth: {scheme: pat}
defaults:
  format: json
EOF
CLI2=("$BIN" --config "$TMPCFG2")
assert_contains  "get-contexts lists default" "default"      "${CLI2[@]}" config get-contexts
assert_contains  "get-contexts lists alt"     "alt"          "${CLI2[@]}" config get-contexts
assert_ok        "use-context alt"                           "${CLI2[@]}" config use-context alt
assert_exit      "unknown context -> 3"       3              "${CLI2[@]}" --use-context ghost doctor
assert_contains  "--use-context selects ctx"  '"healthy": true' \
                                              "${CLI2[@]}" --use-context default doctor
assert_contains  "config show exposes context" '"context"'  "${CLI2[@]}" config show
assert_ok        "delete-context alt"                        "${CLI2[@]}" config delete-context alt
assert_exit      "delete last context -> 2"   2              "${CLI2[@]}" config delete-context default

if [[ "${BITBUCKET_E2E_LIVE:-0}" == "1" ]]; then
  echo "==> live read-only checks (real server from .env)"
  unset BITBUCKET_SERVER BITBUCKET_FLAVOR BITBUCKET_PERSONAL_ACCESS_TOKEN BITBUCKET_RELEASE_API
  LIVECLI=("$BIN" --config "$(mktemp -d)")
  assert_ok "live doctor"        "${LIVECLI[@]}" doctor
  assert_contains "live whoami identity" '"slug"' "${LIVECLI[@]}" whoami
fi

echo
echo "==> e2e summary: $PASS passed, $FAIL failed"
if [[ "$FAIL" -ne 0 ]]; then exit 1; fi
"$ROOT/scripts/e2e-setup.sh"
