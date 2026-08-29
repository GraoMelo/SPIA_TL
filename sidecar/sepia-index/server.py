"""SEPIA-TL index sidecar (arm A) — LanceDB + full-text over gRPC.

Implements the contract in sidecar/sepia-index/proto/index.proto. Runs out-of-process;
the Go client in internal/index/lance talks to it over loopback gRPC (ADR-001 D1).

Run:  python3 server.py --path <case>/index [--port 0]
Prints "LISTEN <port>" on stdout once bound (defaultStart contract).
"""
import argparse
import json
import os
import re
import sys
import threading
import time
from collections import defaultdict
from concurrent import futures

import grpc

import lancedb

import index_pb2 as pb
import index_pb2_grpc as rpc

TOKEN_RE = re.compile(r"[A-Za-z0-9_]+")


def sidecar_path(p):
    if not p:
        return p
    if len(p) >= 3 and p[1] == ":" and p[0].isalpha():
        return "/mnt/" + p[0].lower() + p[2:].replace("\\", "/")
    return p


def tokenize(text):
    return [t.lower() for t in TOKEN_RE.findall(text or "")]


class IndexState:
    """Lance table for vectors + an in-memory inverted index for FTS."""

    def __init__(self, path):
        self.path = path
        self.db = lancedb.connect(path)
        self.table = None
        self.dim = 0
        # token -> {chunk_id -> count}
        self.inverted = defaultdict(lambda: defaultdict(int))
        self.doc_count = 0
        self.chunk_count = 0
        self._load_fts()

    def _fts_path(self):
        return os.path.join(self.path, "fts_index.json")

    def _load_fts(self):
        p = self._fts_path()
        if not os.path.exists(p):
            return
        with open(p, "r", encoding="utf-8") as f:
            data = json.load(f)
        for token, counts in data.items():
            for cid, n in counts.items():
                self.inverted[token][cid] += n

    def _save_fts(self):
        with open(self._fts_path(), "w", encoding="utf-8") as f:
            json.dump(
                {t: dict(c) for t, c in self.inverted.items()}, f, sort_keys=True
            )

    def ensure_schema(self, dim):
        self.dim = dim
        names = self.db.table_names()
        if "chunks" in names:
            self.table = self.db.open_table("chunks")
            return
        self.table = None

    def begin_bulk(self):
        self.bulk = True

    def upsert(self, chunks):
        rows = []
        for c in chunks:
            rows.append(
                {
                    "chunk_id": c.chunk_id,
                    "doc_id": c.doc_id,
                    "content_id": c.content_id,
                    "ordinal": c.ordinal,
                    "page": c.page,
                    "section": c.section,
                    "byte_start": c.byte_start,
                    "byte_end": c.byte_end,
                    "text": c.text,
                    "vector": list(c.vector),
                }
            )
            for tok in tokenize(c.text):
                self.inverted[tok][c.chunk_id] += 1
        if rows:
            if self.table is None:
                self.table = self.db.create_table("chunks", data=rows)
            else:
                self.table.add(rows)
        ids = [c.chunk_id for c in chunks]
        self.chunk_count += len(rows)
        self.doc_count = len({c.doc_id for c in chunks})
        if not getattr(self, "bulk", False):
            self._save_fts()
        return ids

    def end_bulk(self):
        if self.table is not None:
            try:
                self.table.optimize()
            except Exception:
                pass
        self._save_fts()
        self.bulk = False
        return self.chunk_count

    def _fts_search(self, keywords, top_k):
        scores = defaultdict(float)
        for kw in keywords:
            tokens = tokenize(kw)
            if not tokens:
                continue
            token = tokens[0]
            for cid, n in self.inverted.get(token, {}).items():
                scores[cid] += n
        ranked = sorted(scores.items(), key=lambda kv: (-kv[1], kv[0]))
        return ranked[:top_k]

    def _vec_search(self, vector, top_k):
        if self.table is None or self.chunk_count == 0 or not vector:
            return []
        try:
            res = (
                self.table.search(list(vector))
                .metric("cosine")
                .limit(top_k)
                .to_list()
            )
        except Exception:
            return []
        out = []
        for row in res:
            cid = row.get("chunk_id", "")
            score = row.get("_distance", 0.0)
            out.append((cid, 1.0 - max(0.0, min(1.0, score))))
        return out

    def search(self, text, vector, keywords, top_k):
        vec = []
        if vector and self.chunk_count > 0:
            vec = [
                ("vec", key, score)
                for key, score in self._vec_search(vector, top_k or 10)
            ]
        fts = []
        kw = list(keywords or [])
        if not kw and text:
            kw = [text]
        if kw:
            fts = [
                ("fts", key, score)
                for key, score in self._fts_search(kw, top_k or 10)
            ]
        return ("vec", vec), ("fts", fts)

    def stats(self):
        index_bytes = 0
        for base, _dirs, files in os.walk(self.path):
            for name in files:
                try:
                    index_bytes += os.path.getsize(os.path.join(base, name))
                except OSError:
                    pass
        return self.chunk_count, self.doc_count, self.dim, index_bytes


class IndexServicer(rpc.IndexServicer):
    def __init__(self, state):
        self.state = state
        self._mu = threading.Lock()

    def EnsureSchema(self, request, context):
        path = sidecar_path(request.path) or self.state.path
        with self._mu:
            if path != self.state.path:
                os.makedirs(path, exist_ok=True)
                self.state = IndexState(path)
            self.state.ensure_schema(request.dim)
        return pb.Empty()

    def BeginBulk(self, request, context):
        self.state.begin_bulk()
        return pb.Empty()

    def Upsert(self, request_iterator, context):
        chunks = list(request_iterator)
        ids = self.state.upsert(chunks)
        return pb.UpsertSummary(accepted=len(chunks), chunk_ids=ids)

    def EndBulk(self, request, context):
        n = self.state.end_bulk()
        return pb.BuildSummary(chunks=n)

    def Search(self, request, context):
        (vsrc, vhits), (fsrc, fhits) = self.state.search(
            request.text, request.vector, request.keywords, request.top_k
        )
        vec = [
            pb.SearchHit(chunk_id=k, doc_id="", score=s, source="vec")
            for _s, k, s in vhits
        ]
        fts = [
            pb.SearchHit(chunk_id=k, doc_id="", score=s, source="fts")
            for _s, k, s in fhits
        ]
        return pb.SearchResponse(vec=vec, fts=fts)

    def Stats(self, request, context):
        chunks, docs, dim, ibytes = self.state.stats()
        return pb.StatsResponse(chunks=chunks, documents=docs, dim=dim, index_bytes=ibytes)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--path", required=True)
    parser.add_argument("--port", type=int, default=0)
    args = parser.parse_args()

    os.makedirs(args.path, exist_ok=True)
    state = IndexState(args.path)

    server = grpc.server(futures.ThreadPoolExecutor(max_workers=8))
    rpc.add_IndexServicer_to_server(IndexServicer(state), server)
    port = server.add_insecure_port("0.0.0.0:%d" % args.port)
    server.start()
    print("LISTEN %d" % port, flush=True)
    server.wait_for_termination()


if __name__ == "__main__":
    main()