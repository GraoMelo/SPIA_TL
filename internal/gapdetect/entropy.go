package gapdetect

import (
	"context"
	"math"
	"strings"

	"github.com/armorking/sepia/internal/evidence"
)

type entropyShift struct{}

func (entropyShift) ID() string { return KindEntropyShift }

func (entropyShift) Detect(ctx context.Context, in Input) ([]evidence.Gap, error) {
	var gaps []evidence.Gap
	for _, s := range in.Entropy {
		if err := ctx.Err(); err != nil {
			return gaps, err
		}
		if !matchesEntropyShift(s) {
			continue
		}
		as := []Assertion{{
			Subject:    s.Path,
			Witness:    s.Witness,
			SourceKind: "document",
			ChunkID:    s.ChunkID,
		}}
		gaps = append(gaps, makeGap(KindEntropyShift, s.Path, as, in))
	}
	return gaps, nil
}

func matchesEntropyShift(s EntropySample) bool {
	if s.AlreadyCompressed || isCompressedExt(s.DeclaredExt) {
		return false
	}
	return s.Entropy > entropyLimit
}

var compressedExts = []string{
	".zip", ".jpg", ".jpeg", ".png", ".gz", ".7z", ".rar", ".mp3", ".mp4",
	".webp", ".bz2", ".xz", ".gif", ".ogg", ".flac", ".mkv", ".avi", ".cab", ".zst", ".br",
}

func isCompressedExt(ext string) bool {
	ext = strings.ToLower(ext)
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	for _, c := range compressedExts {
		if ext == c {
			return true
		}
	}
	return false
}

func Shannon(b []byte) float64 {
	if len(b) == 0 {
		return 0
	}
	var freq [256]int
	for _, x := range b {
		freq[x]++
	}
	n := float64(len(b))
	var h float64
	for _, c := range freq {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		h -= p * math.Log2(p)
	}
	return h
}
