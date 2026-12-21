package apiclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	cerrors "github.com/angelmsger/bitbucket-cli/pkg/errors"
)

// This file holds the single structured diff model that both inline-anchor
// resolution and line-number annotation derive from. Bitbucket serves a PR diff
// in two wire formats — Cloud (and DC honoring `Accept: text/plain`) returns a
// unified-diff *text*; many Data Center instances return a *JSON* hunk model at
// the same endpoint regardless of Accept. The old pipeline only understood text,
// so against a JSON-serving DC every inline anchor failed with the misleading
// "no new-side lines are part of the diff" and `pr diff --line-numbers` printed
// raw JSON. We now parse whichever format the server actually returned into the
// neutral FileDiff model below (see parseDiff), keeping one source of truth.

// DiffLine is one body line of a file diff with its resolved old/new line
// numbers. A number is 0 when the line does not exist on that side (an added
// line has no old number; a removed line has no new number).
type DiffLine struct {
	Old  int    // old / source (pre-change) line number, 0 if not on the old side
	New  int    // new / destination (post-change) line number, 0 if not on the new side
	Kind string // ADDED | REMOVED | CONTEXT
	Text string // line content without the +/-/space prefix
}

// DiffHunk is one "@@ -old +new @@" hunk of a file diff.
type DiffHunk struct {
	OldStart, OldCount int
	NewStart, NewCount int
	Section            string // the trailing "@@ ... @@ <section heading>" text, if any
	Lines              []DiffLine
}

// FileDiff is a single file's diff as a structured model. It is built from
// either a unified-diff text (parseUnifiedToFiles) or Bitbucket Data Center's
// JSON hunk model (parseDCJSONDiff), so downstream consumers never depend on the
// wire format the server chose.
type FileDiff struct {
	OldPath   string
	NewPath   string
	Hunks     []DiffHunk
	Binary    bool
	Copied    bool
	Truncated bool
}

// allLines flattens the file's hunks into their body lines in order.
func (f *FileDiff) allLines() []DiffLine {
	var out []DiffLine
	for _, h := range f.Hunks {
		out = append(out, h.Lines...)
	}
	return out
}

// FindFileDiff returns the FileDiff for path, matching on either side's path. A
// per-file fetch usually yields exactly one file, so a lone entry is returned
// regardless of path.
func FindFileDiff(files []FileDiff, path string) *FileDiff {
	if len(files) == 1 {
		return &files[0]
	}
	for i := range files {
		if files[i].NewPath == path || files[i].OldPath == path {
			return &files[i]
		}
	}
	return nil
}

// parseDiff turns a raw diff body into the structured model, choosing the parser
// by the response content type (falling back to sniffing the body, since a bare
// JSON object never begins a unified diff). A body that looks like JSON but does
// not decode into the expected hunk shape yields DIFF_PARSE_FAILED rather than a
// silently empty model — the difference between "this PR has no diff" and "the
// CLI could not read the diff the server sent".
func parseDiff(body, contentType string) ([]FileDiff, error) {
	files, _, err := parseDiffDetail(body, contentType)
	return files, err
}

func parseDiffDetail(body, contentType string) ([]FileDiff, bool, error) {
	if isJSONDiff(contentType, body) {
		files, respTruncated, err := parseDCJSONDiffDetail(body)
		if err != nil {
			return nil, false, errDiffParse(contentType, err)
		}
		return files, respTruncated, nil
	}
	if err := validateUnifiedDiff(body, contentType); err != nil {
		return nil, false, err
	}
	return parseUnifiedToFiles(body), false, nil
}

// diffTruncation preserves the server's response-level signal even if no file
// has a name or the server omitted the entire file list.
func diffTruncation(files []FileDiff, truncated bool, requestedPath string) (bool, []string) {
	seen := make(map[string]bool)
	var paths []string
	for _, f := range files {
		if !f.Truncated {
			continue
		}
		truncated = true
		path := f.NewPath
		if path == "" {
			path = f.OldPath
		}
		if path != "" && !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	if truncated && len(paths) == 0 && requestedPath != "" {
		paths = append(paths, requestedPath)
	}
	return truncated, paths
}

// isJSONDiff reports whether the diff body should be decoded as Bitbucket's JSON
// hunk model rather than unified-diff text.
func isJSONDiff(contentType, body string) bool {
	if strings.Contains(strings.ToLower(contentType), "application/json") {
		return true
	}
	// Some DC deployments / proxies omit or mislabel the content type. A unified
	// diff never starts with '{'; a JSON hunk model always does.
	return strings.HasPrefix(strings.TrimSpace(body), "{")
}

// validateUnifiedDiff keeps display-only requests lazy. Accept empty patches
// and metadata-only Git diffs, but never count a login page as an empty diff.
func validateUnifiedDiff(body, contentType string) error {
	if strings.TrimSpace(body) == "" {
		return nil
	}
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "diff --git ") || strings.HasPrefix(line, "--- ") ||
			strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "@@ ") {
			return nil
		}
		if strings.HasPrefix(line, "<") {
			break
		}
	}
	return errDiffParse(contentType, errors.New("missing unified diff headers"))
}

