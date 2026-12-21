package app

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"

	"github.com/angelmsger/bitbucket-cli/pkg/apiclient"
	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// reviewInputDoc is the JSON/YAML document accepted by `pr review --input`.
// Callers may pass either this object or a bare array of ReviewCommentInput.
type reviewInputDoc struct {
	Verdict                   string                         `json:"verdict,omitempty" yaml:"verdict,omitempty"`
	ExpectedSourceCommit      string                         `json:"expected_source_commit,omitempty" yaml:"expected_source_commit,omitempty"`
	ExpectedDestinationBranch string                         `json:"expected_destination_branch,omitempty" yaml:"expected_destination_branch,omitempty"`
	ExpectedDestinationCommit string                         `json:"expected_destination_commit,omitempty" yaml:"expected_destination_commit,omitempty"`
	Comments                  []apiclient.ReviewCommentInput `json:"comments,omitempty" yaml:"comments,omitempty"`
	ResolveComments           []int                          `json:"resolve_comments,omitempty" yaml:"resolve_comments,omitempty"`
}

func newPRReviewCmd(s *appState) *cobra.Command {
	var (
		verdict                   string
		expectedSourceCommit      string
		expectedDestinationBranch string
		expectedDestinationCommit string
		inputPath                 string
		dryRun                    bool
	)
	cmd := &cobra.Command{
		Use:   "review <workspace>/<repo>/<id>",
		Short: "Validate and submit a composite review (comments, resolutions + optional verdict)",
		Long: "Submit zero or more comments, optional thread resolutions, and an optional\n" +
			"verdict in two phases.\n\n" +
			"Phase 1 validates everything before sending any write request: checks\n" +
			"`--expected-source-commit` (PR_HEAD_MOVED), `--expected-destination-branch`\n" +
			"and `--expected-destination-commit` (PR_TARGET_MOVED), validates Markdown\n" +
			"`@` mentions (`@\"<username>\"` on Data Center, `@{<account_id>}` on Cloud),\n" +
			"fetches the diff once, resolves every inline comment anchor, plans any\n" +
			"`resolve_comments`, and verifies the vote target (including Data Center's\n" +
			"confirmed NEEDS_WORK guard for `withdraw-request-changes`). Any validation\n" +
			"error aborts with zero writes.\n\n" +
			"Phase 2 posts comments and resolves threads sequentially, rechecks source and\n" +
			"destination baselines immediately before voting (Bitbucket REST APIs have no\n" +
			"single atomic comments+vote transaction), and applies or withdraws the verdict\n" +
			"only if every prior step succeeded and nothing drifted. On failure or drift,\n" +
			"the partial result (`posted_comments`, `resolved_comments`, `failed_item`,\n" +
			"`vote_applied`) is emitted on stdout before returning REVIEW_PARTIAL_FAILURE\n" +
			"so recovery can be idempotent.\n\n" +
			"Pass `--input <file>` or `--input -` (stdin) with either a JSON/YAML object\n" +
			"(`{verdict, expected_source_commit, expected_destination_branch,\n" +
			"expected_destination_commit, comments: [...], resolve_comments: [...]}`) or a\n" +
			"bare array of comment objects (`{content, path?, line?, side?, reply_to?}`).\n" +
			"Explicit CLI flags override fields in `--input`.",
		Example: "  bitbucket-cli pr review myws/myrepo/7 --verdict approve --expected-source-commit abc1234 --expected-destination-branch main --dry-run\n" +
			"  bitbucket-cli pr review myws/myrepo/7 --verdict withdraw-request-changes --expected-source-commit abc1234 --input correction.json\n" +
			"  bitbucket-cli pr review myws/myrepo/7 --input - <<'EOF'\n" +
			"  [{\"path\":\"src/main.go\",\"line\":42,\"content\":\"Nil dereference here.\"}]\n" +
			"  EOF",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, id, err := resolvePRRef(args[0], apiclient.RepoRef{})
			if err != nil {
				return err
			}
			var doc reviewInputDoc
			if inputPath != "" {
				raw, err := readReviewInput(inputPath, cmd.InOrStdin())
				if err != nil {
					return err
				}
				doc, err = parseReviewInput(raw)
				if err != nil {
					return err
				}
			}
			finalVerdict := doc.Verdict
			if cmd.Flags().Changed("verdict") || verdict != "" {
				finalVerdict = verdict
			}
			if finalVerdict == "" && (len(doc.Comments) > 0 || len(doc.ResolveComments) > 0) {
				finalVerdict = string(apiclient.ReviewVerdictCommentOnly)
			}
			if finalVerdict == "" {
				return cerrors.New(cerrors.CategoryUsage, "REVIEW_EMPTY",
					"pass --verdict and/or --input with comments to submit a review").
					WithNextSteps("Pass --verdict approve|request-changes|withdraw-request-changes|unapprove|comment-only or --input <file|->")
			}
			normVerdict, err := apiclient.NormalizeReviewVerdict(finalVerdict)
			if err != nil {
				return err
			}
			finalCommit := doc.ExpectedSourceCommit
			if cmd.Flags().Changed("expected-source-commit") || expectedSourceCommit != "" {
				finalCommit = expectedSourceCommit
			}
			finalDestBranch := doc.ExpectedDestinationBranch
			if cmd.Flags().Changed("expected-destination-branch") || expectedDestinationBranch != "" {
				finalDestBranch = expectedDestinationBranch
			}
			finalDestCommit := doc.ExpectedDestinationCommit
			if cmd.Flags().Changed("expected-destination-commit") || expectedDestinationCommit != "" {
				finalDestCommit = expectedDestinationCommit
			}

			req := apiclient.SubmitPRReviewReq{
				Repo:                      ref,
				PRID:                      id,
				Verdict:                   normVerdict,
				ExpectedSourceCommit:      finalCommit,
				ExpectedDestinationBranch: finalDestBranch,
				ExpectedDestinationCommit: finalDestCommit,
				Comments:                  doc.Comments,
				ResolveComments:           doc.ResolveComments,
			}

			ctx, cancel := cmdContext(s)
			defer cancel()
			client, err := s.newClient(ctx)
			if err != nil {
				return err
			}
			if dryRun {
				plan, err := client.PlanPRReview(ctx, req)
				if err != nil {
					return err
				}
				return s.emit(plan)
			}
			res, err := client.SubmitPRReview(ctx, req)
			if err != nil {
				if res != nil {
					// Emit the partial outcome on stdout so callers see every
					// posted/resolved comment ID and whether the vote ran before
					// handling the structured error on stderr.
					if emitErr := s.emit(res); emitErr != nil {
						return emitErr
					}
				}
				return err
			}
			return s.emit(res)
		},
	}
	f := cmd.Flags()
	f.StringVar(&verdict, "verdict", "", "approve | request-changes | withdraw-request-changes | unapprove | comment-only")
	f.StringVar(&expectedSourceCommit, "expected-source-commit", "",
		"abort with PR_HEAD_MOVED if the remote PR source commit does not match this SHA")
	f.StringVar(&expectedDestinationBranch, "expected-destination-branch", "",
		"abort with PR_TARGET_MOVED if the remote PR destination branch does not match this branch name")
	f.StringVar(&expectedDestinationCommit, "expected-destination-commit", "",
		"abort with PR_TARGET_MOVED if the remote PR destination commit does not match this SHA")
	f.StringVar(&inputPath, "input", "",
		"JSON or YAML file describing comments (mention users as @\"<username>\" on Data Center or @{<account_id>} on Cloud), resolve_comments, and optional verdict/expected_* fields; use '-' for stdin")
	f.BoolVar(&dryRun, "dry-run", false, "validate anchors and preview all HTTP requests without sending writes")
	enumComplete(cmd, "verdict", "approve", "request-changes", "withdraw-request-changes", "unapprove", "comment-only")
	return cmd
}

