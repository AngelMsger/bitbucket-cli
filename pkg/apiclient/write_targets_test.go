package apiclient

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/angelmsger/agent-cli-kit/doctor"
	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
	"github.com/angelmsger/bitbucket-cli/pkg/transport"
)

var writeTestRepo = RepoRef{Workspace: "PROJ", Slug: "repo"}

// A write that fails after it was sent may have been applied, so its error must
// never read as retryable: it says the outcome is unknown and names the read
// that shows the remote state. Before the kit's write rule these errors carried
// the transport's retryable:true, inviting an agent to repeat the write.
func TestWriteFailuresAreUnknownOutcomes(t *testing.T) {
	cases := []struct {
		name   string
		flavor Flavor
		write  func(Client) error
		target cerrors.WriteTarget
	}{
		{"add comment", FlavorDataCenter, func(c Client) error {
			_, err := c.AddPRComment(context.Background(), AddPRCommentReq{Repo: writeTestRepo, PRID: 7, Content: "hi"})
			return err
		}, commentWriteTarget(writeTestRepo, 7, 0)},
		{"approve", FlavorDataCenter, func(c Client) error {
			return c.ApprovePR(context.Background(), ApprovePRReq{Repo: writeTestRepo, ID: 7, Approve: true})
		}, prReviewWriteTarget(writeTestRepo, 7)},
		{"delete branch", FlavorDataCenter, func(c Client) error {
			return c.DeleteBranch(context.Background(), DeleteBranchReq{Repo: writeTestRepo, Name: "feature/x"})
		}, branchWriteTarget(writeTestRepo, "feature/x")},
		{"create repository", FlavorCloud, func(c Client) error {
			_, err := c.CreateRepository(context.Background(), CreateRepoReq{Workspace: "PROJ", Slug: "repo"})
			return err
		}, repoWriteTarget(writeTestRepo)},
		{"fork repository", FlavorCloud, func(c Client) error {
			_, err := c.ForkRepository(context.Background(), ForkRepoReq{Source: writeTestRepo, Workspace: "team"})
			return err
		}, forkWriteTarget(ForkRepoReq{Source: writeTestRepo, Workspace: "team"})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newWriteTestClient(t, tc.flavor, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			ce := cerrors.AsCLIError(tc.write(c))
			if ce.Category != cerrors.CategoryServer || ce.HTTPStatus != 503 || ce.Retryable {
				t.Fatalf("got category %s, status %d, retryable %v; want a non-retryable server 503",
					ce.Category, ce.HTTPStatus, ce.Retryable)
			}
			if !strings.HasPrefix(ce.Message, "Write outcome is unknown for "+tc.target.Description) {
				t.Fatalf("message %q does not name the write target", ce.Message)
			}
			if len(ce.NextSteps) == 0 || ce.NextSteps[0] != tc.target.ReadSteps[0] {
				t.Fatalf("next steps %q, want the target's read %q", ce.NextSteps, tc.target.ReadSteps)
			}
		})
	}
}

// A definite refusal shows nothing was written, so it keeps its own code and
// guidance.
func TestWriteRefusalPassesThrough(t *testing.T) {
	c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	ce := cerrors.AsCLIError(c.ApprovePR(context.Background(), ApprovePRReq{Repo: writeTestRepo, ID: 7, Approve: true}))
	if ce.Category != cerrors.CategoryNotFound || strings.Contains(ce.Message, "Write outcome") {
		t.Fatalf("got %s %q; want the 404 unchanged", ce.Category, ce.Message)
	}
}

func TestWriteAcknowledgedButUndecodable(t *testing.T) {
	c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":`))
	}))
	_, err := c.AddPRComment(context.Background(), AddPRCommentReq{Repo: writeTestRepo, PRID: 7, Content: "hi"})
	if ce := cerrors.AsCLIError(err); ce.Code != cerrors.CodeWriteSucceededResponseInvalid || ce.Retryable {
		t.Fatalf("got %s retryable=%v; want %s, not retryable", ce.Code, ce.Retryable, cerrors.CodeWriteSucceededResponseInvalid)
	}
}