// A proxy may have returned a sign-in page. Keep the body out of diagnostics.
func errDiffParse(contentType string, cause error) error {
	return cerrors.Wrap(cause, cerrors.CategoryParse, "DIFF_PARSE_FAILED",
		"the diff response was not in a recognized format (expected unified-diff text or a Bitbucket JSON hunk model)").
		WithHint(fmt.Sprintf("The server returned Content-Type %q. Check authentication and the diff endpoint before retrying.", contentType))
}

// --- Bitbucket Data Center JSON hunk model ---------------------------------

type dcDiffResponse struct {
	Diffs     []dcDiff `json:"diffs"`
	Truncated bool     `json:"truncated"`
}

type dcDiff struct {
	Source      *dcDiffPath `json:"source"`
	Destination *dcDiffPath `json:"destination"`
	Hunks       []dcHunk    `json:"hunks"`
	Binary      bool        `json:"binary"`
	Truncated   bool        `json:"truncated"`
}

type dcDiffPath struct {
	ToString   string   `json:"toString"`
	Components []string `json:"components"`
}

type dcHunk struct {
	SourceLine      int         `json:"sourceLine"`
	SourceSpan      int         `json:"sourceSpan"`
	DestinationLine int         `json:"destinationLine"`
	DestinationSpan int         `json:"destinationSpan"`
	Segments        []dcSegment `json:"segments"`
	Truncated       bool        `json:"truncated"`
}

type dcSegment struct {
	Type      string       `json:"type"` // ADDED | REMOVED | CONTEXT
	Lines     []dcDiffJSON `json:"lines"`
	Truncated bool         `json:"truncated"`
}

type dcDiffJSON struct {
	Source      int    `json:"source"`
	Destination int    `json:"destination"`
	Line        string `json:"line"`
	Truncated   bool   `json:"truncated"`
}

// parseDCJSONDiff maps Data Center's JSON diff into FileDiffs. The segment type
// is authoritative — it gives ADDED/REMOVED/CONTEXT directly, so the resolved
// anchor's LineType never falls back to the historical CONTEXT guess.
func parseDCJSONDiff(body string) ([]FileDiff, error) {
	files, _, err := parseDCJSONDiffDetail(body)
	return files, err
}

func parseDCJSONDiffDetail(body string) ([]FileDiff, bool, error) {
	var resp dcDiffResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		return nil, false, err
	}
	// A truncated response may omit the file list altogether.
	if resp.Diffs == nil && !resp.Truncated {
		return nil, false, errors.New("missing Bitbucket diffs array")
	}
	files := make([]FileDiff, 0, len(resp.Diffs))
	for _, d := range resp.Diffs {
		fileTruncated := d.Truncated || resp.Truncated
		fd := FileDiff{
			OldPath:   pathOf(d.Source),
			NewPath:   pathOf(d.Destination),
			Binary:    d.Binary,
			Truncated: fileTruncated,
		}
		for _, h := range d.Hunks {
			if h.Truncated {
				fd.Truncated = true
			}
			hunk := DiffHunk{
				OldStart: h.SourceLine, OldCount: h.SourceSpan,
				NewStart: h.DestinationLine, NewCount: h.DestinationSpan,
			}
			for _, seg := range h.Segments {
				if seg.Truncated {
					fd.Truncated = true
				}
				kind := strings.ToUpper(strings.TrimSpace(seg.Type))
				for _, ln := range seg.Lines {
					if ln.Truncated {
						fd.Truncated = true
					}
					dl := DiffLine{Kind: kind, Text: ln.Line}
					switch kind {
					case "ADDED":
						dl.New = ln.Destination
					case "REMOVED":
						dl.Old = ln.Source
					default: // CONTEXT
						dl.Old = ln.Source
						dl.New = ln.Destination
					}
					hunk.Lines = append(hunk.Lines, dl)
				}
			}
			fd.Hunks = append(fd.Hunks, hunk)
		}
		files = append(files, fd)
	}
	return files, resp.Truncated, nil
}

