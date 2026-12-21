package app

import (
	"encoding/json"
	"github.com/angelmsger/agent-cli-kit/credstore"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/angelmsger/bitbucket-cli/pkg/apiclient"
	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
	"github.com/spf13/cobra"
)

// runCommandCaptureBoth runs the full root CLI while capturing os.Stdout and
// os.Stderr independently so stdout/stderr separation (_notice records, unified
// diff bytes, skill output) can be asserted directly.
func runCommandCaptureBoth(t *testing.T, readOnly bool, stdin, baseURL, flavor string, extraArgs ...string) (string, string, error) {
	t.Helper()
	credstore.MockInit()
	t.Setenv("BITBUCKET_TOKEN", "test-pat")
	t.Setenv("BITBUCKET_PERSONAL_ACCESS_TOKEN", "")
	t.Setenv("BITBUCKET_USERNAME", "")
	t.Setenv("BITBUCKET_PASSWORD", "")
	t.Setenv("BITBUCKET_API_TOKEN", "")
	t.Setenv("BITBUCKET_SERVER", "")
	t.Setenv("BITBUCKET_CONTEXT", "")
	t.Setenv("BITBUCKET_CLI_NO_SKILL_HINT", "1")
	t.Setenv("BITBUCKET_CLI_NO_CONTEXT_HINT", "1")
	if readOnly {
		t.Setenv("BITBUCKET_CLI_READ_ONLY", "1")
	} else {
		t.Setenv("BITBUCKET_CLI_READ_ONLY", "")
	}

	cmd := NewRootCmd()
	args := []string{
		"--config", t.TempDir(),
		"--auth-scheme", "pat",
	}
	if baseURL != "" {
		args = append(args, "--base-url", baseURL)
	}
	if flavor != "" {
		args = append(args, "--flavor", flavor)
	}
	args = append(args, extraArgs...)
	cmd.SetArgs(args)
	if stdin != "" {
		cmd.SetIn(strings.NewReader(stdin))
	}
	return executeCaptured(t, cmd)
}

