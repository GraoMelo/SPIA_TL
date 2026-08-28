package qdrant

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/armorking/sepia/internal/modelclient"
)

const (
	defaultEndpoint    = "http://127.0.0.1:6333"
	defaultCollection  = "sepia"
	defaultBatchSize   = 512
	defaultWorkers     = 4
	defaultRetries     = 3
	defaultHNSWM       = 16
	defaultEFConstruct = 100
	defaultTimeout     = 30 * time.Second
	defaultPoll        = 10 * time.Millisecond
	minBatchSize       = 256
	maxBatchSize       = 1024
)

type collectionSpec struct {
	Name        string
	Dim         int
	Distance    string
	OnDisk      bool
	HNSWM       int
	EFConstruct int
}

type Config struct {
	Endpoint         string
	Collection       string
	ModelID          string
	Registry         *modelclient.Registry
	Dim              int
	BatchSize        int
	Workers          int
	Retries          int
	HNSWM            int
	EFConstruct      int
	OnDisk           bool
	Distance         string
	Timeout          time.Duration
	CardinalityLimit int
	PollInterval     time.Duration
	MaxPolls         int
	HTTPClient       *http.Client
	Sleep            func(ctx context.Context, d time.Duration) error
}

func applyDefaults(c Config) Config {
	c.Endpoint = firstNonEmpty(c.Endpoint, defaultEndpoint)
	c.Collection = firstNonEmpty(c.Collection, defaultCollection)
	c.Distance = firstNonEmpty(c.Distance, "Cosine")
	c.BatchSize = clampBatch(c.BatchSize)
	c.Workers = firstPositive(c.Workers, defaultWorkers)
	c.Retries = firstPositive(c.Retries, defaultRetries)
	c.HNSWM = firstPositive(c.HNSWM, defaultHNSWM)
	c.EFConstruct = firstPositive(c.EFConstruct, defaultEFConstruct)
	c.Timeout = firstDuration(c.Timeout, defaultTimeout)
	c.PollInterval = firstDuration(c.PollInterval, defaultPoll)
	c.CardinalityLimit = firstPositive(c.CardinalityLimit, DefaultCardinalityLimit)
	c.MaxPolls = firstPositive(c.MaxPolls, 512)
	if c.Sleep == nil {
		c.Sleep = sleepWithContext
	}
	return c
}

func resolveDim(cfg Config, schemaDim int) (int, error) {
	if cfg.Registry != nil && cfg.ModelID != "" {
		return dimFromRegistry(cfg, schemaDim)
	}
	if schemaDim > 0 {
		return schemaDim, nil
	}
	if cfg.Dim > 0 {
		return cfg.Dim, nil
	}
	return 0, fmt.Errorf("qdrant: dim not provided by registry or schema")
}

func dimFromRegistry(cfg Config, schemaDim int) (int, error) {
	e, ok := cfg.Registry.Get(cfg.ModelID)
	if !ok {
		return 0, fmt.Errorf("qdrant: unknown model_id %q", cfg.ModelID)
	}
	if e.Dim <= 0 {
		return 0, fmt.Errorf("qdrant: registry dim missing for %s", cfg.ModelID)
	}
	if schemaDim > 0 && schemaDim != e.Dim {
		return 0, fmt.Errorf("qdrant: schema dim %d != registry dim %d", schemaDim, e.Dim)
	}
	return e.Dim, nil
}

func clampBatch(n int) int {
	if n <= 0 {
		return defaultBatchSize
	}
	if n < minBatchSize {
		return minBatchSize
	}
	if n > maxBatchSize {
		return maxBatchSize
	}
	return n
}

func firstNonEmpty(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func firstPositive(v, fallback int) int {
	if v <= 0 {
		return fallback
	}
	return v
}

func firstDuration(v, fallback time.Duration) time.Duration {
	if v <= 0 {
		return fallback
	}
	return v
}
