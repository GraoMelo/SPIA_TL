package parser

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
)

// FilesystemMetadata converts metadata already obtained without reading file
// content. ModTime is known as an instant because os.FileInfo uses time.Time.
func FilesystemMetadata(ctx context.Context, artifactID, path string, info os.FileInfo, emit EmitFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t := info.ModTime().UTC()
	action := "metadata"
	if info.Mode().IsRegular() {
		action = "observed"
	}
	return emit(RawEvent{ArtifactID: artifactID, ArtifactType: "filesystem", EventType: "file", Action: action, FilePath: filepath.ToSlash(path), Description: "filesystem metadata: " + filepath.ToSlash(path), Timestamp: &t, TimestampOriginal: info.ModTime().Format("2006-01-02T15:04:05.999999999Z07:00"), TimestampType: "mtime", TimestampPrecision: "nanosecond", ParserID: "filesystem-metadata", ParserVersion: "1", Extensions: map[string]string{"mode": info.Mode().String(), "size": strconv.FormatInt(info.Size(), 10)}})
}
