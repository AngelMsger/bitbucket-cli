package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
)

func TestPRStatusNestedRepliesAndCommentCountDC(t *testing.T) {
	t.Run("nested human reply after vote without new commit sets signals and comment_count zero", func(t *testing.T) {
		voteMS := int64(1700000100000)   // 2023-11-14T22:15:00Z
		commitMS := int64(1700000000000) // before vote
		rootMS := int64(1700000050000)   // before vote (alice's AI comment)
		reply1MS := int64(1700000080000) // before vote (bob's earlier reply)
		reply2MS := int64(1700000200000) // AFTER vote (depth-3 reply by carol)
		activityCalls := 0

		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/rest/api/1.0/application-properties":
				w.Header().Set("X-AUSERNAME", "alice")
				_, _ = w.Write([]byte(`{"version":"8.19.0"}`))
			case "/rest/api/1.0/users/alice":
				_, _ = w.Write([]byte(`{"name":"alice","slug":"alice","displayName":"Alice"}`))
			case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1":
				_, _ = w.Write([]byte(`{
					"id": 1, "title": "Fix race", "state": "OPEN", "updatedDate": 1700000200000,
					"fromRef": {"displayId":"feat","latestCommit":"aaaa1111bbbb2222","repository":{"slug":"demo","project":{"key":"PROJ"}}},
					"toRef":   {"displayId":"main","latestCommit":"cccc3333dddd4444","repository":{"slug":"demo","project":{"key":"PROJ"}}},
					"properties": {"commentCount": 0},
					"reviewers": [
						{"user":{"name":"alice","slug":"alice"},"role":"REVIEWER","approved":false,"status":"NEEDS_WORK","lastReviewedCommit":"aaaa1111bbbb2222"}
					]
				}`))
			case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/merge":
				_, _ = w.Write([]byte(`{"canMerge":true,"conflicted":false,"vetoes":[]}`))
			case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/commits":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"isLastPage": true,
					"values":     []any{map[string]any{"id": "aaaa1111bbbb2222", "authorTimestamp": commitMS}},
				})
			case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/1/activities":
				activityCalls++
				_ = json.NewEncoder(w).Encode(map[string]any{
					"isLastPage": true,
					"values": []any{
						map[string]any{
							"id": 10, "action": "REVIEWED", "createdDate": voteMS,
							"user": map[string]any{"name": "alice", "slug": "alice"},
						},
						map[string]any{
							"id": 11, "action": "COMMENTED", "commentAction": "ADDED", "createdDate": rootMS,
							"user": map[string]any{"name": "alice", "slug": "alice"},
							"comment": map[string]any{
								"id": 100, "version": 0, "text": "Nil check missing.\n\n*Commented by AI*",
								"state": "OPEN", "severity": "NORMAL",
								"createdDate": rootMS, "updatedDate": rootMS,
								"author": map[string]any{"name": "alice", "slug": "alice"},
								"comments": []any{
									map[string]any{
										"id": 101, "version": 0, "text": "Wait, caller guarantees non-nil.",
										"state": "OPEN", "severity": "NORMAL",
										"createdDate": reply1MS, "updatedDate": reply1MS,
										"author": map[string]any{"name": "bob", "slug": "bob"},
										"comments": []any{
											map[string]any{
												"id": 102, "version": 0, "text": "Confirming bob's invariant in handler.go.",
												"state": "OPEN", "severity": "NORMAL",
												"createdDate": reply2MS, "updatedDate": reply2MS,
												"author": map[string]any{"name": "carol", "slug": "carol"},
											},
										},
									},
								},
							},
						},
						map[string]any{
							"id": 12, "action": "COMMENTED", "commentAction": "ADDED", "createdDate": rootMS,
							"user": map[string]any{"name": "alice", "slug": "alice"},
							"comment": map[string]any{
								"id": 200, "version": 0, "text": "User(s) bob has been added automatically as a predefined branch reviewer.",
								"state": "RESOLVED", "severity": "NORMAL",
								"createdDate": rootMS, "updatedDate": rootMS,
								"author": map[string]any{"name": "alice", "slug": "alice"},
								"comments": []any{map[string]any{
									"id": 201, "text": "I also checked the caller.",
									"author": map[string]any{"name": "alice", "slug": "alice"},
								}},
							},
						},
					},
				})
			case "/rest/build-status/1.0/commits/aaaa1111bbbb2222":
				_, _ = w.Write([]byte(`{"isLastPage":true,"values":[]}`))
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))

		st, err := c.GetPRStatus(context.Background(), RepoRef{Workspace: "PROJ", Slug: "demo"}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if activityCalls != 1 {
			t.Fatalf("expected 1 DC /activities call (no redundant comment fetches), got %d", activityCalls)
		}
		if st.PR == nil || st.PR.CommentCount == nil || *st.PR.CommentCount != 0 {
			t.Fatalf("PR.CommentCount = %v, want non-nil *0", st.PR.CommentCount)
		}
		rawPR, err := json.Marshal(st.PR)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(rawPR), `"comment_count":0`) {
			t.Fatalf("serialized PR should emit explicit comment_count:0, got %s", rawPR)
		}
		mr := st.MyReview
		if mr == nil {
			t.Fatal("MyReview is nil")
		}
		if mr.LastReviewedCommit != "aaaa1111bbbb2222" {
			t.Errorf("LastReviewedCommit = %q, want aaaa1111bbbb2222", mr.LastReviewedCommit)
		}
		if mr.MyThreadsRepliedAfterVote == nil || !*mr.MyThreadsRepliedAfterVote {
			t.Errorf("MyThreadsRepliedAfterVote = %v, want true (depth-3 nested reply after vote)", mr.MyThreadsRepliedAfterVote)
		}
		if mr.UpdatedAfterMyVote == nil || !*mr.UpdatedAfterMyVote {
			t.Errorf("UpdatedAfterMyVote = %v, want true", mr.UpdatedAfterMyVote)
		}
		if mr.MyCommentCount == nil || *mr.MyCommentCount != 2 {
			t.Errorf("MyCommentCount = %v, want 2", mr.MyCommentCount)
		}
		if mr.UnresolvedThreadCount == nil || *mr.UnresolvedThreadCount != 1 {
			t.Errorf("UnresolvedThreadCount = %v, want 1", mr.UnresolvedThreadCount)
		}
	})

	t.Run("edited non-self comment after vote triggers my_threads_replied_after_vote; self reply does not", func(t *testing.T) {
		voteTime := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
		before := "2026-04-01T11:00:00Z"
		after := "2026-04-01T13:00:00Z"
		me := User{Name: "alice", Slug: "alice"}
		bob := User{Name: "bob", Slug: "bob"}

		// Case 1: bob edits an existing reply in alice's thread after alice voted.
		replied, anyAfter := analyzeCommentsAfterVote([]Comment{
			{ID: 1, Author: me, CreatedAt: before, UpdatedAt: before},
			{ID: 2, ParentID: 1, Author: bob, CreatedAt: before, UpdatedAt: after},
		}, me, voteTime)
		if !replied || !anyAfter {
			t.Fatalf("edited non-self reply: got replied=%t anyAfter=%t, want true/true", replied, anyAfter)
		}

		// Case 2: only alice replies to her own thread after voting.
		replied, anyAfter = analyzeCommentsAfterVote([]Comment{
			{ID: 1, Author: me, CreatedAt: before, UpdatedAt: before},
			{ID: 2, ParentID: 1, Author: me, CreatedAt: after, UpdatedAt: after},
		}, me, voteTime)
		if replied || !anyAfter {
			t.Fatalf("self-only reply: got replied=%t anyAfter=%t, want false/true", replied, anyAfter)
		}

		// Case 3: bob replies in an unrelated thread where alice never participated.
		replied, anyAfter = analyzeCommentsAfterVote([]Comment{
			{ID: 1, Author: me, CreatedAt: before, UpdatedAt: before},
			{ID: 10, Author: bob, CreatedAt: before, UpdatedAt: before},
			{ID: 11, ParentID: 10, Author: bob, CreatedAt: after, UpdatedAt: after},
		}, me, voteTime)
		if replied || !anyAfter {
			t.Fatalf("unrelated thread reply: got replied=%t anyAfter=%t, want false/true", replied, anyAfter)
		}
	})
}

