package agent

import (
	"slices"
	"strings"
	"testing"
)

func TestBuiltinSkillsAndOverride(t *testing.T) {
	skills := BuiltinSkills()
	want := []string{"architect", "babysit", "brus-ship", "deslop", "interrogate", "investigate", "tdd", "verify"}
	got := make([]string, 0, len(skills))
	for _, sk := range skills {
		got = append(got, sk.Name)
		if !strings.HasPrefix(sk.Path, "@skills/") || !strings.HasSuffix(sk.Path, "/SKILL.md") {
			t.Fatalf("unexpected builtin skill path: %+v", sk)
		}
	}
	for _, name := range want {
		if !slices.Contains(got, name) {
			t.Fatalf("missing builtin skill %q in %v", name, got)
		}
	}

	// Nested playbook & principles readable.
	for _, rel := range []string{
		"brus-ship/SKILL.md",
		"brus-ship/principles.md",
		"brus-ship/playbooks/feature.md",
		"brus-ship/playbooks/bug-fix.md",
		"brus-ship/playbooks/refactor.md",
		"brus-ship/playbooks/autonomous-run.md",
		"brus-ship/playbooks/shipping.md",
		"brus-ship/playbooks/babysit.md",
	} {
		content, ok := ReadBuiltinSkill(rel)
		if !ok || strings.TrimSpace(content) == "" {
			t.Fatalf("failed to read builtin skill resource %q", rel)
		}
	}

	// Traversal rejected.
	for _, bad := range []string{"", "../prompt.go", "../../go.mod", "/etc/passwd", "brus-ship/../../prompt.go"} {
		if _, ok := ReadBuiltinSkill(bad); ok {
			t.Fatalf("expected traversal path %q to be rejected", bad)
		}
	}
}
