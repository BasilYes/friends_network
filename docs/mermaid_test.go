package docs_test

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type mermaidDiagram struct {
	file string
	line int
	body string
}

// mermaidDiagrams extracts every fenced Mermaid block from the docs. It also
// reports unclosed code fences so a broken Markdown fence cannot hide a
// diagram from validation.
func mermaidDiagrams(t *testing.T, files map[string]string) []mermaidDiagram {
	t.Helper()
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	var out []mermaidDiagram
	for _, name := range names {
		lines := strings.Split(files[name], "\n")
		inFence := false
		fenceChar := byte(0)
		fenceLen := 0
		info := ""
		start := 0
		var body []string
		for i, raw := range lines {
			trimmed := strings.TrimSpace(raw)
			if !inFence {
				ch, n, rest, ok := openFence(trimmed)
				if !ok {
					continue
				}
				inFence = true
				fenceChar = ch
				fenceLen = n
				info = rest
				start = i + 1
				body = nil
				continue
			}
			if closeFence(trimmed, fenceChar, fenceLen) {
				if info == "mermaid" {
					out = append(out, mermaidDiagram{
						file: name,
						line: start,
						body: strings.Join(body, "\n"),
					})
				}
				inFence = false
				continue
			}
			if info == "mermaid" {
				body = append(body, raw)
			}
		}
		if inFence {
			t.Errorf("%s:%d: unclosed code fence", name, start)
		}
	}
	return out
}

