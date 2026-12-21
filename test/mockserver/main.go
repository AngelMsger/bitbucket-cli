// Command mockserver is a minimal in-memory Bitbucket Data Center REST API,
// used by scripts/e2e.sh to exercise bitbucket-cli end-to-end without a real
// server. It prints its base URL on the first line of stdout, then serves.
//
// The mock covers the Data Center (REST 1.0) endpoints the e2e flow touches:
// application-properties probe, repos, pull requests (list / get / diff /
// commits / activities / comments / reactions / approve), branches, commits, plus a
// `/releases/latest` route for the update check. When MOCK_WRITE_LOG names a
// file, every write request is appended to it.
package main

import (
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

func main() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, "mockserver: listen failed:", err)
		os.Exit(1)
	}
	fmt.Printf("http://%s\n", ln.Addr().String())
	_ = os.Stdout.Sync()

	handler := xsrfGuard(routes())
	if path := os.Getenv("MOCK_WRITE_LOG"); path != "" {
		handler = logWrites(handler, path)
	}
	if err := http.Serve(ln, handler); err != nil {
		fmt.Fprintln(os.Stderr, "mockserver:", err)
		os.Exit(1)
	}
}

// logWrites appends "METHOD PATH" to the file at path for every request that
// can change state, so scripts/e2e.sh can assert that read-only mode let no
// write reach the server. A request that cannot be logged fails with 500
// rather than going unrecorded.
func logWrites(next http.Handler, path string) http.Handler {
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			mu.Lock()
			err := appendLine(path, r.Method+" "+r.URL.Path)
			mu.Unlock()
			if err != nil {
				http.Error(w, "mockserver: write log failed: "+err.Error(), http.StatusInternalServerError)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, line); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func routes() http.Handler {
	mux := http.NewServeMux()

	// A gateway can require login even for a Cloud route that does not exist.
	mux.HandleFunc("GET /2.0/user", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "sign in", http.StatusUnauthorized)
	})

	mux.HandleFunc("GET /rest/api/1.0/application-properties", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-AUSERNAME", "alice")
		writeJSON(w, map[string]any{"version": "8.19.0", "buildNumber": "0", "displayName": "Bitbucket"})
	})

	// Workspace / project discovery.
	mux.HandleFunc("GET /rest/api/1.0/projects", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"values": []any{
				map[string]any{
					"key": "PROJ", "name": "Demo project", "id": 1,
					"description": "Demo", "public": false, "type": "NORMAL",
					"links": map[string]any{"self": []any{map[string]string{"href": "https://bitbucket.example.com/projects/PROJ"}}},
				},
			},
			"size": 1, "limit": 25, "start": 0, "isLastPage": true,
		})
	})
	mux.HandleFunc("GET /rest/api/1.0/projects/{key}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"key": r.PathValue("key"), "name": "Demo project", "id": 1,
			"description": "Demo", "public": false, "type": "NORMAL",
		})
	})

	// User discovery.
	mux.HandleFunc("GET /rest/api/1.0/users", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"values":     []any{user()},
			"size":       1,
			"limit":      25,
			"start":      0,
			"isLastPage": true,
		})
	})
	mux.HandleFunc("GET /rest/api/1.0/users/{slug}", func(w http.ResponseWriter, r *http.Request) {
		u := user()
		u["slug"] = r.PathValue("slug")
		u["name"] = r.PathValue("slug")
		writeJSON(w, u)
	})

	// Tags.
	mux.HandleFunc("GET /rest/api/1.0/projects/{key}/repos/{slug}/tags", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"values": []any{
				map[string]any{
					"id": "refs/tags/v1.2.3", "displayId": "v1.2.3",
					"type": "TAG", "latestCommit": "aaaa111",
				},
			},
			"size": 1, "limit": 25, "start": 0, "isLastPage": true,
		})
	})
	mux.HandleFunc("GET /rest/api/1.0/projects/{key}/repos/{slug}/tags/{name}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"id": "refs/tags/" + r.PathValue("name"), "displayId": r.PathValue("name"),
			"type": "TAG", "latestCommit": "aaaa111",
		})
	})

	mux.HandleFunc("GET /rest/api/1.0/projects/{key}/repos", func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		writeJSON(w, map[string]any{
			"values":     []any{repo(key, "demo", "Demo")},
			"size":       1,
			"limit":      25,
			"start":      0,
			"isLastPage": true,
		})
	})
	mux.HandleFunc("GET /rest/api/1.0/projects/{key}/repos/{slug}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, repo(r.PathValue("key"), r.PathValue("slug"), "Demo"))
	})
	mux.HandleFunc("GET /rest/default-reviewers/latest/projects/{key}/repos/{slug}/reviewers", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("sourceRefId") == "refs/heads/feature/defaults-unavailable" {
			http.Error(w, `{"errors":[{"message":"defaults unavailable"}]}`, http.StatusForbidden)
			return
		}
		if q.Get("sourceRepoId") != "1" || q.Get("targetRepoId") != "1" ||
			q.Get("sourceRefId") != "refs/heads/feature/x" || q.Get("targetRefId") != "refs/heads/main" {
			http.Error(w, `{"errors":[{"message":"invalid default reviewer query"}]}`, http.StatusBadRequest)
			return
		}
		writeJSON(w, []any{user()})
	})
	mux.HandleFunc("POST /rest/api/1.0/projects/{key}/repos/{slug}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name    string `json:"name"`
			Project struct {
				Key string `json:"key"`
			} `json:"project"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Name == "" {
			body.Name = r.PathValue("slug")
		}
		if body.Project.Key == "" {
			body.Project.Key = "~alice"
		}
		fork := repo(body.Project.Key, strings.ToLower(body.Name), body.Name)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(fork)
	})

	prKey := "/rest/api/1.0/projects/{key}/repos/{slug}/pull-requests"
	mux.HandleFunc("GET "+prKey, func(w http.ResponseWriter, r *http.Request) {
		if strings.EqualFold(r.URL.Query().Get("state"), "MERGED") {
			if r.URL.Query().Get("start") == "99" {
				http.Error(w, `{"errors":[{"message":"should have early-stopped before page 2"}]}`, http.StatusInternalServerError)
				return
			}
			recentMerged := pr(20, "Recent Bob refactor", "MERGED")
			recentMerged["author"] = map[string]any{"user": namedUser("bob"), "role": "AUTHOR", "approved": false, "status": "UNAPPROVED"}
			recentMerged["updatedDate"] = time.Now().UTC().Add(-2 * time.Hour).UnixMilli()
			oldMerged := pr(19, "Ancient Bob PR", "MERGED")
			oldMerged["author"] = map[string]any{"user": namedUser("bob"), "role": "AUTHOR", "approved": false, "status": "UNAPPROVED"}
			oldMerged["updatedDate"] = int64(1000)
			writeJSON(w, map[string]any{
				"values":        []any{recentMerged, oldMerged},
				"size":          2,
				"limit":         25,
				"start":         0,
				"isLastPage":    false,
				"nextPageStart": 99,
			})
			return
		}
		bobPR := pr(2, "Bob cache change", "OPEN")
		bobPR["author"] = map[string]any{"user": namedUser("bob"), "role": "AUTHOR", "approved": false, "status": "UNAPPROVED"}
		bobPR["reviewers"] = []any{map[string]any{"user": namedUser("bob"), "role": "REVIEWER", "approved": false, "status": "UNAPPROVED"}}
		writeJSON(w, map[string]any{
			"values":     []any{pr(1, "Add login flow", "OPEN"), bobPR},
			"size":       2,
			"limit":      25,
			"start":      0,
			"isLastPage": true,
		})
	})
	mux.HandleFunc("GET "+prKey+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := atoi(r.PathValue("id"))
		if id == 404 {
			http.Error(w, `{"errors":[{"message":"Pull request not found"}]}`, http.StatusNotFound)
			return
		}
		result := pr(id, "Add login flow", "OPEN")
		if id == 409 {
			result = pr(id, "Closed pull request", "DECLINED")
		}
		if id == 3 || id == 4 {
			status := "NEEDS_WORK"
			if id == 4 {
				status = "APPROVED"
			}
			result["author"] = map[string]any{"user": namedUser("bob"), "role": "AUTHOR"}
			result["reviewers"] = []any{map[string]any{"user": user(), "role": "REVIEWER", "status": status, "approved": id == 4}}
		}
		if id == 5 {
			result = pr(id, "Nested reply review loop", "OPEN")
			result["author"] = map[string]any{"user": namedUser("bob"), "role": "AUTHOR"}
			result["properties"] = map[string]any{"commentCount": 0}
			result["reviewers"] = []any{map[string]any{
				"user":               user(),
				"role":               "REVIEWER",
				"status":             "NEEDS_WORK",
				"approved":           false,
				"lastReviewedCommit": "bbbb222",
			}}
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("GET /2.0/repositories/{workspace}/{repo}/pullrequests/{id}", func(w http.ResponseWriter, r *http.Request) {
		alice := map[string]any{"uuid": "{alice}", "nickname": "alice"}
		writeJSON(w, map[string]any{
			"id": atoi(r.PathValue("id")), "state": "OPEN",
			"source":      map[string]any{"commit": map[string]string{"hash": "bbbb222"}},
			"destination": map[string]any{"commit": map[string]string{"hash": "aaaa111"}},
			"reviewers":   []any{alice},
			"participants": []any{map[string]any{
				"user": alice, "role": "REVIEWER", "state": "changes_requested", "approved": false,
			}},
		})
	})
	mux.HandleFunc("GET "+prKey+"/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
		// PR 2 emulates a Data Center instance that returns a JSON hunk model at
		// the diff endpoint (ignoring Accept: text/plain) — the case that used to
		// break inline comments. PR 5 emulates a truncated JSON diff. PR 1 keeps
		// the plain-text path.
		if r.PathValue("id") == "2" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(jsonDiff("src/server.go")))
			return
		}
		if r.PathValue("id") == "5" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"truncated":true,"diffs":[{"source":{"toString":"src/alpha.go"},"destination":{"toString":"src/alpha.go"},"truncated":true,"hunks":[{"sourceLine":1,"sourceSpan":1,"destinationLine":1,"destinationSpan":2,"segments":[{"type":"ADDED","lines":[{"destination":1,"line":"package alpha"}]}]}]}]}`))
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("--- a/src/server.go\n+++ b/src/server.go\n@@ -1 +1 @@\n-old\n+new\n"))
	})
	mux.HandleFunc("GET "+prKey+"/{id}/commits", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"values":     []any{commit("aaaa111", "feat: add login flow")},
			"size":       1,
			"limit":      25,
			"start":      0,
			"isLastPage": true,
		})
	})
	mux.HandleFunc("GET "+prKey+"/{id}/activities", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "5" {
			writeJSON(w, map[string]any{
				"values": []any{
					map[string]any{"id": 501, "action": "REVIEWED", "user": user(), "createdDate": 1000},
					map[string]any{
						"id": 502, "action": "COMMENTED", "commentAction": "ADDED", "user": user(), "createdDate": 500,
						"commentAnchor": map[string]any{"path": "src/alpha.go", "line": 1, "lineType": "ADDED", "fileType": "TO"},
						"comment": map[string]any{
							"id": 9500, "version": 1, "text": "[[AI]](https://angelmsger.github.io/bitbucket-cli/) Nil deref on empty input.",
							"author": user(), "createdDate": 500, "updatedDate": 600,
							"state": "OPEN", "severity": "BLOCKER",
							"comments": []any{
								map[string]any{
									"id": 9501, "version": 0, "text": "Guarded upstream by middleware.",
									"author": namedUser("bob"), "createdDate": 2000, "updatedDate": 2000,
									"state": "OPEN", "severity": "NORMAL",
								},
							},
						},
					},
				},
				"size": 2, "limit": 25, "start": 0, "isLastPage": true,
			})
			return
		}
		writeJSON(w, map[string]any{
			"values": []any{
				map[string]any{"id": 99, "action": "COMMENTED", "commentAction": "ADDED", "user": user(), "createdDate": 1, "comment": map[string]any{
					"id": 9000, "text": "User(s) Bob and Carol have been added automatically as predefined branch reviewers. ", "author": user(), "createdDate": 1, "version": 0,
					"state": "OPEN", "severity": "NORMAL",
				}},
				map[string]any{"id": 100, "action": "COMMENTED", "user": user(), "createdDate": 1, "comment": map[string]any{
					"id": 9001, "text": "Looks good", "author": user(), "createdDate": 1, "version": 0,
					"state": "OPEN", "severity": "NORMAL",
					// Data Center 7.7+ reactions; likedBy mirrors the thumbsup
					// users and must not be counted a second time.
					"properties": map[string]any{
						"repositoryId": 1,
						"reactions": []any{
							map[string]any{"emoticon": map[string]any{"shortcut": "thumbsup"}, "users": []any{user()}},
							map[string]any{"emoticon": map[string]any{"shortcut": "white_check_mark"}, "users": []any{user()}},
						},
						"likedBy": map[string]any{"total": 1, "likers": []any{user()}},
					},
					// DC nests replies under the root comment rather than emitting
					// them as separate activity entries.
					"comments": []any{
						map[string]any{
							"id": 9011, "text": "Thanks for the review", "author": user(),
							"createdDate": 2, "version": 0, "state": "OPEN", "severity": "NORMAL",
						},
						map[string]any{
							"id": 9012, "text": "[[AI]](https://example.com) Summarized feedback", "author": user(),
							"createdDate": 3, "version": 0, "state": "OPEN", "severity": "NORMAL",
						},
					},
				}},
				// Inline comments: DC carries the anchor on the activity
				// (commentAnchor), a sibling of comment — not inside it.
				map[string]any{"id": 102, "action": "COMMENTED", "user": user(), "createdDate": 3,
					"commentAnchor": map[string]any{"path": "src/app.go", "line": 10, "lineType": "CONTEXT", "fileType": "TO"},
					"comment": map[string]any{
						"id": 9002, "text": "Already fixed", "author": user(), "createdDate": 3, "version": 0,
						"state": "RESOLVED", "severity": "NORMAL",
					}},
				map[string]any{"id": 103, "action": "COMMENTED", "user": user(), "createdDate": 4,
					"commentAnchor": map[string]any{"path": "src/app.go", "line": 20, "lineType": "ADDED", "fileType": "TO"},
					"comment": map[string]any{
						"id": 9003, "text": "Please rename this", "author": user(), "createdDate": 4, "version": 0,
						"state": "OPEN", "severity": "BLOCKER",
					}},
				map[string]any{"id": 104, "action": "COMMENTED", "user": botUser("ci-bot"), "createdDate": 5,
					"comment": map[string]any{
						"id": 9004, "text": "Automated check passed", "author": botUser("ci-bot"), "createdDate": 5, "version": 0,
						"state": "RESOLVED", "severity": "NORMAL",
					}},
				map[string]any{"id": 101, "action": "APPROVED", "user": user(), "createdDate": 2},
			},
			"size": 6, "limit": 25, "start": 0, "isLastPage": true,
		})
	})
	mux.HandleFunc("POST "+prKey+"/{id}/comments", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Text == "" {
			body.Text = "added"
		}
		writeJSON(w, map[string]any{
			"id": 9100, "text": body.Text, "author": user(), "createdDate": 1, "version": 0,
		})
	})
	mux.HandleFunc("GET "+prKey+"/{id}/comments/{cid}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"id": atoi(r.PathValue("cid")), "text": "old body", "author": user(),
			"createdDate": 1, "updatedDate": 1, "version": 1, "state": "OPEN", "severity": "NORMAL",
		})
	})
	mux.HandleFunc("PUT "+prKey+"/{id}/comments/{cid}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text     string `json:"text"`
			State    string `json:"state"`
			Severity string `json:"severity"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.State == "" {
			body.State = "OPEN"
		}
		if body.Severity == "" {
			body.Severity = "NORMAL"
		}
		writeJSON(w, map[string]any{
			"id": atoi(r.PathValue("cid")), "text": body.Text, "author": user(),
			"createdDate": 1, "updatedDate": 2, "version": 2, "state": body.State, "severity": body.Severity,
		})
	})
	// Comment reactions (Data Center 7.7+ comment-likes plugin). The mock's
	// application-properties reports 8.19.0, so the CLI uses this endpoint.
	reactionKey := "/rest/comment-likes/latest/projects/{key}/repos/{slug}/pull-requests/{id}/comments/{cid}/reactions/{emoticon}"
	mux.HandleFunc("PUT "+reactionKey, func(w http.ResponseWriter, r *http.Request) {
		emoticon := r.PathValue("emoticon")
		value := map[string]string{"thumbsup": "\U0001F44D", "heart": "\u2764\ufe0f"}[emoticon]
		if value == "" {
			http.Error(w, `{"errors":[{"message":"No emoticon found for '`+emoticon+`'"}]}`, http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{
			"emoticon": map[string]any{"shortcut": emoticon, "value": value},
			"user":     user(),
		})
	})
	mux.HandleFunc("DELETE "+reactionKey, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST "+prKey+"/{id}/approve", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "409" {
			http.Error(w, `{"errors":[{"message":"The pull request is not open."}]}`, http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("DELETE "+prKey+"/{id}/approve", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	// Data Center stores review votes on participants.
	mux.HandleFunc("PUT "+prKey+"/{id}/participants/{user}", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Status             string `json:"status"`
			LastReviewedCommit string `json:"lastReviewedCommit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
			(body.Status != "APPROVED" && body.Status != "NEEDS_WORK" && body.Status != "UNAPPROVED") {
			http.Error(w, `{"errors":[{"message":"status must be APPROVED, NEEDS_WORK, or UNAPPROVED"}]}`, http.StatusBadRequest)
			return
		}
		if body.LastReviewedCommit != "" && body.LastReviewedCommit != "bbbb222" {
			http.Error(w, `{"errors":[{"message":"The pull request has been updated since you last reviewed it."}]}`, http.StatusConflict)
			return
		}
		writeJSON(w, map[string]any{
			"user":               namedUser(r.PathValue("user")),
			"role":               "REVIEWER",
			"approved":           body.Status == "APPROVED",
			"status":             body.Status,
			"lastReviewedCommit": body.LastReviewedCommit,
		})
	})

	branchKey := "/rest/api/1.0/projects/{key}/repos/{slug}/branches"
	mux.HandleFunc("GET "+branchKey, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"values": []any{
				map[string]any{"id": "refs/heads/main", "displayId": "main", "type": "BRANCH",
					"latestCommit": "aaaa111", "isDefault": true},
			},
			"size": 1, "limit": 25, "start": 0, "isLastPage": true,
		})
	})

	commitKey := "/rest/api/1.0/projects/{key}/repos/{slug}/commits"
	mux.HandleFunc("GET "+commitKey, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("since") != "" || q.Get("until") != "" {
			if q.Get("start") == "37" {
				writeJSON(w, map[string]any{
					"values":     []any{commit("cccc333", "compare page two")},
					"size":       1,
					"limit":      25,
					"start":      37,
					"isLastPage": true,
				})
				return
			}
			writeJSON(w, map[string]any{
				"values":        []any{commit("bbbb222", "compare page one")},
				"size":          1,
				"limit":         25,
				"start":         0,
				"isLastPage":    false,
				"nextPageStart": 37,
			})
			return
		}
		writeJSON(w, map[string]any{
			"values":     []any{commit("aaaa111", "feat: add login flow")},
			"size":       1,
			"limit":      25,
			"start":      0,
			"isLastPage": true,
		})
	})
	mux.HandleFunc("GET "+commitKey+"/{hash}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, commit(r.PathValue("hash"), "feat: add login flow"))
	})
	mux.HandleFunc("GET "+commitKey+"/{hash}/diff", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(jsonDiff("src/server.go")))
	})

	// v0.2: source browsing + PR file-level + merge check + build status.
	filesRoot := "/rest/api/1.0/projects/{key}/repos/{slug}/files"
	mux.HandleFunc("GET "+filesRoot, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"values":     []string{"README.md", "src/server.go", "src/cli.go"},
			"size":       3,
			"limit":      1000,
			"start":      0,
			"isLastPage": true,
		})
	})
	mux.HandleFunc("GET "+filesRoot+"/{path...}", func(w http.ResponseWriter, r *http.Request) {
		p := r.PathValue("path")
		writeJSON(w, map[string]any{
			"values":     []string{p + "/hello.go", p + "/world.go"},
			"size":       2,
			"limit":      1000,
			"start":      0,
			"isLastPage": true,
		})
	})
	rawRoot := "/rest/api/1.0/projects/{key}/repos/{slug}/raw"
	mux.HandleFunc("GET "+rawRoot+"/{path...}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("line 1\nline 2\nline 3\nline 4\nline 5\n"))
		_ = r
	})

	mux.HandleFunc("GET "+prKey+"/{id}/changes", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "5" {
			if r.URL.Query().Get("start") == "37" {
				writeJSON(w, map[string]any{
					"values": []any{
						map[string]any{
							"path":     map[string]string{"toString": "src/beta.go"},
							"type":     "ADD",
							"nodeType": "FILE",
						},
					},
					"size": 1, "limit": 1000, "start": 37, "isLastPage": true,
				})
				return
			}
			writeJSON(w, map[string]any{
				"values": []any{
					map[string]any{
						"path":     map[string]string{"toString": "src/alpha.go"},
						"type":     "MODIFY",
						"nodeType": "FILE",
					},
				},
				"size": 1, "limit": 1000, "start": 0, "isLastPage": false, "nextPageStart": 37,
			})
			return
		}
		writeJSON(w, map[string]any{
			"values": []any{
				map[string]any{
					"path":     map[string]string{"toString": "src/server.go"},
					"type":     "MODIFY",
					"nodeType": "FILE",
				},
				map[string]any{
					"path":     map[string]string{"toString": "README.md"},
					"type":     "ADD",
					"nodeType": "FILE",
				},
			},
			"size": 2, "limit": 100, "start": 0, "isLastPage": true,
		})
	})
	mux.HandleFunc("GET "+prKey+"/{id}/diff/{path...}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "2" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(jsonDiff(r.PathValue("path"))))
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("--- a/" + r.PathValue("path") + "\n+++ b/" + r.PathValue("path") + "\n@@ -1 +1 @@\n-old\n+new\n"))
	})
	mux.HandleFunc("GET "+prKey+"/{id}/merge", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"canMerge":   false,
			"conflicted": true,
			"outcome":    "CONFLICTED",
			"vetoes": []any{
				map[string]string{"summaryMessage": "Conflicts in src/server.go", "detailedMessage": "Resolve before merging."},
			},
		})
	})
	mux.HandleFunc("GET /rest/build-status/1.0/commits/{hash}", func(w http.ResponseWriter, r *http.Request) {
		hash := r.PathValue("hash")
		writeJSON(w, map[string]any{
			"values": []any{
				map[string]any{
					"key":         "ci/build",
					"name":        "build",
					"state":       "SUCCESSFUL",
					"url":         "https://ci.example.com/builds/1",
					"description": "Built " + hash,
					"dateAdded":   1,
				},
			},
			"size": 1, "isLastPage": true,
		})
	})

	// v0.2.1: cross-repo PR inbox.
	mux.HandleFunc("GET /rest/api/1.0/dashboard/pull-requests", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-AUSERNAME", "alice")
		approvedPR := pr(8, "Already approved PR", "OPEN")
		approvedPR["reviewers"] = []any{map[string]any{"user": user(), "role": "REVIEWER", "approved": true, "status": "APPROVED"}}
		writeJSON(w, map[string]any{
			"values":     []any{pr(7, "Wire payment retry", "OPEN"), approvedPR},
			"size":       2,
			"limit":      25,
			"start":      0,
			"isLastPage": true,
		})
	})

	mux.HandleFunc("GET /releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"tag_name": "v99.0.0", "html_url": "https://example/releases"})
	})

	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, fmt.Sprintf(`{"errors":[{"message":"no route for %s %s"}]}`, r.Method, r.URL.Path), http.StatusNotFound)
	}))
	return mux
}

