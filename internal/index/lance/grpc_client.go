package lance

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/armorking/sepia/internal/index"
	indexpb "github.com/armorking/sepia/sidecar/sepia-index/proto"
)

type grpcConn struct {
	cc     *grpc.ClientConn
	client indexpb.IndexClient
}

func dialGRPC(ctx context.Context, endpoint string) (indexConn, error) {
	cc, err := grpc.DialContext(ctx, endpoint,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, err
	}
	return &grpcConn{cc: cc, client: indexpb.NewIndexClient(cc)}, nil
}

func (g *grpcConn) EnsureSchema(ctx context.Context, dim int, path string) error {
	_, err := g.client.EnsureSchema(ctx, &indexpb.EnsureSchemaRequest{Dim: int32(dim), Path: path})
	return err
}

func (g *grpcConn) BeginBulk(ctx context.Context) error {
	_, err := g.client.BeginBulk(ctx, &indexpb.Empty{})
	return err
}

func (g *grpcConn) Upsert(ctx context.Context, batch []upsertChunk) (upsertSummary, error) {
	stream, err := g.client.Upsert(ctx)
	if err != nil {
		return upsertSummary{}, err
	}
	for _, c := range batch {
		if err := stream.Send(toProtoChunk(c)); err != nil {
			return upsertSummary{}, err
		}
	}
	resp, err := stream.CloseAndRecv()
	if err != nil {
		return upsertSummary{}, err
	}
	return upsertSummary{Accepted: resp.GetAccepted(), ChunkIDs: resp.GetChunkIds()}, nil
}

func (g *grpcConn) EndBulk(ctx context.Context) error {
	_, err := g.client.EndBulk(ctx, &indexpb.Empty{})
	return err
}

func (g *grpcConn) Search(ctx context.Context, req searchRequest) (searchResponse, error) {
	resp, err := g.client.Search(ctx, toProtoSearch(req))
	if err != nil {
		return searchResponse{}, err
	}
	return fromProtoSearch(resp), nil
}

func (g *grpcConn) Stats(ctx context.Context) (statsResponse, error) {
	resp, err := g.client.Stats(ctx, &indexpb.Empty{})
	if err != nil {
		return statsResponse{}, err
	}
	return statsResponse{
		Chunks:     resp.GetChunks(),
		Documents:  resp.GetDocuments(),
		Dim:        int(resp.GetDim()),
		IndexBytes: resp.GetIndexBytes(),
	}, nil
}

func (g *grpcConn) Close() error {
	return g.cc.Close()
}

func toProtoChunk(c upsertChunk) *indexpb.UpsertChunk {
	return &indexpb.UpsertChunk{
		ChunkId:   c.ChunkID,
		DocId:     c.DocID,
		ContentId: c.ContentID,
		Ordinal:   int32(c.Ordinal),
		Page:      int32(c.Page),
		Section:   c.Section,
		ByteStart: c.ByteStart,
		ByteEnd:   c.ByteEnd,
		Text:      index.WireText(c.Text),
		Vector:    c.Vector,
	}
}

func toProtoSearch(q searchRequest) *indexpb.SearchRequest {
	return &indexpb.SearchRequest{
		Text:        index.WireText(q.Text),
		Vector:      q.Vector,
		Keywords:    q.Keywords,
		FromUnixMs:  q.FromUnixMs,
		ToUnixMs:    q.ToUnixMs,
		HasFrom:     q.HasFrom,
		HasTo:       q.HasTo,
		Entities:    q.Entities,
		SourceTypes: q.SourceTypes,
		TopK:        int32(q.TopK),
		Mode:        q.Mode,
	}
}

func fromProtoSearch(resp *indexpb.SearchResponse) searchResponse {
	out := searchResponse{}
	for _, h := range resp.GetVec() {
		out.Vec = append(out.Vec, searchHit{ChunkID: h.GetChunkId(), DocID: h.GetDocId(), Score: h.GetScore(), Source: h.GetSource()})
	}
	for _, h := range resp.GetFts() {
		out.FTS = append(out.FTS, searchHit{ChunkID: h.GetChunkId(), DocID: h.GetDocId(), Score: h.GetScore(), Source: h.GetSource()})
	}
	return out
}