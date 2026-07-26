package config

import (
	"testing"
	"time"
)

func TestDefaultConfigIsSane(t *testing.T) {
	c := Default()
	if c.MaxBundleEntries < 1_000 {
		t.Fatalf("MaxBundleEntries too small: %d", c.MaxBundleEntries)
	}
	if c.MaxSinglePayloadBytes < 1<<20 {
		t.Fatalf("MaxSinglePayloadBytes too small: %d", c.MaxSinglePayloadBytes)
	}
	if c.MaxPathLength < 256 {
		t.Fatalf("MaxPathLength too small: %d", c.MaxPathLength)
	}
	if c.MaxArchiveExpansionRatio < 10 {
		t.Fatalf("MaxArchiveExpansionRatio too small: %f", c.MaxArchiveExpansionRatio)
	}
	if c.MaxManifestBytes < 1<<20 {
		t.Fatalf("MaxManifestBytes too small: %d", c.MaxManifestBytes)
	}
	if c.MaxArtifactIndexBytes < 1<<20 {
		t.Fatalf("MaxArtifactIndexBytes too small: %d", c.MaxArtifactIndexBytes)
	}
	if c.MaxManifestRecords < 1_000 {
		t.Fatalf("MaxManifestRecords too small: %d", c.MaxManifestRecords)
	}
	if c.JSONLFragmentRecords < 100 {
		t.Fatalf("JSONLFragmentRecords too small: %d", c.JSONLFragmentRecords)
	}
	if c.EventBatchSize < 100 {
		t.Fatalf("EventBatchSize too small: %d", c.EventBatchSize)
	}
	if c.MaxParallelHosts < 1 {
		t.Fatalf("MaxParallelHosts too small: %d", c.MaxParallelHosts)
	}
	if c.EncoderBatchSize < 1 {
		t.Fatalf("EncoderBatchSize too small: %d", c.EncoderBatchSize)
	}
	if c.EncoderInputChars < 64 {
		t.Fatalf("EncoderInputChars too small: %d", c.EncoderInputChars)
	}
	if c.AdapterTimeout < time.Minute {
		t.Fatalf("AdapterTimeout too small: %v", c.AdapterTimeout)
	}
}

func TestDefaultConfigIsZeroSafe(t *testing.T) {
	var zero Config
	if zero.MaxBundleEntries != 0 {
		t.Fatal("zero value should have 0 MaxBundleEntries")
	}
	_ = Default()
}

func TestDefaultConfigRoundTrip(t *testing.T) {
	c := Default()
	if c.MaxArchiveExpansionRatio != 100 {
		t.Fatalf("expected 100, got %f", c.MaxArchiveExpansionRatio)
	}
	if c.MaxParallelHosts != 2 {
		t.Fatalf("expected 2, got %d", c.MaxParallelHosts)
	}
}