func TestPRStatusNestedRepliesAndCommentCountCloud(t *testing.T) {
	c := newWriteTestClient(t, FlavorCloud, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/2.0/user":
			_, _ = w.Write([]byte(`{"uuid":"{alice-uuid}","nickname":"alice","display_name":"Alice"}`))
		case "/2.0/repositories/ws/demo/pullrequests/5":
			_, _ = w.Write([]byte(`{
				"id": 5, "title": "Cloud PR", "state": "OPEN", "comment_count": 0,
				"source": {"branch":{"name":"feat"},"commit":{"hash":"1111aaaa"}},
				"destination": {"branch":{"name":"main"},"commit":{"hash":"2222bbbb"}},
				"participants": [
					{"user":{"uuid":"{alice-uuid}","nickname":"alice"},"role":"REVIEWER","state":"changes_requested","participated_on":"2026-04-01T12:00:00Z"}
				]
			}`))
		case "/2.0/repositories/ws/demo/pullrequests/5/activity":
			_, _ = w.Write([]byte(`{"values":[]}`))
		case "/2.0/repositories/ws/demo/pullrequests/5/commits":
			_, _ = w.Write([]byte(`{"values":[{"hash":"1111aaaa","date":"2026-04-01T11:00:00Z"}]}`))
		case "/2.0/repositories/ws/demo/pullrequests/5/statuses":
			_, _ = w.Write([]byte(`{"values":[]}`))
		case "/2.0/repositories/ws/demo/pullrequests/5/comments":
			_, _ = w.Write([]byte(`{"values":[
				{"id":10,"content":{"raw":"Please handle nil."},"user":{"uuid":"{alice-uuid}","nickname":"alice"},"created_on":"2026-04-01T11:30:00Z","updated_on":"2026-04-01T11:30:00Z"},
				{"id":11,"parent":{"id":10},"content":{"raw":"Handled upstream."},"user":{"uuid":"{bob-uuid}","nickname":"bob"},"created_on":"2026-04-01T12:30:00Z","updated_on":"2026-04-01T12:30:00Z"}
			]}`))
		default:
			t.Errorf("unexpected Cloud request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	st, err := c.GetPRStatus(context.Background(), RepoRef{Workspace: "ws", Slug: "demo"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if st.PR.CommentCount == nil || *st.PR.CommentCount != 0 {
		t.Fatalf("Cloud PR.CommentCount = %v, want *0", st.PR.CommentCount)
	}
	mr := st.MyReview
	if mr == nil {
		t.Fatal("MyReview is nil")
	}
	if mr.MyCommentCount == nil || *mr.MyCommentCount != 1 {
		t.Errorf("MyCommentCount = %v, want 1", mr.MyCommentCount)
	}
	if mr.MyThreadsRepliedAfterVote == nil || !*mr.MyThreadsRepliedAfterVote {
		t.Errorf("MyThreadsRepliedAfterVote = %v, want true", mr.MyThreadsRepliedAfterVote)
	}
	if mr.UpdatedAfterMyVote == nil || !*mr.UpdatedAfterMyVote {
		t.Errorf("UpdatedAfterMyVote = %v, want true", mr.UpdatedAfterMyVote)
	}
}

func TestPullRequestCommentCountZeroVsOmitted(t *testing.T) {
	dcWithZero := mapDCPR(RepoRef{Workspace: "PROJ", Slug: "demo"}, dcPR{
		ID: 1,
		Properties: struct {
			CommentCount *int `json:"commentCount"`
		}{CommentCount: intPtr(0)},
	})
	rawZero, _ := json.Marshal(dcWithZero)
	if !strings.Contains(string(rawZero), `"comment_count":0`) {
		t.Fatalf("expected comment_count:0 in JSON, got %s", rawZero)
	}

	dcOmitted := mapDCPR(RepoRef{Workspace: "PROJ", Slug: "demo"}, dcPR{ID: 2})
	rawOmitted, _ := json.Marshal(dcOmitted)
	if strings.Contains(string(rawOmitted), `"comment_count"`) {
		t.Fatalf("expected comment_count omitted when server omits it, got %s", rawOmitted)
	}
}

func TestListPRFilesPagePaginationNonContiguousDC(t *testing.T) {
	var seenQueries []string
	c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/9/changes" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		seenQueries = append(seenQueries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("start") {
		case "", "0":
			// Deliberately non-contiguous nextPageStart (37 for 2 returned items).
			_, _ = w.Write([]byte(`{
				"isLastPage": false,
				"nextPageStart": 37,
				"values": [
					{"path":{"toString":"b.go"},"type":"MODIFY"},
					{"path":{"toString":"a.go"},"type":"ADD"}
				]
			}`))
		case "37":
			_, _ = w.Write([]byte(`{
				"start": 37, "isLastPage": true,
				"values": [
					{"path":{"components":["c.go"]},"srcPath":{"components":["old_c.go"]},"type":"MOVE"}
				]
			}`))
		default:
			t.Fatalf("unexpected start cursor: %q", r.URL.Query().Get("start"))
		}
	}))

	page1, err := c.ListPRFilesPage(context.Background(), ListPRFilesOpts{
		Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, PRID: 9,
	})
	if err != nil {
		t.Fatal(err)
	}
	if page1.Next != "37" || len(page1.Items) != 2 {
		t.Fatalf("page1 = %+v (next=%q), want 2 items and next=37", page1.Items, page1.Next)
	}
	if !strings.Contains(seenQueries[0], "limit=1000") {
		t.Errorf("page1 query = %q, want default limit=1000", seenQueries[0])
	}

	page2, err := c.ListPRFilesPage(context.Background(), ListPRFilesOpts{
		Repo:     RepoRef{Workspace: "PROJ", Slug: "demo"},
		PRID:     9,
		ListOpts: ListOpts{Cursor: page1.Next},
	})
	if err != nil {
		t.Fatal(err)
	}
	if page2.Next != "" || len(page2.Items) != 1 || page2.Items[0].Path != "c.go" || page2.Items[0].OldPath != "old_c.go" {
		t.Fatalf("page2 = %+v (next=%q), want 1 renamed item and empty next", page2.Items, page2.Next)
	}

	// ListPRFiles returns page 1 with the server continuation cursor exposed (no silent truncation).
	first, err := c.ListPRFiles(context.Background(), RepoRef{Workspace: "PROJ", Slug: "demo"}, 9)
	if err != nil {
		t.Fatal(err)
	}
	if first.Next != "37" || len(first.Items) != 2 {
		t.Fatalf("ListPRFiles = %+v (next=%q), want 2 items and next=37", first.Items, first.Next)
	}

	// CollectAll over ListPRFilesPage walks every page cleanly.
	all, err := CollectAll(func(cursor string) (ListResult[Diffstat], error) {
		return c.ListPRFilesPage(context.Background(), ListPRFilesOpts{
			Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, PRID: 9,
			ListOpts: ListOpts{Cursor: cursor},
		})
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	SortDiffstat(all)
	if len(all) != 3 || all[0].Path != "a.go" || all[1].Path != "b.go" || all[2].Path != "c.go" {
		t.Fatalf("CollectAll(ListPRFilesPage) = %+v, want all 3 sorted files", all)
	}
}

func TestListPRFilesPageCloud(t *testing.T) {
	var srvURL string
	c := newWriteTestClient(t, FlavorCloud, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(`{"values":[{"status":"removed","lines_removed":5,"old":{"path":"old.go"}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"values":[{"status":"added","lines_added":10,"new":{"path":"new.go"}}],"next":"` + srvURL + `/2.0/repositories/ws/demo/pullrequests/3/diffstat?page=2"}`))
	}))
	srvURL = c.BaseURL()

	p1, err := c.ListPRFilesPage(context.Background(), ListPRFilesOpts{Repo: RepoRef{Workspace: "ws", Slug: "demo"}, PRID: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Items) != 1 || p1.Next == "" {
		t.Fatalf("cloud page1 = %+v (next=%q)", p1.Items, p1.Next)
	}
	p2, err := c.ListPRFilesPage(context.Background(), ListPRFilesOpts{
		Repo:     RepoRef{Workspace: "ws", Slug: "demo"},
		PRID:     3,
		ListOpts: ListOpts{Cursor: p1.Next},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Items) != 1 || p2.Items[0].Path != "old.go" || p2.Next != "" {
		t.Fatalf("cloud page2 = %+v (next=%q)", p2.Items, p2.Next)
	}
}

func TestGetPRDiffDetailTruncationLevelsDC(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantTrunc bool
		wantFiles []string
	}{
		{
			name: "non-truncated",
			body: `{"truncated":false,"diffs":[{"destination":{"toString":"ok.go"},"truncated":false,"hunks":[{"sourceLine":1,"sourceSpan":1,"destinationLine":1,"destinationSpan":1,"truncated":false,"segments":[{"type":"ADDED","truncated":false,"lines":[{"destination":1,"line":"x","truncated":false}]}]}]}]}`,
		},
		{
			name:      "response-level truncated",
			body:      `{"truncated":true,"diffs":[{"destination":{"toString":"a.go"},"hunks":[]}]}`,
			wantTrunc: true,
			wantFiles: []string{"a.go"},
		},
		{
			name:      "file-level truncated",
			body:      `{"truncated":false,"diffs":[{"destination":{"toString":"big.go"},"truncated":true,"hunks":[]},{"destination":{"toString":"small.go"},"truncated":false,"hunks":[]}]}`,
			wantTrunc: true,
			wantFiles: []string{"big.go"},
		},
		{
			name:      "hunk-level truncated",
			body:      `{"truncated":false,"diffs":[{"destination":{"toString":"hunk.go"},"hunks":[{"sourceLine":1,"sourceSpan":1,"destinationLine":1,"destinationSpan":1,"truncated":true,"segments":[]}]}]}`,
			wantTrunc: true,
			wantFiles: []string{"hunk.go"},
		},
		{
			name:      "segment-level truncated",
			body:      `{"truncated":false,"diffs":[{"destination":{"toString":"seg.go"},"hunks":[{"sourceLine":1,"sourceSpan":1,"destinationLine":1,"destinationSpan":1,"segments":[{"type":"ADDED","truncated":true,"lines":[]}]}]}]}`,
			wantTrunc: true,
			wantFiles: []string{"seg.go"},
		},
		{
			name:      "line-level truncated",
			body:      `{"truncated":false,"diffs":[{"destination":{"toString":"line.go"},"hunks":[{"sourceLine":1,"sourceSpan":1,"destinationLine":1,"destinationSpan":1,"segments":[{"type":"ADDED","lines":[{"destination":1,"line":"very long","truncated":true}]}]}]}]}`,
			wantTrunc: true,
			wantFiles: []string{"line.go"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			res, err := c.GetPRDiffDetail(context.Background(), RepoRef{Workspace: "PROJ", Slug: "demo"}, 1, "")
			if err != nil {
				t.Fatal(err)
			}
			if res.Truncated != tc.wantTrunc {
				t.Errorf("Truncated = %t, want %t", res.Truncated, tc.wantTrunc)
			}
			if !reflect.DeepEqual(res.TruncatedFiles, tc.wantFiles) {
				t.Errorf("TruncatedFiles = %v, want %v", res.TruncatedFiles, tc.wantFiles)
			}
		})
	}
}

