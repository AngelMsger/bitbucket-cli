package apiclient

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
)

func TestCommitStatDCMetadataOnlyTextDiff(t *testing.T) {
	const diff = `diff --git a/old name b/new name
similarity index 100%
rename from old name
rename to new name
diff --git a/template b/clone
similarity index 100%
copy from template
copy to clone
diff --git a/images/new icon b/images/new icon
new file mode 100644
index 0000000..abbccdd
Binary files /dev/null and b/images/new icon differ
diff --git "a/old\ticon" "b/old\ticon"
deleted file mode 100644
index abbccdd..0000000
Binary files "a/old\ticon" and /dev/null differ
diff --git a/script b/script
old mode 100644
new mode 100755
`
	c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/commits/aaa111/diff") {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		if !strings.HasPrefix(r.Header.Get("Accept"), "application/json") {
			t.Errorf("requested representations = %s", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, diff)
	}))
	st, err := c.GetCommitStat(context.Background(), RepoRef{Workspace: "PROJ", Slug: "demo"}, "aaa111")
	if err != nil {
		t.Fatal(err)
	}
	want := []Diffstat{
		{Path: "clone", OldPath: "template", Status: "copied"},
		{Path: "images/new icon", Status: "added", Binary: true},
		{Path: "new name", OldPath: "old name", Status: "renamed"},
		{Path: "old\ticon", Status: "removed", Binary: true},
		{Path: "script", Status: "modified"},
	}
	if st.FilesChanged != len(want) || st.Truncated || !reflect.DeepEqual(st.Files, want) {
		t.Fatalf("stat = %+v, want %+v", st, want)
	}
}

func TestCommitStatDCIncompleteResponse(t *testing.T) {
	for _, scenario := range []string{"interrupted diff", "failed changes page", "stalled changes cursor"} {
		t.Run(scenario, func(t *testing.T) {
			c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/diff") {
					w.Header().Set("Content-Type", "application/json")
					if scenario == "interrupted diff" {
						w.Header().Set("Content-Length", "4096")
						_, _ = io.WriteString(w, `{"diffs":[]}`)
						return
					}
					_, _ = io.WriteString(w, `{"truncated":true,"diffs":[]}`)
					return
				}
				if scenario == "failed changes page" {
					http.Error(w, "permission denied", http.StatusForbidden)
					return
				}
				_, _ = io.WriteString(w, `{"values":[],"isLastPage":false,"nextPageStart":11}`)
			}))
			st, err := c.GetCommitStat(context.Background(), RepoRef{Workspace: "PROJ", Slug: "demo"}, "aaa111")
			if err == nil || st != nil {
				t.Fatalf("got (%+v, %v), want an error", st, err)
			}
		})
	}
}

func TestCommitStatDCJSONCopy(t *testing.T) {
	c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/diff") {
			_, _ = io.WriteString(w, `{"diffs":[{"source":{"components":["src","origin"]},"destination":{"components":["src","copy"]}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"isLastPage":true,"values":[{"srcPath":{"components":["src","origin"]},"path":{"components":["src","copy"]},"type":"COPY"}]}`)
	}))
	st, err := c.GetCommitStat(context.Background(), RepoRef{Workspace: "PROJ", Slug: "demo"}, "aaa111")
	if err != nil {
		t.Fatal(err)
	}
	want := []Diffstat{{Path: "src/copy", OldPath: "src/origin", Status: "copied"}}
	if st.Truncated || !reflect.DeepEqual(st.Files, want) {
		t.Fatalf("stat = %+v, want %+v", st, want)
	}
}

func TestCommitStatDistinguishesEmptyAndInvalidDiffs(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, body string
		valid                   bool
	}{
		{"login page", "text/html", "<html><title>Sign in</title></html>", false},
		{"unexpected text", "text/plain", "authentication required", false},
		{"unrelated JSON", "application/json", `{"errors":[]}`, false},
		{"empty patch", "text/plain", "", true},
		{"whitespace", "text/plain", " \n", true},
		{"empty JSON diff", "application/json", `{"diffs":[]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				_, _ = io.WriteString(w, tc.body)
			}))
			ctx, repo := context.Background(), RepoRef{Workspace: "PROJ", Slug: "demo"}
			st, err := c.GetCommitStat(ctx, repo, "aaa111")
			if tc.valid {
				if err != nil || st == nil || st.FilesChanged != 0 || st.Truncated {
					t.Fatalf("empty diff = %+v, %v", st, err)
				}
				return
			}
			if st != nil || err == nil || cerrors.AsCLIError(err).Code != "DIFF_PARSE_FAILED" {
				t.Fatalf("unrecognized diff = %+v, %v", st, err)
			}
			if _, err := c.GetPRDiff(ctx, repo, 1); err == nil || cerrors.AsCLIError(err).Code != "DIFF_PARSE_FAILED" {
				t.Fatalf("displayed an unrecognized PR diff: %v", err)
			}
		})
	}
}
