package apiclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/angelmsger/bitbucket-cli/pkg/transport"
)

// offlineClient builds a client with a fixed base URL and no server. It is only
// valid for DescribeWrite when the request explicitly bypasses any pre-fetch;
// anything that resolves server state will fail on dial.
func offlineClient(flavor Flavor) Client {
	return New(Config{Flavor: flavor, BaseURL: "https://bb.example", Transport: transport.New(transport.Options{})})
}

// TestCapabilityMatrixComplete is the guard that keeps the divergence table
// honest: every listed capability must spell out BOTH flavors, and any
// non-native support must carry a reason (surfaced in errors / help). A new
// capability added without covering both flavors fails here.
func TestCapabilityMatrixComplete(t *testing.T) {
	for cap, byFlavor := range CapabilityMatrix() {
		for _, f := range []Flavor{FlavorCloud, FlavorDataCenter} {
			s, ok := byFlavor[f]
			if !ok {
				t.Errorf("capability %q missing an entry for flavor %q", cap, f)
				continue
			}
			if s.Level != SupportNative && strings.TrimSpace(s.Reason) == "" {
				t.Errorf("capability %q on %q is %q but has no reason", cap, f, s.Level)
			}
			if s.Since != "" && !parseServerVersion(s.Since).known {
				t.Errorf("capability %q on %q has an unparseable Since %q", cap, f, s.Since)
			}
			if s.Before != nil && s.Since == "" {
				t.Errorf("capability %q on %q has Before without Since", cap, f)
			}
			if b := s.Before; b != nil {
				if b.Since != "" || b.Before != nil {
					t.Errorf("capability %q on %q nests a version floor inside Before", cap, f)
				}
				if b.Level != SupportNative && strings.TrimSpace(b.Reason) == "" {
					t.Errorf("capability %q on %q before %s is %q but has no reason", cap, f, s.Since, b.Level)
				}
			}
		}
	}
}

// Both flavors must preview the same request they execute.
func TestRequestChangesMatchesRegistry(t *testing.T) {
	for _, flavor := range []Flavor{FlavorCloud, FlavorDataCenter} {
		for _, request := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/request=%t", flavor, request), func(t *testing.T) {
				if !capabilitySupportFor(CapPRRequestChanges, flavor).Supported() {
					t.Fatalf("flavor %q marks request-changes unsupported", flavor)
				}
				wantMethod, wantURI := http.MethodPost, "/2.0/repositories/PROJ/repo/pullrequests/7/request-changes"
				var wantBody map[string]any
				if !request {
					wantMethod = http.MethodDelete
				}
				if flavor == FlavorDataCenter {
					wantMethod = http.MethodPut
					wantURI = "/rest/api/1.0/projects/PROJ/repos/repo/pull-requests/7/participants/alice"
					wantBody = map[string]any{"status": "NEEDS_WORK"}
					if !request {
						wantBody = map[string]any{"status": "UNAPPROVED"}
					}
				}
				writes := 0
				var sentBody map[string]any
				c := newWriteTestClient(t, flavor, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch {
					case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/application-properties":
						w.Header().Set("X-AUSERNAME", "alice")
						_, _ = w.Write([]byte(`{"version":"8.19.0"}`))
					case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/users/alice":
						_, _ = w.Write([]byte(`{"name":"alice","slug":"alice","displayName":"Alice"}`))
					case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/repo/pull-requests/7":
						_, _ = w.Write([]byte(`{"id":7,"reviewers":[{"user":{"slug":"alice"},"status":"NEEDS_WORK"}]}`))
					case r.Method == wantMethod && r.URL.RequestURI() == wantURI:
						writes++
						if r.Body != nil && wantBody != nil {
							if err := json.NewDecoder(r.Body).Decode(&sentBody); err != nil {
								t.Errorf("decode body: %v", err)
							}
						}
						_, _ = w.Write([]byte(`{}`))
					default:
						t.Errorf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
						w.WriteHeader(http.StatusNotFound)
					}
				}))
				req := RequestChangesReq{Repo: RepoRef{Workspace: "PROJ", Slug: "repo"}, ID: 7, Request: request}
				plan, err := NewReadOnly(c).DescribeWrite(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				if writes != 0 {
					t.Fatalf("preview sent %d writes", writes)
				}
				if plan.Method != wantMethod || plan.URL != c.BaseURL()+wantURI {
					t.Fatalf("preview target = %s %s, want %s %s", plan.Method, plan.URL, wantMethod, wantURI)
				}
				if !reflect.DeepEqual(plan.Payload, anyOrNil(wantBody)) {
					t.Fatalf("preview payload = %#v, want %#v", plan.Payload, wantBody)
				}
				if err := c.RequestPRChanges(context.Background(), req); err != nil {
					t.Fatal(err)
				}
				if writes != 1 {
					t.Fatalf("live call sent %d writes, want 1", writes)
				}
				if wantBody != nil && !reflect.DeepEqual(sentBody, wantBody) {
					t.Fatalf("live payload = %#v, want %#v", sentBody, wantBody)
				}
			})
		}
	}
}

