package lance

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"

	indexpb "github.com/armorking/sepia/sidecar/sepia-index/proto"
)

type fakeIndexServer struct {
	indexpb.UnimplementedIndexServer
	accepted int
	lastPath string
	lastDim  int32
	lastText string
}

func (f *fakeIndexServer) EnsureSchema(_ context.Context, req *indexpb.EnsureSchemaRequest) (*indexpb.Empty, error) {
	f.lastPath = req.GetPath()
	f.lastDim = req.GetDim()
	return &indexpb.Empty{}, nil
}

func (f *fakeIndexServer) BeginBulk(context.Context, *indexpb.Empty) (*indexpb.Empty, error) {
	return &indexpb.Empty{}, nil
}

func (f *fakeIndexServer) Upsert(stream indexpb.Index_UpsertServer) error {
	var ids []string
	for {
		chunk, err := stream.Recv()
		if err != nil {
			break
		}
		ids = append(ids, chunk.ChunkId)
		f.lastText = chunk.GetText()
	}
	f.accepted = len(ids)
	return stream.SendAndClose(&indexpb.UpsertSummary{Accepted: int64(len(ids)), ChunkIds: ids})
}

func (f *fakeIndexServer) EndBulk(context.Context, *indexpb.Empty) (*indexpb.BuildSummary, error) {
	return &indexpb.BuildSummary{Chunks: 5}, nil
}

func (f *fakeIndexServer) Search(context.Context, *indexpb.SearchRequest) (*indexpb.SearchResponse, error) {
	return &indexpb.SearchResponse{
		Vec: []*indexpb.SearchHit{{ChunkId: "v1", DocId: "d", Score: 0.9, Source: "vec"}},
		Fts: []*indexpb.SearchHit{{ChunkId: "f1", DocId: "d", Score: 0.5, Source: "fts"}},
	}, nil
}

func (f *fakeIndexServer) Stats(context.Context, *indexpb.Empty) (*indexpb.StatsResponse, error) {
	return &indexpb.StatsResponse{Chunks: 3, Documents: 2, Dim: 4, IndexBytes: 99}, nil
}

func newBufGRPCConn(t *testing.T, srv indexpb.IndexServer) (*grpc.ClientConn, *bufconn.Listener) {
	t.Helper()
	lis := bufconn.Listen(1024 * 1024)
	gs := grpc.NewServer()
	indexpb.RegisterIndexServer(gs, srv)
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)
	cc, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cc.Close() })
	return cc, lis
}

func TestGRPCConnRoundTrip(t *testing.T) {
	srv := &fakeIndexServer{}
	cc, _ := newBufGRPCConn(t, srv)
	g := &grpcConn{cc: cc, client: indexpb.NewIndexClient(cc)}
	ctx := context.Background()
	if err := g.EnsureSchema(ctx, 4, "/tmp/lance-a"); err != nil {
		t.Fatal(err)
	}
	if srv.lastPath != "/tmp/lance-a" || srv.lastDim != 4 {
		t.Fatalf("schema path=%q dim=%d", srv.lastPath, srv.lastDim)
	}
	if err := g.BeginBulk(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := g.Upsert(ctx, []upsertChunk{
		{ChunkID: "c1", DocID: "d1", ContentID: "x1", Text: "alpha", Vector: []float32{1, 0, 0, 0}},
		{ChunkID: "c2", DocID: "d1", ContentID: "x2", Text: "beta", Vector: []float32{0, 1, 0, 0}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Accepted != 2 || len(got.ChunkIDs) != 2 {
		t.Fatalf("%+v", got)
	}
	if err := g.EndBulk(ctx); err != nil {
		t.Fatal(err)
	}
	sr, err := g.Search(ctx, searchRequest{Text: "alpha", Keywords: []string{"alpha"}, TopK: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(sr.Vec) != 1 || len(sr.FTS) != 1 {
		t.Fatalf("%+v", sr)
	}
	st, err := g.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Chunks != 3 || st.Dim != 4 {
		t.Fatalf("%+v", st)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestGRPCConnDialAndUpsertOrder(t *testing.T) {
	srv := &fakeIndexServer{}
	cc, _ := newBufGRPCConn(t, srv)
	g := &grpcConn{cc: cc, client: indexpb.NewIndexClient(cc)}
	got, err := g.Upsert(context.Background(), []upsertChunk{
		{ChunkID: "z", Text: "z"},
		{ChunkID: "a", Text: "a"},
		{ChunkID: "m", Text: "m"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ChunkIDs) != 3 || got.ChunkIDs[0] != "z" || got.ChunkIDs[2] != "m" {
		t.Fatalf("order %v", got.ChunkIDs)
	}
}

func TestReadListenPort(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("boot log\nLISTEN 8080\nmore\n"))
	if p := readListenPort(context.Background(), r); p != 8080 {
		t.Fatalf("port=%d", p)
	}
	empty := bufio.NewReader(strings.NewReader("no port here\n"))
	if p := readListenPort(context.Background(), empty); p != 0 {
		t.Fatalf("port=%d", p)
	}
}

func TestSpawnSidecarMissingBinary(t *testing.T) {
	_, _, err := spawnSidecar(context.Background(), Config{Binary: "/nonexistent/sepia-index"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestSpawnSidecarEmptyBinary(t *testing.T) {
	_, _, err := defaultStart(context.Background(), Config{})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestGRPCWireTextInvalidUTF8(t *testing.T) {
	srv := &fakeIndexServer{}
	cc, _ := newBufGRPCConn(t, srv)
	g := &grpcConn{cc: cc, client: indexpb.NewIndexClient(cc)}
	_, err := g.Upsert(context.Background(), []upsertChunk{
		{ChunkID: "bin", Text: "ok\xff\xfe end"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if srv.lastText == "ok\xff\xfe end" {
		t.Fatal("invalid UTF-8 reached protobuf")
	}
	if srv.lastText == "" {
		t.Fatal("empty text")
	}
}