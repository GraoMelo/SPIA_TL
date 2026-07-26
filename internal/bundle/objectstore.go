package bundle

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/armorking/sepia/internal/config"
	"github.com/armorking/sepia/internal/domain"
)

var (
	bundleFileSync  = func(file *os.File) error { return file.Sync() }
	bundleFileClose = func(file *os.File) error { return file.Close() }
)

// Materialize copies only selected, already verified payloads into a
// content-addressed object store. Original archive paths are never used as
// filesystem destinations.
func Materialize(ctx context.Context, archivePath, archiveRoot, objectDir string, cfg config.Config, artifacts []domain.ArtifactRecord) (map[string]string, error) {
	type wantedObject struct {
		artifact domain.ArtifactRecord
		path     string
	}
	wanted := make(map[string]wantedObject, len(artifacts))
	for _, artifact := range artifacts {
		if artifact.TargetPath == "" || artifact.SHA256 == "" || artifact.Status != "collected" {
			continue
		}
		safe, err := safeArchivePath(artifact.TargetPath, cfg.MaxPathLength)
		if err != nil {
			return nil, err
		}
		if safe != archiveRoot && !strings.HasPrefix(safe, archiveRoot+"/") {
			safe = archiveRoot + "/" + safe
		}
		wanted[safe] = wantedObject{artifact: artifact, path: safe}
	}
	result := make(map[string]string, len(wanted))
	if len(wanted) == 0 {
		return result, nil
	}
	if err := bundleMkdirAll(objectDir, 0o700); err != nil {
		return nil, fmt.Errorf("create object store: %w", err)
	}
	file, err := bundleOpen(archivePath)
	if err != nil {
		return nil, fmt.Errorf("open bundle: %w", err)
	}
	defer file.Close()
	decoder, err := bundleZstdReader(file)
	if err != nil {
		return nil, fmt.Errorf("open zstd stream: %w", err)
	}
	defer decoder.Close()
	tarReader := tar.NewReader(decoder)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read TAR header: %w", err)
		}
		name, err := safeArchivePath(header.Name, cfg.MaxPathLength)
		if err != nil {
			return nil, err
		}
		object, ok := wanted[name]
		if !ok {
			continue
		}
		if header.Size != object.artifact.Size {
			return nil, fmt.Errorf("materialization size mismatch for %q", name)
		}
		digest := strings.ToLower(object.artifact.SHA256)
		if len(digest) != 64 {
			return nil, fmt.Errorf("invalid object digest for %q", name)
		}
		output := filepath.Join(objectDir, digest[:2], digest)
		if err := materializeOne(tarReader, header.Size, output, digest); err != nil {
			return nil, fmt.Errorf("materialize %q: %w", name, err)
		}
		result[object.artifact.ArtifactID] = output
		delete(wanted, name)
	}
	if len(wanted) != 0 {
		return nil, fmt.Errorf("%d selected objects were not found", len(wanted))
	}
	return result, nil
}

func materializeOne(reader io.Reader, size int64, output, expected string) error {
	if existing, err := objectFileDigest(output); err == nil {
		if existing != expected {
			return errors.New("content-addressed object has unexpected digest")
		}
		_, err = io.CopyN(io.Discard, reader, size)
		return err
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := bundleMkdirAll(filepath.Dir(output), 0o700); err != nil {
		return err
	}
	tmp, err := bundleCreateTemp(filepath.Dir(output), ".object-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	committed := false
	defer func() {
		_ = bundleFileClose(tmp)
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()
	hasher := sha256.New()
	copied, err := io.CopyN(io.MultiWriter(tmp, hasher), reader, size)
	if err != nil || copied != size {
		return fmt.Errorf("copy object: %w", err)
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if actual != expected {
		return errors.New("object SHA-256 mismatch")
	}
	if err := bundleFileSync(tmp); err != nil {
		return err
	}
	if err := bundleFileClose(tmp); err != nil {
		return err
	}
	if err := bundleRename(tmpPath, output); err != nil {
		return err
	}
	committed = true
	return nil
}

func objectFileDigest(path string) (string, error) {
	file, err := bundleOpen(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := bundleCopy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
