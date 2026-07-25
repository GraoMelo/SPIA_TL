package search

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/armorking/sepia/internal/domain"
)

type Index struct {
	mu     sync.RWMutex
	events map[string]domain.EventRecord
	terms  map[string]map[string]struct{}
}

type indexWriter interface {
	Write([]byte) (int, error)
	Flush() error
}

var (
	marshalIndexEvent = json.Marshal
	newIndexWriter    = func(w io.Writer) indexWriter { return bufio.NewWriter(w) }
	closeIndexFile    = func(f *os.File) error { return f.Close() }
	addToIndex        = (*Index).Add
)

func New() *Index {
	return &Index{events: map[string]domain.EventRecord{}, terms: map[string]map[string]struct{}{}}
}

func (x *Index) Add(ctx context.Context, e domain.EventRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if old, ok := x.events[e.EventID]; ok {
		x.remove(old)
	}
	x.events[e.EventID] = e
	for _, term := range tokenize(eventText(e)) {
		ids := x.terms[term]
		if ids == nil {
			ids = map[string]struct{}{}
			x.terms[term] = ids
		}
		ids[e.EventID] = struct{}{}
	}
	return nil
}

func (x *Index) remove(e domain.EventRecord) {
	for _, term := range tokenize(eventText(e)) {
		delete(x.terms[term], e.EventID)
		if len(x.terms[term]) == 0 {
			delete(x.terms, term)
		}
	}
}

func (x *Index) Query(ctx context.Context, text string, limit int) ([]domain.EventRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	terms := tokenize(text)
	if len(terms) == 0 {
		return nil, nil
	}
	x.mu.RLock()
	defer x.mu.RUnlock()
	var ids map[string]struct{}
	for _, term := range terms {
		current := x.terms[term]
		if ids == nil {
			ids = cloneSet(current)
		} else {
			for id := range ids {
				if _, ok := current[id]; !ok {
					delete(ids, id)
				}
			}
		}
	}
	keys := make([]string, 0, len(ids))
	for id := range ids {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	out := make([]domain.EventRecord, 0, len(keys))
	for _, id := range keys {
		out = append(out, x.events[id])
	}
	return out, nil
}

// Save writes a rebuildable JSONL derivative, never a replacement for events.
func (x *Index) Save(ctx context.Context, path string) error {
	x.mu.RLock()
	defer x.mu.RUnlock()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := newIndexWriter(f)
	keys := make([]string, 0, len(x.events))
	for id := range x.events {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	for _, id := range keys {
		if err := ctx.Err(); err != nil {
			_ = closeIndexFile(f)
			return err
		}
		b, err := marshalIndexEvent(x.events[id])
		if err != nil {
			_ = closeIndexFile(f)
			return err
		}
		if _, err = w.Write(append(b, '\n')); err != nil {
			_ = closeIndexFile(f)
			return err
		}
	}
	if err = w.Flush(); err != nil {
		_ = closeIndexFile(f)
		return err
	}
	return closeIndexFile(f)
}

func Load(ctx context.Context, path string) (*Index, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	x := New()
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for s.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var e domain.EventRecord
		if err := json.Unmarshal(s.Bytes(), &e); err != nil {
			return nil, err
		}
		if err := addToIndex(x, ctx, e); err != nil {
			return nil, err
		}
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	return x, nil
}

func tokenize(s string) []string {
	seen := map[string]struct{}{}
	for _, v := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '.' && r != '/'
	}) {
		if len(v) > 1 {
			seen[v] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}
func eventText(e domain.EventRecord) string {
	return strings.Join([]string{e.Description, e.CommandLine, e.FilePath, e.User, e.Process, e.SourceIP, e.EventType, e.Action}, " ")
}
func cloneSet(in map[string]struct{}) map[string]struct{} {
	out := map[string]struct{}{}
	for k := range in {
		out[k] = struct{}{}
	}
	return out
}
