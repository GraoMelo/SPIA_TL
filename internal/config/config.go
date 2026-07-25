package config

import "time"

type Config struct {
	MaxBundleEntries        int64
	MaxSinglePayloadBytes   int64
	MaxPathLength           int
	MaxArchiveExpansionRatio float64
	MaxManifestBytes        int64
	MaxArtifactIndexBytes   int64
	MaxManifestRecords      int
	JSONLFragmentRecords    int
	EventBatchSize          int
	MaxParallelHosts        int
	EncoderBatchSize        int
	EncoderInputChars       int
	AdapterTimeout          time.Duration
}

func Default() Config {
	return Config{
		MaxBundleEntries:         5_000_000,
		MaxSinglePayloadBytes:    1 << 40,
		MaxPathLength:            4096,
		MaxArchiveExpansionRatio: 100,
		MaxManifestBytes:         256 << 20,
		MaxArtifactIndexBytes:    256 << 20,
		MaxManifestRecords:       5_000_000,
		JSONLFragmentRecords:     250_000,
		EventBatchSize:           10_000,
		MaxParallelHosts:         2,
		EncoderBatchSize:         32,
		EncoderInputChars:        4096,
		AdapterTimeout:           time.Hour,
	}
}
