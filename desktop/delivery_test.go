package desktop

import (
	"testing"

	"github.com/QinYangWang/brus/durable"
)

func TestBuildSkillRowsIncludesBuiltinScope(t *testing.T) {
	skills := []durable.DiscoveredSkill{
		{Name: "brus-ship", Description: "Router", Scope: "builtin", Path: "@skills/brus-ship/SKILL.md"},
		{Name: "my-global", Description: "Global skill", Scope: "global", SourceDir: "/g"},
		{Name: "my-proj", Description: "Project skill", Scope: "project", Workspace: "api", SourceDir: "/p"},
	}
	b, g, p := buildSkillRows(skills, "")
	if len(b) != 1 || b[0].title != "Brus Ship" {
		t.Fatalf("unexpected builtin rows: %+v", b)
	}
	if len(g) != 1 || g[0].title != "My Global" {
		t.Fatalf("unexpected global rows: %+v", g)
	}
	if len(p) != 1 || p[0].badge != "api" {
		t.Fatalf("unexpected project rows: %+v", p)
	}
}
