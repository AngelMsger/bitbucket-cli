package apiclient

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
)

// Error codes returned when a PR Markdown body contains an unquoted or
// flavor-incompatible @mention.
const (
	CodeUnquotedMention  = "UNQUOTED_MENTION"
	CodeBadMentionSyntax = "BAD_MENTION_SYNTAX"
)

type mentionIssueKind int

const (
	issueUnquotedMention mentionIssueKind = iota + 1
	issueEscapedQuote
	issueMalformedQuoted
	issueMalformedBraced
	issueWrongFlavorQuoted
	issueWrongFlavorBraced
)

type mentionIssue struct {
	kind  mentionIssueKind
	token string
	query string
}

func (m mentionIssue) key() string {
	return fmt.Sprintf("%d:%s", m.kind, m.token)
}

// ValidateMarkdownMentions checks a pull-request Markdown body (PR description,
// comment, review comment, or decline message) for unquoted or malformed user
// mentions outside Markdown code blocks, inline code spans, links, and URLs.
//
// On Bitbucket Data Center, unquoted mentions such as @Thomas.Zhuang are split
// at punctuation or spaces when a prefix user such as @Thomas also exists,
// notifying the wrong user and leaving ".Zhuang" as plain text; mentions must
// be double-quoted as @"<username>". On Bitbucket Cloud, REST 2.0 resolves
// mentions only via Atlassian account IDs (@{<account_id>}).
func ValidateMarkdownMentions(flavor Flavor, repo RepoRef, body string) error {
	return validateMarkdownMentions(flavor, repo, body, "")
}

// validateMarkdownMentions validates body while tolerating any mention issues
// already present in existingBody (used on Data Center PR/comment updates where
// the current text was already fetched for optimistic locking, so unrelated
// edits do not fail on pre-existing human prose).
func validateMarkdownMentions(flavor Flavor, repo RepoRef, body, existingBody string) error {
	if strings.TrimSpace(body) == "" || !strings.ContainsRune(body, '@') {
		return nil
	}
	issues := scanMarkdownMentions(flavor, body)
	if len(issues) == 0 {
		return nil
	}
	var allowed map[string]int
	if existingBody != "" && strings.ContainsRune(existingBody, '@') {
		existing := scanMarkdownMentions(flavor, existingBody)
		if len(existing) > 0 {
			allowed = make(map[string]int, len(existing))
			for _, item := range existing {
				allowed[item.key()]++
			}
		}
	}
	for _, issue := range issues {
		if allowed != nil {
			k := issue.key()
			if allowed[k] > 0 {
				allowed[k]--
				continue
			}
		}
		return buildMentionError(flavor, repo, issue)
	}
	return nil
}