func pathOf(p *dcDiffPath) string {
	if p == nil {
		return ""
	}
	if p.ToString != "" {
		return p.ToString
	}
	return strings.Join(p.Components, "/")
}

// --- Unified-diff text -> model --------------------------------------------

// parseUnifiedToFiles parses a (possibly multi-file) unified-diff text into the
// structured model.
func parseUnifiedToFiles(diff string) []FileDiff {
	var files []FileDiff
	var cur *FileDiff
	var hunk *DiffHunk
	oldNo, newNo := 0, 0

	flushHunk := func() {
		if cur != nil && hunk != nil {
			cur.Hunks = append(cur.Hunks, *hunk)
		}
		hunk = nil
	}
	flushFile := func() {
		flushHunk()
		if cur != nil {
			files = append(files, *cur)
		}
		cur = nil
	}

	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			flushFile()
			path := sameGitHeaderPath(strings.TrimPrefix(line, "diff --git "))
			cur = &FileDiff{OldPath: path, NewPath: path}
		// `---`/`+++` are file headers only outside a hunk body; once a hunk is
		// open a leading `-`/`+` is a removed/added line (whose content may itself
		// start with "-- "/"++ "), so let those fall through to the body cases.
		case hunk == nil && strings.HasPrefix(line, "--- "):
			if cur == nil {
				cur = &FileDiff{}
			}
			cur.OldPath = stripDiffPath(strings.TrimPrefix(line, "--- "))
		case hunk == nil && strings.HasPrefix(line, "+++ "):
			if cur == nil {
				cur = &FileDiff{}
			}
			cur.NewPath = stripDiffPath(strings.TrimPrefix(line, "+++ "))
		case strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch"):
			if cur != nil {
				cur.Binary = true
			}
		case strings.HasPrefix(line, "@@"):
			flushHunk()
			if cur == nil {
				cur = &FileDiff{}
			}
			oldNo, newNo = parseHunkHeaderFull(line)
			hunk = &DiffHunk{OldStart: oldNo, NewStart: newNo, Section: hunkSection(line)}
		case hunk == nil:
			if cur == nil {
				continue
			}
			switch {
			case strings.HasPrefix(line, "rename from "):
				cur.OldPath = unquoteGitPath(strings.TrimPrefix(line, "rename from "))
			case strings.HasPrefix(line, "rename to "):
				cur.NewPath = unquoteGitPath(strings.TrimPrefix(line, "rename to "))
			case strings.HasPrefix(line, "copy from "):
				cur.OldPath = unquoteGitPath(strings.TrimPrefix(line, "copy from "))
				cur.Copied = true
			case strings.HasPrefix(line, "copy to "):
				cur.NewPath = unquoteGitPath(strings.TrimPrefix(line, "copy to "))
			case strings.HasPrefix(line, "new file mode "):
				cur.OldPath = ""
			case strings.HasPrefix(line, "deleted file mode "):
				cur.NewPath = ""
			}
		case line == "" || strings.HasPrefix(line, "\\"):
			// Trailing split artifact or "\ No newline at end of file" metadata.
			continue
		case strings.HasPrefix(line, "+"):
			hunk.Lines = append(hunk.Lines, DiffLine{New: newNo, Kind: "ADDED", Text: line[1:]})
			newNo++
		case strings.HasPrefix(line, "-"):
			hunk.Lines = append(hunk.Lines, DiffLine{Old: oldNo, Kind: "REMOVED", Text: line[1:]})
			oldNo++
		default:
			text := line
			if strings.HasPrefix(line, " ") {
				text = line[1:]
			}
			hunk.Lines = append(hunk.Lines, DiffLine{Old: oldNo, New: newNo, Kind: "CONTEXT", Text: text})
			oldNo++
			newNo++
		}
	}
	flushFile()
	return files
}

// parseUnifiedFile parses a single-file unified diff into one FileDiff, stamping
// path when the diff carried no +++/--- headers.
func parseUnifiedFile(diff, path string) *FileDiff {
	files := parseUnifiedToFiles(diff)
	if len(files) == 0 {
		return &FileDiff{NewPath: path, OldPath: path}
	}
	fd := &files[0]
	if fd.NewPath == "" {
		fd.NewPath = path
	}
	if fd.OldPath == "" {
		fd.OldPath = path
	}
	return fd
}

