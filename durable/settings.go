package durable

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/QinYangWang/brus/agent"
)

const maxSettingsFileBytes = 256 << 10

// BeagleSettings configures Brus's default-on local safety guard.
type BeagleSettings struct {
	Enabled        bool   `json:"enabled"`
	BlockDangerous bool   `json:"blockDangerous"`
	ModelPath      string `json:"modelPath,omitempty"`
}

// GuardSettings configures an optional external judge endpoint (no API keys stored).
type GuardSettings struct {
	URL   string `json:"url,omitempty"`
	Kind  string `json:"kind,omitempty"` // "", "openai", or "jev"
	Model string `json:"model,omitempty"`
}

// RoleModelConfig binds a subagent or shipping role to a preferred model and effort.
type RoleModelConfig struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// RuntimeSettings stores non-secret runtime configuration in config.json.
type RuntimeSettings struct {
	Beagle         BeagleSettings             `json:"beagle"`
	Guard          GuardSettings              `json:"guard,omitempty"`
	ProtectedPaths []string                   `json:"protectedPaths,omitempty"`
	MaxTurns       int                        `json:"maxTurns"`
	CompactTokens  int                        `json:"compactTokens"`
	Workers        int                        `json:"workers"`
	AutoTitle      bool                       `json:"autoTitle"`
	TitleModel     string                     `json:"titleModel,omitempty"`
	Delegate       bool                       `json:"delegate"`
	AskUser        bool                       `json:"askUser"`
	ComputerUse    bool                       `json:"computerUse"`
	BuiltinSkills  *bool                      `json:"builtinSkills,omitempty"`
	RoleModels     map[string]RoleModelConfig `json:"roleModels,omitempty"`
	SkillsDirs     []string                   `json:"skillsDirs,omitempty"`
	MCPEndpoint    string                     `json:"mcpEndpoint,omitempty"`
	SystemPrompt   string                     `json:"systemPrompt,omitempty"`
	AppendPrompt   string                     `json:"appendPrompt,omitempty"`
	DefaultMode    string                     `json:"defaultMode,omitempty"`
	DefaultEffort  string                     `json:"defaultEffort,omitempty"`
}

// UseBuiltinSkills reports whether embedded default skills are enabled.
func (s RuntimeSettings) UseBuiltinSkills() bool {
	return s.BuiltinSkills == nil || *s.BuiltinSkills
}

// DiscoveredSkill describes a skill exposed for progressive disclosure in
// either global or workspace scope.
type DiscoveredSkill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
	Scope       string `json:"scope"`               // "global" or "project"
	Workspace   string `json:"workspace,omitempty"` // workspace name when Scope == "project"
	SourceDir   string `json:"sourceDir,omitempty"`
}

// DiscoveredMCPTool describes an MCP tool currently registered on the runtime.
type DiscoveredMCPTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// SettingsView exposes RuntimeSettings along with live Beagle status and
// discovered skills/MCP tools.
type SettingsView struct {
	Settings        RuntimeSettings     `json:"settings"`
	ConfigPath      string              `json:"configPath,omitempty"`
	BeagleStatus    string              `json:"beagleStatus"` // "model", "rules", "disabled", or "error"
	BeagleDetail    string              `json:"beagleDetail,omitempty"`
	RestartRequired bool                `json:"restartRequired,omitempty"`
	Skills          []DiscoveredSkill   `json:"skills,omitempty"`
	MCPTools        []DiscoveredMCPTool `json:"mcpTools,omitempty"`
}

func boolPtr(v bool) *bool { return &v }

// DefaultRuntimeSettings returns the safe default configuration with Beagle
// enabled, Pi's 4 core tools, built-in shipping skills, and medium default reasoning effort.
func DefaultRuntimeSettings() RuntimeSettings {
	return RuntimeSettings{
		Beagle: BeagleSettings{
			Enabled:        true,
			BlockDangerous: true,
		},
		MaxTurns:      defaultMainMaxTurns,
		CompactTokens: defaultCompactTokens,
		Workers:       3,
		AutoTitle:     true,
		Delegate:      false,
		BuiltinSkills: boolPtr(true),
		DefaultEffort: "medium",
	}
}

func validSettingsURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme == "http" {
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	}
	return false
}

