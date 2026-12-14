package docs_test

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var linkRE = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)

// markdownFiles returns every .md file under docs, keyed by slash-separated
// path relative to the docs directory.
func markdownFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(".", func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(p, ".md") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(p)
		rel = strings.TrimPrefix(rel, "./")
		files[rel] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// stripFences removes fenced code blocks so links inside examples are ignored.
func stripFences(s string) string {
	var b strings.Builder
	inFence := false
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			b.WriteString("\n")
			continue
		}
		if inFence {
			b.WriteString("\n")
			continue
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

// links returns relative link targets from a document, ignoring anchors and
// external URLs.
func links(content string) []string {
	var out []string
	for _, m := range linkRE.FindAllStringSubmatch(stripFences(content), -1) {
		target := strings.TrimSpace(m[1])
		if target == "" || strings.HasPrefix(target, "#") ||
			strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
			continue
		}
		if i := strings.IndexAny(target, "#?"); i >= 0 {
			target = target[:i]
		}
		if target = strings.TrimSpace(target); target != "" {
			out = append(out, target)
		}
	}
	return out
}

func resolve(from, target string) string {
	return path.Clean(path.Join(path.Dir(from), target))
}

// headerList reads a "Key: a, b" metadata line.
func headerList(content, key string) []string {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, key+":") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, key+":"))
		if rest == "" {
			return nil
		}
		var out []string
		for _, p := range strings.Split(rest, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	return nil
}

func set(in []string) map[string]bool {
	m := map[string]bool{}
	for _, v := range in {
		m[v] = true
	}
	return m
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestLayout(t *testing.T) {
	files := markdownFiles(t)

	// (d) Every relative link resolves, and every page named in shared/api.md
	// exists.
	for name, content := range files {
		for _, target := range links(content) {
			resolved := resolve(name, target)
			if _, err := os.Stat(filepath.FromSlash(resolved)); err != nil {
				t.Errorf("%s: link %q resolves to missing path %q", name, target, resolved)
			}
		}
	}

	indexName := "shared/api.md"
	indexContent, ok := files[indexName]
	if !ok {
		t.Fatalf("missing %s", indexName)
	}
	indexed := map[string]bool{}
	for _, target := range links(indexContent) {
		indexed[resolve(indexName, target)] = true
	}

	// (a) Every page the index names is a markdown file.
	for p := range indexed {
		if strings.HasSuffix(p, ".md") {
			if _, ok := files[p]; !ok {
				t.Errorf("%s names missing page %s", indexName, p)
			}
		}
	}

	var callPages, processPages []string
	for name := range files {
		switch {
		case strings.HasPrefix(name, "units/") && strings.Contains(name, "/calls/") && strings.HasSuffix(name, ".md"):
			callPages = append(callPages, name)
		case strings.HasPrefix(name, "processes/") && strings.HasSuffix(name, ".md"):
			processPages = append(processPages, name)
		}
	}
	sort.Strings(callPages)
	sort.Strings(processPages)

	// (b) Every call page is named in the index.
	for _, c := range callPages {
		if !indexed[c] {
			t.Errorf("%s is not indexed in %s", c, indexName)
		}
	}

	// Declared relationships, normalized to docs-relative paths.
	callProcesses := map[string]map[string]bool{}
	processCalls := map[string]map[string]bool{}
	for _, c := range callPages {
		m := map[string]bool{}
		for _, p := range headerList(files[c], "Processes") {
			// Header entries are docs-relative paths.
			m[path.Clean(p)] = true
		}
		callProcesses[c] = m
		if len(m) == 0 {
			t.Errorf("%s has no Processes: line", c)
		}
	}
	for _, p := range processPages {
		m := map[string]bool{}
		for _, c := range headerList(files[p], "Calls") {
			m[path.Clean(c)] = true
		}
		processCalls[p] = m
	}

	// (c) Process and call links are bidirectional.
	for _, p := range processPages {
		for c := range processCalls[p] {
			if _, ok := files[c]; !ok {
				t.Errorf("%s names missing call %s", p, c)
				continue
			}
			if !callProcesses[c][p] {
				t.Errorf("%s links %s, but that page's Processes: line does not name %s", p, c, p)
			}
		}
		// The Calls: line must match the call pages actually linked.
		actual := map[string]bool{}
		for _, target := range links(files[p]) {
			r := resolve(p, target)
			if strings.HasPrefix(r, "units/") && strings.Contains(r, "/calls/") && strings.HasSuffix(r, ".md") {
				actual[r] = true
			}
		}
		if strings.Join(sortedKeys(actual), ",") != strings.Join(sortedKeys(processCalls[p]), ",") {
			t.Errorf("%s: Calls: line %v does not match linked call pages %v", p, sortedKeys(processCalls[p]), sortedKeys(actual))
		}
	}
	for _, c := range callPages {
		for p := range callProcesses[c] {
			if _, ok := files[p]; !ok {
				t.Errorf("%s names missing process %s", c, p)
				continue
			}
			if !processCalls[p][c] {
				t.Errorf("%s names process %s, but that page's Calls: line does not name %s", c, p, c)
			}
		}
		// A call page may link a process page only if its Processes: line
		// declares it.
		declared := callProcesses[c]
		for _, target := range links(files[c]) {
			r := resolve(c, target)
			if strings.HasPrefix(r, "processes/") && strings.HasSuffix(r, ".md") && !declared[r] {
				t.Errorf("%s links undeclared process page %s", c, r)
			}
		}
	}
}