// sameGitHeaderPath extracts the common path of a metadata-only change. Git
// leaves spaces unquoted, so the separator between identical a/ and b/ names
// is at the midpoint. Copies and renames have their own unambiguous headers.
func sameGitHeaderPath(pair string) string {
	mid := len(pair) / 2
	if mid == 0 || pair[mid] != ' ' {
		return ""
	}
	old, oldOK := strings.CutPrefix(unquoteGitPath(pair[:mid]), "a/")
	newPath, newOK := strings.CutPrefix(unquoteGitPath(pair[mid+1:]), "b/")
	if !oldOK || !newOK || old != newPath {
		return ""
	}
	return old
}

func unquoteGitPath(path string) string {
	if strings.HasPrefix(path, `"`) {
		if unquoted, err := strconv.Unquote(path); err == nil {
			return unquoted
		}
	}
	return path
}

// stripDiffPath removes the a/ or b/ prefix from a --- / +++ header path and
// maps /dev/null to the empty string (added/deleted file).
func stripDiffPath(p string) string {
	// Drop a trailing tab + timestamp some diff producers append.
	if i := strings.IndexByte(p, '\t'); i >= 0 {
		p = p[:i]
	}
	p = unquoteGitPath(p)
	if p == "/dev/null" {
		return ""
	}
	if strings.HasPrefix(p, "a/") || strings.HasPrefix(p, "b/") {
		return p[2:]
	}
	return p
}

// parseHunkHeaderFull returns the old/new start lines from a hunk header,
// defaulting to (1,1) on a malformed header so body lines still get numbers.
func parseHunkHeaderFull(line string) (oldStart, newStart int) {
	o, n, ok := parseHunkHeader(line)
	if !ok {
		return 1, 1
	}
	return o, n
}

// hunkSection returns the section heading after the closing "@@" of a hunk
// header, e.g. "func handle() error {" — preserved for faithful rendering.
func hunkSection(line string) string {
	if i := strings.Index(line, "@@"); i >= 0 {
		rest := line[i+2:]
		if j := strings.Index(rest, "@@"); j >= 0 {
			return strings.TrimSpace(rest[j+2:])
		}
	}
	return ""
}

// --- model -> unified-diff text --------------------------------------------

// RenderUnifiedDiff renders the structured model back into a unified-diff text.
// It is used to present a JSON-sourced diff (Data Center) as the same readable
// text a Cloud diff arrives in, so `pr diff` and its --line-numbers annotation
// behave identically regardless of the wire format.
func RenderUnifiedDiff(files []FileDiff) string {
	var b strings.Builder
	for _, f := range files {
		old, new := f.OldPath, f.NewPath
		if old == "" {
			old = new
		}
		if new == "" {
			new = old
		}
		fmt.Fprintf(&b, "diff --git a/%s b/%s\n", old, new)
		if f.Binary {
			fmt.Fprintf(&b, "Binary files a/%s and b/%s differ\n", old, new)
			continue
		}
		if f.OldPath == "" {
			b.WriteString("--- /dev/null\n")
		} else {
			fmt.Fprintf(&b, "--- a/%s\n", f.OldPath)
		}
		if f.NewPath == "" {
			b.WriteString("+++ /dev/null\n")
		} else {
			fmt.Fprintf(&b, "+++ b/%s\n", f.NewPath)
		}
		for _, h := range f.Hunks {
			b.WriteString(renderHunkHeader(h))
			for _, ln := range h.Lines {
				switch ln.Kind {
				case "ADDED":
					b.WriteByte('+')
				case "REMOVED":
					b.WriteByte('-')
				default:
					b.WriteByte(' ')
				}
				b.WriteString(ln.Text)
				b.WriteByte('\n')
			}
		}
	}
	return b.String()
}

func renderHunkHeader(h DiffHunk) string {
	oldC, newC := h.OldCount, h.NewCount
	if oldC == 0 {
		oldC = countLines(h.Lines, true)
	}
	if newC == 0 {
		newC = countLines(h.Lines, false)
	}
	header := fmt.Sprintf("@@ -%s +%s @@", rangeSpec(h.OldStart, oldC), rangeSpec(h.NewStart, newC))
	if h.Section != "" {
		header += " " + h.Section
	}
	return header + "\n"
}

func countLines(lines []DiffLine, old bool) int {
	n := 0
	for _, ln := range lines {
		if old && ln.Kind != "ADDED" {
			n++
		}
		if !old && ln.Kind != "REMOVED" {
			n++
		}
	}
	return n
}

func rangeSpec(start, count int) string {
	if count == 1 {
		return strconv.Itoa(start)
	}
	return fmt.Sprintf("%d,%d", start, count)
}