func readReviewInput(path string, stdin io.Reader) ([]byte, error) {
	if path == "-" {
		b, err := io.ReadAll(stdin)
		if err != nil {
			return nil, cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_STDIN",
				"could not read --input from stdin")
		}
		return b, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_FILE",
			"could not read --input file")
	}
	return b, nil
}

// parseReviewInput parses either a JSON/YAML object ({verdict,
// expected_source_commit, comments}) or a bare JSON/YAML array of comment
// objects (including YAML flow style such as `[{content: hello}]`). Valid JSON
// is decoded strictly with encoding/json (preserving RFC 8259 UTF-16 surrogate
// escapes and rejecting fractional numbers for integer fields); non-JSON inputs
// fall back to YAML 1.2 with matching strict integer and single-document checks.
func parseReviewInput(raw []byte) (reviewInputDoc, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return reviewInputDoc{}, cerrors.New(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"--input content is empty")
	}

	if json.Valid(trimmed) {
		switch trimmed[0] {
		case '[', '{':
			if err := validateJSONReviewTokens(trimmed); err != nil {
				return reviewInputDoc{}, err
			}
		}
		switch trimmed[0] {
		case '[':
			var comments []apiclient.ReviewCommentInput
			dec := json.NewDecoder(bytes.NewReader(trimmed))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&comments); err != nil {
				return reviewInputDoc{}, cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
					"could not parse --input JSON comment array")
			}
			if err := ensureSingleJSONDoc(dec); err != nil {
				return reviewInputDoc{}, err
			}
			return reviewInputDoc{Comments: comments}, nil
		case '{':
			var doc reviewInputDoc
			dec := json.NewDecoder(bytes.NewReader(trimmed))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&doc); err != nil {
				return reviewInputDoc{}, cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
					"could not parse --input JSON object")
			}
			if err := ensureSingleJSONDoc(dec); err != nil {
				return reviewInputDoc{}, err
			}
			return doc, nil
		}
	}

	// Non-JSON input (including YAML block and flow collections such as
	// `[{content: hello}]`): decode AST first to verify single-document EOF,
	// enforce integer-only scalar types on line/reply_to, and route by kind.
	nodeDec := yaml.NewDecoder(bytes.NewReader(trimmed))
	var node yaml.Node
	if err := nodeDec.Decode(&node); err != nil {
		return reviewInputDoc{}, cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"could not parse --input as JSON or YAML")
	}
	if err := ensureSingleYAMLDoc(nodeDec); err != nil {
		return reviewInputDoc{}, err
	}
	if len(node.Content) == 0 {
		return reviewInputDoc{}, cerrors.New(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"--input content is empty")
	}

	root := node.Content[0]
	if err := rejectNonIntegerCommentFields(root); err != nil {
		return reviewInputDoc{}, err
	}
	switch root.Kind {
	case yaml.SequenceNode:
		var comments []apiclient.ReviewCommentInput
		dec := yaml.NewDecoder(bytes.NewReader(trimmed))
		dec.KnownFields(true)
		if err := dec.Decode(&comments); err != nil {
			return reviewInputDoc{}, cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"could not parse --input comment list")
		}
		if err := ensureSingleYAMLDoc(dec); err != nil {
			return reviewInputDoc{}, err
		}
		return reviewInputDoc{Comments: comments}, nil
	case yaml.MappingNode:
		var doc reviewInputDoc
		dec := yaml.NewDecoder(bytes.NewReader(trimmed))
		dec.KnownFields(true)
		if err := dec.Decode(&doc); err != nil {
			return reviewInputDoc{}, cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"could not parse --input review object")
		}
		if err := ensureSingleYAMLDoc(dec); err != nil {
			return reviewInputDoc{}, err
		}
		return doc, nil
	default:
		return reviewInputDoc{}, cerrors.Newf(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"--input must be a JSON/YAML object or array of comments (got %s)", strings.ToLower(string(trimmed[:min(len(trimmed), 24)])))
	}
}

