package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/angelmsger/bitbucket-cli/pkg/constants"
	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
	"github.com/angelmsger/bitbucket-cli/pkg/transport"
)

// Client is the flavor-agnostic Bitbucket API surface. All methods return
// normalized models; flavor-specific request shapes are hidden. It is the
// union of Reader and Writer, so every method is classified as one or the
// other; NewReadOnly relies on that split.
type Client interface {
	Reader
	Writer
}

// Reader is the part of Client that never changes remote state: lookups,
// listings, connectivity probes, and the --dry-run preview. The read-only
// wrapper delegates exactly this interface, so a method that can mutate
// Bitbucket must never be declared here.
type Reader interface {
	Flavor() Flavor
	BaseURL() string
	Ping(ctx context.Context) (ServerInfo, error)

	CurrentUser(ctx context.Context) (*User, error)

	ListWorkspaces(ctx context.Context, opt WorkspaceListOpts) (ListResult[Workspace], error)
	GetWorkspace(ctx context.Context, slug string) (*Workspace, error)

	ListUsers(ctx context.Context, opt UserListOpts) (ListResult[User], error)
	GetUser(ctx context.Context, selector string) (*User, error)

	ListTags(ctx context.Context, opt TagListOpts) (ListResult[Tag], error)
	GetTag(ctx context.Context, repo RepoRef, name string) (*Tag, error)

	ListRepositories(ctx context.Context, opt RepoListOpts) (ListResult[Repository], error)
	GetRepository(ctx context.Context, ref RepoRef) (*Repository, error)

	ListPRs(ctx context.Context, opt PRListOpts) (ListResult[PullRequest], error)
	ListMyPRs(ctx context.Context, opt MyPRListOpts) (ListResult[PullRequest], error)
	GetPR(ctx context.Context, opt GetPROpts) (*PullRequest, error)
	GetPRDiff(ctx context.Context, repo RepoRef, id int) (string, error)
	ListPRCommits(ctx context.Context, opt PRListOpts) (ListResult[Commit], error)
	ListPRActivity(ctx context.Context, opt PRListOpts) (ListResult[Activity], error)

	ListPRComments(ctx context.Context, opt ListPRCommentsOpts) (ListResult[Comment], error)

	ListBranches(ctx context.Context, opt BranchListOpts) (ListResult[Branch], error)
	GetBranch(ctx context.Context, repo RepoRef, name string) (*Branch, error)

	GetCommit(ctx context.Context, repo RepoRef, hash string) (*Commit, error)
	GetCommitStat(ctx context.Context, repo RepoRef, hash string) (*CommitStat, error)
	ListCommits(ctx context.Context, opt ListCommitsOpts) (ListResult[Commit], error)
	CompareCommits(ctx context.Context, req CompareCommitsReq) (ListResult[Commit], error)

	// v0.2: source browsing.
	ListFiles(ctx context.Context, opt FileListOpts) (ListResult[FileEntry], error)
	GetFile(ctx context.Context, opt FileGetOpts) (*FileContent, error)
	Tree(ctx context.Context, opt TreeOpts) (ListResult[FileEntry], error)

	// v0.2: PR file-level operations.
	ListPRFiles(ctx context.Context, repo RepoRef, id int) (ListResult[Diffstat], error)
	ListPRFilesPage(ctx context.Context, opt ListPRFilesOpts) (ListResult[Diffstat], error)
	GetPRDiffByPath(ctx context.Context, repo RepoRef, id int, path string) (string, error)
	GetPRDiffDetail(ctx context.Context, repo RepoRef, id int, path string) (*PRDiffResult, error)
	GetPRFileDiffs(ctx context.Context, repo RepoRef, id int, path string) ([]FileDiff, error)
	ListPRThreads(ctx context.Context, repo RepoRef, id int) (ListResult[Thread], error)

	// v0.2: PR merge readiness + CI status.
	CheckPRMerge(ctx context.Context, repo RepoRef, id int) (*MergeCheck, error)
	ListCommitStatuses(ctx context.Context, repo RepoRef, hash string) (ListResult[BuildStatus], error)
	ListPRStatuses(ctx context.Context, repo RepoRef, id int) (ListResult[BuildStatus], error)
	GetPRStatus(ctx context.Context, repo RepoRef, id int) (*PRStatus, error)

	// PlanPRReview validates a composite review (source commit check + inline
	// diff anchors + vote plan) without sending any write requests.
	PlanPRReview(ctx context.Context, req SubmitPRReviewReq) (*PRReviewPlan, error)

	// DescribeWrite returns the request a write would send, without sending
	// it; --dry-run previews use it, so it stays usable in read-only mode.
	DescribeWrite(ctx context.Context, op any) (WriteRequestPlan, error)
}

