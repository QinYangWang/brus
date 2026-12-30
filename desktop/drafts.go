package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"unicode/utf8"
)

const (
	draftsFileName     = "drafts.json"
	maxPersistedDrafts = 200
	maxDraftTextBytes  = 64 << 10
	maxDraftFileBytes  = 32 << 20
)

type draftsState struct {
	mu      sync.Mutex
	writeMu sync.Mutex
	path    string
	data    map[string]string
	order   map[string]uint64
	seq     uint64
	async   bool
	dirty   bool
	writing bool
}

func clampDraftText(text string) string {
	if len(text) <= maxDraftTextBytes {
		return text
	}
	text = text[:maxDraftTextBytes]
	for len(text) > 0 && !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return text
}

func cleanDraftMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		if k == "" || v == "" {
			continue
		}
		out[k] = clampDraftText(v)
	}
	if len(out) > maxPersistedDrafts {
		keys := make([]string, 0, len(out))
		for k := range out {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys[maxPersistedDrafts:] {
			delete(out, k)
		}
	}
	return out
}

func (s *draftsState) load(path string) {
	data := map[string]string{}
	if path != "" {
		if info, err := os.Stat(path); err == nil && info.Size() <= maxDraftFileBytes {
			if raw, err := os.ReadFile(path); err == nil {
				var saved map[string]string
				if json.Unmarshal(raw, &saved) == nil {
					data = cleanDraftMap(saved)
				}
			}
		}
	}
	s.mu.Lock()
	s.path = path
	s.async = true
	s.data = data
	s.order = make(map[string]uint64, len(data))
	s.seq = 0
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s.seq++
		s.order[k] = s.seq
	}
	s.dirty = false
	s.mu.Unlock()
}

func (s *draftsState) get(key string) string {
	if key == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data[key]
}

func (s *draftsState) set(key, text string) {
	if key == "" {
		return
	}
	s.mu.Lock()
	if s.data == nil {
		s.data = map[string]string{}
	}
	if text == "" {
		if _, ok := s.data[key]; !ok {
			s.mu.Unlock()
			return
		}
		delete(s.data, key)
		delete(s.order, key)
	} else {
		text = clampDraftText(text)
		if s.data[key] == text && len(s.data) <= maxPersistedDrafts {
			s.mu.Unlock()
			return
		}
		s.data[key] = text
		if s.order == nil {
			s.order = make(map[string]uint64, len(s.data))
			for k := range s.data {
				if k != key {
					s.seq++
					s.order[k] = s.seq
				}
			}
		}
		s.seq++
		s.order[key] = s.seq
	}
	s.pruneLocked()
	s.dirty = true
	async := s.async
	start := false
	if async {
		start = !s.writing
		if start {
			s.writing = true
		}
	}
	s.mu.Unlock()
	if async && start {
		go s.flushLoop()
	} else if !async {
		s.writeLatest()
	}
}

func (s *draftsState) pruneLocked() {
	for k, v := range s.data {
		if k == "" || v == "" {
			delete(s.data, k)
			delete(s.order, k)
			continue
		}
		s.data[k] = clampDraftText(v)
	}
	for len(s.data) > maxPersistedDrafts {
		oldest := ""
		var oldestSeq uint64
		for k := range s.data {
			seq := s.order[k]
			if oldest == "" || seq < oldestSeq || (seq == oldestSeq && k < oldest) {
				oldest, oldestSeq = k, seq
			}
		}
		delete(s.data, oldest)
		delete(s.order, oldest)
	}
}

func (s *draftsState) flushLoop() {
	for {
		s.mu.Lock()
		if !s.dirty {
			s.writing = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
		s.writeLatest()
	}
}

func (s *draftsState) writeLatest() {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	if !s.dirty {
		s.mu.Unlock()
		return
	}
	snap := make(map[string]string, len(s.data))
	for k, v := range s.data {
		snap[k] = v
	}
	s.dirty = false
	path := s.path
	s.mu.Unlock()
	if path != "" {
		_ = writeDraftFile(path, snap)
	}
}

func (s *draftsState) flushSync() { s.writeLatest() }

func (s *draftsState) idle() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.writing && !s.dirty
}

func writeDraftFile(path string, drafts map[string]string) error {
	data, err := json.MarshalIndent(cleanDraftMap(drafts), "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err = os.Chmod(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".drafts-*")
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
	if err = os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func (a *app) draftsFilePath() string {
	p := a.preferencesState.resolvePath()
	if p == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(p), draftsFileName)
}

func (a *app) restoreDrafts() {
	a.draftStore.load(a.draftsFilePath())
}

func (a *app) flushDrafts() {
	a.rememberDraft(a.currentDraftLocation())
	a.draftStore.flushSync()
}

func (a *app) draftHost() string {
	if a.host != "" {
		return a.host
	}
	return "Local"
}

func (a *app) draftWorkspace() string {
	if a.workspace >= 0 && a.workspace < len(a.info.Workspaces) {
		return a.info.Workspaces[a.workspace]
	}
	return a.sessionProject
}

func (a *app) draftKey(location navLocation) string {
	if location.page != "" {
		return ""
	}
	host := a.draftHost()
	if location.session != "" {
		return host + "|" + location.session
	}
	location = a.normalizeDraftLocation(location)
	return host + "|new|" + location.workspace
}

func (a *app) currentDraftLocation() navLocation {
	if a.tracking && a.observed.page == "" {
		return a.observed
	}
	return a.location()
}

func (a *app) persistedDraftText(location navLocation) string {
	if location.page != "" {
		return ""
	}
	return a.draftStore.get(a.draftKey(location))
}

func (a *app) storeDraft(location navLocation, draft draftState) {
	if location.page != "" {
		return
	}
	location = a.normalizeDraftLocation(location)
	if a.drafts == nil {
		a.drafts = map[navLocation]draftState{}
	}
	a.drafts[location] = draftState{
		input:  draft.input,
		files:  append([]attachment(nil), draft.files...),
		images: append([]imageAttachment(nil), draft.images...),
	}
	a.draftStore.set(a.draftKey(location), draft.input)
}

func (a *app) applyDraftFields(draft draftState) {
	a.draftID++
	a.restoringDraft = true
	a.input = draft.input
	a.files = append([]attachment(nil), draft.files...)
	a.images = append([]imageAttachment(nil), draft.images...)
	setSig(a.inputSig, a.input)
	a.restoringDraft = false
}