func TestCommentMetadataURLVersionEditedAndTask(t *testing.T) {
	t.Run("DC regular and personal repo URLs, version zero, edited, stable task/resolved", func(t *testing.T) {
		v0 := 0
		v2 := 2
		root := dcComment{
			ID: 50, Version: &v0, Text: "Root note", State: "OPEN", Severity: "NORMAL",
			CreatedDate: 1700000000000, UpdatedDate: 1700000000000,
			Comments: []dcComment{
				{
					ID: 51, Version: &v2, Text: "Edited reply", State: "RESOLVED", Severity: "BLOCKER",
					CreatedDate: 1700000000000, UpdatedDate: 1700000005000,
				},
			},
		}
		var flat []Comment
		flattenDCComment("https://bb.example", RepoRef{Workspace: "PROJ", Slug: "demo"}, 7, 0, nil, root, &flat)
		if len(flat) != 2 {
			t.Fatalf("len = %d, want 2", len(flat))
		}
		if flat[0].URL != "https://bb.example/projects/PROJ/repos/demo/pull-requests/7/overview?commentId=50" {
			t.Errorf("root URL = %q", flat[0].URL)
		}
		if flat[0].Version == nil || *flat[0].Version != 0 || flat[0].Edited {
			t.Errorf("root version/edited = %v/%t, want 0/false", flat[0].Version, flat[0].Edited)
		}
		rawRoot, _ := json.Marshal(flat[0])
		for _, want := range []string{`"version":0`, `"task":false`, `"resolved":false`} {
			if !strings.Contains(string(rawRoot), want) {
				t.Errorf("root JSON missing %s: %s", want, rawRoot)
			}
		}
		if flat[1].ParentID != 50 || flat[1].Version == nil || *flat[1].Version != 2 || !flat[1].Edited || !flat[1].Task || !flat[1].Resolved {
			t.Errorf("reply = %+v", flat[1])
		}
		if flat[1].URL != "https://bb.example/projects/PROJ/repos/demo/pull-requests/7/overview?commentId=51" {
			t.Errorf("reply URL = %q", flat[1].URL)
		}

		// Personal repo (~alice) uses /users/alice/repos/...
		personal := mapDCCommentWithURL("https://bb.example", RepoRef{Workspace: "~alice", Slug: "fork"}, 3, root)
		if personal.URL != "https://bb.example/users/alice/repos/fork/pull-requests/3/overview?commentId=50" {
			t.Errorf("personal repo URL = %q", personal.URL)
		}
	})

	t.Run("Cloud comment edited, parent_id, url, stable task/resolved", func(t *testing.T) {
		var raw cloudComment
		raw.ID = 88
		raw.Content.Raw = "Updated reply"
		raw.CreatedOn = "2026-04-01T10:00:00Z"
		raw.UpdatedOn = "2026-04-01T10:05:00Z"
		raw.Parent = &struct {
			ID int `json:"id"`
		}{ID: 77}
		raw.Links.HTML.Href = "https://bitbucket.org/ws/demo/pull-requests/5#comment-88"

		cm := mapCloudComment(5, raw)
		if cm.ParentID != 77 || cm.URL != raw.Links.HTML.Href || !cm.Edited {
			t.Fatalf("mapped Cloud comment = %+v", cm)
		}
		b, _ := json.Marshal(cm)
		for _, want := range []string{`"parent_id":77`, `"edited":true`, `"task":false`, `"resolved":false`} {
			if !strings.Contains(string(b), want) {
				t.Errorf("Cloud JSON missing %s: %s", want, b)
			}
		}
	})
}

