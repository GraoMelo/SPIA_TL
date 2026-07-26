package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/fsutil"
)

var (
	workspaceStat            = os.Stat
	workspaceMkdirAll        = os.MkdirAll
	workspaceOpen            = os.Open
	workspaceOpenFile        = os.OpenFile
	workspaceRemove          = os.Remove
	workspaceGetpid          = os.Getpid
	workspaceWriteJSONAtomic = fsutil.WriteJSONAtomic
)

const MetadataSchemaVersion = "sepia-operation-v1"

// Metadata identifies an operation independently from process-local state.
type Metadata struct {
	SchemaVersion string         `json:"schema_version"`
	OperationID   string         `json:"operation_id"`
	JobID         string         `json:"job_id"`
	CreatedAtUTC  time.Time      `json:"created_at_utc"`
	SepiaVersion  string         `json:"sepia_version"`
	BundlePath    string         `json:"bundle_path,omitempty"`
	BundleSHA256  string         `json:"bundle_sha256,omitempty"`
	Resume        *ResumeOptions `json:"resume,omitempty"`
}

// ResumeOptions contains only durable inputs needed to reproduce an analysis.
type ResumeOptions struct {
	ExpectedSHA256     string        `json:"expected_sha256,omitempty"`
	SidecarPath        string        `json:"sidecar_path,omitempty"`
	TrustDir           string        `json:"trust_dir,omitempty"`
	Config             config.Config `json:"config"`
	EncoderExecutable  string        `json:"encoder_executable,omitempty"`
	EncoderSHA256      string        `json:"encoder_sha256,omitempty"`
	EncoderModelPath   string        `json:"encoder_model_path,omitempty"`
	EncoderModelID     string        `json:"encoder_model_id,omitempty"`
	EncoderModelSHA256 string        `json:"encoder_model_sha256,omitempty"`
	YARAExecutable     string        `json:"yara_executable,omitempty"`
	YARASHA256         string        `json:"yara_sha256,omitempty"`
	YARARulesetPath    string        `json:"yara_ruleset_path,omitempty"`
	YARARulesetSHA256  string        `json:"yara_ruleset_sha256,omitempty"`
}

type Layout struct {
	Root        string
	Metadata    string
	Data        string
	Receipts    string
	State       string
	Transitions string
	Lock        string
}

func Paths(root string) Layout {
	return Layout{
		Root:        root,
		Metadata:    filepath.Join(root, "operation.json"),
		Data:        filepath.Join(root, "data"),
		Receipts:    filepath.Join(root, "receipts"),
		State:       filepath.Join(root, "state"),
		Transitions: filepath.Join(root, "state", "transitions.jsonl"),
		Lock:        filepath.Join(root, "operation.lock"),
	}
}

// Create initializes all durable workspace directories and immutable metadata.
func Create(root string, metadata Metadata) (Layout, error) {
	layout := Paths(root)
	if metadata.OperationID == "" || metadata.JobID == "" {
		return Layout{}, errors.New("operation_id and job_id are required")
	}
	if metadata.SchemaVersion == "" {
		metadata.SchemaVersion = MetadataSchemaVersion
	}
	if metadata.CreatedAtUTC.IsZero() {
		metadata.CreatedAtUTC = time.Now().UTC()
	}
	if _, err := workspaceStat(layout.Metadata); err == nil {
		_, existing, openErr := Open(root)
		if openErr != nil {
			return Layout{}, openErr
		}
		if existing.OperationID != metadata.OperationID || existing.JobID != metadata.JobID ||
			!strings.EqualFold(existing.BundleSHA256, metadata.BundleSHA256) {
			return Layout{}, errors.New("existing operation metadata does not match bundle and operation")
		}
		return layout, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return Layout{}, fmt.Errorf("inspect operation metadata: %w", err)
	}
	for _, dir := range []string{layout.Root, layout.Data, layout.Receipts, layout.State} {
		if err := workspaceMkdirAll(dir, 0o700); err != nil {
			return Layout{}, fmt.Errorf("create workspace directory %q: %w", dir, err)
		}
	}
	if err := workspaceWriteJSONAtomic(layout.Metadata, metadata, 0o600); err != nil {
		return Layout{}, fmt.Errorf("write operation metadata: %w", err)
	}
	return layout, nil
}

func Open(root string) (Layout, Metadata, error) {
	layout := Paths(root)
	file, err := workspaceOpen(layout.Metadata)
	if err != nil {
		return Layout{}, Metadata{}, fmt.Errorf("open operation metadata: %w", err)
	}
	defer file.Close()
	var metadata Metadata
	if err := json.NewDecoder(file).Decode(&metadata); err != nil {
		return Layout{}, Metadata{}, fmt.Errorf("decode operation metadata: %w", err)
	}
	if metadata.SchemaVersion != MetadataSchemaVersion || metadata.OperationID == "" || metadata.JobID == "" {
		return Layout{}, Metadata{}, errors.New("invalid operation metadata")
	}
	return layout, metadata, nil
}

// StableID returns the same lowercase SHA-256 identifier for the same ordered values.
func StableID(values ...string) string {
	h := sha256.New()
	for _, value := range values {
		_, _ = h.Write([]byte(fmt.Sprintf("%d:", len(value))))
		_, _ = h.Write([]byte(value))
	}
	return hex.EncodeToString(h.Sum(nil))
}

type LockInfo struct {
	Token       string    `json:"token"`
	PID         int       `json:"pid"`
	AcquiredUTC time.Time `json:"acquired_utc"`
}

type LockHeldError struct {
	Info  LockInfo
	Stale bool
}

func (e *LockHeldError) Error() string {
	if e.Stale {
		return fmt.Sprintf("workspace lock is stale (pid %d, acquired %s); explicit removal is required", e.Info.PID, e.Info.AcquiredUTC.Format(time.RFC3339))
	}
	return fmt.Sprintf("workspace is locked by pid %d", e.Info.PID)
}

type Lock struct {
	path  string
	token string
}

// AcquireLock creates an exclusive lock. An old lock is reported as stale but is never removed.
func AcquireLock(path string, staleAfter time.Duration) (*Lock, error) {
	if err := workspaceMkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create lock directory: %w", err)
	}
	now := time.Now().UTC()
	info := LockInfo{PID: workspaceGetpid(), AcquiredUTC: now}
	info.Token = StableID(path, fmt.Sprint(info.PID), now.Format(time.RFC3339Nano))
	f, err := workspaceOpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		existing, readErr := readLock(path)
		if readErr != nil {
			return nil, fmt.Errorf("workspace lock exists and cannot be read: %w", readErr)
		}
		stale := staleAfter > 0 && now.Sub(existing.AcquiredUTC) > staleAfter
		return nil, &LockHeldError{Info: existing, Stale: stale}
	}
	if err != nil {
		return nil, fmt.Errorf("create workspace lock: %w", err)
	}
	if err := writeLock(f, info); err != nil {
		_ = f.Close()
		_ = workspaceRemove(path)
		return nil, err
	}
	return &Lock{path: path, token: info.Token}, nil
}

func (l *Lock) Release() error {
	info, err := readLock(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.EqualFold(info.Token, l.token) {
		return errors.New("refusing to remove a lock owned by another process")
	}
	if err := workspaceRemove(l.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove workspace lock: %w", err)
	}
	return nil
}