// Cloud's resolve endpoint does not return the comment, so the client reads it
// back. When that read fails the resolve still happened: the error says so and
// must not invite a second resolve.
func TestCloudResolveReadBackFailureKeepsTheWrite(t *testing.T) {
	c := newWriteTestClient(t, FlavorCloud, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	_, err := c.ResolvePRComment(context.Background(), ResolvePRCommentReq{Repo: writeTestRepo, PRID: 7, ID: 9, Resolve: true})
	ce := cerrors.AsCLIError(err)
	if ce.Code != cerrors.CodeWriteSucceededReadFailed || ce.Retryable ||
		!strings.HasPrefix(ce.Message, "Write succeeded for comment 9 on pull request PROJ/repo/7") {
		t.Fatalf("got %s retryable=%v %q; want %s", ce.Code, ce.Retryable, ce.Message, cerrors.CodeWriteSucceededReadFailed)
	}
}

// A merge that succeeded must never read as retryable because its source-branch
// cleanup failed. The cleanup keeps its own outcome: a refused delete kept the
// branch, a failed one leaves it unknown, and both name the branch read.
func TestMergeBranchCleanupKeepsTheDeleteOutcome(t *testing.T) {
	for name, tc := range map[string]struct {
		status   int
		code     string
		category cerrors.Category
	}{
		"refused": {http.StatusForbidden, "PR_MERGED_BRANCH_KEPT", cerrors.CategoryPermission},
		"unknown": {http.StatusServiceUnavailable, "PR_MERGED_BRANCH_DELETE_UNKNOWN", cerrors.CategoryServer},
	} {
		t.Run(name, func(t *testing.T) {
			fromRef := map[string]any{
				"displayId": "feature", "latestCommit": "merged-tip",
				"repository": map[string]any{"slug": "repo", "project": map[string]any{"key": "FORK"}},
			}
			c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method {
				case http.MethodGet:
					_ = json.NewEncoder(w).Encode(map[string]any{"id": 3, "version": 2, "fromRef": fromRef})
				case http.MethodPost:
					_ = json.NewEncoder(w).Encode(map[string]any{"id": 3, "version": 3, "state": "MERGED", "fromRef": fromRef})
				default:
					w.WriteHeader(tc.status)
				}
			}))
			pr, err := c.MergePR(context.Background(), MergePRReq{Repo: writeTestRepo, ID: 3, CloseSourceBranch: true})
			ce := cerrors.AsCLIError(err)
			if pr == nil || ce.Code != tc.code || ce.Category != tc.category || ce.HTTPStatus != tc.status || ce.Retryable {
				t.Fatalf("got pr=%v %s/%s status %d retryable=%v; want the merged PR and a non-retryable %s %s",
					pr != nil, ce.Code, ce.Category, ce.HTTPStatus, ce.Retryable, tc.category, tc.code)
			}
			if !strings.HasPrefix(ce.Message, "Write succeeded for pull request PROJ/repo/3") ||
				len(ce.NextSteps) == 0 || ce.NextSteps[0] != "bitbucket-cli branch get 'feature' --repo 'FORK/repo'" {
				t.Fatalf("message %q, next steps %q; want the merge reported done and the branch read", ce.Message, ce.NextSteps)
			}
		})
	}
}