func cleanStringSlice(in []string) []string {
	var out []string
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// ValidateRuntimeSettings normalizes and checks bounds on RuntimeSettings.
func ValidateRuntimeSettings(s *RuntimeSettings) error {
	s.Beagle.ModelPath = strings.TrimSpace(s.Beagle.ModelPath)
	s.Guard.URL = strings.TrimSpace(s.Guard.URL)
	s.Guard.Kind = strings.TrimSpace(s.Guard.Kind)
	s.Guard.Model = strings.TrimSpace(s.Guard.Model)
	s.ProtectedPaths = cleanStringSlice(s.ProtectedPaths)
	s.SkillsDirs = cleanStringSlice(s.SkillsDirs)
	s.MCPEndpoint = strings.TrimSpace(s.MCPEndpoint)
	s.TitleModel = strings.TrimSpace(s.TitleModel)
	s.SystemPrompt = strings.TrimSpace(s.SystemPrompt)
	s.AppendPrompt = strings.TrimSpace(s.AppendPrompt)
	s.DefaultMode = strings.TrimSpace(s.DefaultMode)
	s.DefaultEffort = strings.TrimSpace(s.DefaultEffort)

	if s.MaxTurns == 0 {
		s.MaxTurns = defaultMainMaxTurns
	}
	if s.MaxTurns < 1 || s.MaxTurns > 200 {
		return errors.New("maxTurns must be between 1 and 200")
	}
	if s.CompactTokens == 0 {
		s.CompactTokens = defaultCompactTokens
	}
	if s.CompactTokens < 1000 || s.CompactTokens > 2000000 {
		return errors.New("compactTokens must be between 1000 and 2000000")
	}
	if s.Workers == 0 {
		s.Workers = 3
	}
	if s.Workers < 1 || s.Workers > 64 {
		return errors.New("workers must be between 1 and 64")
	}
	switch s.Guard.Kind {
	case "", "openai", "jev":
	default:
		return errors.New("guard.kind must be empty, openai, or jev")
	}
	if s.Guard.URL != "" && !validSettingsURL(s.Guard.URL) {
		return errors.New("guard.url must be HTTPS or loopback HTTP")
	}
	if s.MCPEndpoint != "" && !validSettingsURL(s.MCPEndpoint) {
		return errors.New("mcpEndpoint must be HTTPS or loopback HTTP")
	}
	switch s.DefaultMode {
	case "", "ask", "read", "write", "trust":
	default:
		return errors.New("defaultMode must be empty, ask, read, write, or trust")
	}
	switch s.DefaultEffort {
	case "", "low", "medium", "high":
	default:
		return errors.New("defaultEffort must be empty, low, medium, or high")
	}
	if len(s.RoleModels) > 0 {
		cleaned := make(map[string]RoleModelConfig, len(s.RoleModels))
		for role, rc := range s.RoleModels {
			role = strings.TrimSpace(strings.ToLower(role))
			switch role {
			case "planner", "implementer", "verifier", "reviewer":
			default:
				return errors.New("invalid roleModels key: " + role)
			}
			rc.Model = strings.TrimSpace(rc.Model)
			rc.Effort = strings.TrimSpace(rc.Effort)
			switch rc.Effort {
			case "", "low", "medium", "high":
			default:
				return errors.New("invalid roleModels effort for " + role)
			}
			if rc.Model != "" || rc.Effort != "" {
				cleaned[role] = rc
			}
		}
		if len(cleaned) == 0 {
			s.RoleModels = nil
		} else {
			s.RoleModels = cleaned
		}
	}
	return nil
}

// LoadRuntimeSettingsFile loads non-secret runtime settings from path, seeding
// defaults when fields are omitted or when the file does not exist yet.
func LoadRuntimeSettingsFile(path string) (RuntimeSettings, bool, error) {
	s := DefaultRuntimeSettings()
	if strings.TrimSpace(path) == "" {
		return s, false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, false, nil
		}
		return s, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSettingsFileBytes+1))
	if err != nil {
		return s, false, err
	}
	if len(data) > maxSettingsFileBytes {
		return s, false, errors.New("config file exceeds 256 KiB")
	}
	if strings.TrimSpace(string(data)) != "" {
		if err := json.Unmarshal(data, &s); err != nil {
			return s, false, err
		}
	}
	if err := ValidateRuntimeSettings(&s); err != nil {
		return s, false, err
	}
	return s, true, nil
}

// SaveRuntimeSettingsFile atomically writes validated non-secret settings to path.
func SaveRuntimeSettingsFile(path string, s RuntimeSettings) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("config path required")
	}
	if err := ValidateRuntimeSettings(&s); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func cloneSettings(s RuntimeSettings) RuntimeSettings {
	s.ProtectedPaths = slices.Clone(s.ProtectedPaths)
	s.SkillsDirs = slices.Clone(s.SkillsDirs)
	if s.BuiltinSkills != nil {
		v := *s.BuiltinSkills
		s.BuiltinSkills = &v
	}
	if len(s.RoleModels) > 0 {
		cp := make(map[string]RoleModelConfig, len(s.RoleModels))
		for k, v := range s.RoleModels {
			cp[k] = v
		}
		s.RoleModels = cp
	}
	return s
}

