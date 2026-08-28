package ingest

import (
	"context"
	"errors"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/armorking/sepia/internal/evidence"
	"github.com/armorking/sepia/internal/platform"
)

func (p *Pipeline) Run(ctx context.Context, progress func(Progress)) (Summary, error) {
	var acc error
	if err := p.validate(); err != nil {
		return Summary{}, err
	}
	p.applyDefaults()
	rt, err := loadRuntime(p.Opts.StatePath, p.Clock, p.Opts.StateEvery)
	acc = errors.Join(acc, err)
	files, loops, err := collectFiles(ctx, p.Opts)
	acc = errors.Join(acc, err)
	results := p.runPools(ctx, files, rt, progress)
	sum, err := p.finish(ctx, rt, files, loops, results)
	acc = errors.Join(acc, err)
	if err := rt.save(); err != nil {
		acc = errors.Join(acc, err)
	}
	if err := ctx.Err(); err != nil {
		acc = errors.Join(acc, err)
	}
	return sum, acc
}

func (p *Pipeline) validate() error {
	if p.Store == nil {
		return errNilStore
	}
	if p.Embedder == nil {
		return errNilEmbedder
	}
	return nil
}

func (p *Pipeline) applyDefaults() {
	if p.Opts.HotWorkers <= 0 {
		p.Opts.HotWorkers = runtime.NumCPU()
	}
	if p.Opts.StructWorkers <= 0 {
		n := runtime.NumCPU() / 2
		if n < 1 {
			n = 1
		}
		p.Opts.StructWorkers = n
	}
	if p.Opts.SlowWorkers <= 0 {
		p.Opts.SlowWorkers = 1
	}
	if p.Opts.EmbedBatch <= 0 {
		p.Opts.EmbedBatch = 32
	}
	if m := p.Embedder.MaxBatch(); m > 0 && p.Opts.EmbedBatch > m {
		p.Opts.EmbedBatch = m
	}
	if p.Opts.SlowItemBudget <= 0 {
		p.Opts.SlowItemBudget = 30 * time.Second
	}
	if p.Opts.StateEvery <= 0 {
		p.Opts.StateEvery = 10
	}
}

func (p *Pipeline) runPools(ctx context.Context, files []fileEntry, rt *runtimeState, progress func(Progress)) []itemResult {
	hotCh := make(chan fileEntry, len(files)+1)
	structCh := make(chan fileEntry, len(files)+1)
	slowCh := make(chan fileEntry, len(files)+1)
	outCh := make(chan itemResult, len(files)+1)
	var wg sync.WaitGroup
	startPool(&wg, p.Opts.HotWorkers, hotCh, func(fe fileEntry) {
		outCh <- p.processItem(ctx, fe, rt)
	})
	startPool(&wg, p.Opts.StructWorkers, structCh, func(fe fileEntry) {
		outCh <- p.processItem(ctx, fe, rt)
	})
	startPool(&wg, p.Opts.SlowWorkers, slowCh, func(fe fileEntry) {
		outCh <- p.processSlow(ctx, fe, rt)
	})
	var extra []itemResult
	for _, fe := range files {
		if ctx.Err() != nil {
			extra = append(extra, itemResult{entry: fe, skipped: true})
			continue
		}
		switch fe.Queue {
		case evidence.QueueStructural:
			structCh <- fe
		case evidence.QueueSlow:
			if p.Opts.SkipSlowQueue {
				extra = append(extra, itemResult{entry: fe, deferred: true, reason: "skip_slow"})
				continue
			}
			slowCh <- fe
		default:
			hotCh <- fe
		}
	}
	close(hotCh)
	close(structCh)
	close(slowCh)
	go func() {
		wg.Wait()
		close(outCh)
	}()
	results := extra
	var docs, chunks int
	for r := range outCh {
		_ = rt.persistIfDirty()
		docs, chunks = tallyProgress(docs, chunks, r)
		emitProgress(progress, Progress{Documents: docs, Chunks: chunks, Path: r.entry.RelPath, Queue: r.entry.Queue})
		results = append(results, r)
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].entry.Root != results[j].entry.Root {
			return results[i].entry.Root < results[j].entry.Root
		}
		return results[i].entry.RelPath < results[j].entry.RelPath
	})
	return results
}

func startPool(wg *sync.WaitGroup, n int, in <-chan fileEntry, fn func(fileEntry)) {
	if n < 1 {
		n = 1
	}
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for fe := range in {
				fn(fe)
			}
		}()
	}
}

func tallyProgress(docs, chunks int, r itemResult) (int, int) {
	if r.parsed || r.dedupDoc {
		docs++
	}
	return docs, chunks + len(r.chunks)
}

func emitProgress(progress func(Progress), pr Progress) {
	if progress != nil {
		progress(pr)
	}
}

func (p *Pipeline) processSlow(ctx context.Context, fe fileEntry, rt *runtimeState) itemResult {
	cctx, cancel := context.WithTimeout(ctx, p.Opts.SlowItemBudget)
	defer cancel()
	r := p.processItem(cctx, fe, rt)
	if errors.Is(r.err, context.DeadlineExceeded) && ctx.Err() == nil {
		if r.doc.DocID != "" {
			rt.forget(r.doc.DocID)
		}
		r.err = nil
		r.deferred = true
		r.reason = "slow_budget"
		r.chunks = nil
		r.parsed = false
	}
	return r
}