func TestListPRsUpdatedSinceEarlyStopDCAndCloud(t *testing.T) {
	t.Run("DC author + state MERGED + updated-since stops early without --all", func(t *testing.T) {
		since := time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)
		pagesFetched := 0
		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			pagesFetched++
			if got := r.URL.Query().Get("order"); got != "NEWEST" {
				t.Errorf("order = %q, want NEWEST", got)
			}
			if got := r.URL.Query().Get("state"); got != "MERGED" {
				t.Errorf("state = %q, want MERGED", got)
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("start") {
			case "", "0":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"isLastPage": false, "nextPageStart": 10,
					"values": []any{
						map[string]any{"id": 101, "state": "MERGED", "updatedDate": time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC).UnixMilli(), "author": map[string]any{"user": map[string]any{"name": "bob", "slug": "bob"}}},
						map[string]any{"id": 100, "state": "MERGED", "updatedDate": time.Date(2026, 4, 14, 0, 0, 0, 0, time.UTC).UnixMilli(), "author": map[string]any{"user": map[string]any{"name": "carol", "slug": "carol"}}},
					},
				})
			case "10":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"isLastPage": false, "nextPageStart": 20,
					"values": []any{
						map[string]any{"id": 99, "state": "MERGED", "updatedDate": time.Date(2026, 4, 11, 0, 0, 0, 0, time.UTC).UnixMilli(), "author": map[string]any{"user": map[string]any{"name": "bob", "slug": "bob"}}},
						// Older than since -> must stop immediately and never request start=20.
						map[string]any{"id": 98, "state": "MERGED", "updatedDate": time.Date(2026, 4, 5, 0, 0, 0, 0, time.UTC).UnixMilli(), "author": map[string]any{"user": map[string]any{"name": "bob", "slug": "bob"}}},
					},
				})
			default:
				t.Fatalf("did not stop early: fetched unexpected page start=%q", r.URL.Query().Get("start"))
			}
		}))

		opt := PRListOpts{
			Repo:         RepoRef{Workspace: "PROJ", Slug: "demo"},
			State:        "MERGED",
			Author:       "bob",
			UpdatedSince: since,
		}
		page, err := c.ListPRs(context.Background(), opt)
		if err != nil || pagesFetched != 1 || page.Next != "10" || len(page.Items) != 1 || page.Items[0].ID != 101 {
			t.Fatalf("first page = %+v, fetched %d pages, err = %v", page, pagesFetched, err)
		}
		opt.Cursor = page.Next
		page, err = c.ListPRs(context.Background(), opt)
		if err != nil || pagesFetched != 2 || page.Next != "" || len(page.Items) != 1 || page.Items[0].ID != 99 {
			t.Fatalf("resumed page = %+v, fetched %d pages, err = %v", page, pagesFetched, err)
		}
		opt.Cursor = ""
		opt.Reviewer = "zoe"
		page, err = c.ListPRs(context.Background(), opt)
		if err != nil || pagesFetched != 3 || len(page.Items) != 0 || page.Next != "10" {
			t.Fatalf("empty filtered page = %+v, fetched %d pages, err = %v", page, pagesFetched, err)
		}

		// Without --all and without --updated-since, --author still rejects with helpful guidance.
		_, err = c.ListPRs(context.Background(), PRListOpts{
			Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, Author: "bob",
		})
		if err == nil || cerrors.AsCLIError(err).Code != "PR_USER_FILTER_REQUIRES_ALL" {
			t.Fatalf("want PR_USER_FILTER_REQUIRES_ALL, got %v", err)
		}
	})

	t.Run("Cloud pushes updated_on into BBQL and filters client-side", func(t *testing.T) {
		since := time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)
		var gotQ string
		c := newWriteTestClient(t, FlavorCloud, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotQ = r.URL.Query().Get("q")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"values":[
				{"id":10,"state":"MERGED","updated_on":"2026-04-12T00:00:00Z"},
				{"id":9,"state":"MERGED","updated_on":"2026-04-01T00:00:00Z"}
			]}`))
		}))

		res, err := c.ListPRs(context.Background(), PRListOpts{
			Repo: RepoRef{Workspace: "ws", Slug: "demo"}, State: "MERGED", UpdatedSince: since,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(gotQ, "updated_on >= 2026-04-10T00:00:00Z") {
			t.Errorf("Cloud q = %q, want updated_on >= 2026-04-10T00:00:00Z", gotQ)
		}
		if len(res.Items) != 1 || res.Items[0].ID != 10 {
			t.Fatalf("items = %+v, want only PR 10", res.Items)
		}
	})
}

func TestListMyPRsUpdatedSinceDCAndCloud(t *testing.T) {
	t.Run("DC early stops with order=NEWEST and preserves paging when combined with closed-since", func(t *testing.T) {
		since := time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)
		var lastOrder string
		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			lastOrder = r.URL.Query().Get("order")
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-AUSERNAME", "alice")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"isLastPage": false, "nextPageStart": 25,
				"values": []any{
					map[string]any{"id": 1, "state": "OPEN", "updatedDate": time.Date(2026, 4, 12, 0, 0, 0, 0, time.UTC).UnixMilli()},
					map[string]any{"id": 2, "state": "OPEN", "updatedDate": time.Date(2026, 4, 8, 0, 0, 0, 0, time.UTC).UnixMilli()},
					map[string]any{"id": 3, "state": "OPEN", "updatedDate": time.Date(2026, 4, 13, 0, 0, 0, 0, time.UTC).UnixMilli()},
				},
			})
		}))

		// Without closed-since: order=NEWEST, stops at PR 2 and clears Next.
		res, err := c.ListMyPRs(context.Background(), MyPRListOpts{Role: "REVIEWER", State: "OPEN", UpdatedSince: since})
		if err != nil {
			t.Fatal(err)
		}
		if lastOrder != "NEWEST" || res.Next != "" || len(res.Items) != 1 || res.Items[0].ID != 1 {
			t.Fatalf("order=%q next=%q items=%+v", lastOrder, res.Next, res.Items)
		}

		// With closed-since: order=CLOSED_DATE, must NOT early-stop (keeps PR 3 and Next).
		res2, err := c.ListMyPRs(context.Background(), MyPRListOpts{Role: "REVIEWER", State: "MERGED", ClosedSinceSeconds: 86400, UpdatedSince: since})
		if err != nil {
			t.Fatal(err)
		}
		if lastOrder != "CLOSED_DATE" || res2.Next != "25" || len(res2.Items) != 2 || res2.Items[1].ID != 3 {
			t.Fatalf("with closed-since: order=%q next=%q items=%+v", lastOrder, res2.Next, res2.Items)
		}
	})
}

func TestPRReviewDestinationGuardsWithdrawalsAndResolutions(t *testing.T) {
	t.Run("Phase 1 destination branch and commit guards abort with zero writes", func(t *testing.T) {
		var writes int32
		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				atomic.AddInt32(&writes, 1)
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7":
				_, _ = w.Write([]byte(`{
					"id": 7, "state": "OPEN",
					"fromRef": {"displayId":"feat","latestCommit":"1111aaaa"},
					"toRef":   {"displayId":"main","latestCommit":"2222bbbb"}
				}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))

		_, err := c.SubmitPRReview(context.Background(), SubmitPRReviewReq{
			Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, PRID: 7,
			Verdict:                   ReviewVerdictApprove,
			ExpectedDestinationBranch: "dev",
		})
		if err == nil || cerrors.AsCLIError(err).Code != "PR_TARGET_MOVED" {
			t.Fatalf("want PR_TARGET_MOVED for branch mismatch, got %v", err)
		}
		_, err = c.SubmitPRReview(context.Background(), SubmitPRReviewReq{
			Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, PRID: 7,
			Verdict:                   ReviewVerdictApprove,
			ExpectedDestinationBranch: "refs/heads/main",
			ExpectedDestinationCommit: "9999zzzz",
		})
		if err == nil || cerrors.AsCLIError(err).Code != "PR_TARGET_MOVED" {
			t.Fatalf("want PR_TARGET_MOVED for commit mismatch, got %v", err)
		}
		if atomic.LoadInt32(&writes) != 0 {
			t.Fatalf("expected 0 writes on Phase 1 target guard failure, got %d", writes)
		}
	})

	t.Run("Phase 2 mid-flight retarget aborts before voting and returns partial result", func(t *testing.T) {
		var prGets int32
		var voteSent int32
		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/application-properties":
				w.Header().Set("X-AUSERNAME", "alice")
				_, _ = w.Write([]byte(`{"version":"8.19.0"}`))
			case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/users/alice":
				_, _ = w.Write([]byte(`{"name":"alice","slug":"alice","displayName":"Alice"}`))
			case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7":
				n := atomic.AddInt32(&prGets, 1)
				destBranch := "dev"
				if n >= 2 {
					destBranch = "main" // retargeted after comment was posted
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": 7, "state": "OPEN",
					"fromRef": map[string]any{"displayId": "feat", "latestCommit": "1111aaaa"},
					"toRef":   map[string]any{"displayId": destBranch, "latestCommit": "2222bbbb"},
				})
			case r.Method == http.MethodPost && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7/comments":
				_, _ = w.Write([]byte(`{"id":301,"version":0,"text":"Looks fine for dev"}`))
			case r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/participants/"):
				atomic.AddInt32(&voteSent, 1)
				_, _ = w.Write([]byte(`{}`))
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))

		res, err := c.SubmitPRReview(context.Background(), SubmitPRReviewReq{
			Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, PRID: 7,
			Verdict:                   ReviewVerdictApprove,
			ExpectedSourceCommit:      "1111aaaa",
			ExpectedDestinationBranch: "dev",
			Comments:                  []ReviewCommentInput{{Content: "Looks fine for dev"}},
		})
		if err == nil || cerrors.AsCLIError(err).Code != "REVIEW_PARTIAL_FAILURE" {
			t.Fatalf("want REVIEW_PARTIAL_FAILURE, got %v", err)
		}
		if atomic.LoadInt32(&voteSent) != 0 {
			t.Fatalf("vote should not have been sent after retarget")
		}
		if res == nil || len(res.PostedComments) != 1 || res.VoteApplied || res.FailedItem == nil || res.FailedItem.Error.Code != "PR_TARGET_MOVED" {
			t.Fatalf("unexpected partial result: %+v", res)
		}
	})

	t.Run("DC withdraw-request-changes enforces NEEDS_WORK guard and resolves threads", func(t *testing.T) {
		participantStatus := "APPROVED"
		var voteMethod, votePath string
		var voteBody map[string]any
		var resolvedIDs []string

		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/application-properties":
				w.Header().Set("X-AUSERNAME", "alice")
				_, _ = w.Write([]byte(`{"version":"8.19.0"}`))
			case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/users/alice":
				_, _ = w.Write([]byte(`{"name":"alice","slug":"alice","displayName":"Alice"}`))
			case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": 7, "state": "OPEN",
					"fromRef":   map[string]any{"displayId": "feat", "latestCommit": "1111aaaa"},
					"toRef":     map[string]any{"displayId": "main", "latestCommit": "2222bbbb"},
					"reviewers": []any{map[string]any{"user": map[string]any{"name": "alice", "slug": "alice"}, "status": participantStatus}},
				})
			case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7/comments/55":
				_, _ = w.Write([]byte(`{"id":55,"version":1,"text":"Old finding","state":"OPEN","severity":"NORMAL"}`))
			case r.Method == http.MethodPost && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7/comments":
				_, _ = w.Write([]byte(`{"id":56,"version":0,"text":"Correction: withdrawing"}`))
			case r.Method == http.MethodPut && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7/comments/55":
				resolvedIDs = append(resolvedIDs, "55")
				_, _ = w.Write([]byte(`{"id":55,"version":2,"text":"Old finding","state":"RESOLVED","severity":"NORMAL"}`))
			case r.Method == http.MethodPut && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7/participants/alice":
				voteMethod = r.Method
				votePath = r.URL.Path
				_ = json.NewDecoder(r.Body).Decode(&voteBody)
				_, _ = w.Write([]byte(`{}`))
			default:
				t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		}))

		// Guard must reject APPROVED in preview (zero writes).
		_, err := NewReadOnly(c).PlanPRReview(context.Background(), SubmitPRReviewReq{
			Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, PRID: 7,
			Verdict: ReviewVerdictWithdrawRequestChanges,
		})
		if err == nil || cerrors.AsCLIError(err).Code != "PR_NO_CHANGE_REQUEST" {
			t.Fatalf("want PR_NO_CHANGE_REQUEST when status=APPROVED, got %v", err)
		}

		// With NEEDS_WORK confirmed: post correction + resolve comment 55 (deduped) + withdraw vote.
		participantStatus = "NEEDS_WORK"
		req := SubmitPRReviewReq{
			Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, PRID: 7,
			Verdict:                   ReviewVerdictWithdrawRequestChanges,
			ExpectedSourceCommit:      "1111aaaa",
			ExpectedDestinationBranch: "main",
			Comments:                  []ReviewCommentInput{{Content: "Correction: withdrawing", ReplyTo: 55}},
			ResolveComments:           []int{55, 55},
		}
		plan, err := NewReadOnly(c).PlanPRReview(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Resolutions) != 1 || plan.Resolutions[0].CommentID != 55 || plan.Vote == nil {
			t.Fatalf("unexpected plan: %+v", plan)
		}
		res, err := c.SubmitPRReview(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if !res.VoteApplied || len(res.PostedComments) != 1 || len(res.ResolvedComments) != 1 || len(resolvedIDs) != 1 {
			t.Fatalf("unexpected result: %+v", res)
		}
		if voteMethod != http.MethodPut || votePath != "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7/participants/alice" || voteBody["status"] != "UNAPPROVED" {
			t.Fatalf("vote = %s %s %v", voteMethod, votePath, voteBody)
		}
	})

	t.Run("Cloud withdraw-request-changes and unapprove hit expected DELETE endpoints", func(t *testing.T) {
		for _, tc := range []struct {
			verdict  ReviewVerdict
			wantPath string
		}{
			{ReviewVerdictWithdrawRequestChanges, "/2.0/repositories/ws/demo/pullrequests/3/request-changes"},
			{ReviewVerdictUnapprove, "/2.0/repositories/ws/demo/pullrequests/3/approve"},
		} {
			var gotMethod, gotPath string
			c := newWriteTestClient(t, FlavorCloud, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.Method == http.MethodGet {
					_, _ = w.Write([]byte(`{"id":3,"source":{"commit":{"hash":"aaa"}},"destination":{"branch":{"name":"main"},"commit":{"hash":"bbb"}}}`))
					return
				}
				gotMethod, gotPath = r.Method, r.URL.Path
				w.WriteHeader(http.StatusNoContent)
			}))
			res, err := c.SubmitPRReview(context.Background(), SubmitPRReviewReq{
				Repo: RepoRef{Workspace: "ws", Slug: "demo"}, PRID: 3, Verdict: tc.verdict,
			})
			if err != nil {
				t.Fatal(err)
			}
			if !res.VoteApplied || gotMethod != http.MethodDelete || gotPath != tc.wantPath {
				t.Fatalf("%s: got %s %s (applied=%t), want DELETE %s", tc.verdict, gotMethod, gotPath, res.VoteApplied, tc.wantPath)
			}
		}
	})
}

