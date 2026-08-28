package trust

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/armorking/sepia/internal/domain"
)

func TestWriteRecordAtomicErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "record")
	reset := func() {
		tofuMkdirAll, tofuCreateTemp, tofuLink, tofuReadFile, tofuRemove = os.MkdirAll, os.CreateTemp, os.Link, os.ReadFile, os.Remove
		tofuChmod = func(f *os.File, m os.FileMode) error { return f.Chmod(m) }
		tofuSync, tofuClose = func(f *os.File) error { return f.Sync() }, func(f *os.File) error { return f.Close() }
		tofuWrite = func(f *os.File, r Record) error { return json.NewEncoder(f).Encode(r) }
	}
	t.Cleanup(reset)
	boom := errors.New("boom")
	for _, tc := range []struct {
		name string
		set  func()
	}{
		{"mkdir", func() { tofuMkdirAll = func(string, os.FileMode) error { return boom } }},
		{"temp", func() { tofuCreateTemp = func(string, string) (*os.File, error) { return nil, boom } }},
		{"chmod", func() { tofuChmod = func(*os.File, os.FileMode) error { return boom } }},
		{"write", func() { tofuWrite = func(*os.File, Record) error { return boom } }},
		{"sync", func() { tofuSync = func(*os.File) error { return boom } }},
		{"close", func() { tofuClose = func(f *os.File) error { _ = f.Close(); return boom } }},
		{"link", func() { tofuLink = func(string, string) error { return boom } }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reset()
			tc.set()
			if writeRecordAtomic(path, Record{}) == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestObserveCommitRaceErrors(t *testing.T) {
	boom := errors.New("boom")
	originalRead, originalWrite := tofuReadRecord, tofuWriteRecordAtomic
	t.Cleanup(func() { tofuReadRecord, tofuWriteRecordAtomic = originalRead, originalWrite })
	tofuReadRecord = func(string) (Record, error) { return Record{}, os.ErrNotExist }
	tofuWriteRecordAtomic = func(string, Record) error { return boom }
	if _, err := (Store{Dir: t.TempDir()}).Observe("id", []byte("key")); err == nil {
		t.Fatal("expected commit error")
	}
	tofuReadRecord = func(string) (Record, error) { return Record{KeyID: "id", PublicKey: "a2V5"}, nil }
	if state, err := (Store{Dir: t.TempDir()}).Observe("id", []byte("key")); err != nil || state == "" {
		t.Fatalf("state=%q err=%v", state, err)
	}
}

func TestObserveReadFailure(t *testing.T) {
	originalRead := tofuReadRecord
	t.Cleanup(func() { tofuReadRecord = originalRead })
	tofuReadRecord = func(string) (Record, error) { return Record{}, errors.New("read") }
	if _, err := (Store{Dir: t.TempDir()}).Observe("id", []byte("key")); err == nil {
		t.Fatal("expected read error")
	}
}

func TestObserveReReadAfterWriteLoss(t *testing.T) {
	originalRead, originalWrite := tofuReadRecord, tofuWriteRecordAtomic
	t.Cleanup(func() { tofuReadRecord, tofuWriteRecordAtomic = originalRead, originalWrite })
	calls := 0
	tofuReadRecord = func(string) (Record, error) {
		calls++
		if calls == 1 {
			return Record{}, os.ErrNotExist
		}
		return Record{KeyID: "id", PublicKey: base64.StdEncoding.EncodeToString([]byte("key"))}, nil
	}
	tofuWriteRecordAtomic = func(string, Record) error { return errors.New("lost race") }
	state, err := (Store{Dir: t.TempDir()}).Observe("id", []byte("key"))
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if state != domain.TrustTOFUTrusted {
		t.Fatalf("state=%q", state)
	}
}
