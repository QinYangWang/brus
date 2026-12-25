package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/QinYangWang/brus/desktop/dogart"
)

const preferencesFileName = "preferences.json"

var preferenceThemes = [...]string{"system", "light", "dark"}
var preferenceEfforts = [...]string{"default", "low", "medium", "high"}

type preferencesState struct {
	mu      sync.Mutex
	path    string
	pending *savedPreferences
	writing bool
}

type savedPreferences struct {
	appearanceOptions
	Shortcuts        map[string][]string  `json:"shortcuts,omitempty"`
	ArchivedSessions []string             `json:"archivedSessions,omitempty"`
	PinnedSessions   []string             `json:"pinnedSessions,omitempty"`
	PinnedProjects   []string             `json:"pinnedProjects,omitempty"`
	TrustedProjects  []string             `json:"trustedProjects,omitempty"`
	Theme            string               `json:"theme"`
	Effort           string               `json:"effort"`
	Language         string               `json:"language,omitempty"`
	BotAvatar        *dogart.AvatarConfig `json:"botAvatar,omitempty"`
	Squad            []SquadMember        `json:"squad,omitempty"`
	LegacyCaptains   []SquadMember        `json:"captains,omitempty"`
}

func (s *preferencesState) resolvePath() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		return s.path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	s.path = filepath.Join(dir, "brus", preferencesFileName)
	return s.path
}

func (a *app) restorePreferences() {
	path := a.preferencesState.resolvePath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var saved savedPreferences
	if json.Unmarshal(data, &saved) != nil {
		return
	}
	a.appearanceOptions = saved.appearanceOptions
	a.validateAppearance()
	if saved.BotAvatar != nil {
		a.avatar = saved.BotAvatar.Normalize()
		a.avatar.Swatch = "neutral"
	}
	if len(saved.Squad) > 0 {
		a.squad = slices.Clone(saved.Squad)
	} else if len(saved.LegacyCaptains) > 0 {
		a.squad = slices.Clone(saved.LegacyCaptains)
	}
	for i := range a.squad {
		a.squad[i].Avatar = a.squad[i].Avatar.Normalize()
	}
	a.shortcuts = validatedShortcuts(saved.Shortcuts)
	a.archivedSessions = slices.Clone(saved.ArchivedSessions)
	a.pinnedSessions = slices.Clone(saved.PinnedSessions)
	a.pinnedProjects = slices.Clone(saved.PinnedProjects)
	a.trustedProjects = slices.Clone(saved.TrustedProjects)
	if theme, ok := parsePreferenceIndex(saved.Theme, preferenceThemes[:]); ok {
		a.theme = theme
	}
	if effort, ok := parsePreferenceIndex(saved.Effort, preferenceEfforts[:]); ok {
		a.effort = effort
	}
	if saved.Language != "" {
		if lang, ok := parsePreferenceIndex(saved.Language, preferenceLanguages[:]); ok {
			a.lang = lang
		}
	}
}

func (a *app) savePreferences() {
	s := savedPreferences{
		appearanceOptions: a.appearanceOptions,
		ArchivedSessions:  slices.Clone(a.archivedSessions),
		PinnedSessions:    slices.Clone(a.pinnedSessions),
		PinnedProjects:    slices.Clone(a.pinnedProjects),
		TrustedProjects:   slices.Clone(a.trustedProjects),
	}
	defaults := defaultShortcuts()
	for id, keys := range a.shortcuts {
		if !slices.Equal(keys, defaults[id]) {
			if s.Shortcuts == nil {
				s.Shortcuts = make(map[string][]string)
			}
			s.Shortcuts[id] = slices.Clone(keys)
		}
	}
	s.Theme = preferenceValue(a.theme, preferenceThemes[:])
	s.Effort = preferenceValue(a.effort, preferenceEfforts[:])
	if a.lang > 0 && a.lang < len(preferenceLanguages) {
		s.Language = preferenceLanguages[a.lang]
	}
	if av := a.avatar.Normalize(); av != dogart.DefaultAvatar() {
		s.BotAvatar = &av
	}
	if len(a.squad) > 0 {
		s.Squad = slices.Clone(a.squad)
	}
	a.preferencesState.save(s)
}

func (s *preferencesState) save(saved savedPreferences) {
	s.mu.Lock()
	if s.path == "" {
		s.mu.Unlock()
		return
	}
	s.pending = &saved
	if s.writing {
		s.mu.Unlock()
		return
	}
	s.writing = true
	s.mu.Unlock()
	go s.flush()
}

func (s *preferencesState) flush() {
	for {
		s.mu.Lock()
		if s.pending == nil {
			s.writing = false
			s.mu.Unlock()
			return
		}
		saved := *s.pending
		path := s.path
		s.pending = nil
		s.mu.Unlock()
		if path != "" {
			_ = writePreferences(path, saved)
		}
	}
}

func (s *preferencesState) idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.writing && s.pending == nil
}

func writePreferences(path string, saved savedPreferences) error {
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".preferences-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func parsePreferenceIndex(value string, values []string) (int, bool) {
	for i, candidate := range values {
		if value == candidate {
			return i, true
		}
	}
	return 0, false
}

func preferenceValue(index int, values []string) string {
	if index < 0 || index >= len(values) {
		return values[0]
	}
	return values[index]
}

func (a *app) connectionLabel(status string) string {
	switch status {
	case "":
		return a.tr("connNone")
	case "Connected", "已连接":
		return a.tr("connConnected")
	case "Connecting…", "连接中…":
		return a.tr("connConnecting")
	case "Reconnecting…", "Reconnecting...":
		return a.tr("connReconnecting")
	case "连接异常":
		return a.tr("connError")
	default:
		return status
	}
}

func connectionLabel(status string) string {
	switch status {
	case "":
		return translate(localeZhHans, "connNone")
	case "Connected", "已连接":
		return translate(localeZhHans, "connConnected")
	case "Connecting…", "连接中…":
		return translate(localeZhHans, "connConnecting")
	case "Reconnecting…", "Reconnecting...":
		return translate(localeZhHans, "connReconnecting")
	default:
		return status
	}
}

func (a *app) summaryNames(names []string) string {
	if len(names) == 0 {
		return a.tr("none")
	}
	return strings.Join(names, a.tr("listSep"))
}

func summaryNames(names []string) string {
	if len(names) == 0 {
		return translate(localeZhHans, "none")
	}
	return strings.Join(names, translate(localeZhHans, "listSep"))
}