func repo(key, slug, name string) map[string]any {
	return map[string]any{
		"slug":        slug,
		"id":          1,
		"name":        name,
		"description": "Demo repository",
		"public":      false,
		"state":       "AVAILABLE",
		"project":     map[string]any{"key": key, "name": "Demo project", "id": 1},
		"links": map[string]any{
			"clone": []any{
				map[string]any{"href": "https://bitbucket.example.com/scm/" + strings.ToLower(key) + "/" + slug + ".git", "name": "http"},
				map[string]any{"href": "ssh://git@bitbucket.example.com/" + strings.ToLower(key) + "/" + slug + ".git", "name": "ssh"},
			},
			"self": []any{map[string]any{"href": "https://bitbucket.example.com/projects/" + key + "/repos/" + slug + "/browse"}},
		},
	}
}

func pr(id int, title, state string) map[string]any {
	return map[string]any{
		"id":          id,
		"version":     0,
		"title":       title,
		"description": "PR description",
		"state":       state,
		"open":        state == "OPEN",
		"closed":      state != "OPEN",
		"createdDate": 1,
		"updatedDate": 2,
		"fromRef": map[string]any{
			"id": "refs/heads/feature/x", "displayId": "feature/x", "latestCommit": "bbbb222",
			"repository": repo("PROJ", "demo", "Demo"),
		},
		"toRef": map[string]any{
			"id": "refs/heads/main", "displayId": "main", "latestCommit": "aaaa111",
			"repository": repo("PROJ", "demo", "Demo"),
		},
		"author":       map[string]any{"user": user(), "role": "AUTHOR", "approved": false, "status": "UNAPPROVED"},
		"reviewers":    []any{map[string]any{"user": user(), "role": "REVIEWER", "approved": false, "status": "UNAPPROVED"}},
		"participants": []any{},
		"properties":   map[string]any{"commentCount": 1},
		"links":        map[string]any{"self": []any{map[string]any{"href": "https://bitbucket.example.com/pr/" + itoa(id)}}},
	}
}