func openFence(line string) (byte, int, string, bool) {
	if len(line) < 3 || (line[0] != '`' && line[0] != '~') {
		return 0, 0, "", false
	}
	ch := line[0]
	n := 0
	for n < len(line) && line[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	info := strings.TrimSpace(line[n:])
	if ch == '`' && strings.Contains(info, "`") {
		return 0, 0, "", false
	}
	return ch, n, info, true
}

func closeFence(line string, ch byte, min int) bool {
	if len(line) < min || line[0] != ch {
		return false
	}
	for i := 0; i < len(line); i++ {
		if line[i] != ch {
			return false
		}
	}
	return true
}

func TestMermaidDiagrams(t *testing.T) {
	files := markdownFiles(t)
	diagrams := mermaidDiagrams(t, files)
	seen := map[string]bool{}
	for _, d := range diagrams {
		if !strings.HasPrefix(d.file, "processes/") {
			t.Errorf("%s:%d: Mermaid diagrams are allowed only under processes/", d.file, d.line)
		}
		seen[d.file] = true
		if err := validateSequenceDiagram(d.body); err != nil {
			t.Errorf("%s:%d: invalid Mermaid diagram: %v", d.file, d.line, err)
		}
	}
	for name := range files {
		if strings.HasPrefix(name, "processes/") && strings.HasSuffix(name, ".md") && !seen[name] {
			t.Errorf("%s: process page has no Mermaid diagram", name)
		}
	}
}

var (
	identRE         = `[A-Za-z_][A-Za-z0-9_.]*`
	identPattern    = regexp.MustCompile(`^` + identRE + `$`)
	participantRE   = regexp.MustCompile(`^(participant|actor)\s+(.+)$`)
	createRE        = regexp.MustCompile(`^create\s+(participant|actor)\s+(.+)$`)
	noteRE          = regexp.MustCompile(`(?i)^note\s+(left of|right of|over)\s+([^:]+):\s*(.*)$`)
	messageRE       = regexp.MustCompile(`^(` + identRE + `)\s*(<<-->>|<<->>|-->>|->>|--x|-x|--\)|-\)|-->|->)([+-]?)\s*(` + identRE + `)\s*:(.*)$`)
	bareEndRE       = regexp.MustCompile(`\bend\b`)
	endWrapperRE    = regexp.MustCompile(`\(end\)|\[end\]|\{end\}`)
	entityRE        = regexp.MustCompile(`(?:&|#)[A-Za-z0-9#]+;`)
	autonumberArgRE = regexp.MustCompile(`^(?:off|\d+\s+\d+)$`)
)

type sequenceFrame struct {
	kind string
	line int
}

// validateSequenceDiagram checks the sequence-diagram subset used by the
// process docs for the syntax pitfalls that Mermaid rejects or renders
// incorrectly. It deliberately stays dependency-free so go test works without
// a browser or Node.js.
func validateSequenceDiagram(src string) error {
	sawHeader := false
	seenStatement := false
	var stack []sequenceFrame
	activations := map[string]int{}

	diagramErr := func(line int, format string, args ...any) error {
		return fmt.Errorf("line %d: %s", line, fmt.Sprintf(format, args...))
	}

	for i, raw := range strings.Split(src, "\n") {
		line := i + 1
		stmt := strings.TrimSpace(raw)
		if stmt == "" {
			continue
		}
		if strings.HasPrefix(stmt, "%%") {
			continue
		}
		if strings.Contains(stmt, "%%") {
			return diagramErr(line, "comment must be on its own line")
		}
		if !sawHeader {
			if stmt != "sequenceDiagram" {
				return diagramErr(line, "diagram must start with sequenceDiagram")
			}
			sawHeader = true
			continue
		}
		if stmt == "sequenceDiagram" {
			return diagramErr(line, "duplicate sequenceDiagram header")
		}

		keyword, rest := firstWord(stmt)
		if keyword == "autonumber" {
			if seenStatement {
				return diagramErr(line, "autonumber must appear immediately after sequenceDiagram")
			}
			args := strings.TrimSpace(rest)
			if args != "" && !autonumberArgRE.MatchString(args) {
				return diagramErr(line, "invalid autonumber arguments %q", args)
			}
			seenStatement = true
			continue
		}
		seenStatement = true

		switch keyword {
		case "end":
			if rest != "" {
				return diagramErr(line, "unexpected text after end")
			}
			if len(stack) == 0 {
				return diagramErr(line, "end without an open block")
			}
			stack = stack[:len(stack)-1]
			continue
		case "else":
			if len(stack) == 0 || stack[len(stack)-1].kind != "alt" {
				return diagramErr(line, "else outside an alt block")
			}
			if err := checkLabel(line, "else label", rest); err != nil {
				return err
			}
			continue
		case "and":
			if len(stack) == 0 || stack[len(stack)-1].kind != "par" {
				return diagramErr(line, "and outside a par block")
			}
			if err := checkLabel(line, "and label", rest); err != nil {
				return err
			}
			continue
		case "option":
			if len(stack) == 0 || stack[len(stack)-1].kind != "critical" {
				return diagramErr(line, "option outside a critical block")
			}
			if err := checkLabel(line, "option label", rest); err != nil {
				return err
			}
			continue
		case "loop", "alt", "opt", "par", "critical", "break":
			if strings.TrimSpace(rest) != "" {
				if err := checkLabel(line, keyword+" label", rest); err != nil {
					return err
				}
			}
			stack = append(stack, sequenceFrame{kind: keyword, line: line})
			continue
		case "box":
			if strings.Contains(rest, "#") {
				return diagramErr(line, "box colors use rgb()/rgba()/hsl()/hsla() or named colors, not hex")
			}
			if strings.TrimSpace(rest) != "" {
				if err := checkLabel(line, "box label", rest); err != nil {
					return err
				}
			}
			stack = append(stack, sequenceFrame{kind: "box", line: line})
			continue
		case "rect":
			if strings.TrimSpace(rest) == "" {
				return diagramErr(line, "rect requires a color")
			}
			if err := checkLabel(line, "rect color", rest); err != nil {
				return err
			}
			stack = append(stack, sequenceFrame{kind: "rect", line: line})
			continue
		case "participant", "actor":
			if _, err := checkParticipantDecl(line, rest); err != nil {
				return err
			}
			continue
		case "create":
			m := createRE.FindStringSubmatch(stmt)
			if m == nil {
				return diagramErr(line, "invalid create statement")
			}
			if _, err := checkParticipantDecl(line, m[2]); err != nil {
				return err
			}
			continue
		case "destroy":
			id := strings.TrimSpace(rest)
			if !identPattern.MatchString(id) {
				return diagramErr(line, "invalid participant in destroy: %q", id)
			}
			continue
		case "activate":
			id := strings.TrimSpace(rest)
			if !identPattern.MatchString(id) {
				return diagramErr(line, "invalid participant in activate: %q", id)
			}
			activations[id]++
			continue
		case "deactivate":
			id := strings.TrimSpace(rest)
			if !identPattern.MatchString(id) {
				return diagramErr(line, "invalid participant in deactivate: %q", id)
			}
			if activations[id] == 0 {
				return diagramErr(line, "deactivate %s without matching activate", id)
			}
			activations[id]--
			continue
		}

		if m := noteRE.FindStringSubmatch(stmt); m != nil {
			for _, id := range strings.Split(m[2], ",") {
				id = strings.TrimSpace(id)
				if !identPattern.MatchString(id) {
					return diagramErr(line, "invalid participant in note: %q", id)
				}
			}
			if err := checkLabel(line, "note", m[3]); err != nil {
				return err
			}
			continue
		}

		m := messageRE.FindStringSubmatch(stmt)
		if m == nil {
			return diagramErr(line, "unrecognized sequence statement %q", stmt)
		}
		from, arrow, suffix, to, label := m[1], m[2], m[3], m[4], m[5]
		_ = arrow
		if err := checkLabel(line, "message", label); err != nil {
			return err
		}
		switch suffix {
		case "+":
			activations[to]++
		case "-":
			if activations[from] == 0 {
				return diagramErr(line, "deactivating arrow for %s without matching activation", from)
			}
			activations[from]--
		}
	}

	if !sawHeader {
		return fmt.Errorf("line 1: diagram must start with sequenceDiagram")
	}
	if len(stack) > 0 {
		f := stack[len(stack)-1]
		return fmt.Errorf("line %d: unclosed %s block", f.line, f.kind)
	}
	ids := make([]string, 0, len(activations))
	for id := range activations {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if activations[id] > 0 {
			return fmt.Errorf("participant %s has %d unclosed activation(s)", id, activations[id])
		}
	}
	return nil
}

func firstWord(s string) (string, string) {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		return s[:i], strings.TrimSpace(s[i:])
	}
	return s, ""
}