func settingsFromConfig(cfg Config) RuntimeSettings {
	s := DefaultRuntimeSettings()
	if cfg.Settings != nil {
		s = cloneSettings(*cfg.Settings)
		_ = ValidateRuntimeSettings(&s)
		return s
	}
	if cfg.MaxTurns > 0 {
		s.MaxTurns = cfg.MaxTurns
	}
	if cfg.CompactTokens > 0 {
		s.CompactTokens = cfg.CompactTokens
	}
	if cfg.Workers > 0 {
		s.Workers = cfg.Workers
	}
	s.AutoTitle = cfg.AutoTitle
	s.TitleModel = cfg.TitleModel
	s.SkillsDirs = slices.Clone(cfg.SkillsDirs)
	s.BuiltinSkills = boolPtr(cfg.BuiltinSkills)
	s.SystemPrompt = cfg.Prompt.Preamble
	s.AppendPrompt = cfg.Prompt.Append
	_, s.Delegate = cfg.Engine.Tools["delegate"]
	_, s.AskUser = cfg.Engine.Tools["ask_user"]
	_, s.ComputerUse = cfg.Engine.Tools["computer_windows"]
	return s
}

func needsRestart(boot, cur RuntimeSettings) bool {
	return boot.Workers != cur.Workers ||
		boot.Delegate != cur.Delegate ||
		boot.AskUser != cur.AskUser ||
		boot.ComputerUse != cur.ComputerUse ||
		boot.MCPEndpoint != cur.MCPEndpoint
}

func (r *Runtime) initSettings() {
	s := settingsFromConfig(r.cfg)
	r.settings = cloneSettings(s)
	r.bootSettings = cloneSettings(s)
	r.gateFn = r.cfg.Engine.BeforeToolCall
	r.beagleStatus = r.cfg.BeagleStatus
	if r.beagleStatus == "" {
		if r.gateFn != nil {
			r.beagleStatus = "rules"
		} else {
			r.beagleStatus = "disabled"
		}
	}
	r.beagleDetail = r.cfg.BeagleDetail
}

func (r *Runtime) beforeToolCall() agent.ToolGate {
	r.settingsMu.RLock()
	defer r.settingsMu.RUnlock()
	return r.gateFn
}

func (r *Runtime) autoTitleConfig() (bool, string) {
	r.settingsMu.RLock()
	defer r.settingsMu.RUnlock()
	return r.settings.AutoTitle, r.settings.TitleModel
}

func (r *Runtime) defaultEffort() string {
	r.settingsMu.RLock()
	defer r.settingsMu.RUnlock()
	return r.settings.DefaultEffort
}

func (r *Runtime) promptSettings() ([]string, string, string) {
	r.settingsMu.RLock()
	defer r.settingsMu.RUnlock()
	return slices.Clone(r.settings.SkillsDirs), r.settings.SystemPrompt, r.settings.AppendPrompt
}

func (r *Runtime) useBuiltinSkills() bool {
	r.settingsMu.RLock()
	defer r.settingsMu.RUnlock()
	return r.settings.UseBuiltinSkills()
}

func (r *Runtime) roleModel(role string) RoleModelConfig {
	r.settingsMu.RLock()
	defer r.settingsMu.RUnlock()
	return r.settings.RoleModels[role]
}

func (r *Runtime) defaultGlobalSkillDirs() []string {
	if strings.TrimSpace(r.cfg.ConfigPath) == "" {
		return nil
	}
	dirs := []string{filepath.Join(filepath.Dir(r.cfg.ConfigPath), "skills")}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".agents", "skills"))
	}
	return dirs
}