// anyOrNil keeps a nil map comparable with a nil `any` payload.
func anyOrNil(m map[string]any) any {
	if m == nil {
		return nil
	}
	return m
}

// Pin each backend's decline contract and prove the preview matches the live
// request without sending a write, including under local read-only posture.
func TestDeclinePRPayloadParity(t *testing.T) {
	for _, flavor := range []Flavor{FlavorCloud, FlavorDataCenter} {
		for _, message := range []string{"", "Superseded by the replacement PR"} {
			t.Run(string(flavor)+"/"+message, func(t *testing.T) {
				prPath := "/2.0/repositories/PROJ/repo/pullrequests/7"
				wantBody := map[string]any{"message": message}
				wantReads := 0
				if flavor == FlavorDataCenter {
					prPath = "/rest/api/1.0/projects/PROJ/repos/repo/pull-requests/7"
					wantBody = map[string]any{"version": float64(9)}
					if message != "" {
						wantBody["comment"] = message
					}
					wantReads = 1
				}
				wantURI := prPath + "/decline"
				if flavor == FlavorDataCenter {
					wantURI += "?version=9"
				}
				reads, writes := 0, 0
				var sentBody map[string]any
				c := newWriteTestClient(t, flavor, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					switch r.Method {
					case http.MethodGet:
						reads++
						if flavor != FlavorDataCenter || r.URL.RequestURI() != prPath {
							t.Errorf("unexpected version read: %s", r.URL.RequestURI())
						}
						_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "version": 9})
					case http.MethodPost:
						writes++
						if r.URL.RequestURI() != wantURI {
							t.Errorf("POST URI = %q, want %q", r.URL.RequestURI(), wantURI)
						}
						if err := json.NewDecoder(r.Body).Decode(&sentBody); err != nil {
							t.Errorf("decode decline body: %v", err)
						}
						_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "state": "DECLINED"})
					default:
						t.Errorf("unexpected method: %s", r.Method)
						w.WriteHeader(http.StatusMethodNotAllowed)
					}
				}))
				req := DeclinePRReq{Repo: RepoRef{Workspace: "PROJ", Slug: "repo"}, ID: 7, Message: message}
				plan, err := NewReadOnly(c).DescribeWrite(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				if reads != wantReads || writes != 0 {
					t.Fatalf("preview requests = %d reads, %d writes; want %d reads, no writes", reads, writes, wantReads)
				}
				if plan.Method != http.MethodPost || plan.URL != c.BaseURL()+wantURI {
					t.Fatalf("preview target = %s %s", plan.Method, plan.URL)
				}
				raw, err := json.Marshal(plan.Payload)
				if err != nil {
					t.Fatal(err)
				}
				var plannedBody map[string]any
				if err := json.Unmarshal(raw, &plannedBody); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(plannedBody, wantBody) {
					t.Fatalf("preview body = %v, want %v", plannedBody, wantBody)
				}
				pr, err := c.DeclinePR(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				if pr.ID != 7 || pr.State != "DECLINED" || reads != 2*wantReads || writes != 1 {
					t.Fatalf("decline result = %+v; requests = %d reads, %d writes", pr, reads, writes)
				}
				if !reflect.DeepEqual(sentBody, plannedBody) {
					t.Errorf("live body = %v, preview = %v", sentBody, plannedBody)
				}
			})
		}
	}
}

func TestForkImplicitTargetMatchesRegistry(t *testing.T) {
	req := ForkRepoReq{Source: RepoRef{Workspace: "source", Slug: "repo"}}
	for _, f := range []Flavor{FlavorCloud, FlavorDataCenter} {
		sup := capabilitySupportFor(CapRepoForkImplicitTarget, f)
		_, err := offlineClient(f).DescribeWrite(context.Background(), req)
		if sup.Supported() && err != nil {
			t.Errorf("flavor %q supports an implicit fork target but validation failed: %v", f, err)
		}
		if !sup.Supported() && err == nil {
			t.Errorf("flavor %q rejects an implicit fork target but validation allowed it", f)
		}
	}
}