func (p *Pipeline) processItem(ctx context.Context, fe fileEntry, rt *runtimeState) itemResult {
	r := itemResult{entry: fe}
	if err := ctx.Err(); err != nil {
		r.skipped = true
		return r
	}
	docID, size, err := hashFile(fe.AbsPath)
	if err != nil {
		r.err = err
		return r
	}
	if rt.claim(docID, fe.RelPath) {
		r.dedupDoc = true
		return r
	}
	r.doc = evidence.Document{
		DocID:      docID,
		SourcePath: fe.RelPath,
		SourceType: sourceType(fe.RelPath),
		Size:       size,
		ModTime:    fe.ModTime,
		Queue:      fe.Queue,
	}
	if p.Opts.MaxFileSize > 0 && size > p.Opts.MaxFileSize {
		rt.noteDone()
		return r
	}
	parsed, chunks, err := p.parseChunk(ctx, fe, r.doc)
	if err != nil {
		rt.forget(docID)
		r.err = err
		return r
	}
	r.doc.ParserID = parsed.ParserID
	r.parsed = true
	r.chunks = chunks
	rt.commitChunks(docID, chunkIDs(chunks))
	return r
}

func (p *Pipeline) parseChunk(ctx context.Context, fe fileEntry, doc evidence.Document) (ParsedDoc, []evidence.Chunk, error) {
	parsed, err := p.parseFile(ctx, fe)
	if err != nil {
		return ParsedDoc{}, nil, err
	}
	chunks, err := DefaultChunker{}.Chunk(doc, parsed)
	return parsed, chunks, err
}

func (p *Pipeline) parseFile(ctx context.Context, fe fileEntry) (ParsedDoc, error) {
	if fe.Queue == evidence.QueueSlow {
		return parseSlow(ctx, fe.AbsPath)
	}
	f, err := platform.OpenShared(ioPath(fe.AbsPath))
	if err != nil {
		return ParsedDoc{}, err
	}
	defer f.Close()
	return parseOpened(fe.AbsPath, f)
}

func (p *Pipeline) finish(ctx context.Context, rt *runtimeState, files []fileEntry, loops []string, results []itemResult) (Summary, error) {
	var acc error
	sum := Summary{Walked: len(files), SymlinkLoops: append([]string(nil), loops...)}
	var chunks []evidence.Chunk
	for _, r := range results {
		applyResult(&sum, r, &acc)
		chunks = append(chunks, r.chunks...)
	}
	sort.Slice(chunks, func(i, j int) bool { return chunks[i].ChunkID < chunks[j].ChunkID })
	docs, parsed, dedup := rt.snapshot()
	sum.Documents = len(docs)
	sum.Parsed = parsed
	sum.DocDedupHits = dedup
	sum.SourcePaths = sourcePathMap(docs)
	if err := p.Store.BeginBulk(ctx); err != nil {
		acc = errors.Join(acc, err)
	}
	vecs, hits, err := p.embedChunks(ctx, chunks)
	acc = errors.Join(acc, err)
	sum.EmbedDedupHits = hits
	if err == nil && len(chunks) > 0 {
		acc = errors.Join(acc, p.Store.UpsertChunks(ctx, chunks, vecs))
	}
	acc = errors.Join(acc, p.Store.EndBulk(ctx))
	sum.Chunks = len(chunks)
	sum.ChunkIDs = chunkIDs(chunks)
	sort.Slice(sum.Failed, func(i, j int) bool { return sum.Failed[i].Path < sum.Failed[j].Path })
	sort.Slice(sum.Deferred, func(i, j int) bool { return sum.Deferred[i].Path < sum.Deferred[j].Path })
	sort.Strings(sum.SymlinkLoops)
	sort.Strings(sum.ChunkIDs)
	return sum, acc
}

func applyResult(sum *Summary, r itemResult, acc *error) {
	switch {
	case r.deferred:
		sum.Deferred = append(sum.Deferred, Deferred{Path: r.entry.RelPath, Reason: r.reason})
	case r.err != nil:
		sum.Failed = append(sum.Failed, Failure{Path: r.entry.RelPath, Reason: failReason(r.err)})
		*acc = errors.Join(*acc, r.err)
	}
}

func failReason(err error) string {
	if errors.Is(err, platform.ErrLocked) {
		return "locked"
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

func sourcePathMap(docs map[string]DocState) map[string][]string {
	out := make(map[string][]string, len(docs))
	keys := make([]string, 0, len(docs))
	for k := range docs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out[k] = append([]string(nil), docs[k].SourcePaths...)
	}
	return out
}

func chunkIDs(chunks []evidence.Chunk) []string {
	ids := make([]string, len(chunks))
	for i, c := range chunks {
		ids[i] = c.ChunkID
	}
	return ids
}

func (p *Pipeline) embedChunks(ctx context.Context, chunks []evidence.Chunk) ([][]float32, int, error) {
	order, texts, hits := uniqueEmbedInputs(chunks)
	cache := make(map[string][]float32, len(order))
	for start := 0; start < len(order); start += p.Opts.EmbedBatch {
		end := start + p.Opts.EmbedBatch
		if end > len(order) {
			end = len(order)
		}
		got, err := p.Embedder.Embed(ctx, texts[start:end])
		if err != nil {
			return nil, hits, err
		}
		for i, cid := range order[start:end] {
			cache[cid] = got[i]
		}
	}
	vecs := make([][]float32, len(chunks))
	for i, ch := range chunks {
		vecs[i] = cache[ch.ContentID]
	}
	return vecs, hits, nil
}

func uniqueEmbedInputs(chunks []evidence.Chunk) ([]string, []string, int) {
	seen := make(map[string]struct{}, len(chunks))
	order := make([]string, 0, len(chunks))
	texts := make([]string, 0, len(chunks))
	hits := 0
	for _, ch := range chunks {
		if _, ok := seen[ch.ContentID]; ok {
			hits++
			continue
		}
		seen[ch.ContentID] = struct{}{}
		order = append(order, ch.ContentID)
		texts = append(texts, ch.Text)
	}
	return order, texts, hits
}