func uniqueCleanDirs(dirs ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range dirs {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		clean := filepath.Clean(d)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

// discoverPlugins scans global and workspace skill directories and registered
// MCP tools strictly outside SQLite transactions.
func (r *Runtime) discoverPlugins() ([]DiscoveredSkill, []DiscoveredMCPTool) {
	r.settingsMu.RLock()
	cfgSkills := slices.Clone(r.settings.SkillsDirs)
	r.settingsMu.RUnlock()

	globalDirs := uniqueCleanDirs(append(cfgSkills, r.defaultGlobalSkillDirs()...)...)
	var skills []DiscoveredSkill
	seenGlobal := map[string]bool{}
	for _, dir := range globalDirs {
		for _, sk := range agent.DiscoverSkills(dir) {
			if seenGlobal[sk.Name] {
				continue
			}
			seenGlobal[sk.Name] = true
			skills = append(skills, DiscoveredSkill{
				Name:        sk.Name,
				Description: sk.Description,
				Path:        sk.Path,
				Scope:       "global",
				SourceDir:   dir,
			})
		}
	}

	type wsEntry struct{ name, root string }
	r.rootMu.RLock()
	workspaces := make([]wsEntry, 0, len(r.cfg.Roots))
	for name, root := range r.cfg.Roots {
		workspaces = append(workspaces, wsEntry{name: name, root: root})
	}
	r.rootMu.RUnlock()
	sort.Slice(workspaces, func(i, j int) bool { return workspaces[i].name < workspaces[j].name })

	for _, ws := range workspaces {
		if strings.TrimSpace(ws.root) == "" {
			continue
		}
		projDirs := uniqueCleanDirs(
			filepath.Join(ws.root, ".brus", "skills"),
			filepath.Join(ws.root, ".agents", "skills"),
		)
		seenProj := map[string]bool{}
		for _, dir := range projDirs {
			for _, sk := range agent.DiscoverSkills(dir) {
				if seenProj[sk.Name] {
					continue
				}
				seenProj[sk.Name] = true
				skills = append(skills, DiscoveredSkill{
					Name:        sk.Name,
					Description: sk.Description,
					Path:        sk.Path,
					Scope:       "project",
					Workspace:   ws.name,
					SourceDir:   dir,
				})
			}
		}
	}

	if r.useBuiltinSkills() {
		for _, sk := range agent.BuiltinSkills() {
			if seenGlobal[sk.Name] {
				continue
			}
			seenGlobal[sk.Name] = true
			skills = append(skills, DiscoveredSkill{
				Name:        sk.Name,
				Description: sk.Description,
				Path:        sk.Path,
				Scope:       "builtin",
			})
		}
	}

	var mcpTools []DiscoveredMCPTool
	for name, tool := range r.cfg.Engine.Tools {
		if strings.HasPrefix(name, "mcp_") {
			mcpTools = append(mcpTools, DiscoveredMCPTool{
				Name:        name,
				Description: strings.TrimSpace(tool.Schema.Description),
			})
		}
	}
	sort.Slice(mcpTools, func(i, j int) bool { return mcpTools[i].Name < mcpTools[j].Name })
	return skills, mcpTools
}

// Settings returns the current non-secret runtime settings, Beagle status,
// and discovered skills/MCP tools.
func (r *Runtime) Settings(context.Context) (SettingsView, error) {
	skills, mcpTools := r.discoverPlugins()
	r.settingsMu.RLock()
	defer r.settingsMu.RUnlock()
	return SettingsView{
		Settings:        cloneSettings(r.settings),
		ConfigPath:      r.cfg.ConfigPath,
		BeagleStatus:    r.beagleStatus,
		BeagleDetail:    r.beagleDetail,
		RestartRequired: r.restartRequired,
		Skills:          skills,
		MCPTools:        mcpTools,
	}, nil
}

// UpdateSettings validates, hot-applies (outside transactions), and persists
// non-secret runtime settings to ConfigPath when configured.
func (r *Runtime) UpdateSettings(_ context.Context, in RuntimeSettings) (SettingsView, error) {
	if err := ValidateRuntimeSettings(&in); err != nil {
		return SettingsView{}, err
	}
	in = cloneSettings(in)

	var (
		gate    agent.ToolGate
		bStatus string
		bDetail string
	)
	if r.cfg.ApplySettings != nil {
		var err error
		gate, bStatus, bDetail, err = r.cfg.ApplySettings(in)
		if err != nil {
			return SettingsView{}, err
		}
	} else {
		r.settingsMu.RLock()
		gate = r.gateFn
		bStatus = r.beagleStatus
		bDetail = r.beagleDetail
		r.settingsMu.RUnlock()
		if !in.Beagle.Enabled {
			bStatus = "disabled"
		}
	}

	if r.cfg.ConfigPath != "" {
		if err := SaveRuntimeSettingsFile(r.cfg.ConfigPath, in); err != nil {
			return SettingsView{}, err
		}
	}

	r.settingsMu.Lock()
	r.settings = cloneSettings(in)
	r.gateFn = gate
	r.beagleStatus = bStatus
	r.beagleDetail = bDetail
	r.restartRequired = needsRestart(r.bootSettings, in)
	view := SettingsView{
		Settings:        cloneSettings(r.settings),
		ConfigPath:      r.cfg.ConfigPath,
		BeagleStatus:    r.beagleStatus,
		BeagleDetail:    r.beagleDetail,
		RestartRequired: r.restartRequired,
	}
	r.settingsMu.Unlock()
	skills, mcpTools := r.discoverPlugins()
	view.Skills = skills
	view.MCPTools = mcpTools
	return view, nil
}