func TestForkRepositoryPayloadGolden(t *testing.T) {
	req := ForkRepoReq{
		Source:    RepoRef{Workspace: "source", Slug: "repo"},
		Workspace: "target",
		Name:      "repo-fork",
	}

	cloud := describePayloadJSON(t, offlineClient(FlavorCloud), req)
	wantCloud := `{
  "name": "repo-fork",
  "workspace": {
    "slug": "target"
  }
}`
	if cloud != wantCloud {
		t.Errorf("Cloud fork payload drift:\n got:\n%s\nwant:\n%s", cloud, wantCloud)
	}

	dc := describePayloadJSON(t, offlineClient(FlavorDataCenter), req)
	wantDC := `{
  "name": "repo-fork",
  "project": {
    "key": "target"
  }
}`
	if dc != wantDC {
		t.Errorf("DC fork payload drift:\n got:\n%s\nwant:\n%s", dc, wantDC)
	}
}

// describePayloadJSON renders a write op's planned payload as canonical JSON
// (map keys sorted by encoding/json) for golden comparison.
func describePayloadJSON(t *testing.T, c Client, op any) string {
	t.Helper()
	plan, err := c.DescribeWrite(context.Background(), op)
	if err != nil {
		t.Fatalf("DescribeWrite: %v", err)
	}
	b, err := json.MarshalIndent(plan.Payload, "", "  ")
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return string(b)
}

// TestCreatePRPayloadGolden snapshots the exact create-PR wire payload for each
// flavor. The point is review-time visibility: if someone wires a new field on
// one flavor and forgets the other, the golden for that flavor changes and the
// other does not — the asymmetry is staring at you in the diff.
func TestCreatePRPayloadGolden(t *testing.T) {
	req := CreatePRReq{
		Repo: RepoRef{Workspace: "UP", Slug: "repo"}, Title: "t", Description: "d",
		Source: "feature", Destination: "dev", Reviewers: []string{},
	}

	cloud := describePayloadJSON(t, offlineClient(FlavorCloud), req)
	wantCloud := `{
  "description": "d",
  "destination": {
    "branch": {
      "name": "dev"
    }
  },
  "source": {
    "branch": {
      "name": "feature"
    }
  },
  "title": "t"
}`
	if cloud != wantCloud {
		t.Errorf("Cloud create payload drift:\n got:\n%s\nwant:\n%s", cloud, wantCloud)
	}

	dc := describePayloadJSON(t, offlineClient(FlavorDataCenter), req)
	wantDC := `{
  "closed": false,
  "description": "d",
  "fromRef": {
    "id": "refs/heads/feature",
    "repository": {
      "project": {
        "key": "UP"
      },
      "slug": "repo"
    }
  },
  "open": true,
  "state": "OPEN",
  "title": "t",
  "toRef": {
    "id": "refs/heads/dev",
    "repository": {
      "project": {
        "key": "UP"
      },
      "slug": "repo"
    }
  }
}`
	if dc != wantDC {
		t.Errorf("DC create payload drift:\n got:\n%s\nwant:\n%s", dc, wantDC)
	}
}

// TestCreatePRCloseSourceBranchParity exercises every flavor with the
// --close-source-branch intent set, the field that previously slipped through
// the DC create branch. Cloud sends it natively; DC create must reject it (the
// emulation only exists at merge time) rather than silently drop it.
func TestCreatePRCloseSourceBranchParity(t *testing.T) {
	req := CreatePRReq{
		Repo: RepoRef{Workspace: "UP", Slug: "repo"}, Title: "t",
		Source: "feature", Destination: "dev", Reviewers: []string{}, CloseSourceBranch: true,
	}

	cloud := describePayloadJSON(t, offlineClient(FlavorCloud), req)
	if !strings.Contains(cloud, `"close_source_branch": true`) {
		t.Errorf("Cloud create should carry close_source_branch; got:\n%s", cloud)
	}

	_, err := offlineClient(FlavorDataCenter).DescribeWrite(context.Background(), req)
	if err == nil {
		t.Error("DC create with --close-source-branch should be rejected, not silently dropped")
	}
}