func TestGetCommitStatCloudAndDC(t *testing.T) {
	t.Run("Cloud aggregates multi-page diffstat", func(t *testing.T) {
		var baseURL string
		c := newWriteTestClient(t, FlavorCloud, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Query().Get("page") == "2" {
				_, _ = w.Write([]byte(`{"values":[{"status":"removed","lines_added":0,"lines_removed":7,"old":{"path":"a.go"}}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"values":[{"status":"modified","lines_added":12,"lines_removed":3,"new":{"path":"b.go"}}],"next":"` + baseURL + `/2.0/repositories/ws/demo/diffstat/abc123?page=2"}`))
		}))
		baseURL = c.BaseURL()

		st, err := c.GetCommitStat(context.Background(), RepoRef{Workspace: "ws", Slug: "demo"}, "abc123")
		if err != nil {
			t.Fatal(err)
		}
		if st.FilesChanged != 2 || st.LinesAdded != 12 || st.LinesRemoved != 10 || st.Truncated || len(st.Files) != 2 || st.Files[0].Path != "b.go" || st.Files[1].Path != "a.go" {
			t.Fatalf("cloud commit stat = %+v", st)
		}
	})

	t.Run("DC truncated JSON commit diff reconciles file inventory via paginated /changes", func(t *testing.T) {
		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/rest/api/1.0/projects/PROJ/repos/demo/commits/abc123/diff":
				_, _ = w.Write([]byte(`{
					"truncated": true,
					"diffs": [{
						"source": {"toString": "a.go"}, "destination": {"toString": "a.go"},
						"hunks": [{"sourceLine":1,"sourceSpan":1,"destinationLine":1,"destinationSpan":2,"segments":[
							{"type":"ADDED","lines":[{"destination":1,"line":"x"},{"destination":2,"line":"y"}]},
							{"type":"REMOVED","lines":[{"source":1,"line":"old"}]}
						]}]
					}]
				}`))
			case "/rest/api/1.0/projects/PROJ/repos/demo/commits/abc123/changes":
				switch r.URL.Query().Get("start") {
				case "", "0":
					_, _ = w.Write([]byte(`{"isLastPage":false,"nextPageStart":19,"values":[{"path":{"toString":"a.go"},"type":"MODIFY"}]}`))
				case "19":
					_, _ = w.Write([]byte(`{"isLastPage":true,"values":[{"path":{"toString":"b.go"},"type":"ADD"}]}`))
				default:
					t.Fatalf("unexpected start=%q", r.URL.Query().Get("start"))
				}
			default:
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
		}))

		st, err := c.GetCommitStat(context.Background(), RepoRef{Workspace: "PROJ", Slug: "demo"}, "abc123")
		if err != nil {
			t.Fatal(err)
		}
		if !st.Truncated || st.FilesChanged != 2 || st.LinesAdded != 2 || st.LinesRemoved != 1 || len(st.Files) != 2 {
			t.Fatalf("dc commit stat = %+v", st)
		}
		if st.Files[0].Path != "a.go" || st.Files[0].LinesAdded != 2 || st.Files[1].Path != "b.go" || st.Files[1].Status != "added" {
			t.Fatalf("dc commit stat files = %+v", st.Files)
		}
	})
}

