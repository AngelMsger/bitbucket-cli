package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
)

func TestValidateMarkdownMentionsDataCenter(t *testing.T) {
	repo := RepoRef{Workspace: "PROJ", Slug: "repo"}

	valid := []struct {
		name string
		body string
	}{
		{"empty", ""},
		{"plain_prose", "Looks good to me."},
		{"quoted_dotted_username", `cc @"Thomas.Zhuang" please check this edge case.`},
		{"quoted_simple_username", `Thanks @"Thomas" and @"Thomas.Zhuang"!`},
		{"quoted_username_with_space", `Assigned to @"Thomas Zhuang" for verification.`},
		{"chinese_adjacent_quoted", `请@"Thomas.Zhuang"帮忙看一下这段逻辑`},
		{"inline_code_annotation", "Keep `@Override` and `@Transactional` on the method."},
		{"double_backtick_code", "Use `` `@Thomas.Zhuang` `` when showing raw syntax."},
		{"single_line_triple_backtick_inline_code", "```@Override``` is a Java annotation."},
		{"fenced_backtick_block", "```java\n@Override\npublic void run() {} // @Thomas.Zhuang\n```"},
		{"fenced_tilde_block", "~~~python\n@pytest.mark.parametrize('x', [1])\ndef test_x(x): pass\n~~~"},
		{"blockquote_fenced_block", "> ```go\n> // @Thomas.Zhuang inside quoted code\n> ```\n>\n> Quoted prose with @\"Thomas.Zhuang\"."},
		{"numbered_list_fenced_block", "10. Example:\n    ```\n    @Thomas.Zhuang in list code\n    ```\n    Follow up with @\"Thomas.Zhuang\"."},
		{"indented_code_block", "Paragraph above.\n\n    @Override\n    // @Thomas.Zhuang in indented code\n"},
		{"email_addresses", "Contact Thomas.Zhuang@example.com or dev+ops@sub.example.org."},
		{"git_ssh_and_urls", "Clone git@bitbucket.example:PROJ/repo.git or see https://www.npmjs.com/package/@angelmsger/bitbucket-cli."},
		{"autolinks", "See <https://www.npmjs.com/package/@angelmsger/bitbucket-cli> and <Thomas.Zhuang@example.com>."},
		{"inline_link_and_image", "See [@angelmsger/bitbucket-cli](https://example.com/@Thomas.Zhuang) and ![@alt](https://example.com/a.png)."},
		{"defined_reference_link", "See [@angelmsger/bitbucket-cli][pkg].\n\n[pkg]: https://www.npmjs.com/package/@angelmsger/bitbucket-cli"},
		{"html_comment", "Visible text <!-- hidden @Thomas.Zhuang comment --> done."},
		{"diff_hunk_header", "@@ -12,4 +12,6 @@ func main()"},
		{"escaped_literal_at", `Write \@Thomas.Zhuang or \@Override when you want literal text.`},
		{"package_path_segment", "Updated node_modules/@angelmsger/bitbucket-cli/package.json."},
	}
	for _, tc := range valid {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			if err := ValidateMarkdownMentions(FlavorDataCenter, repo, tc.body); err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.body, err)
			}
		})
	}

	invalid := []struct {
		name      string
		body      string
		wantCode  string
		wantToken string
		wantStep  string
	}{
		{
			name:      "unquoted_dotted_username",
			body:      "cc @Thomas.Zhuang please take a look",
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
			wantStep:  "bitbucket-cli user list --query 'Thomas.Zhuang'",
		},
		{
			name:      "unquoted_simple_username",
			body:      "Hi @Thomas, could you review?",
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas",
			wantStep:  "bitbucket-cli user list --query 'Thomas'",
		},
		{
			name:      "chinese_adjacent_unquoted",
			body:      "请@Thomas.Zhuang看一下这个问题",
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
			wantStep:  "bitbucket-cli user list --query 'Thomas.Zhuang'",
		},
		{
			name:      "escaped_quotes_from_shell",
			body:      `cc @\"Thomas.Zhuang\" please check`,
			wantCode:  CodeBadMentionSyntax,
			wantToken: `@\"Thomas.Zhuang\"`,
			wantStep:  "bitbucket-cli user list --query 'Thomas.Zhuang'",
		},
		{
			name:      "unclosed_quote",
			body:      `cc @"Thomas.Zhuang please check`,
			wantCode:  CodeBadMentionSyntax,
			wantToken: `@"Thomas.Zhuang please check`,
		},
		{
			name:      "empty_quotes",
			body:      `cc @"" here`,
			wantCode:  CodeBadMentionSyntax,
			wantToken: `@""`,
		},
		{
			name:      "whitespace_only_quotes",
			body:      `cc @"   " here`,
			wantCode:  CodeBadMentionSyntax,
			wantToken: `@"   "`,
		},
		{
			name:      "cloud_account_id_on_dc",
			body:      "cc @{557058:f9876543-1234-5678-9abc-def012345678}",
			wantCode:  CodeBadMentionSyntax,
			wantToken: "@{557058:f9876543-1234-5678-9abc-def012345678}",
		},
		{
			name:      "prose_after_single_line_triple_backtick_span",
			body:      "```@Override``` cc @Thomas.Zhuang",
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
		},
		{
			name:      "numbered_list_continuation_is_prose_not_indented_code",
			body:      "10. Check the nil guard\n    cc @Thomas.Zhuang",
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
		},
		{
			name:      "non_link_brackets_still_scanned",
			body:      "[P1] Ask [cc @Thomas.Zhuang] about migration",
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
		},
		{
			name:      "undefined_shortcut_brackets_still_scanned",
			body:      "[P1][@Thomas.Zhuang] needs follow-up",
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
		},
		{
			name:      "double_backslash_leaves_at_active",
			body:      `Path C:\\@Thomas.Zhuang`,
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
		},
		{
			name:      "escaped_backtick_is_not_code_span",
			body:      "\\`@Thomas.Zhuang\\`",
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
		},
		{
			name:      "escaped_open_bracket_is_not_link",
			body:      `\[@Thomas.Zhuang](https://example.com)`,
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
		},
		{
			name:      "double_at_attached_to_name",
			body:      "typo @@Thomas.Zhuang",
			wantCode:  CodeUnquotedMention,
			wantToken: "@Thomas.Zhuang",
		},
	}
	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			err := ValidateMarkdownMentions(FlavorDataCenter, repo, tc.body)
			if err == nil {
				t.Fatalf("expected error for %q, got nil", tc.body)
			}
			ce := cerrors.AsCLIError(err)
			if ce.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q (err: %v)", ce.Code, tc.wantCode, err)
			}
			if ce.Category != cerrors.CategoryUsage {
				t.Fatalf("category = %q, want %q", ce.Category, cerrors.CategoryUsage)
			}
			if tc.wantToken != "" && !strings.Contains(ce.Message, tc.wantToken) {
				t.Errorf("message = %q, want substring %q", ce.Message, tc.wantToken)
			}
			if tc.wantStep != "" {
				joined := strings.Join(ce.NextSteps, "\n")
				if !strings.Contains(joined, tc.wantStep) {
					t.Errorf("next_steps = %v, want %q", ce.NextSteps, tc.wantStep)
				}
			}
		})
	}
}

