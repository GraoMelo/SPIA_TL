package trust

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

var (
	tofuMkdirAll   = os.MkdirAll
	tofuCreateTemp = os.CreateTemp
	tofuLink       = os.Link
	tofuReadFile   = os.ReadFile
	tofuRemove     = os.Remove
	tofuChmod      = func(file *os.File, mode os.FileMode) error { return file.Chmod(mode) }
	tofuSync       = func(file *os.File) error { return file.Sync() }
	tofuClose      = func(file *os.File) error { return file.Close() }
	tofuWrite      = func(file *os.File, record Record) error {
		encoder := json.NewEncoder(file)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		return encoder.Encode(record)
	}
	tofuReadRecord        = readRecord
	tofuWriteRecordAtomic = writeRecordAtomic
)

// Store is an append-only, local trust-on-first-use key store.
type Store struct {
	Dir string
}

type Record struct {
	KeyID        string    `json:"key_id"`
	PublicKey    string    `json:"public_key"`
	Fingerprint  string    `json:"sha256"`
	FirstSeenUTC time.Time `json:"first_seen_utc"`
}

// Observe records key the first time keyID is seen. A key ID can never be
// silently rebound to different key material.
func (s Store) Observe(keyID string, key []byte) (domain.TrustState, error) {
	if keyID == "" || len(key) == 0 {
		return domain.TrustUnknown, errors.New("key_id and public key are required")
	}
	if s.Dir == "" {
		return domain.TrustUnknown, errors.New("TOFU store directory is required")
	}
	sum := sha256.Sum256([]byte(keyID))
	path := filepath.Join(s.Dir, hex.EncodeToString(sum[:])+".json")

	existing, err := tofuReadRecord(path)
	if err == nil {
		return compare(existing, keyID, key)
	}
	if !os.IsNotExist(err) {
		return domain.TrustUnknown, fmt.Errorf("read TOFU record: %w", err)
	}

	fingerprint := sha256.Sum256(key)
	record := Record{
		KeyID:        keyID,
		PublicKey:    base64.StdEncoding.EncodeToString(key),
		Fingerprint:  hex.EncodeToString(fingerprint[:]),
		FirstSeenUTC: time.Now().UTC(),
	}
	if err := tofuWriteRecordAtomic(path, record); err == nil {
		return domain.TrustTOFUNew, nil
	}
	// Another process may have won the immutable-create race.
	existing, readErr := tofuReadRecord(path)
	if readErr != nil {
		return domain.TrustUnknown, fmt.Errorf("commit TOFU record: %w", err)
	}
	return compare(existing, keyID, key)
}

func writeRecordAtomic(path string, record Record) error {
	dir := filepath.Dir(path)
	if err := tofuMkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create TOFU directory: %w", err)
	}
	temporary, err := tofuCreateTemp(dir, ".tofu-*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer tofuRemove(temporaryPath)
	if err := tofuChmod(temporary, 0o600); err != nil {
		tofuClose(temporary)
		return err
	}
	if err := tofuWrite(temporary, record); err != nil {
		tofuClose(temporary)
		return err
	}
	if err := tofuSync(temporary); err != nil {
		tofuClose(temporary)
		return err
	}
	if err := tofuClose(temporary); err != nil {
		return err
	}
	// Linking publishes a complete file and, unlike rename on POSIX, cannot
	// replace a record created concurrently.
	if err := tofuLink(temporaryPath, path); err != nil {
		return err
	}
	return nil
}

func readRecord(path string) (Record, error) {
	data, err := tofuReadFile(path)
	if err != nil {
		return Record{}, err
	}
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, fmt.Errorf("decode %q: %w", path, err)
	}
	return record, nil
}

func compare(record Record, keyID string, key []byte) (domain.TrustState, error) {
	stored, err := base64.StdEncoding.DecodeString(record.PublicKey)
	if err != nil {
		return domain.TrustUnknown, errors.New("stored TOFU public key is invalid")
	}
	if record.KeyID != keyID || !bytes.Equal(stored, key) {
		return domain.TrustTOFUConflict, fmt.Errorf("TOFU conflict for key_id %q", keyID)
	}
	return domain.TrustTOFUTrusted, nil
}