func buildMentionError(flavor Flavor, repo RepoRef, issue mentionIssue) *cerrors.CLIError {
	discoverStep := mentionDiscoveryStep(flavor, repo, issue.query)
	if flavor == FlavorCloud {
		switch issue.kind {
		case issueWrongFlavorQuoted:
			e := cerrors.Newf(cerrors.CategoryUsage, CodeBadMentionSyntax,
				"Data Center mention %s does not resolve on Bitbucket Cloud; use @{<account_id>}",
				issue.token).
				WithHint("Bitbucket Cloud REST 2.0 resolves mentions only by Atlassian account_id (@{<account_id>}); quoted @\"<username>\" mentions render as plain text without notifying the user.").
				WithNextSteps(
					discoverStep,
					"Replace "+issue.token+" with @{<account_id>} (from .items[].account_id), wrap code literals in backticks, or escape literal @ as \\@",
				)
			e.Retryable = false
			return e
		case issueEscapedQuote, issueMalformedQuoted, issueMalformedBraced:
			e := cerrors.Newf(cerrors.CategoryUsage, CodeBadMentionSyntax,
				"malformed @mention %s in Markdown body", issue.token).
				WithHint("Bitbucket Cloud mentions must be formatted as @{<account_id>} with no spaces or escaped delimiters. Wrap code tokens in backticks (`@Override`) or escape literal @ as \\@.").
				WithNextSteps(
					discoverStep,
					"Format Cloud user mentions as @{<account_id>}, or wrap code tokens in backticks",
				)
			e.Retryable = false
			return e
		default:
			e := cerrors.Newf(cerrors.CategoryUsage, CodeUnquotedMention,
				"bare @ token %s in Markdown body does not resolve as a Bitbucket Cloud mention",
				issue.token).
				WithHint("Bitbucket Cloud REST 2.0 requires @{<account_id>} to notify a user; bare @name renders as plain text. Wrap code annotations or package names in backticks (`"+issue.token+"`), or escape literal @ as \\@.").
				WithNextSteps(
					discoverStep,
					"Use @{<account_id>} to mention a Cloud user, or wrap `"+issue.token+"` in backticks for code",
				)
			e.Retryable = false
			return e
		}
	}

	// Data Center (default).
	switch issue.kind {
	case issueWrongFlavorBraced:
		e := cerrors.Newf(cerrors.CategoryUsage, CodeBadMentionSyntax,
			"Cloud mention %s does not resolve on Bitbucket Data Center; use @\"<username>\"",
			issue.token).
			WithHint("Bitbucket Data Center mentions users by exact username wrapped in double quotes (@\"<username>\"), not @{<account_id>}.").
			WithNextSteps(
				discoverStep,
				"Replace "+issue.token+" with @\"<username>\" (from .items[].name; prefer --content-file, --description-file, or pr review --input so shell quotes are preserved)",
			)
		e.Retryable = false
		return e
	case issueEscapedQuote:
		e := cerrors.Newf(cerrors.CategoryUsage, CodeBadMentionSyntax,
			"escaped quote in @mention %s prevents Bitbucket Data Center from parsing a quoted username",
			issue.token).
			WithHint("Pass real double quotes around the username (@\"username\", not @\\\"username\\\"). Prefer --content-file, --description-file, or `pr review --input`, or single-quote the shell argument without backslash-escaping `\"`.").
			WithNextSteps(
				discoverStep,
				"Write @\"<username>\" with unescaped double quotes via --content-file, --description-file, or pr review --input",
			)
		e.Retryable = false
		return e
	case issueMalformedQuoted:
		e := cerrors.Newf(cerrors.CategoryUsage, CodeBadMentionSyntax,
			"malformed quoted @mention %s in Markdown body", issue.token).
			WithHint("Close double-quoted Bitbucket Data Center mentions on the same line with a non-empty username (@\"<username>\"), wrap code literals in backticks, or escape literal @ as \\@.").
			WithNextSteps(
				discoverStep,
				"Format Data Center user mentions as @\"<username>\"",
			)
		e.Retryable = false
		return e
	default:
		quotedExample := `@"username"`
		if issue.query != "" && !strings.Contains(issue.query, "/") {
			quotedExample = `@"` + issue.query + `"`
		}
		e := cerrors.Newf(cerrors.CategoryUsage, CodeUnquotedMention,
			"unquoted @mention %s in Markdown body; Bitbucket Data Center requires @\"<username>\"",
			issue.token).
			WithHint("Bitbucket Data Center splits unquoted mentions at dots, hyphens, and spaces when a shorter prefix user exists (for example, @Thomas.Zhuang mentions @Thomas followed by literal .Zhuang, and shell double quotes strip unescaped @\"...\"). Wrap user mentions in double quotes ("+quotedExample+"), wrap code annotations or package scopes in backticks (`"+issue.token+"`), or escape literal @ as \\@.").
			WithNextSteps(
				discoverStep,
				"Quote user mentions as "+quotedExample+" (prefer --content-file, --description-file, or pr review --input so the shell does not strip quotes), or wrap `"+issue.token+"` in backticks",
			)
		e.Retryable = false
		return e
	}
}

func mentionDiscoveryStep(flavor Flavor, repo RepoRef, rawQuery string) string {
	q := sanitizeMentionQuery(rawQuery)
	queryArg := "<name>"
	if q != "" {
		queryArg = cerrors.ShellArg(q)
	}
	if flavor == FlavorCloud {
		ws := strings.TrimSpace(repo.Workspace)
		if ws == "" {
			ws = "<workspace>"
		} else {
			ws = cerrors.ShellArg(ws)
		}
		return "bitbucket-cli user list --workspace " + ws + " --query " + queryArg
	}
	return "bitbucket-cli user list --query " + queryArg
}