func TestValidateMarkdownMentionsCloud(t *testing.T) {
	repo := RepoRef{Workspace: "acme", Slug: "service"}

	valid := []string{
		"cc @{557058:f9876543-1234-5678-9abc-def012345678} for review",
		"cc @{{d3025920-1234-5678-9abc-def012345678}} for UUID mention",
		"Keep `@\"Thomas.Zhuang\"` inside inline code.",
	}
	for _, body := range valid {
		if err := ValidateMarkdownMentions(FlavorCloud, repo, body); err != nil {
			t.Fatalf("unexpected Cloud error for %q: %v", body, err)
		}
	}

	invalid := []struct {
		name     string
		body     string
		wantCode string
		wantStep string
	}{
		{
			name:     "dc_quoted_username_on_cloud",
			body:     `cc @"Thomas.Zhuang" please review`,
			wantCode: CodeBadMentionSyntax,
			wantStep: "bitbucket-cli user list --workspace 'acme' --query 'Thomas.Zhuang'",
		},
		{
			name:     "bare_username_on_cloud",
			body:     "cc @Thomas.Zhuang please review",
			wantCode: CodeUnquotedMention,
			wantStep: "bitbucket-cli user list --workspace 'acme' --query 'Thomas.Zhuang'",
		},
		{
			name:     "empty_braces",
			body:     "cc @{} please review",
			wantCode: CodeBadMentionSyntax,
		},
		{
			name:     "spaces_in_braces",
			body:     "cc @{557058:bad id} please review",
			wantCode: CodeBadMentionSyntax,
		},
		{
			name:     "unclosed_braces",
			body:     "cc @{557058:f9876543",
			wantCode: CodeBadMentionSyntax,
		},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateMarkdownMentions(FlavorCloud, repo, tc.body)
			if err == nil {
				t.Fatalf("expected error for %q, got nil", tc.body)
			}
			ce := cerrors.AsCLIError(err)
			if ce.Code != tc.wantCode {
				t.Fatalf("code = %q, want %q (err: %v)", ce.Code, tc.wantCode, err)
			}
			if tc.wantStep != "" && !strings.Contains(strings.Join(ce.NextSteps, "\n"), tc.wantStep) {
				t.Errorf("next_steps = %v, want %q", ce.NextSteps, tc.wantStep)
			}
		})
	}
}