func intPtr(v int) *int { return &v }

func TestWithdrawOnlyRechecksParticipantAfterIdentityLookup(t *testing.T) {
	status := "NEEDS_WORK"
	writes := 0
	c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method != http.MethodGet:
			writes++
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/pull-requests/7"):
			_, _ = w.Write([]byte(`{"reviewers":[{"user":{"slug":"alice"},"status":"` + status + `"}]}`))
		case strings.HasSuffix(r.URL.Path, "/application-properties"):
			w.Header().Set("X-AUSERNAME", "alice")
			status = "APPROVED"
		case strings.HasSuffix(r.URL.Path, "/users/alice"):
			_, _ = w.Write([]byte(`{"name":"alice","slug":"alice"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	result, err := c.SubmitPRReview(context.Background(), SubmitPRReviewReq{
		Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, PRID: 7, Verdict: ReviewVerdictWithdrawRequestChanges,
	})
	if err == nil || cerrors.AsCLIError(err).Code != "PR_NO_CHANGE_REQUEST" || result != nil || writes != 0 {
		t.Fatalf("withdraw after approval: result=%+v err=%v writes=%d", result, err, writes)
	}
}

func TestCompositeResolutionPreservesValidatedCommentVersion(t *testing.T) {
	const path = "/rest/api/1.0/projects/PROJ/repos/demo/pull-requests/7"
	version := 3
	var reads, puts, votes int
	c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == path:
			_, _ = w.Write([]byte(`{"id":7,"state":"OPEN"}`))
		case r.Method == http.MethodGet && r.URL.Path == path+"/comments/55":
			reads++
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 55, "version": version, "state": "OPEN"})
		case r.Method == http.MethodPost && r.URL.Path == path+"/comments":
			version++ // A concurrent edit after Phase 1 changes the resolution target.
			_, _ = w.Write([]byte(`{"id":60,"text":"Review note."}`))
		case r.Method == http.MethodPut && r.URL.Path == path+"/comments/55":
			puts++
			var body struct{ Version int }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.Version != version {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"errors":[{"message":"Comment version changed"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":55,"state":"RESOLVED"}`))
		case r.Method == http.MethodDelete && r.URL.Path == path+"/approve":
			votes++
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	result, err := c.SubmitPRReview(context.Background(), SubmitPRReviewReq{
		Repo: RepoRef{Workspace: "PROJ", Slug: "demo"}, PRID: 7,
		Verdict: ReviewVerdictUnapprove, Comments: []ReviewCommentInput{{Content: "Review note."}}, ResolveComments: []int{55},
	})
	if err == nil || cerrors.AsCLIError(err).Code != "REVIEW_PARTIAL_FAILURE" || cerrors.AsCLIError(err).HTTPStatus != http.StatusConflict {
		t.Fatalf("want partial failure on version conflict, got %v", err)
	}
	if result == nil || len(result.PostedComments) != 1 || result.PostedComments[0].ID != 60 || len(result.ResolvedComments) != 0 || result.VoteApplied || result.FailedItem == nil || result.FailedItem.CommentID != 55 {
		t.Fatalf("unexpected partial result %+v", result)
	}
	if reads != 1 || puts != 1 || votes != 0 {
		t.Fatalf("comment version reads=%d resolution attempts=%d votes=%d", reads, puts, votes)
	}
}