func checkParticipantDecl(line int, rest string) (string, error) {
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", fmt.Errorf("line %d: participant declaration is missing an id", line)
	}
	id := fields[0]
	if !identPattern.MatchString(id) {
		return "", fmt.Errorf("line %d: invalid participant id %q", line, id)
	}
	if len(fields) > 1 {
		if fields[1] != "as" {
			return "", fmt.Errorf("line %d: expected 'as' in participant declaration", line)
		}
		alias := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rest), id)), "as"))
		if alias == "" {
			return "", fmt.Errorf("line %d: participant alias is empty", line)
		}
		if err := checkLabel(line, "participant alias", alias); err != nil {
			return "", err
		}
	}
	return id, nil
}

func checkLabel(line int, kind, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("line %d: %s text is empty", line, kind)
	}
	withoutWrappedEnd := endWrapperRE.ReplaceAllString(text, "")
	if bareEndRE.MatchString(withoutWrappedEnd) {
		return fmt.Errorf("line %d: %s contains bare 'end'; wrap it as (end), [end], or {end}", line, kind)
	}
	if strings.Contains(entityRE.ReplaceAllString(text, ""), ";") {
		return fmt.Errorf("line %d: %s contains raw ';'; escape it as #59;", line, kind)
	}
	return nil
}

func TestValidateSequenceDiagram(t *testing.T) {
	valid := []string{
		"sequenceDiagram\n    autonumber\n    participant A as Alice\n    actor B\n    A->>B: hello\n    activate B\n    B-->>A: hi\n    deactivate B\n",
		"sequenceDiagram\n    participant A\n    participant B\n    alt yes\n        A->>B: call\n    else no\n        A-->>B: fallback\n    end\n    Note over A,B: done\n",
		"sequenceDiagram\n    box Aqua Internal services\n        participant A\n    end\n    participant B\n    rect rgba(200, 150, 255, 0.4)\n        A->>B: one#59; two\n    end\n",
		"sequenceDiagram\n    participant A\n    participant B\n    A->>+B: call\n    B-->>-A: done\n",
	}
	for _, src := range valid {
		if err := validateSequenceDiagram(src); err != nil {
			t.Errorf("valid diagram rejected: %v\n%s", err, src)
		}
	}

	invalid := map[string]string{
		"wrong header":         "graph TD\n    A-->B\n",
		"duplicate header":     "sequenceDiagram\nsequenceDiagram\n",
		"unmatched end":        "sequenceDiagram\n    end\n",
		"unclosed alt":         "sequenceDiagram\n    alt yes\n        A->>B: hi\n",
		"else outside alt":     "sequenceDiagram\n    participant A\n    participant B\n    else no\n",
		"unmatched deactivate": "sequenceDiagram\n    participant A\n    deactivate A\n",
		"unclosed activation":  "sequenceDiagram\n    participant A\n    activate A\n",
		"raw semicolon":        "sequenceDiagram\n    participant A\n    participant B\n    A->>B: one; two\n",
		"raw note semicolon":   "sequenceDiagram\n    participant A\n    Note over A: one; two\n",
		"bare end label":       "sequenceDiagram\n    participant A\n    participant B\n    A->>B: the end\n",
		"hex box color":        "sequenceDiagram\n    box #ff0000 bad\n        participant A\n    end\n",
		"bad arrow":            "sequenceDiagram\n    participant A\n    participant B\n    A=>B: hi\n",
		"missing colon":        "sequenceDiagram\n    participant A\n    participant B\n    A->>B hi\n",
		"trailing comment":     "sequenceDiagram\n    participant A\n    participant B\n    A->>B: hi %% no\n",
		"late autonumber":      "sequenceDiagram\n    participant A\n    autonumber\n",
		"bad autonumber args":  "sequenceDiagram\n    autonumber 1 2 3\n",
	}
	for name, src := range invalid {
		if err := validateSequenceDiagram(src); err == nil {
			t.Errorf("%s: invalid diagram accepted:\n%s", name, src)
		}
	}
}