var (
	validReviewRootKeys = map[string]bool{
		"verdict":                     true,
		"expected_source_commit":      true,
		"expected_destination_branch": true,
		"expected_destination_commit": true,
		"comments":                    true,
		"resolve_comments":            true,
	}
	validReviewCommentKeys = map[string]bool{
		"content":  true,
		"path":     true,
		"line":     true,
		"side":     true,
		"reply_to": true,
	}
)

// validateJSONReviewTokens walks the raw JSON token stream of a review input
// document to reject duplicate keys (e.g. two `"comments"` fields where the
// second silently overwrites the first) and case-insensitive key matches (such
// as `"Comments"` or `"Content"`, which encoding/json accepts by default).
func validateJSONReviewTokens(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"could not parse --input JSON")
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return cerrors.New(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"--input JSON must be an object or array")
	}
	switch d {
	case '{':
		return validateJSONReviewObject(dec, validReviewRootKeys, true)
	case '[':
		return validateJSONCommentArray(dec)
	default:
		return cerrors.New(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"--input JSON must be an object or array")
	}
}

func validateJSONReviewObject(dec *json.Decoder, allowed map[string]bool, isRoot bool) error {
	seen := make(map[string]bool, len(allowed))
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"could not parse --input JSON key")
		}
		key, ok := kt.(string)
		if !ok {
			return cerrors.New(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"expected string key in --input JSON object")
		}
		if !allowed[key] {
			return cerrors.Newf(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"unknown field %q in --input JSON (field names are case-sensitive)", key)
		}
		if seen[key] {
			return cerrors.Newf(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"duplicate field %q in --input JSON object", key)
		}
		seen[key] = true

		vt, err := dec.Token()
		if err != nil {
			return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"could not parse --input JSON value")
		}
		if delim, isDelim := vt.(json.Delim); isDelim {
			if isRoot && key == "comments" && delim == '[' {
				if err := validateJSONCommentArray(dec); err != nil {
					return err
				}
				continue
			}
			if err := skipJSONContainer(dec, delim); err != nil {
				return err
			}
		}
	}
	if _, err := dec.Token(); err != nil {
		return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"unclosed JSON object in --input")
	}
	return nil
}