func TestDataCenterCommentVersionPreflight(t *testing.T) {
	ctx := context.Background()
	repo := RepoRef{Workspace: "PROJ", Slug: "demo"}
	ops := []any{
		UpdatePRCommentReq{Repo: repo, PRID: 7, ID: 55, Content: "edit"},
		ResolvePRCommentReq{Repo: repo, PRID: 7, ID: 55, Resolve: true},
		ResolvePRCommentReq{Repo: repo, PRID: 7, ID: 55},
		DeletePRCommentReq{Repo: repo, PRID: 7, ID: 55},
	}
	for _, tc := range []struct {
		name, comment string
		valid         bool
	}{
		{"missing", `{"id":55}`, false},
		{"null", `{"id":55,"version":null}`, false},
		{"negative", `{"id":55,"version":-1}`, false},
		{"zero", `{"id":55,"version":0}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method != http.MethodGet:
					writes.Add(1)
					_, _ = w.Write([]byte(`{"id":88}`))
				case strings.HasSuffix(r.URL.Path, "/comments/55"):
					_, _ = w.Write([]byte(tc.comment))
				case strings.HasSuffix(r.URL.Path, "/pull-requests/7"):
					_, _ = w.Write([]byte(`{"id":7,"fromRef":{"latestCommit":"abc1234"}}`))
				default:
					t.Errorf("unexpected GET %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			checkError := func(err error) {
				t.Helper()
				if err == nil || cerrors.AsCLIError(err).Code != "COMMENT_VERSION_MISSING" {
					t.Fatalf("want comment version error, got %v", err)
				}
			}
			for _, op := range ops {
				plan, err := c.DescribeWrite(ctx, op)
				if !tc.valid {
					checkError(err)
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				if plan.Method == http.MethodDelete {
					if !strings.HasSuffix(plan.URL, "?version=0") {
						t.Fatalf("missing zero in URL %s", plan.URL)
					}
				} else if plan.Payload.(map[string]any)["version"] != 0 {
					t.Fatalf("missing zero in payload %v", plan.Payload)
				}
			}
			if !tc.valid {
				req := SubmitPRReviewReq{
					Repo: repo, PRID: 7, Verdict: ReviewVerdictApprove,
					Comments: []ReviewCommentInput{{Content: "Review note."}}, ResolveComments: []int{55},
				}
				plan, err := c.PlanPRReview(ctx, req)
				checkError(err)
				result, err := c.SubmitPRReview(ctx, req)
				checkError(err)
				if plan != nil || result != nil {
					t.Fatalf("preflight returned a plan or partial result: %+v, %+v", plan, result)
				}
			}
			if writes.Load() != 0 {
				t.Fatalf("preflight sent %d writes", writes.Load())
			}
		})
	}
}