// Writer is the part of Client that changes remote state. The read-only
// wrapper (NewReadOnly) blocks each method explicitly, so adding one here
// without its blocking override fails compilation.
type Writer interface {
	CreateRepository(ctx context.Context, req CreateRepoReq) (*Repository, error)
	ForkRepository(ctx context.Context, req ForkRepoReq) (*Repository, error)
	DeleteRepository(ctx context.Context, req DeleteRepoReq) error

	CreatePR(ctx context.Context, req CreatePRReq) (*PullRequest, error)
	UpdatePR(ctx context.Context, req UpdatePRReq) (*PullRequest, error)
	DeclinePR(ctx context.Context, req DeclinePRReq) (*PullRequest, error)
	MergePR(ctx context.Context, req MergePRReq) (*PullRequest, error)
	ApprovePR(ctx context.Context, req ApprovePRReq) error
	RequestPRChanges(ctx context.Context, req RequestChangesReq) error
	SubmitPRReview(ctx context.Context, req SubmitPRReviewReq) (*PRReviewResult, error)

	AddPRComment(ctx context.Context, req AddPRCommentReq) (*Comment, error)
	UpdatePRComment(ctx context.Context, req UpdatePRCommentReq) (*Comment, error)
	DeletePRComment(ctx context.Context, req DeletePRCommentReq) error
	ResolvePRComment(ctx context.Context, req ResolvePRCommentReq) (*Comment, error)
	ReactPRComment(ctx context.Context, req ReactPRCommentReq) (*Reaction, error)

	CreateBranch(ctx context.Context, req CreateBranchReq) (*Branch, error)
	DeleteBranch(ctx context.Context, req DeleteBranchReq) error
}

// apiClient is the single Client implementation. Per-flavor behaviour is
// selected by the flavor field and the helpers in dialect.go / mapping.go.
type apiClient struct {
	flavor      Flavor
	baseURL     string
	pageSize    int
	http        *transport.Client
	warningSink WarningSink
}

// Config configures a Client.
type Config struct {
	Flavor    Flavor
	BaseURL   string
	PageSize  int
	Transport *transport.Client
	// WarningSink receives recoverable warnings such as optional metadata
	// lookups failing before a write. Nil keeps library callers quiet.
	WarningSink WarningSink
}

// New builds a Client. The transport must already carry the auth decorator.
func New(cfg Config) Client {
	ps := cfg.PageSize
	if ps <= 0 {
		ps = constants.DefaultPageSize
	}
	if ps > constants.MaxPageSize {
		ps = constants.MaxPageSize
	}
	return &apiClient{
		flavor:      cfg.Flavor,
		baseURL:     strings.TrimRight(cfg.BaseURL, "/"),
		pageSize:    ps,
		http:        cfg.Transport,
		warningSink: cfg.WarningSink,
	}
}

func (c *apiClient) Flavor() Flavor  { return c.flavor }
func (c *apiClient) BaseURL() string { return c.baseURL }

func (c *apiClient) warn(w Warning) {
	if c.warningSink != nil {
		c.warningSink(w)
	}
}

// limitOf returns the effective page size for a ListOpts.
func (c *apiClient) limitOf(opt ListOpts) int {
	if opt.Limit > 0 {
		if opt.Limit > constants.MaxPageSize {
			return constants.MaxPageSize
		}
		return opt.Limit
	}
	return c.pageSize
}

// getJSON performs a GET and decodes the JSON body into out.
func (c *apiClient) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	return c.doJSON(ctx, http.MethodGet, path, query, nil, out)
}