func sanitizeMentionQuery(q string) string {
	q = strings.TrimSpace(q)
	if q == "" || strings.ContainsAny(q, "/ \t\r\n\"'\\`") || len(q) > 64 {
		return ""
	}
	return q
}

type fenceState struct {
	open       bool
	char       byte
	count      int
	quoteDepth int
}

// scanMarkdownMentions walks CommonMark blocks and inline spans, returning any
// unquoted or malformed @mentions in prose while skipping fenced code blocks,
// indented code blocks, inline backtick spans, autolinks, Markdown link labels
// and destinations, HTML comments, bare URLs, email addresses, and backslash
// escapes.
func scanMarkdownMentions(flavor Flavor, body string) []mentionIssue {
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	lines := strings.Split(normalized, "\n")

	var (
		fence           fenceState
		inIndentedCode  bool
		prevBlank       = true
		listIndent      = 0
		definedRefs     = collectLinkReferenceDefinitions(lines)
		paragraph       []string
		issues          []mentionIssue
		flushParagraphs = func() {
			if len(paragraph) == 0 {
				return
			}
			issues = append(issues, scanInlineMentions(flavor, strings.Join(paragraph, "\n"), definedRefs)...)
			paragraph = paragraph[:0]
		}
	)

	for _, line := range lines {
		inner, qDepth := stripBlockquoteMarkers(line)

		if fence.open {
			if qDepth < fence.quoteDepth {
				fence = fenceState{}
			} else {
				if isClosingFence(inner, fence.char, fence.count, listIndent+3) {
					fence = fenceState{}
				}
				continue
			}
		}

		if strings.TrimSpace(inner) == "" {
			flushParagraphs()
			if !inIndentedCode {
				prevBlank = true
			}
			continue
		}

		indent := leadingIndentColumns(inner)
		if inIndentedCode {
			minCodeIndent := 4
			if listIndent > 0 {
				minCodeIndent = listIndent + 4
			}
			if qDepth == 0 && indent >= minCodeIndent {
				continue
			}
			inIndentedCode = false
		}

		minCodeIndent := 4
		if listIndent > 0 {
			minCodeIndent = listIndent + 4
		}
		if prevBlank && len(paragraph) == 0 && qDepth == 0 && indent >= minCodeIndent {
			inIndentedCode = true
			prevBlank = false
			continue
		}

		afterList, itemIndent, isList := stripListMarker(inner)
		if isList {
			flushParagraphs()
			listIndent = itemIndent
			if fch, fn, ok := parseOpeningFence(afterList); ok {
				fence = fenceState{open: true, char: fch, count: fn, quoteDepth: qDepth}
				prevBlank = false
				continue
			}
			paragraph = append(paragraph, afterList)
			prevBlank = false
			continue
		}
		if prevBlank && indent == 0 {
			listIndent = 0
		}

		if fch, fn, ok := parseOpeningFence(inner); ok {
			flushParagraphs()
			fence = fenceState{open: true, char: fch, count: fn, quoteDepth: qDepth}
			prevBlank = false
			continue
		}

		if len(paragraph) == 0 && isLinkReferenceDefinition(inner) {
			prevBlank = false
			continue
		}

		paragraph = append(paragraph, inner)
		prevBlank = false
	}
	flushParagraphs()
	return issues
}

func stripBlockquoteMarkers(line string) (rest string, depth int) {
	s := line
	for {
		trimmed := stripUpToSpaces(s, 3)
		if len(trimmed) == 0 || trimmed[0] != '>' {
			return s, depth
		}
		depth++
		s = trimmed[1:]
		if len(s) > 0 && s[0] == ' ' {
			s = s[1:]
		} else if len(s) > 0 && s[0] == '\t' {
			s = s[1:]
		}
	}
}

func stripUpToSpaces(s string, maxSpaces int) string {
	i := 0
	for i < len(s) && i < maxSpaces && s[i] == ' ' {
		i++
	}
	return s[i:]
}

