package lance

import (
	"time"

	"github.com/armorking/sepia/internal/index"
)

const (
	DefaultBatchSize  = 1000
	DefaultHealthWait = 10 * time.Second
	DefaultTermWait   = 5 * time.Second
)

type Config struct {
	Path       string
	AutoStart  bool
	Endpoint   string
	Binary     string
	BatchSize  int
	RRFK       int
	HealthWait time.Duration
	TermWait   time.Duration
}

func configFrom(sc index.StoreConfig, prev Config) Config {
	prev.Path = sc.Path
	prev.AutoStart = sc.AutoStart
	prev.Endpoint = sc.Endpoint
	return prev.withDefaults()
}

func (c Config) withDefaults() Config {
	if c.BatchSize <= 0 {
		c.BatchSize = DefaultBatchSize
	}
	if c.RRFK <= 0 {
		c.RRFK = index.DefaultRRFK
	}
	if c.HealthWait <= 0 {
		c.HealthWait = DefaultHealthWait
	}
	if c.TermWait <= 0 {
		c.TermWait = DefaultTermWait
	}
	return c
}