// The transport returns a write's redirect instead of following it, so a
// redirect (here to a login page) is an unknown outcome with its status and
// the code 0.28.0 gave a redirected write, HTTP_REDIRECTED. Before, a 302
// was followed with a GET and reported as HTTP_REDIRECTED, but a 307 or 308
// sent the approve again and read as approved.
func TestRedirectedWriteIsAnUnknownOutcome(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var landed int
			c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/login" {
					landed++
					w.Header().Set("Content-Type", "text/html")
					_, _ = w.Write([]byte("<html>sign in</html>"))
					return
				}
				http.Redirect(w, r, "/login", status)
			}))
			err := c.ApprovePR(context.Background(), ApprovePRReq{Repo: writeTestRepo, ID: 7, Approve: true})
			ce := cerrors.AsCLIError(err)
			if ce == nil || ce.Code != "HTTP_REDIRECTED" || ce.Retryable || ce.HTTPStatus != status || landed != 0 ||
				!strings.HasPrefix(ce.Message, "Write outcome is unknown for your review on pull request") ||
				!strings.Contains(ce.Hint, "answered it with a redirect") {
				t.Fatalf("got %+v after %d login page requests; want an unknown outcome with the %d", ce, landed, status)
			}
		})
	}
}

// A read's 3xx is not a redirected write: it keeps its own code, as in 0.28.0.
// It is not retryable (0.28.0 said "retry later"): the same request gets the
// same answer.
func TestReadRedirectStatusKeepsItsCode(t *testing.T) {
	c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}))
	_, err := c.GetBranch(context.Background(), writeTestRepo, "feature")
	ce := cerrors.AsCLIError(err)
	if ce == nil || ce.Code != "HTTP_"+http.StatusText(http.StatusNotModified) || ce.HTTPStatus != http.StatusNotModified ||
		ce.Retryable || !strings.Contains(ce.Hint, "HTTP 304 and no redirect target") {
		t.Fatalf("got %+v; want the read's own 304 code, not retryable", ce)
	}
}

// A file, diff or identity read that gets a 3xx back (a 304, or the tenth
// hop of a loop) is an error, not an empty file, diff or user. 0.28.0 took
// any status below 400 as the answer.
func TestRawReadRedirectIsAnError(t *testing.T) {
	reads := map[string]func(Client) error{
		"file get": func(c Client) error {
			_, err := c.GetFile(context.Background(), FileGetOpts{Repo: writeTestRepo, Ref: "main", Path: "README.md"})
			return err
		},
		"pr diff": func(c Client) error {
			_, err := c.GetPRDiff(context.Background(), writeTestRepo, 7)
			return err
		},
	}
	for name, read := range reads {
		for _, status := range []int{http.StatusNotModified, http.StatusFound} {
			c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if status == http.StatusFound {
					http.Redirect(w, r, r.URL.Path, status)
					return
				}
				w.WriteHeader(status)
			}))
			ce := cerrors.AsCLIError(read(c))
			if ce == nil || ce.HTTPStatus != status || ce.Retryable {
				t.Fatalf("%s %d: got %+v; want the %d as an error, not retryable", name, status, ce, status)
			}
		}
	}
}

// A read that loops through redirects ends at the tenth hop, which is
// reported with the kit's redirect rule: its own code (HTTP_Found), not
// retryable, a hint naming --base-url and doctor first. 0.28.0 reported
// NETWORK (exit 8, retryable). doctor reports it as redirected.
func TestReadRedirectLoopIsReportedNotRetried(t *testing.T) {
	var sent atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		http.Redirect(w, r, r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	c := New(Config{Flavor: FlavorDataCenter, BaseURL: srv.URL, Transport: transport.New(transport.Options{MaxRetries: 2})})
	_, err := c.Ping(context.Background())
	ce := cerrors.AsCLIError(err)
	if ce == nil || ce.Code != "HTTP_Found" || ce.HTTPStatus != http.StatusFound || ce.Retryable ||
		!strings.Contains(ce.Hint, "check --base-url first") ||
		len(ce.NextSteps) == 0 || ce.NextSteps[0] != "bitbucket-cli doctor" {
		t.Fatalf("got %+v; want HTTP_Found 302, not retryable", ce)
	}
	if got := sent.Load(); got != 10 {
		t.Fatalf("requests = %d, want 10 (no retry)", got)
	}
	if got := doctor.Status(err); got != doctor.StatusRedirected {
		t.Fatalf("doctor.Status = %q, want redirected", got)
	}
	if got := doctor.Detail(err); !strings.Contains(got, "Bitbucket returned HTTP 302. The server redirected the request to ") {
		t.Fatalf("doctor.Detail = %q", got)
	}
}

// A branch is not found only once every substring match has been read. The
// read after an uncertain branch create or delete is branch get, which used
// to give up after the first 50 matches.
func TestGetBranchFollowsEveryPage(t *testing.T) {
	var starts []string
	c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		start := r.URL.Query().Get("start")
		starts = append(starts, start)
		if start == "" || start == "0" {
			_, _ = w.Write([]byte(`{"values":[{"id":"refs/heads/feature-a","displayId":"feature-a"}],"isLastPage":false,"nextPageStart":50}`))
			return
		}
		_, _ = w.Write([]byte(`{"values":[{"id":"refs/heads/feature","displayId":"feature"}],"isLastPage":true}`))
	}))
	b, err := c.GetBranch(context.Background(), writeTestRepo, "feature")
	if err != nil || b.Name != "feature" || len(starts) != 2 {
		t.Fatalf("got %+v, %v after pages %q; want feature from the second page", b, err, starts)
	}
}

