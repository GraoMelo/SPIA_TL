package modelclient

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"strconv"
)

const deterministicModelID = "deterministic"

type Deterministic struct {
	dim      int
	maxBatch int
	sha      string
}

func NewDeterministic(dim int) *Deterministic {
	if dim <= 0 {
		dim = 384
	}
	d := &Deterministic{dim: dim, maxBatch: 64}
	sum := sha256.Sum256([]byte(deterministicModelID + ":" + strconv.Itoa(dim)))
	d.sha = hex.EncodeToString(sum[:])
	return d
}

func (d *Deterministic) Name() string         { return ProviderDeterministic }
func (d *Deterministic) ModelID() string      { return deterministicModelID }
func (d *Deterministic) ModelSHA256() string  { return d.sha }
func (d *Deterministic) Dim() int             { return d.dim }
func (d *Deterministic) MaxBatch() int        { return d.maxBatch }

func (d *Deterministic) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		out[i] = deterministicVector(text, d.dim)
	}
	return out, nil
}

func deterministicVector(text string, dim int) []float32 {
	v := make([]float32, dim)
	seed := sha256.Sum256([]byte(text))
	block := seed
	offset := 0
	for offset < dim {
		if offset > 0 {
			block = sha256.Sum256(block[:])
		}
		for i := 0; i+4 <= len(block) && offset < dim; i += 4 {
			u := binary.LittleEndian.Uint32(block[i : i+4])
			v[offset] = float32(int32(u)) / float32(1<<31)
			offset++
		}
	}
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	norm := math.Sqrt(sum)
	if norm == 0 {
		v[0] = 1
		return v
	}
	inv := float32(1 / norm)
	for i := range v {
		v[i] *= inv
	}
	return v
}
