package agent

import (
	"embed"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed all:skills
var builtinSkillsFS embed.FS

// BuiltinSkills returns compact metadata for Brus's embedded default skills.
func BuiltinSkills() []SkillMeta {
	entries, err := fs.ReadDir(builtinSkillsFS, "skills")
	if err != nil {
		return nil
	}
	var out []SkillMeta
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !validSkillName.MatchString(name) {
			continue
		}
		raw, err := fs.ReadFile(builtinSkillsFS, path.Join("skills", name, "SKILL.md"))
		if err != nil || len(raw) > MaxPromptFile {
			continue
		}
		content := strings.TrimPrefix(string(raw), "\ufeff")
		if strings.TrimSpace(content) == "" {
			continue
		}
		skillName, desc := parseSkillMeta(name, content)
		out = append(out, SkillMeta{
			Name:        skillName,
			Description: desc,
			Path:        "@skills/" + name + "/SKILL.md",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ReadBuiltinSkill reads a file from the embedded skills pack using a relative
// path under @skills/ (for example "brus-ship/SKILL.md" or "brus-ship/principles.md").
func ReadBuiltinSkill(rel string) (string, bool) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", false
	}
	native := filepath.Clean(filepath.FromSlash(rel))
	if !filepath.IsLocal(native) {
		return "", false
	}
	cleaned := path.Clean(filepath.ToSlash(native))
	if cleaned == "." || cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "..") {
		return "", false
	}
	raw, err := fs.ReadFile(builtinSkillsFS, path.Join("skills", cleaned))
	if err != nil || len(raw) > MaxPromptFile {
		return "", false
	}
	s := strings.TrimPrefix(string(raw), "\ufeff")
	if strings.TrimSpace(s) == "" {
		return "", false
	}
	return s, true
}

// DiscoverSkillsWithBuiltins merges external skills with Brus's built-in skills.
// External skills (workspace or global) override built-in skills of the same name.
func DiscoverSkillsWithBuiltins(dirs ...string) []SkillMeta {
	out := DiscoverSkills(dirs...)
	seen := make(map[string]bool, len(out))
	for _, sk := range out {
		seen[sk.Name] = true
	}
	for _, sk := range BuiltinSkills() {
		if seen[sk.Name] {
			continue
		}
		seen[sk.Name] = true
		out = append(out, sk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
