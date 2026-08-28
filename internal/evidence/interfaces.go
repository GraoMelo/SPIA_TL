package evidence

import "context"

type Embedder interface {
	ModelID() string
	ModelSHA256() string
	Dim() int
	MaxBatch() int
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

type Tagger interface {
	ModelID() string
	Tag(ctx context.Context, texts []string) ([][]Entity, error)
}

type Classifier interface {
	ModelID() string
	Labels() []string
	Classify(ctx context.Context, texts []string) ([]Label, error)
}
