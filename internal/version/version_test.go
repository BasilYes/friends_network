package version

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var semverPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

func TestVersionFileIsSemver(t *testing.T) {
	t.Helper()
	path := filepath.Join("..", "..", "VERSION")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	got := strings.TrimSpace(string(data))
	if !semverPattern.MatchString(got) {
		t.Fatalf("VERSION %q must match MAJOR.MINOR.PATCH with non-negative integers", got)
	}
}