func validateJSONCommentArray(dec *json.Decoder) error {
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"could not parse --input JSON comment array")
		}
		delim, isDelim := tok.(json.Delim)
		if !isDelim || delim != '{' {
			if isDelim {
				_ = skipJSONContainer(dec, delim)
			}
			return cerrors.New(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"each item in --input comments must be a JSON object")
		}
		if err := validateJSONReviewObject(dec, validReviewCommentKeys, false); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"unclosed JSON array in --input")
	}
	return nil
}

func skipJSONContainer(dec *json.Decoder, open json.Delim) error {
	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return cerrors.Wrap(err, cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
				"malformed JSON container in --input")
		}
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
		}
	}
	return nil
}

// rejectNonIntegerCommentFields prevents gopkg.in/yaml.v3 from silently
// truncating float scalars (such as `reply_to: 42.9` -> 42) into Go int fields.
func rejectNonIntegerCommentFields(n *yaml.Node) error {
	if n == nil {
		return nil
	}
	switch n.Kind {
	case yaml.SequenceNode:
		for _, child := range n.Content {
			if err := rejectNonIntegerCommentFields(child); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if k.Value == "reply_to" || k.Value == "line" {
				if v.Kind == yaml.ScalarNode && v.Tag == "!!float" {
					return cerrors.Newf(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
						"field %q must be an integer, got %q", k.Value, v.Value)
				}
			}
			if k.Value == "resolve_comments" && v.Kind == yaml.SequenceNode {
				for _, elem := range v.Content {
					if elem.Kind == yaml.ScalarNode && elem.Tag == "!!float" {
						return cerrors.Newf(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
							"field %q must contain integers, got %q", k.Value, elem.Value)
					}
				}
			}
			if err := rejectNonIntegerCommentFields(v); err != nil {
				return err
			}
		}
	}
	return nil
}

func ensureSingleJSONDoc(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return cerrors.New(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"unexpected trailing content after JSON document in --input")
	}
	return nil
}

func ensureSingleYAMLDoc(dec *yaml.Decoder) error {
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return cerrors.New(cerrors.CategoryUsage, "BAD_REVIEW_INPUT",
			"unexpected extra document or trailing content in --input")
	}
	return nil
}
