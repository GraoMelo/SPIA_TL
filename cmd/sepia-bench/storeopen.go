package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/armorking/sepia/internal/index"
	"github.com/armorking/sepia/internal/index/lance"
	"github.com/armorking/sepia/internal/index/native"
	"github.com/armorking/sepia/internal/index/qdrant"
)

func openNativeAt(path string) (index.Store, func(), error) {
	ctx := context.Background()
	st := native.New(native.Options{})
	if err := st.Open(ctx, index.StoreConfig{Path: path}); err != nil {
		return nil, func() {}, err
	}
	return openAndEnsure(ctx, st)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func openLanceAt(path string) (index.Store, func(), error) {
	ctx := context.Background()
	ep := envOr("SEPIA_LANCE_ENDPOINT", "127.0.0.1:50099")
	st := lance.New()
	if err := st.Open(ctx, index.StoreConfig{Path: path, Endpoint: ep}); err != nil {
		return nil, func() {}, err
	}
	return openAndEnsure(ctx, st)
}

func openQdrantAt() (index.Store, func(), error) {
	ctx := context.Background()
	ep := envOr("SEPIA_QDRANT_ENDPOINT", "http://127.0.0.1:6333")
	st := qdrant.New(qdrant.Config{Endpoint: ep, Collection: "sepia-tl-mini"})
	if err := st.Open(ctx, index.StoreConfig{Endpoint: ep}); err != nil {
		return nil, func() {}, err
	}
	return openAndEnsure(ctx, st)
}

func openAndEnsure(ctx context.Context, st index.Store) (index.Store, func(), error) {
	if err := st.EnsureSchema(ctx, 384); err != nil {
		_ = st.Close()
		return nil, func() {}, err
	}
	return st, func() { _ = st.Close() }, nil
}

func openQueryStore(arm, path string) (index.Store, func(), error) {
	switch arm {
	case "a":
		return openLanceAt(path)
	case "b":
		return openQdrantAt()
	case "c":
		return openNativeAt(path)
	default:
		return nil, func() {}, fmt.Errorf("unknown arm %q", arm)
	}
}

func dumpStorePath(arm, dir string) string {
	switch arm {
	case "a":
		return filepath.Join(dir, "lance-index")
	case "c":
		return filepath.Join(dir, "native-index")
	default:
		return dir
	}
}