func leadingIndentColumns(s string) int {
	cols := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			cols++
		case '\t':
			cols += 4 - (cols % 4)
		default:
			return cols
		}
	}
	return cols
}

func stripListMarker(s string) (rest string, contentIndent int, ok bool) {
	i := 0
	cols := 0
	for i < len(s) && cols < 4 && s[i] == ' ' {
		i++
		cols++
	}
	if i >= len(s) {
		return "", 0, false
	}
	switch s[i] {
	case '-', '*', '+':
		if i+1 < len(s) && (s[i+1] == ' ' || s[i+1] == '\t') {
			j := i + 1
			spaceCols := 0
			for j < len(s) && (s[j] == ' ' || s[j] == '\t') && spaceCols < 4 {
				if s[j] == '\t' {
					spaceCols += 4
				} else {
					spaceCols++
				}
				j++
			}
			return s[j:], cols + 1 + max(1, spaceCols), true
		}
	default:
		if s[i] >= '0' && s[i] <= '9' {
			j := i
			for j < len(s) && j-i < 9 && s[j] >= '0' && s[j] <= '9' {
				j++
			}
			if j < len(s) && (s[j] == '.' || s[j] == ')') && j+1 < len(s) && (s[j+1] == ' ' || s[j+1] == '\t') {
				markerLen := (j + 1) - i
				k := j + 1
				spaceCols := 0
				for k < len(s) && (s[k] == ' ' || s[k] == '\t') && spaceCols < 4 {
					if s[k] == '\t' {
						spaceCols += 4
					} else {
						spaceCols++
					}
					k++
				}
				return s[k:], cols + markerLen + max(1, spaceCols), true
			}
		}
	}
	return "", 0, false
}

func parseOpeningFence(s string) (ch byte, count int, ok bool) {
	trimmed := strings.TrimLeft(s, " \t")
	if len(trimmed) < 3 {
		return 0, 0, false
	}
	c := trimmed[0]
	if c != '`' && c != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	info := trimmed[n:]
	// CommonMark §4.5: backtick code fence info strings cannot contain backticks;
	// e.g. "```@Override``` text" is an inline code span, not a fenced block.
	if c == '`' && strings.IndexByte(info, '`') >= 0 {
		return 0, 0, false
	}
	return c, n, true
}

func isClosingFence(s string, ch byte, minCount, maxSpaces int) bool {
	trimmed := stripUpToSpaces(s, maxSpaces)
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < minCount {
		return false
	}
	return strings.Trim(trimmed[n:], " \t") == ""
}

func parseLinkReferenceDefinitionLabel(s string) (string, bool) {
	trimmed := stripUpToSpaces(s, 3)
	if len(trimmed) < 5 || trimmed[0] != '[' {
		return "", false
	}
	for i := 1; i < len(trimmed); i++ {
		if trimmed[i] == '\\' && i+1 < len(trimmed) {
			i++
			continue
		}
		if trimmed[i] == '[' {
			return "", false
		}
		if trimmed[i] == ']' {
			if i == 1 || i+1 >= len(trimmed) || trimmed[i+1] != ':' {
				return "", false
			}
			if strings.TrimSpace(trimmed[i+2:]) == "" {
				return "", false
			}
			return normalizeLinkRefLabel(trimmed[1:i]), true
		}
	}
	return "", false
}

func isLinkReferenceDefinition(s string) bool {
	_, ok := parseLinkReferenceDefinitionLabel(s)
	return ok
}

func collectLinkReferenceDefinitions(lines []string) map[string]bool {
	var refs map[string]bool
	for _, line := range lines {
		inner, _ := stripBlockquoteMarkers(line)
		if label, ok := parseLinkReferenceDefinitionLabel(inner); ok && label != "" {
			if refs == nil {
				refs = make(map[string]bool)
			}
			refs[label] = true
		}
	}
	return refs
}