// TestCreatePRForkPayloadGolden locks the cross-fork wire shape: fromRef points
// at the fork, toRef at the upstream.
func TestCreatePRForkPayloadGolden(t *testing.T) {
	req := CreatePRReq{
		Repo: RepoRef{Workspace: "UP", Slug: "repo"}, Title: "t",
		Source: "feature", SourceRepo: "FORK/repo", Destination: "dev", Reviewers: []string{},
	}
	dc := describePayloadJSON(t, offlineClient(FlavorDataCenter), req)
	if !strings.Contains(dc, `"key": "FORK"`) {
		t.Errorf("fork fromRef should reference project FORK; got:\n%s", dc)
	}
	// fromRef → fork, toRef → upstream.
	from := strings.Index(dc, `"fromRef"`)
	to := strings.Index(dc, `"toRef"`)
	if from < 0 || to < 0 || strings.Index(dc, `"FORK"`) > to {
		t.Errorf("expected fromRef(FORK) before toRef(UP); got:\n%s", dc)
	}
}

// TestCreatePRDefaultReviewerParity guards the read-before-write behavior on
// both flavors: an omitted reviewer list resolves the backend's effective
// defaults and places them in the same payload used by --dry-run and live POSTs.
func TestCreatePRDefaultReviewerParity(t *testing.T) {
	tests := []struct {
		name       string
		flavor     Flavor
		handler    http.Handler
		assertBody func(*testing.T, map[string]any)
	}{
		{
			name:   "cloud",
			flavor: FlavorCloud,
			handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/2.0/repositories/UP/repo/effective-default-reviewers" {
					t.Fatalf("unexpected Cloud request: %s %s", r.Method, r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"values": []any{map[string]any{"user": map[string]string{"uuid": "{cloud-reviewer}"}}},
				})
			}),
			assertBody: func(t *testing.T, body map[string]any) {
				t.Helper()
				raw, _ := json.Marshal(body["reviewers"])
				if !strings.Contains(string(raw), `"uuid":"{cloud-reviewer}"`) {
					t.Fatalf("Cloud reviewers = %s; want effective default reviewer", raw)
				}
			},
		},
		{
			name:   "data-center",
			flavor: FlavorDataCenter,
			handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/rest/api/1.0/projects/UP/repos/repo":
					_ = json.NewEncoder(w).Encode(map[string]any{"id": 42})
				case "/rest/default-reviewers/latest/projects/UP/repos/repo/reviewers":
					_ = json.NewEncoder(w).Encode([]any{map[string]string{"name": "dc-reviewer"}})
				default:
					t.Fatalf("unexpected Data Center request: %s %s", r.Method, r.URL.Path)
				}
			}),
			assertBody: func(t *testing.T, body map[string]any) {
				t.Helper()
				if got := reviewerNamesFromPayload(t, body); strings.Join(got, ",") != "dc-reviewer" {
					t.Fatalf("Data Center reviewers = %v; want effective default reviewer", got)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			t.Cleanup(srv.Close)
			client := New(Config{Flavor: tt.flavor, BaseURL: srv.URL, Transport: transport.New(transport.Options{})})
			plan, err := client.DescribeWrite(context.Background(), CreatePRReq{
				Repo: RepoRef{Workspace: "UP", Slug: "repo"}, Title: "t",
				Source: "feature", Destination: "dev",
			})
			if err != nil {
				t.Fatal(err)
			}
			tt.assertBody(t, plan.Payload.(map[string]any))
		})
	}
}

// TestCreatePRDefaultReviewerFailureParity keeps the compatibility fallback
// symmetric: either backend may fail to expose its default-reviewer endpoint,
// but PR creation still plans the original payload and surfaces one warning.
func TestCreatePRDefaultReviewerFailureParity(t *testing.T) {
	for _, flavor := range []Flavor{FlavorCloud, FlavorDataCenter} {
		t.Run(string(flavor), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, `{"errors":[{"message":"defaults unavailable"}]}`, http.StatusForbidden)
			}))
			t.Cleanup(srv.Close)

			var warnings []Warning
			client := New(Config{
				Flavor: flavor, BaseURL: srv.URL, Transport: transport.New(transport.Options{}),
				WarningSink: func(w Warning) { warnings = append(warnings, w) },
			})
			plan, err := client.DescribeWrite(context.Background(), CreatePRReq{
				Repo: RepoRef{Workspace: "UP", Slug: "repo"}, Title: "t",
				Source: "feature", Destination: "dev",
			})
			if err != nil {
				t.Fatalf("default-reviewer lookup should not block create: %v", err)
			}
			if _, ok := plan.Payload.(map[string]any)["reviewers"]; ok {
				t.Fatal("fallback payload should preserve the original omitted-reviewer behavior")
			}
			if len(warnings) != 1 || warnings[0].Code != "PR_DEFAULT_REVIEWERS_UNAVAILABLE" {
				t.Fatalf("warnings = %#v; want one default-reviewer warning", warnings)
			}
		})
	}
}