// A command may write more than an OS pipe buffer before Execute returns.
func executeCaptured(t *testing.T, cmd *cobra.Command) (string, string, error) {
	t.Helper()
	dir := t.TempDir()
	create := func(name string) *os.File {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	read := func(f *os.File) string {
		t.Helper()
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	stdout := create("stdout")
	defer stdout.Close()
	stderr := create("stderr")
	defer stderr.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = stdout, stderr
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	cmd.SetErr(stderr)
	err := cmd.Execute()
	return read(stdout), read(stderr), err
}

func TestPRFilesPaginationAndDiffTruncationNoticeCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/changes":
			if r.URL.Query().Get("start") == "41" {
				_, _ = w.Write([]byte(`{"start":41,"isLastPage":true,"values":[{"path":{"toString":"b.go"},"type":"ADD"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"isLastPage":false,"nextPageStart":41,"values":[{"path":{"toString":"a.go"},"type":"MODIFY"}]}`))
		case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/diff":
			_, _ = w.Write([]byte(`{
				"truncated": true,
				"diffs": [{
					"source":{"toString":"big.go"},"destination":{"toString":"big.go"},"truncated":true,
					"hunks":[{"sourceLine":1,"sourceSpan":1,"destinationLine":1,"destinationSpan":2,"segments":[
						{"type":"ADDED","lines":[{"destination":1,"line":"package big"}]}
					]}]
				}]
			}`))
		case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/diff/ok.go":
			_, _ = w.Write([]byte(`{"diffs":[{"destination":{"toString":"ok.go"}}]}`))
		case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/2/diff":
			_, _ = w.Write([]byte(`{"truncated":true,"diffs":[]}`))
		case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/2/changes":
			// DC's one-page implementation ignores start and can cap below limit.
			_, _ = w.Write([]byte(`{"start":0,"limit":100,"isLastPage":true,"values":[{"path":{"toString":"visible.go"},"type":"ADD"}]}`))
		case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/3/changes":
			_, _ = w.Write([]byte(`{"start":0,"isLastPage":false,"nextPageStart":0,"values":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// NDJSON single page emits rows on stdout and _notice.pagination with cursor "41" on stderr.
	stdout, stderr, err := runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"--format", "ndjson", "pr", "files", "PROJ/demo/1")
	if err != nil {
		t.Fatalf("pr files ndjson failed: %v (stderr=%s)", err, stderr)
	}
	if !strings.Contains(stdout, `"path":"a.go"`) || strings.Contains(stdout, `"b.go"`) {
		t.Fatalf("unexpected page 1 stdout: %s", stdout)
	}
	if !strings.Contains(stderr, `"_notice"`) || !strings.Contains(stderr, `"next":"41"`) {
		t.Fatalf("expected _notice.pagination with next=41 on stderr, got: %s", stderr)
	}

	// --all walks both pages and returns both items with has_more=false.
	stdout, stderr, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"--format", "json", "pr", "files", "PROJ/demo/1", "--all")
	if err != nil {
		t.Fatalf("pr files --all failed: %v", err)
	}
	var filesEnv struct {
		HasMore bool `json:"has_more"`
		Items   []struct {
			Path string `json:"path"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(stdout), &filesEnv); err != nil {
		t.Fatalf("unmarshal pr files --all: %v\n%s", err, stdout)
	}
	if filesEnv.HasMore || len(filesEnv.Items) != 2 || filesEnv.Items[0].Path != "a.go" || filesEnv.Items[1].Path != "b.go" {
		t.Fatalf("pr files --all = %+v", filesEnv)
	}
	if strings.TrimSpace(stderr) != "" {
		t.Fatalf("expected empty stderr on complete --all, got: %s", stderr)
	}

	// pr diff emits clean unified diff on stdout and _notice.truncated_files on stderr.
	stdout, stderr, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"pr", "diff", "PROJ/demo/1")
	if err != nil {
		t.Fatalf("pr diff failed: %v", err)
	}
	if !strings.Contains(stdout, "+package big") || strings.Contains(stdout, `"_notice"`) {
		t.Fatalf("pr diff stdout polluted or missing diff: %s", stdout)
	}
	if !strings.Contains(stderr, `"truncated":true`) || !strings.Contains(stderr, `"big.go"`) {
		t.Fatalf("expected truncation _notice on stderr, got: %s", stderr)
	}

	// pr get --scope diff also surfaces the truncation _notice on stderr.
	stdout, stderr, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"pr", "get", "PROJ/demo/1", "--scope", "diff")
	if err != nil {
		t.Fatalf("pr get --scope diff failed: %v", err)
	}
	if !strings.Contains(stdout, "+package big") || !strings.Contains(stderr, `"truncated_files":["big.go"]`) {
		t.Fatalf("pr get --scope diff stdout=%q stderr=%q", stdout, stderr)
	}

	stdout, stderr, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"pr", "diff", "PROJ/demo/1", "--path", "ok.go")
	if err != nil || !strings.Contains(stdout, "ok.go") || strings.TrimSpace(stderr) != "" {
		t.Fatalf("complete scoped diff stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}

	stdout, stderr, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"pr", "diff", "PROJ/demo/2", "--commentable")
	if err != nil || strings.TrimSpace(stdout) != "[]" || !strings.Contains(stderr, `"truncated":true`) {
		t.Fatalf("empty truncated ranges stdout=%q stderr=%q err=%v", stdout, stderr, err)
	}

	for _, limit := range []string{"1", "1000"} {
		stdout, stderr, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
			"pr", "files", "PROJ/demo/2", "--limit", limit, "--all")
		if err != nil || !strings.Contains(stdout, "visible.go") || !strings.Contains(stderr, "PR_FILES_COVERAGE_UNVERIFIED") {
			t.Fatalf("capped list (limit=%s) stdout=%q stderr=%q err=%v", limit, stdout, stderr, err)
		}
	}
	stdout, _, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"pr", "files", "PROJ/demo/2", "--cursor", "41")
	if err == nil || cerrors.AsCLIError(err).Code != "PR_FILES_CURSOR_UNAVAILABLE" || stdout != "" {
		t.Fatalf("ignored start should fail without repeating rows, stdout=%q err=%v", stdout, err)
	}
	_, stderr, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"pr", "files", "PROJ/demo/3", "--all")
	if err != nil || !strings.Contains(stderr, "PR_FILES_COVERAGE_UNVERIFIED") {
		t.Fatalf("non-advancing cursor stderr=%q err=%v", stderr, err)
	}

}

func TestPRThreadsAndCommentListFiltersCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/api/1.0/application-properties":
			w.Header().Set("X-AUSERNAME", "alice")
			_, _ = w.Write([]byte(`{"version":"8.19.0"}`))
		case "/rest/api/1.0/users/alice":
			_, _ = w.Write([]byte(`{"name":"alice","slug":"alice","displayName":"Alice","type":"NORMAL"}`))
		case "/rest/api/1.0/users/bob":
			_, _ = w.Write([]byte(`{"name":"bob","slug":"bob","displayName":"Bob","type":"NORMAL"}`))
		case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/activities":
			_, _ = w.Write([]byte(`{
				"isLastPage": true,
				"values": [
					{
						"id": 1, "action": "COMMENTED", "commentAction": "ADDED",
						"comment": {
							"id": 100, "version": 1, "text": "[[AI]](https://github.com/AngelMsger/bitbucket-cli) Potential nil deref.",
							"state": "OPEN", "severity": "BLOCKER",
							"createdDate": 1700000000000, "updatedDate": 1700000010000,
							"author": {"name":"alice","slug":"alice","displayName":"Alice"},
							"comments": [{
								"id": 101, "version": 0, "text": "Guarded by caller check.",
								"state": "OPEN", "severity": "NORMAL",
								"createdDate": 1700000020000, "updatedDate": 1700000020000,
								"author": {"name":"bob","slug":"bob","displayName":"Bob"}
							}]
						}
					},
					{
						"id": 2, "action": "COMMENTED", "commentAction": "ADDED",
						"comment": {
							"id": 200, "version": 0, "text": "[[AI]](https://github.com/AngelMsger/bitbucket-cli) Another AI note without human reply.",
							"state": "OPEN", "severity": "NORMAL",
							"createdDate": 1700000000000, "updatedDate": 1700000000000,
							"author": {"name":"alice","slug":"alice","displayName":"Alice"}
						}
					},
					{
						"id": 3, "action": "COMMENTED", "commentAction": "ADDED",
						"comment": {
							"id": 300, "version": 0, "text": "Plain human comment by bob",
							"state": "RESOLVED", "severity": "NORMAL",
							"createdDate": 1700000000000, "updatedDate": 1700000000000,
							"author": {"name":"bob","slug":"bob","displayName":"Bob"}
						}
					}
				]
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// pr threads --ai --has-human-reply returns only thread 100 with parent_id, url, version, edited, task, resolved.
	stdout, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"--format", "json", "pr", "threads", "PROJ/demo/1", "--ai", "--has-human-reply")
	if err != nil {
		t.Fatalf("pr threads failed: %v", err)
	}
	var threadsEnv struct {
		Items []struct {
			Comments []struct {
				ID       int    `json:"id"`
				ParentID int    `json:"parent_id"`
				URL      string `json:"url"`
				Version  *int   `json:"version"`
				Edited   bool   `json:"edited"`
				Task     bool   `json:"task"`
				Resolved bool   `json:"resolved"`
			} `json:"comments"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(stdout), &threadsEnv); err != nil {
		t.Fatalf("unmarshal threads: %v\n%s", err, stdout)
	}
	if len(threadsEnv.Items) != 1 || len(threadsEnv.Items[0].Comments) != 2 || threadsEnv.Items[0].Comments[0].ID != 100 {
		t.Fatalf("unexpected filtered threads: %+v", threadsEnv.Items)
	}
	c0, c1 := threadsEnv.Items[0].Comments[0], threadsEnv.Items[0].Comments[1]
	if !c0.Edited || !c0.Task || c0.Version == nil || *c0.Version != 1 || !strings.HasSuffix(c0.URL, "/pull-requests/1/overview?commentId=100") {
		t.Errorf("unexpected root comment metadata: %+v", c0)
	}
	if c1.ParentID != 100 || c1.Edited || c1.Task || c1.Version == nil || *c1.Version != 0 || !strings.HasSuffix(c1.URL, "/pull-requests/1/overview?commentId=101") {
		t.Errorf("unexpected reply comment metadata: %+v", c1)
	}

	// comment list --actor bob --has-human-reply returns only comment 101 (bob's reply in thread 100, excluding 300).
	stdout, _, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"--format", "json", "comment", "list", "--pr", "PROJ/demo/1", "--actor", "bob", "--has-human-reply", "--all")
	if err != nil {
		t.Fatalf("comment list failed: %v", err)
	}
	var commentsEnv struct {
		Items []struct {
			ID int `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(stdout), &commentsEnv); err != nil {
		t.Fatalf("unmarshal comments: %v", err)
	}
	if len(commentsEnv.Items) != 1 || commentsEnv.Items[0].ID != 101 {
		t.Fatalf("expected only comment 101, got %+v", commentsEnv.Items)
	}
}

func TestParseUpdatedSinceAndPRListEarlyStopCLI(t *testing.T) {
	now := time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC)
	got, err := parseUpdatedSince("7d", now)
	if err != nil || !got.Equal(now.Add(-7*24*time.Hour)) {
		t.Fatalf("7d = %v, %v", got, err)
	}
	got, err = parseUpdatedSince("2026-04-01", now)
	if err != nil || !got.Equal(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date = %v, %v", got, err)
	}
	if _, err := parseUpdatedSince("not-a-time", now); err == nil {
		t.Fatal("expected error for invalid updated-since")
	}

	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"isLastPage": false, "nextPageStart": 25,
			"values": []any{
				map[string]any{"id": 10, "state": "MERGED", "updatedDate": time.Now().UTC().Add(-2 * time.Hour).UnixMilli(), "author": map[string]any{"user": map[string]any{"name": "bob", "slug": "bob"}}},
				map[string]any{"id": 9, "state": "MERGED", "updatedDate": time.Now().UTC().Add(-30 * 24 * time.Hour).UnixMilli(), "author": map[string]any{"user": map[string]any{"name": "bob", "slug": "bob"}}},
			},
		})
	}))
	defer srv.Close()

	stdout, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"--format", "json", "pr", "list", "--repo", "PROJ/demo", "--author", "bob", "--state", "MERGED", "--updated-since", "7d")
	if err != nil {
		t.Fatalf("pr list --updated-since failed: %v", err)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("expected early-stop after 1 page, got %d calls", calls)
	}
	var prEnv struct {
		Items []struct {
			ID int `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(stdout), &prEnv); err != nil {
		t.Fatalf("unmarshal pr list: %v\n%s", err, stdout)
	}
	if len(prEnv.Items) != 1 || prEnv.Items[0].ID != 10 {
		t.Fatalf("unexpected pr list items: %+v", prEnv.Items)
	}
}