// Data Center lists PRs from a branch as outgoing from the branch's own
// repository, so an uncertain cross-fork create is read in the fork. Cloud
// keeps the PR in its destination repository.
func TestCreatePRReadFindsCrossForkPRs(t *testing.T) {
	req := CreatePRReq{Repo: writeTestRepo, Source: "feature", SourceRepo: "FORK/repo", Destination: "main"}
	for flavor, want := range map[Flavor]string{
		FlavorDataCenter: "bitbucket-cli pr list --repo 'FORK/repo' --source 'feature' --state ALL --limit 25",
		FlavorCloud:      "bitbucket-cli pr list --repo 'PROJ/repo' --source 'feature' --state ALL --limit 25",
	} {
		if got := createPRWriteTarget(flavor, req).ReadSteps[0]; got != want {
			t.Errorf("%s read %q, want %q", flavor, got, want)
		}
	}
}

// Cloud filters pr list --source and --target server-side; both flags used to
// be ignored there, so the read after an uncertain create listed every PR.
func TestCloudPRListFiltersBranches(t *testing.T) {
	var q string
	c := newWriteTestClient(t, FlavorCloud, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"values":[]}`))
	}))
	if _, err := c.ListPRs(context.Background(), PRListOpts{Repo: writeTestRepo, Source: "feature", Target: "main"}); err != nil {
		t.Fatal(err)
	}
	if q != `source.branch.name="feature" AND destination.branch.name="main"` {
		t.Fatalf("q = %q", q)
	}
}

type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(req *http.Request) (*http.Response, error) { return f(req) }

// A library caller can pass its own HTTP client in Config.Transport: one that
// follows redirects by Go's policy, or one that builds responses without
// Request. A write's redirect is still an unknown outcome under the code
// 0.28.0 gave it, HTTP_REDIRECTED, never the login page's 200.
func TestCallerClientRedirectedWriteIsAnUnknownOutcome(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			_, _ = w.Write([]byte("<html>sign in</html>"))
			return
		}
		http.Redirect(w, r, "/login", http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	synthetic := doerFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"/login"}},
			Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	for name, doer := range map[string]transport.Doer{"following client": &http.Client{}, "response without Request": synthetic} {
		c := New(Config{Flavor: FlavorDataCenter, BaseURL: srv.URL, Transport: transport.New(transport.Options{Doer: doer})})
		ce := cerrors.AsCLIError(c.ApprovePR(context.Background(), ApprovePRReq{Repo: writeTestRepo, ID: 7, Approve: true}))
		if ce == nil || ce.Code != "HTTP_REDIRECTED" || ce.Retryable || ce.HTTPStatus != http.StatusFound ||
			!strings.HasPrefix(ce.Message, "Write outcome is unknown") {
			t.Fatalf("%s: got %+v; want an unknown outcome with HTTP_REDIRECTED and the 302", name, ce)
		}
	}
}