func TestMergeStrategyPayload(t *testing.T) {
	for _, tc := range []struct {
		flavor         Flavor
		strategy, want string
	}{
		{FlavorDataCenter, "", `{"version":7}`},
		{FlavorDataCenter, "merge_commit", `{"strategyId":"no-ff","version":7}`},
		{FlavorDataCenter, "squash", `{"strategyId":"squash","version":7}`},
		{FlavorCloud, "", `{"merge_strategy":"merge_commit"}`},
		{FlavorCloud, "squash", `{"merge_strategy":"squash"}`},
	} {
		t.Run(string(tc.flavor)+"/"+tc.strategy, func(t *testing.T) {
			c := newWriteTestClient(t, tc.flavor, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || tc.flavor != FlavorDataCenter {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				_, _ = w.Write([]byte(`{"version":7}`))
			}))
			plan, err := c.DescribeWrite(context.Background(), MergePRReq{Repo: writeTestRepo, ID: 3, Strategy: tc.strategy})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(plan.Payload)
			if err != nil || string(raw) != tc.want {
				t.Fatalf("payload = %s, %v; want %s", raw, err, tc.want)
			}
		})
	}
}

func TestMarkdownMentionsMatchesRegistry(t *testing.T) {
	cases := []struct {
		flavor      Flavor
		validBody   string
		wrongBody   string
		unquoted    string
		wantComment string
	}{
		{
			flavor:      FlavorCloud,
			validBody:   "cc @{557058:f9876543-1234-5678-9abc-def012345678}",
			wrongBody:   `cc @"Thomas.Zhuang"`,
			unquoted:    "cc @Thomas.Zhuang",
			wantComment: `{"content":{"raw":"cc @{557058:f9876543-1234-5678-9abc-def012345678}"}}`,
		},
		{
			flavor:      FlavorDataCenter,
			validBody:   `cc @"Thomas.Zhuang"`,
			wrongBody:   "cc @{557058:f9876543-1234-5678-9abc-def012345678}",
			unquoted:    "cc @Thomas.Zhuang",
			wantComment: `{"text":"cc @\"Thomas.Zhuang\""}`,
		},
	}

	for _, tc := range cases {
		t.Run(string(tc.flavor), func(t *testing.T) {
			sup := capabilitySupportFor(CapMarkdownMentions, tc.flavor)
			if !sup.Supported() || strings.TrimSpace(sup.Reason) == "" {
				t.Fatalf("flavor %q capability %q = %+v; want supported with explicit syntax reason", tc.flavor, CapMarkdownMentions, sup)
			}

			writes := 0
			c := newWriteTestClient(t, tc.flavor, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writes++
				w.Header().Set("Content-Type", "application/json")
				if tc.flavor == FlavorCloud {
					_, _ = w.Write([]byte(`{"id":11,"content":{"raw":"ok"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"id":11,"version":0,"text":"ok"}`))
			}))

			for _, bad := range []string{tc.wrongBody, tc.unquoted} {
				req := AddPRCommentReq{Repo: writeTestRepo, PRID: 7, Content: bad}
				if _, err := NewReadOnly(c).DescribeWrite(context.Background(), req); err == nil {
					t.Fatalf("DescribeWrite(%q) succeeded; want mention error", bad)
				}
				if _, err := c.AddPRComment(context.Background(), req); err == nil {
					t.Fatalf("AddPRComment(%q) succeeded; want mention error", bad)
				}
			}
			if writes != 0 {
				t.Fatalf("invalid mentions sent %d HTTP requests, want 0", writes)
			}

			validReq := AddPRCommentReq{Repo: writeTestRepo, PRID: 7, Content: tc.validBody}
			plan, err := NewReadOnly(c).DescribeWrite(context.Background(), validReq)
			if err != nil {
				t.Fatalf("DescribeWrite(valid): %v", err)
			}
			raw, err := json.Marshal(plan.Payload)
			if err != nil || string(raw) != tc.wantComment {
				t.Fatalf("planned payload = %s, %v; want %s", raw, err, tc.wantComment)
			}
			if _, err := c.AddPRComment(context.Background(), validReq); err != nil {
				t.Fatalf("AddPRComment(valid): %v", err)
			}
			if writes != 1 {
				t.Fatalf("live AddPRComment sent %d writes, want 1", writes)
			}
		})
	}
}
