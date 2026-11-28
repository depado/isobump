package version

import (
	"strings"
	"testing"
)

func TestString(t *testing.T) {
	oldVersion, oldBuild, oldDate := Version, Build, BuildDate
	t.Cleanup(func() {
		Version, Build, BuildDate = oldVersion, oldBuild, oldDate
	})

	Version, Build, BuildDate = "v1.2.3", "abc123", "2026-11-28T10:00:00Z"
	out := String()
	for _, want := range []string{"Build: abc123", "Version: v1.2.3", "Build Date: 2026-11-28T10:00:00Z"} {
		if !strings.Contains(out, want) {
			t.Errorf("String() = %q, missing %q", out, want)
		}
	}
}