func normalizeLinkRefLabel(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func scanInlineMentions(flavor Flavor, p string, definedRefs map[string]bool) []mentionIssue {
	var issues []mentionIssue
	for i := 0; i < len(p); {
		ch := p[i]

		// CommonMark §2.4: backslash before any ASCII punctuation escapes it.
		if ch == '\\' {
			if i+1 < len(p) && isASCIIPunct(p[i+1]) {
				i += 2
				continue
			}
			i++
			continue
		}

		// HTML comment <!-- ... -->.
		if ch == '<' && strings.HasPrefix(p[i:], "<!--") {
			if end := strings.Index(p[i+4:], "-->"); end >= 0 {
				i += 4 + end + 3
				continue
			}
			break
		}

		// CommonMark §6.1: inline backtick code span.
		if ch == '`' {
			k := 0
			for i+k < len(p) && p[i+k] == '`' {
				k++
			}
			if closeEnd, ok := findClosingBacktickRun(p, i+k, k); ok {
				i = closeEnd
				continue
			}
			i += k
			continue
		}

		// Autolinks <https://...> or <user@example.com>.
		if ch == '<' {
			if closeEnd, ok := scanAutolink(p, i); ok {
				i = closeEnd
				continue
			}
		}

		// Markdown inline/reference links [label](dest) / ![alt](dest) / [label][ref].
		if ch == '!' && i+1 < len(p) && p[i+1] == '[' {
			if closeEnd, ok := scanMarkdownLink(p, i+1, definedRefs); ok {
				i = closeEnd
				continue
			}
		}
		if ch == '[' {
			if closeEnd, ok := scanMarkdownLink(p, i, definedRefs); ok {
				i = closeEnd
				continue
			}
		}

		// Bare URLs in prose (https://..., http://..., ssh://..., git://..., mailto:...).
		if closeEnd, ok := scanBareURL(p, i); ok {
			i = closeEnd
			continue
		}

		if ch != '@' {
			_, rw := utf8.DecodeRuneInString(p[i:])
			i += max(1, rw)
			continue
		}

		// Consecutive '@' (e.g. unified diff hunk headers "@@ -1,3 +1,4 @@").
		if i+1 < len(p) && p[i+1] == '@' {
			j := i
			for j < len(p) && p[j] == '@' {
				j++
			}
			if j >= len(p) || p[j] == ' ' || p[j] == '\t' || p[j] == '\n' {
				i = j
				continue
			}
			// Keep the final '@' if followed directly by a mention candidate (e.g. @@Thomas).
			i = j - 1
		}

		if isEmailOrPathPrefix(p, i) {
			i++
			continue
		}

		after := i + 1
		if after >= len(p) {
			i++
			continue
		}

		// Backslash-escaped quote right after '@': @\"Thomas.Zhuang\".
		if p[after] == '\\' && after+1 < len(p) && p[after+1] == '"' {
			end := scanEscapedQuoteToken(p, after)
			raw := p[i:end]
			q := strings.Trim(strings.TrimPrefix(raw, `@\"`), `\"`)
			issues = append(issues, mentionIssue{kind: issueEscapedQuote, token: raw, query: q})
			i = end
			continue
		}

		// Quoted mention: @"...".
		if p[after] == '"' {
			end, inner, malformed, escaped := scanQuotedMention(p, after+1)
			raw := p[i:end]
			switch {
			case escaped:
				issues = append(issues, mentionIssue{kind: issueEscapedQuote, token: raw, query: strings.Trim(inner, `\" `)})
			case malformed:
				issues = append(issues, mentionIssue{kind: issueMalformedQuoted, token: raw, query: strings.TrimSpace(inner)})
			case flavor == FlavorCloud:
				issues = append(issues, mentionIssue{kind: issueWrongFlavorQuoted, token: raw, query: strings.TrimSpace(inner)})
			}
			i = end
			continue
		}

		// Braced Cloud mention: @{...} (including UUID form @{{...}}).
		if p[after] == '{' {
			end, inner, malformed := scanBracedMention(p, after)
			raw := p[i:end]
			switch {
			case malformed:
				issues = append(issues, mentionIssue{kind: issueMalformedBraced, token: raw})
			case flavor != FlavorCloud:
				issues = append(issues, mentionIssue{kind: issueWrongFlavorBraced, token: raw})
			default:
				_ = inner // valid Cloud @{<account_id>} mention
			}
			i = end
			continue
		}

		// Unquoted @<identifier>.
		r, _ := utf8.DecodeRuneInString(p[after:])
		if isASCIIIdentStart(r) {
			end := scanASCIIMentionToken(p, after)
			issues = append(issues, mentionIssue{
				kind:  issueUnquotedMention,
				token: p[i:end],
				query: p[after:end],
			})
			i = end
			continue
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			end := scanUnicodeMentionToken(p, after)
			issues = append(issues, mentionIssue{
				kind:  issueUnquotedMention,
				token: p[i:end],
				query: p[after:end],
			})
			i = end
			continue
		}

		i++
	}
	return issues
}

func findClosingBacktickRun(p string, start, want int) (int, bool) {
	for i := start; i < len(p); {
		if p[i] != '`' {
			i++
			continue
		}
		k := 0
		for i+k < len(p) && p[i+k] == '`' {
			k++
		}
		if k == want {
			return i + k, true
		}
		i += k
	}
	return 0, false
}

func scanAutolink(p string, start int) (int, bool) {
	for i := start + 1; i < len(p); i++ {
		c := p[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '<' {
			return 0, false
		}
		if c == '>' {
			inner := p[start+1 : i]
			if strings.ContainsRune(inner, ':') || (strings.ContainsRune(inner, '@') && strings.ContainsRune(inner, '.')) {
				return i + 1, true
			}
			return 0, false
		}
	}
	return 0, false
}

func scanMarkdownLink(p string, openBracket int, definedRefs map[string]bool) (int, bool) {
	depth := 1
	i := openBracket + 1
	for i < len(p) && depth > 0 {
		switch p[i] {
		case '\\':
			i += 2
			continue
		case '`':
			k := 0
			for i+k < len(p) && p[i+k] == '`' {
				k++
			}
			if closeEnd, ok := findClosingBacktickRun(p, i+k, k); ok {
				i = closeEnd
				continue
			}
			i += k
			continue
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				goto foundCloseBracket
			}
		}
		i++
	}
	return 0, false

foundCloseBracket:
	next := i + 1
	if next >= len(p) {
		return 0, false
	}
	switch p[next] {
	case '(':
		parenDepth := 1
		j := next + 1
		for j < len(p) && parenDepth > 0 {
			switch p[j] {
			case '\\':
				j += 2
				continue
			case '(':
				parenDepth++
			case ')':
				parenDepth--
				if parenDepth == 0 {
					return j + 1, true
				}
			}
			j++
		}
		return 0, false
	case '[':
		if len(definedRefs) == 0 {
			return 0, false
		}
		for j := next + 1; j < len(p); j++ {
			if p[j] == '\\' {
				j++
				continue
			}
			if p[j] == '[' {
				return 0, false
			}
			if p[j] == ']' {
				refLabel := normalizeLinkRefLabel(p[next+1 : j])
				if refLabel == "" {
					refLabel = normalizeLinkRefLabel(p[openBracket+1 : i])
				}
				if definedRefs[refLabel] {
					return j + 1, true
				}
				return 0, false
			}
		}
		return 0, false
	default:
		return 0, false
	}
}

var bareURLPrefixes = []string{"https://", "http://", "ssh://", "git://", "mailto:"}

func scanBareURL(p string, start int) (int, bool) {
	if start > 0 {
		prev := p[start-1]
		if isASCIIAlphaNum(rune(prev)) {
			return 0, false
		}
	}
	matched := ""
	for _, pfx := range bareURLPrefixes {
		if len(p)-start > len(pfx) && strings.EqualFold(p[start:start+len(pfx)], pfx) {
			matched = pfx
			break
		}
	}
	if matched == "" {
		return 0, false
	}
	i := start + len(matched)
	openParens := 0
	for i < len(p) {
		c := p[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '<' || c == '>' || c == '"' || c == '\'' || c == '`' {
			break
		}
		if c == '(' {
			openParens++
		} else if c == ')' {
			if openParens == 0 {
				break
			}
			openParens--
		}
		i++
	}
	// Strip trailing sentence punctuation so a URL followed by "." or "," ends cleanly.
	for i > start+len(matched) {
		last := p[i-1]
		if last == '.' || last == ',' || last == ';' || last == ':' || last == '!' || last == '?' {
			i--
			continue
		}
		break
	}
	if i <= start+len(matched) {
		return 0, false
	}
	return i, true
}

func isEmailOrPathPrefix(p string, atIdx int) bool {
	if atIdx <= 0 {
		return false
	}
	prev, prevW := utf8.DecodeLastRuneInString(p[:atIdx])
	if isASCIIAlphaNum(prev) {
		return true
	}
	switch prev {
	case '.', '_', '-', '+', '%', '~', '/':
		beforeIdx := atIdx - prevW
		if beforeIdx > 0 {
			before, _ := utf8.DecodeLastRuneInString(p[:beforeIdx])
			if isASCIIAlphaNum(before) {
				return true
			}
		}
	}
	return false
}

func scanEscapedQuoteToken(p string, slashIdx int) int {
	i := slashIdx + 2 // past \"
	for i < len(p) && p[i] != '\n' && p[i] != ' ' && p[i] != '\t' {
		if p[i] == '\\' && i+1 < len(p) && p[i+1] == '"' {
			return i + 2
		}
		if p[i] == '"' {
			return i + 1
		}
		i++
	}
	return i
}

func scanQuotedMention(p string, contentStart int) (end int, inner string, malformed, escaped bool) {
	for i := contentStart; i < len(p); i++ {
		if p[i] == '\n' || p[i] == '\r' {
			return i, p[contentStart:i], true, false
		}
		if p[i] == '\\' && i+1 < len(p) && p[i+1] == '"' {
			endIdx := i + 2
			return endIdx, p[contentStart:i], false, true
		}
		if p[i] == '"' {
			sub := p[contentStart:i]
			if strings.TrimSpace(sub) == "" {
				return i + 1, sub, true, false
			}
			return i + 1, sub, false, false
		}
	}
	return len(p), p[contentStart:], true, false
}

func scanBracedMention(p string, openBraceIdx int) (end int, inner string, malformed bool) {
	depth := 0
	for i := openBraceIdx; i < len(p); i++ {
		c := p[i]
		if c == '\n' || c == '\r' {
			return i, p[openBraceIdx+1 : i], true
		}
		if c == '{' {
			depth++
			if depth > 2 {
				return i + 1, p[openBraceIdx+1 : i], true
			}
			continue
		}
		if c == '}' {
			depth--
			if depth == 0 {
				sub := p[openBraceIdx+1 : i]
				trimmed := strings.Trim(sub, "{}")
				if strings.TrimSpace(trimmed) == "" || strings.ContainsAny(sub, " \t") {
					return i + 1, sub, true
				}
				return i + 1, sub, false
			}
		}
	}
	return len(p), p[openBraceIdx+1:], true
}

func scanASCIIMentionToken(p string, start int) int {
	i := start
	for i < len(p) {
		c := p[i]
		if isASCIIIdentContinue(c) {
			i++
			continue
		}
		if (c == '.' || c == '-' || c == '/') && i+1 < len(p) && isASCIIIdentContinue(p[i+1]) {
			i++
			continue
		}
		break
	}
	return i
}

func scanUnicodeMentionToken(p string, start int) int {
	i := start
	for i < len(p) {
		r, rw := utf8.DecodeRuneInString(p[i:])
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' {
			i += rw
			continue
		}
		if (r == '.' || r == '-') && i+rw < len(p) {
			next, _ := utf8.DecodeRuneInString(p[i+rw:])
			if unicode.IsLetter(next) || unicode.IsNumber(next) || next == '_' {
				i += rw
				continue
			}
		}
		break
	}
	return i
}

func isASCIIAlphaNum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func isASCIIIdentStart(r rune) bool {
	return isASCIIAlphaNum(r) || r == '_'
}

func isASCIIIdentContinue(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isASCIIPunct(b byte) bool {
	switch b {
	case '!', '"', '#', '$', '%', '&', '\'', '(', ')', '*', '+', ',', '-', '.', '/',
		':', ';', '<', '=', '>', '?', '@', '[', '\\', ']', '^', '_', '`', '{', '|', '}', '~':
		return true
	}
	return false
}