// getJSONWithHeader performs a GET, decodes the JSON body into out, and returns
// one response header (used on Data Center to read X-AUSERNAME from an already
// issued GET without an extra round trip).
func (c *apiClient) getJSONWithHeader(ctx context.Context, path string, query url.Values, header string, out any) (string, error) {
	endpoint := c.absEndpoint(path, query)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return "", cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REQUEST", "failed to build request")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(ctx, req)
	if err != nil {
		return "", cerrors.Wrap(err, cerrors.CategoryNetwork, "NETWORK",
			fmt.Sprintf("request to %s failed", endpoint))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", c.httpError(resp)
	}
	hdr := resp.Header.Get(header)
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return hdr, nil
	}
	rawResp, _ := io.ReadAll(resp.Body)
	if len(bytes.TrimSpace(rawResp)) == 0 {
		return hdr, nil
	}
	if err := decodeJSON(rawResp, out); err != nil {
		return hdr, cerrors.AsCLIError(err).WithHTTPStatus(resp.StatusCode)
	}
	return hdr, nil
}

// getResponseHeader performs a GET and returns one response header, discarding
// the body. Data Center reports the authenticated user only in the X-AUSERNAME
// header rather than through any "current user" endpoint, so reading a header
// is the sole way to answer whoami there.
func (c *apiClient) getResponseHeader(ctx context.Context, path, header string, query url.Values) (string, error) {
	endpoint := c.absEndpoint(path, query)

	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return "", cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REQUEST", "failed to build request")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(ctx, req)
	if err != nil {
		return "", cerrors.Wrap(err, cerrors.CategoryNetwork, "NETWORK",
			fmt.Sprintf("request to %s failed", endpoint))
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", c.httpError(resp)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.Header.Get(header), nil
}

// getDiffBody performs a GET against a diff endpoint and returns the response
// body together with its Content-Type. Bitbucket serves the PR diff as either
// unified-diff text or a JSON hunk model depending on the deployment, and some
// Data Center instances ignore the Accept header entirely — so the caller must
// inspect the actual content type rather than trust a requested format. We
// advertise a preference for text but explicitly accept JSON so a JSON-only
// server still returns 200 instead of 406.
func (c *apiClient) getDiffBody(ctx context.Context, path string, query url.Values) (body, contentType string, err error) {
	endpoint := c.absEndpoint(path, query)
	req, rerr := http.NewRequest(http.MethodGet, endpoint, nil)
	if rerr != nil {
		return "", "", cerrors.Wrap(rerr, cerrors.CategoryUsage, "BAD_REQUEST", "failed to build request")
	}
	req.Header.Set("Accept", "text/plain, application/json")
	resp, derr := c.http.Do(ctx, req)
	if derr != nil {
		return "", "", cerrors.Wrap(derr, cerrors.CategoryNetwork, "NETWORK",
			fmt.Sprintf("request to %s failed", endpoint))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", c.httpError(resp)
	}
	raw, _ := io.ReadAll(resp.Body)
	return string(raw), resp.Header.Get("Content-Type"), nil
}

// doJSON performs an HTTP request and decodes a JSON response into out.
// Non-2xx responses are converted into structured *errors.CLIError values.
func (c *apiClient) doJSON(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	endpoint := c.absEndpoint(path, query)

	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return cerrors.Wrap(err, cerrors.CategoryInternal, "ENCODE", "failed to encode request body")
		}
		reqBody = bytes.NewReader(raw)
	}

	req, err := http.NewRequest(method, endpoint, reqBody)
	if err != nil {
		return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REQUEST", "failed to build request")
	}
	req.Header.Set("Accept", "application/json")
	// Writes declare JSON even without a body: Data Center's XSRF guard rejects
	// a POST with no Content-Type (such as approve) with HTTP 403.
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(ctx, req)
	if err != nil {
		return cerrors.Wrap(err, cerrors.CategoryNetwork, "NETWORK",
			fmt.Sprintf("request to %s failed", endpoint))
	}
	defer resp.Body.Close()

	// Only a 2xx acknowledges a request: an unfollowed redirect is not success,
	// and for a write it leaves the outcome unknown.
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return c.httpError(resp)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	rawResp, _ := io.ReadAll(resp.Body)
	if len(bytes.TrimSpace(rawResp)) == 0 {
		return nil
	}
	// A decode error keeps the response status, so a write the server
	// acknowledged (2xx) reports that it succeeded.
	if err := decodeJSON(rawResp, out); err != nil {
		return cerrors.AsCLIError(err).WithHTTPStatus(resp.StatusCode)
	}
	return nil
}