func TestWriteOperationsEnforceMentionsAndTolerateExistingDCProse(t *testing.T) {
	repo := RepoRef{Workspace: "PROJ", Slug: "repo"}

	t.Run("create_and_decline_abort_before_network", func(t *testing.T) {
		hits := 0
		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			w.WriteHeader(http.StatusInternalServerError)
		}))

		if _, err := c.CreatePR(context.Background(), CreatePRReq{
			Repo: repo, Title: "chore: bump @angelmsger/pkg", Source: "feat",
			Description: "cc @Thomas.Zhuang",
		}); err == nil || cerrors.AsCLIError(err).Code != CodeUnquotedMention {
			t.Fatalf("CreatePR err = %v, want %s", err, CodeUnquotedMention)
		}
		if _, err := c.DeclinePR(context.Background(), DeclinePRReq{
			Repo: repo, ID: 7, Message: "Superseded, cc @Thomas.Zhuang",
		}); err == nil || cerrors.AsCLIError(err).Code != CodeUnquotedMention {
			t.Fatalf("DeclinePR err = %v, want %s", err, CodeUnquotedMention)
		}
		if hits != 0 {
			t.Fatalf("expected 0 HTTP requests on invalid mention, got %d", hits)
		}
	})

	t.Run("non_mention_fields_allow_bare_at", func(t *testing.T) {
		plan, err := offlineClient(FlavorDataCenter).DescribeWrite(context.Background(), CreatePRReq{
			Repo: repo, Title: "chore: upgrade @angelmsger/cli", Description: `Reviewed with @"Thomas.Zhuang".`,
			Source: "feat", Destination: "main", Reviewers: []string{},
		})
		if err != nil || plan.Method == "" {
			t.Fatalf("CreatePR title with @scope should succeed: %v", err)
		}

		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"version":3}`))
		}))
		if _, err := c.DescribeWrite(context.Background(), MergePRReq{
			Repo: repo, ID: 7, Message: "chore: merge @angelmsger/cli bump",
		}); err != nil {
			t.Fatalf("MergePR commit message with @scope should succeed: %v", err)
		}
	})

	t.Run("dc_update_preserves_preexisting_unquoted_mention_but_blocks_new_one", func(t *testing.T) {
		puts := 0
		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/repo/pull-requests/7":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": 7, "version": 2, "title": "old",
					"description": "Legacy note from @legacy.author",
				})
			case r.Method == http.MethodPut && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/repo/pull-requests/7":
				puts++
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 7, "version": 3})
			case r.Method == http.MethodGet && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/repo/pull-requests/7/comments/42":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": 42, "version": 1, "text": "Legacy comment mentioning @legacy.author",
				})
			case r.Method == http.MethodPut && r.URL.Path == "/rest/api/1.0/projects/PROJ/repos/repo/pull-requests/7/comments/42":
				puts++
				_ = json.NewEncoder(w).Encode(map[string]any{"id": 42, "version": 2, "text": "updated"})
			default:
				t.Fatalf("unexpected %s %s", r.Method, r.URL.Path)
			}
		}))

		// Keeping the pre-existing @legacy.author while adding a properly quoted @"Thomas.Zhuang" succeeds.
		if _, err := c.UpdatePR(context.Background(), UpdatePRReq{
			Repo: repo, ID: 7, Description: `Legacy note from @legacy.author — updated by @"Thomas.Zhuang"`,
		}); err != nil {
			t.Fatalf("UpdatePR with pre-existing mention failed: %v", err)
		}
		if _, err := c.UpdatePRComment(context.Background(), UpdatePRCommentReq{
			Repo: repo, PRID: 7, ID: 42, Content: `Legacy comment mentioning @legacy.author (checked by @"Thomas.Zhuang")`,
		}); err != nil {
			t.Fatalf("UpdatePRComment with pre-existing mention failed: %v", err)
		}
		if puts != 2 {
			t.Fatalf("puts = %d, want 2", puts)
		}

		// Introducing a new unquoted @Thomas.Zhuang on update is rejected before PUT.
		if _, err := c.UpdatePR(context.Background(), UpdatePRReq{
			Repo: repo, ID: 7, Description: "Legacy note from @legacy.author and @Thomas.Zhuang",
		}); err == nil || cerrors.AsCLIError(err).Code != CodeUnquotedMention {
			t.Fatalf("UpdatePR with new unquoted mention = %v, want %s", err, CodeUnquotedMention)
		}
		if puts != 2 {
			t.Fatalf("expected no additional PUT when new mention is invalid, got %d", puts)
		}
	})

	t.Run("pr_review_phase1_rejects_bad_mention_with_zero_http_calls", func(t *testing.T) {
		hits := 0
		c := newWriteTestClient(t, FlavorDataCenter, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits++
			w.WriteHeader(http.StatusInternalServerError)
		}))

		req := SubmitPRReviewReq{
			Repo:    repo,
			PRID:    7,
			Verdict: ReviewVerdictCommentOnly,
			Comments: []ReviewCommentInput{
				{Content: `Good catch @"Thomas.Zhuang".`},
				{Path: "main.go", Line: 10, Content: "Please check this with @Thomas.Zhuang"},
			},
		}
		if _, err := c.PlanPRReview(context.Background(), req); err == nil {
			t.Fatal("expected PlanPRReview to reject unquoted mention")
		} else {
			ce := cerrors.AsCLIError(err)
			if ce.Code != CodeUnquotedMention || !strings.Contains(ce.Message, "review comment[1]:") {
				t.Fatalf("unexpected PlanPRReview error: %+v", ce)
			}
		}
		if _, err := c.SubmitPRReview(context.Background(), req); err == nil || cerrors.AsCLIError(err).Code != CodeUnquotedMention {
			t.Fatalf("SubmitPRReview err = %v, want %s", err, CodeUnquotedMention)
		}
		if hits != 0 {
			t.Fatalf("expected 0 HTTP requests during Phase 1 mention failure, got %d", hits)
		}
	})
}
