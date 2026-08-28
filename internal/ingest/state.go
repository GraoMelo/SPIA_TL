package ingest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/platform"
)

type runtimeState struct {
	mu       sync.Mutex
	persistM sync.Mutex
	docs     map[string]DocState
	path     string
	clock    evidence.Clock
	every    int
	parsed   int
	dedup    int
	done     int
	dirty    bool
}

func loadRuntime(path string, clock evidence.Clock, every int) (*runtimeState, error) {
	rt := &runtimeState{
		docs:  make(map[string]DocState),
		path:  path,
		clock: clock,
		every: every,
	}
	if path == "" {
		return rt, nil
	}
	data, err := os.ReadFile(platform.LongPath(path))
	if err != nil {
		if os.IsNotExist(err) {
			return rt, nil
		}
		return rt, err
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return rt, err
	}
	if st.Docs != nil {
		rt.docs = st.Docs
	}
	return rt, nil
}

func (s *runtimeState) claim(docID, rel string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.docs[docID]
	if ok {
		d.SourcePaths = appendUniqueSorted(d.SourcePaths, rel)
		s.docs[docID] = d
		s.dedup++
		s.dirty = true
		return true
	}
	s.docs[docID] = DocState{DocID: docID, SourcePaths: []string{rel}}
	return false
}

func (s *runtimeState) forget(docID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.docs, docID)
}

func (s *runtimeState) commitChunks(docID string, ids []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.docs[docID]
	d.ChunkIDs = append([]string(nil), ids...)
	s.docs[docID] = d
	s.parsed++
	s.done++
	if s.every > 0 && s.done%s.every == 0 {
		s.dirty = true
	}
}

func (s *runtimeState) noteDone() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done++
	if s.every > 0 && s.done%s.every == 0 {
		s.dirty = true
	}
}

func (s *runtimeState) persistIfDirty() error {
	s.mu.Lock()
	dirty := s.dirty
	s.dirty = false
	s.mu.Unlock()
	if !dirty {
		return nil
	}
	return s.save()
}

func (s *runtimeState) save() error {
	if s.path == "" {
		return nil
	}
	s.persistM.Lock()
	defer s.persistM.Unlock()
	s.mu.Lock()
	st := State{SavedAt: formatNow(s.clock), Docs: cloneDocs(s.docs)}
	s.mu.Unlock()
	return writeState(s.path, st)
}

func (s *runtimeState) snapshot() (map[string]DocState, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneDocs(s.docs), s.parsed, s.dedup
}

func formatNow(clock evidence.Clock) string {
	if clock == nil {
		return ""
	}
	return clock.Now().UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
}

func cloneDocs(m map[string]DocState) map[string]DocState {
	out := make(map[string]DocState, len(m))
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := m[k]
		v.SourcePaths = append([]string(nil), v.SourcePaths...)
		v.ChunkIDs = append([]string(nil), v.ChunkIDs...)
		sort.Strings(v.SourcePaths)
		sort.Strings(v.ChunkIDs)
		out[k] = v
	}
	return out
}

func writeState(path string, st State) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(platform.LongPath(dir), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	tmpIO := platform.LongPath(tmp)
	dstIO := platform.LongPath(path)
	if err := os.WriteFile(tmpIO, data, 0o644); err != nil {
		return err
	}
	_ = os.Remove(dstIO)
	return os.Rename(tmpIO, dstIO)
}

func appendUniqueSorted(ss []string, x string) []string {
	for _, s := range ss {
		if s == x {
			return ss
		}
	}
	ss = append(ss, x)
	sort.Strings(ss)
	return ss
}