func commit(hash, message string) map[string]any {
	return map[string]any{
		"id":              hash,
		"displayId":       hash[:min(7, len(hash))],
		"message":         message,
		"authorTimestamp": 1,
		"author":          user(),
		"parents":         []any{},
	}
}

func user() map[string]any {
	return namedUser("alice")
}

func namedUser(name string) map[string]any {
	return map[string]any{
		"name":         name,
		"emailAddress": name + "@example.com",
		"id":           1,
		"displayName":  strings.ToUpper(name[:1]) + name[1:] + " Example",
		"active":       true,
		"slug":         name,
		"type":         "NORMAL",
	}
}

func botUser(name string) map[string]any {
	u := namedUser(name)
	u["type"] = "SERVICE"
	return u
}

// xsrfGuard mimics Data Center's XSRF check: a POST that declares no
// Content-Type, or a form-like one, is refused with 403 unless it carries
// X-Atlassian-Token: no-check.
func xsrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		switch mediaType {
		case "", "application/x-www-form-urlencoded", "multipart/form-data", "text/plain":
			if r.Method == http.MethodPost && r.Header.Get("X-Atlassian-Token") != "no-check" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = fmt.Fprint(w, `{"errors":[{"message":"XSRF check failed"}]}`)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// jsonDiff returns a Bitbucket Data Center JSON hunk model for path: a hunk at
// old/new line 10 removing one line and adding two (new lines 10 and 11). It
// lets the e2e flow exercise the JSON diff path that text-only parsing missed.
func jsonDiff(path string) string {
	return `{"diffs":[{"source":{"toString":"` + path + `"},"destination":{"toString":"` + path + `"},` +
		`"hunks":[{"sourceLine":10,"sourceSpan":2,"destinationLine":10,"destinationSpan":3,"segments":[` +
		`{"type":"CONTEXT","lines":[{"source":10,"destination":10,"line":"old"}]},` +
		`{"type":"REMOVED","lines":[{"source":11,"destination":11,"line":"old"}]},` +
		`{"type":"ADDED","lines":[{"source":12,"destination":11,"line":"new"},{"source":12,"destination":12,"line":"new2"}]}` +
		`]}]}]}`
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return n
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
