package parser

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/armorking/sepia/internal/domain"
)

// ManifestFilesystemMetadata creates a deterministic event from metadata
// signed into the Octopus manifest without materializing the payload.
func ManifestFilesystemMetadata(ctx context.Context, artifact domain.ArtifactRecord, emit EmitFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rawTime, _ := artifact.Metadata["mod_time"].(string)
	stamp, err := time.Parse(time.RFC3339Nano, rawTime)
	var normalized *time.Time
	if err == nil {
		stamp = stamp.UTC()
		normalized = &stamp
	}
	extensions := map[string]string{"status": artifact.Status}
	if mode, ok := artifact.Metadata["mode"]; ok {
		extensions["mode"] = fmt.Sprint(mode)
	}
	if artifact.Size != 0 {
		extensions["size"] = strconv.FormatInt(artifact.Size, 10)
	}
	return emit(RawEvent{
		ArtifactID: artifact.ArtifactID, ArtifactType: "filesystem", EventType: "file_metadata",
		Action: artifact.Status, FilePath: artifact.OriginalPath,
		Description: "filesystem metadata: " + artifact.OriginalPath,
		Timestamp:   normalized, TimestampOriginal: rawTime, TimestampType: "mtime", TimestampPrecision: "nanosecond",
		SourceSHA256: artifact.SHA256, ParserID: "octopus-filesystem-metadata", ParserVersion: "1", Extensions: extensions,
		VerificationState: artifact.VerificationState,
	})
}