func TestCommentUpdateContentFileAndPRReviewGuardsCLI(t *testing.T) {
	var sentUpdateText string
	var writeCount int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			atomic.AddInt32(&writeCount, 1)
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/comments/42":
			_, _ = w.Write([]byte(`{"id":42,"version":3,"text":"old"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/comments/42":
			var body struct {
				Text string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			sentUpdateText = body.Text
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 42, "version": 4, "text": body.Text})
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1":
			_, _ = w.Write([]byte(`{
				"id": 1, "state": "OPEN",
				"fromRef": {"displayId":"feat","latestCommit":"abc1234"},
				"toRef":   {"displayId":"main","latestCommit":"def5678"}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Exact bytes: literal \n, \\, and fenced backticks survive intact.
	exactBody := "Use `fmt.Sprintf(\"a\\nb\\\\c\")` verbatim.\nSecond line.\n"
	filePath := filepath.Join(t.TempDir(), "comment.md")
	if err := os.WriteFile(filePath, []byte(exactBody), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"--format", "json", "comment", "update", "42", "--pr", "PROJ/demo/1", "--content-file", filePath)
	if err != nil {
		t.Fatalf("comment update --content-file failed: %v", err)
	}
	if sentUpdateText != exactBody {
		t.Fatalf("sentUpdateText = %q, want exact %q", sentUpdateText, exactBody)
	}

	// Combining --content and --content-file must fail before hitting network.
	_, _, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"comment", "update", "42", "--pr", "PROJ/demo/1", "--content", "x", "--content-file", filePath)
	if err == nil || cerrors.AsCLIError(err).Code != "BAD_COMMENT_FLAGS" {
		t.Fatalf("want BAD_COMMENT_FLAGS, got %v", err)
	}

	// pr review --expected-destination-branch mismatch aborts with zero remote writes.
	beforeWrites := atomic.LoadInt32(&writeCount)
	_, _, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"pr", "review", "PROJ/demo/1", "--verdict", "approve", "--expected-destination-branch", "dev")
	if err == nil || cerrors.AsCLIError(err).Code != "PR_TARGET_MOVED" {
		t.Fatalf("want PR_TARGET_MOVED, got %v", err)
	}
	if atomic.LoadInt32(&writeCount) != beforeWrites {
		t.Fatalf("expected zero writes on destination branch mismatch")
	}

	// parseReviewInput supports expected_destination_branch, expected_destination_commit, resolve_comments, and rejects floats.
	doc, err := parseReviewInput([]byte(`{
		"verdict": "withdraw-request-changes",
		"expected_source_commit": "abc1234",
		"expected_destination_branch": "main",
		"expected_destination_commit": "def5678",
		"resolve_comments": [42, 43],
		"comments": [{"reply_to": 42, "content": "Withdrawing after verification."}]
	}`))
	if err != nil {
		t.Fatalf("parseReviewInput failed: %v", err)
	}
	if doc.ExpectedDestinationBranch != "main" || doc.ExpectedDestinationCommit != "def5678" || len(doc.ResolveComments) != 2 {
		t.Fatalf("unexpected parsed doc: %+v", doc)
	}
	if _, err := parseReviewInput([]byte("resolve_comments:\n  - 12.5\n")); err == nil || cerrors.AsCLIError(err).Code != "BAD_REVIEW_INPUT" {
		t.Fatalf("expected BAD_REVIEW_INPUT for float resolve_comments, got %v", err)
	}
}

func TestPRCommitsStatCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/commits":
			_, _ = w.Write([]byte(`{"isLastPage":true,"values":[{"id":"aaa111","message":"feat: add parser","authorTimestamp":1700000000000,"author":{"displayName":"Bob"}}]}`))
		case "/rest/api/1.0/projects/PROJ/repos/demo/commits/aaa111/diff":
			_, _ = w.Write([]byte(`{"truncated":false,"diffs":[{"destination":{"toString":"parser.go"},"hunks":[{"sourceLine":0,"sourceSpan":0,"destinationLine":1,"destinationSpan":2,"segments":[{"type":"ADDED","lines":[{"destination":1,"line":"a"},{"destination":2,"line":"b"}]}]}]}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	stdout, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"--format", "json", "pr", "commits", "PROJ/demo/1", "--stat")
	if err != nil {
		t.Fatalf("pr commits --stat failed: %v", err)
	}
	var env struct {
		Items []struct {
			Hash string `json:"hash"`
			Stat *struct {
				FilesChanged int `json:"files_changed"`
				Added        int `json:"added"`
				Removed      int `json:"removed"`
			} `json:"stat"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("unmarshal commits: %v\n%s", err, stdout)
	}
	if len(env.Items) != 1 || env.Items[0].Stat == nil || env.Items[0].Stat.FilesChanged != 1 || env.Items[0].Stat.Added != 2 {
		t.Fatalf("unexpected commits --stat output: %+v", env.Items)
	}
}

func TestSkillCommandsSkipSiteConfigLoad(t *testing.T) {
	credstore.MockInit()
	// Point HOME to a directory containing a syntactically broken config.yaml and
	// set an unknown BITBUCKET_CONTEXT to prove skill/version never load site config.
	home := t.TempDir()
	badCfgDir := filepath.Join(home, ".angelmsger", "bitbucket")
	if err := os.MkdirAll(badCfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badCfgDir, "config.yaml"), []byte(":::not valid yaml::: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BITBUCKET_CONTEXT", "nonexistent-context")
	t.Setenv("BITBUCKET_CLI_NO_SKILL_HINT", "1")
	t.Setenv("BITBUCKET_CLI_NO_CONTEXT_HINT", "1")

	runNoConfig := func(args ...string) (string, error) {
		cmd := NewRootCmd()
		cmd.SetArgs(args)
		out, _, err := executeCaptured(t, cmd)
		return out, err
	}

	out, err := runNoConfig("skill", "show")
	if err != nil {
		t.Fatalf("skill show failed with broken config: %v", err)
	}
	if !strings.Contains(out, "name: bitbucket") {
		t.Fatalf("skill show did not print embedded SKILL.md: %q", out[:min(len(out), 120)])
	}

	out, err = runNoConfig("skill", "status")
	if err != nil {
		t.Fatalf("skill status failed with broken config: %v", err)
	}
	if !strings.Contains(out, `"embedded_version"`) {
		t.Fatalf("skill status missing embedded_version: %s", out)
	}

	out, err = runNoConfig("skill", "path")
	if err != nil {
		t.Fatalf("skill path failed with broken config: %v", err)
	}
	if !strings.Contains(out, `"path"`) {
		t.Fatalf("skill path missing entries: %s", out)
	}

	out, err = runNoConfig("version")
	if err != nil {
		t.Fatalf("version failed with broken config: %v", err)
	}
	if !strings.Contains(out, "bitbucket-cli") {
		t.Fatalf("version unexpected output: %q", out)
	}
}

func TestHumanReplyFilterAcrossCloudPages(t *testing.T) {
	const path = "/2.0/repositories/ws/demo/pullrequests/1/comments"
	identityStatus := http.StatusOK
	identity := `{"uuid":"{alice}","nickname":"shared"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/2.0/user":
			w.WriteHeader(identityStatus)
			_, _ = w.Write([]byte(identity))
		case path:
			if r.URL.Query().Get("page") == "2" {
				_, _ = w.Write([]byte(`{"values":[{"id":2,"parent":{"id":1},"content":{"raw":"Updated"},"user":{"uuid":"{bob}","nickname":"shared"}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"next":"http://` + r.Host + path + `?page=2","values":[{"id":1,"content":{"raw":"[[AI]](https://example.org) Check this change"},"user":{"uuid":"{alice}","nickname":"shared"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	list := []string{"comment", "list", "--pr", "ws/demo/1", "--ai", "--has-human-reply", "--limit", "1"}
	for _, extra := range [][]string{nil, {"--all", "--cursor", srv.URL + path + "?page=2"}} {
		_, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "cloud", append(list, extra...)...)
		if err == nil || cerrors.AsCLIError(err).Code != "COMMENT_FILTER_REQUIRES_ALL" {
			t.Fatalf("partial thread filter %v: %v", extra, err)
		}
	}
	list = append(list, "--all")
	out, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "cloud", list...)
	var result struct {
		Items   []struct{ ID int }
		HasMore bool `json:"has_more"`
	}
	if err != nil || json.Unmarshal([]byte(out), &result) != nil || len(result.Items) != 1 || result.Items[0].ID != 1 || result.HasMore {
		t.Fatalf("cross-page result = %s, err = %v", out, err)
	}

	out, _, err = runCommandCaptureBoth(t, false, "", srv.URL, "cloud", "comment", "list", "--pr", "ws/demo/1", "--all", "--actor", "me")
	if err != nil || json.Unmarshal([]byte(out), &result) != nil || len(result.Items) != 1 || result.Items[0].ID != 1 {
		t.Fatalf("actor filter with shared nicknames: %s, %v", out, err)
	}

	for _, status := range []int{http.StatusForbidden, http.StatusOK} {
		identityStatus, identity = status, `{"display_name":"Alice"}`
		for _, command := range [][]string{list, {"pr", "threads", "ws/demo/1", "--has-human-reply"}} {
			_, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "cloud", command...)
			if err == nil {
				t.Fatalf("%v accepted missing identity (HTTP %d)", command, status)
			}
			ce := cerrors.AsCLIError(err)
			if status == http.StatusForbidden && ce.HTTPStatus != status || status == http.StatusOK && ce.Code != "AUTH_IDENTITY_UNAVAILABLE" {
				t.Fatalf("%v returned %v for identity HTTP %d", command, ce, status)
			}
		}
		out, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "cloud", "comment", "list", "--pr", "ws/demo/1")
		if err != nil || !strings.Contains(out, `"id": 1`) || strings.Contains(out, `"is_self"`) {
			t.Fatalf("ordinary listing with unknown identity: %s, %v", out, err)
		}
	}
}

func TestPRUpdateDescriptionFileAndMentionGuards(t *testing.T) {
	var hits int32
	var sentDesc string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1":
			_, _ = w.Write([]byte(`{"id":1,"version":4,"title":"t","description":"old"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1":
			var body struct {
				Description string `json:"description"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			sentDesc = body.Description
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 1, "version": 5, "description": body.Description})
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()

	descBody := "Reviewed with @\"Thomas.Zhuang\" and kept `@Override` plus literal \\n intact.\n"
	descPath := filepath.Join(t.TempDir(), "desc.md")
	if err := os.WriteFile(descPath, []byte(descBody), 0o600); err != nil {
		t.Fatal(err)
	}

	// Combining --description and --description-file fails before network.
	_, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"pr", "update", "PROJ/demo/1", "--description", "x", "--description-file", descPath)
	if err == nil || cerrors.AsCLIError(err).Code != "BAD_PR_FLAGS" {
		t.Fatalf("want BAD_PR_FLAGS, got %v", err)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("expected 0 HTTP requests on BAD_PR_FLAGS, got %d", hits)
	}

	// Inline comment with unquoted @Thomas.Zhuang fails before fetching PR diff when writes or --dry-run are active,
	// while read-only mode without --dry-run still returns READONLY_BLOCKED.
	_, _, err = runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"comment", "add", "--pr", "PROJ/demo/1", "--inline", "main.go:10", "--content", "cc @Thomas.Zhuang")
	if err == nil || cerrors.AsCLIError(err).Code != apiclient.CodeUnquotedMention {
		t.Fatalf("want %s on inline comment add, got %v", apiclient.CodeUnquotedMention, err)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("expected 0 HTTP requests before inline diff fetch when mention is invalid, got %d", hits)
	}

	// pr update --description-file sends exact bytes including quoted @"Thomas.Zhuang".
	if _, _, err := runCommandCaptureBoth(t, false, "", srv.URL, "datacenter",
		"--format", "json", "pr", "update", "PROJ/demo/1", "--description-file", descPath); err != nil {
		t.Fatalf("pr update --description-file failed: %v", err)
	}
	if sentDesc != descBody {
		t.Fatalf("sentDesc = %q, want %q", sentDesc, descBody)
	}
}

func TestDiffTruncationNoticeQuotesArguments(t *testing.T) {
	const path = "release notes/it's ready.md"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"truncated":true,"diffs":[{"destination":{"toString":"release notes/it's ready.md"}}]}`))
	}))
	defer srv.Close()
	ref := srv.URL + "/projects/PROJ/repos/demo/pull-requests/1/overview?foo=1&bar=2"
	for _, scoped := range []bool{false, true} {
		args := []string{"pr", "diff", ref}
		if scoped {
			args = append(args, "--path", path)
		}
		_, stderr, err := runCommandCaptureBoth(t, false, "", srv.URL, "datacenter", args...)
		if err != nil {
			t.Fatal(err)
		}
		var message struct {
			Notice struct {
				Files []string `json:"truncated_files"`
				Steps []string `json:"next_steps"`
			} `json:"_notice"`
		}
		if err := json.Unmarshal([]byte(stderr), &message); err != nil {
			t.Fatalf("notice: %v, %s", err, stderr)
		}
		n := message.Notice
		if len(n.Files) != 1 || n.Files[0] != path || len(n.Steps) != 2 {
			t.Fatalf("notice = %+v", n)
		}
		for _, step := range n.Steps {
			if !strings.Contains(step, "'"+ref+"'") {
				t.Fatalf("unquoted PR reference: %q", step)
			}
		}
		if !scoped && !strings.HasSuffix(n.Steps[0], `--path 'release notes/it'"'"'s ready.md'`) {
			t.Fatalf("unquoted path: %q", n.Steps[0])
		}
	}
}