func (c *apiClient) absEndpoint(path string, query url.Values) string {
	endpoint := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		endpoint = c.baseURL + path
	}
	if len(query) > 0 {
		sep := "?"
		if strings.Contains(endpoint, "?") {
			sep = "&"
		}
		endpoint += sep + query.Encode()
	}
	return endpoint
}

// decodeJSON unmarshals a server response body into out, surfacing parse errors
// with a body snippet so a shape mismatch is diagnosable.
func decodeJSON(body []byte, out any) error {
	if err := json.Unmarshal(body, out); err != nil {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 200 {
			snippet = snippet[:200] + "…"
		}
		return cerrors.Wrap(err, cerrors.CategoryParse, "DECODE",
			fmt.Sprintf("could not decode the server response: %v", err)).
			WithHint("The server's JSON did not match what bitbucket-cli expected; " +
				"this is likely a client bug, not a failed request.").
			WithNextSteps("Report it with this snippet: " + snippet)
	}
	return nil
}

// httpError turns a non-2xx response into a classified CLIError.
func (c *apiClient) httpError(resp *http.Response) error {
	cat := cerrors.FromHTTPStatus(resp.StatusCode)
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	msg := fmt.Sprintf("Bitbucket returned HTTP %d", resp.StatusCode)
	detail, exception := apiErrorDetail(snippet)
	if detail != "" {
		msg += ": " + detail
	}
	code := "HTTP_" + http.StatusText(resp.StatusCode)
	if resp.StatusCode >= 300 && resp.StatusCode < 400 && sentAWrite(resp.Request) {
		// The kit's transport hands a write its redirect instead of following
		// it. 0.28.0 reported a redirected write as HTTP_REDIRECTED, so a
		// write's 3xx keeps that code; http_status says which redirect it was.
		// A read's 3xx (a 304, say) keeps its own code, as in 0.28.0.
		code = "HTTP_REDIRECTED"
	}
	permission401 := c.flavor == FlavorDataCenter && resp.StatusCode == http.StatusUnauthorized &&
		exception == "com.atlassian.bitbucket.AuthorisationException" &&
		!strings.EqualFold(resp.Header.Get("X-AUSERNAME"), "anonymous")
	if permission401 {
		cat = cerrors.CategoryPermission
	}
	e := cerrors.New(cat, code, msg).WithHTTPStatus(resp.StatusCode)
	if permission401 {
		e = e.WithHint("Data Center denied access to this resource. Verify the active identity, token permissions and repository access.").
			WithNextSteps("bitbucket-cli whoami", "Check the account and token permissions for this repository and action.")
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		// The kit's transport returns a redirect it does not follow: a
		// write's, a 304, or the tenth hop of a read. The kit's redirect rule
		// reports it; for a write, the write rule then replaces its hint with
		// its own.
		loc, _ := resp.Location()
		e = e.WithRedirect(loc, redirectGuide)
	}
	return e
}

// redirectGuide is what a redirect's error tells the user to check.
var redirectGuide = cerrors.RedirectGuide{Setting: "--base-url", Steps: []string{"bitbucket-cli doctor"}}

// sentAWrite reports whether req, the request a response answered, is a
// write. Every read is a GET (an empty method is one too).
func sentAWrite(req *http.Request) bool {
	return req != nil && req.Method != "" && req.Method != http.MethodGet && req.Method != http.MethodHead
}

// apiErrorDetail reads the Cloud or Data Center error envelope.
func apiErrorDetail(raw []byte) (message, exception string) {
	var data struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Errors []struct {
			Message       string `json:"message"`
			ExceptionName string `json:"exceptionName"`
		} `json:"errors"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return "", ""
	}
	if data.Error.Message != "" || len(data.Errors) == 0 {
		return data.Error.Message, ""
	}
	return data.Errors[0].Message, data.Errors[0].ExceptionName
}
