package ingest

import (
	"strings"

	"github.com/armorking/sepia/internal/evidence"
)

const (
	targetMinTokens = 200
	targetMaxTokens = 400
	hardCapTokens   = 512
	longLineLimit   = 8 * 1024
	truncMarker     = "<<<TRUNCATED>>>"
	tableContextN   = 5
)

type prepared struct {
	text  string
	start int64
	end   int64
	trunc bool
}

func (DefaultChunker) Chunk(doc evidence.Document, parsed ParsedDoc) ([]evidence.Chunk, error) {
	var out []evidence.Chunk
	ord := 0
	for _, sec := range parsed.Sections {
		var part []evidence.Chunk
		if sec.Kind == "table" {
			part = chunkTable(doc, sec, &ord)
		} else {
			part = packSection(doc, sec, &ord)
		}
		out = append(out, part...)
	}
	return out, nil
}

func packSection(doc evidence.Document, sec Section, ord *int) []evidence.Chunk {
	pk := packer{doc: doc, sec: sec, ord: ord}
	for _, b := range sec.Blocks {
		pb, ok := prepareBlock(b.Text, b.ByteStart, b.ByteEnd)
		if !ok {
			continue
		}
		pk.add(pb)
	}
	pk.flush()
	return pk.out
}

func chunkTable(doc evidence.Document, sec Section, ord *int) []evidence.Chunk {
	var rows []prepared
	for _, b := range sec.Blocks {
		pb, ok := prepareBlock(b.Text, b.ByteStart, b.ByteEnd)
		if ok {
			rows = append(rows, pb)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	var out []evidence.Chunk
	out = append(out, emitContext(doc, sec, rows, ord))
	for _, row := range rows {
		*ord++
		out = append(out, buildChunk(doc, pageOf(sec), *ord, sectionName(sec, row.trunc), row.text, row.start, row.end))
	}
	return out
}

func emitContext(doc evidence.Document, sec Section, rows []prepared, ord *int) evidence.Chunk {
	parts := make([]string, 0, tableContextN+1)
	if sec.Header != "" {
		parts = append(parts, sec.Header)
	}
	extra := rows
	if len(rows) > 0 && sec.Header != "" && rows[0].text == sec.Header {
		extra = rows[1:]
	}
	n := tableContextN
	if n > len(extra) {
		n = len(extra)
	}
	for i := 0; i < n; i++ {
		parts = append(parts, extra[i].text)
	}
	text := strings.Join(parts, "\n")
	start, end := rows[0].start, rows[len(rows)-1].end
	if n > 0 && len(extra) > 0 {
		end = extra[n-1].end
	}
	*ord++
	return buildChunk(doc, pageOf(sec), *ord, sectionName(sec, false), text, start, end)
}

type packer struct {
	doc   evidence.Document
	sec   Section
	ord   *int
	out   []evidence.Chunk
	buf   []string
	start int64
	end   int64
	toks  int
	trunc bool
}

func (p *packer) add(pb prepared) {
	n := tokenCount(pb.text)
	if len(p.buf) > 0 && shouldFlush(p.toks, n) {
		p.flush()
	}
	if len(p.buf) == 0 {
		p.start = pb.start
	}
	p.buf = append(p.buf, pb.text)
	p.end = pb.end
	p.toks += n
	p.trunc = p.trunc || pb.trunc
	if p.toks >= targetMaxTokens {
		p.flush()
	}
}

func shouldFlush(toks, next int) bool {
	if toks+next > hardCapTokens {
		return true
	}
	return toks >= targetMinTokens && toks+next > targetMaxTokens
}

func (p *packer) flush() {
	if len(p.buf) == 0 {
		return
	}
	text := strings.Join(p.buf, "\n")
	p.buf = nil
	p.toks = 0
	trunc := p.trunc
	p.trunc = false
	if strings.TrimSpace(text) == "" {
		return
	}
	*p.ord++
	p.out = append(p.out, buildChunk(p.doc, pageOf(p.sec), *p.ord, sectionName(p.sec, trunc), text, p.start, p.end))
}

func prepareBlock(text string, start, end int64) (prepared, bool) {
	trunc := false
	if len(text) > longLineLimit {
		text = text[:longLineLimit] + "\n" + truncMarker
		trunc = true
	}
	if strings.TrimSpace(text) == "" {
		return prepared{}, false
	}
	if tokenCount(text) > hardCapTokens {
		text = firstTokens(text, hardCapTokens) + "\n" + truncMarker
		trunc = true
	}
	return prepared{text: text, start: start, end: end, trunc: trunc}, true
}

func buildChunk(doc evidence.Document, page, ord int, section, text string, start, end int64) evidence.Chunk {
	norm := evidence.NormalizeText(text)
	return evidence.Chunk{
		ChunkID:   evidence.ChunkID(doc.DocID, page, ord),
		DocID:     doc.DocID,
		ContentID: evidence.ContentID(norm),
		Ordinal:   ord,
		Page:      page,
		Section:   section,
		ByteStart: start,
		ByteEnd:   end,
		Text:      text,
	}
}

func sectionName(sec Section, trunc bool) string {
	name := sec.Title
	if !trunc {
		return name
	}
	if name == "" {
		return "truncated"
	}
	return name + "|truncated"
}

func pageOf(sec Section) int {
	if sec.Page <= 0 {
		return 1
	}
	return sec.Page
}

func tokenCount(s string) int {
	return len(strings.Fields(s))
}

func firstTokens(s string, n int) string {
	fields := strings.Fields(s)
	if len(fields) <= n {
		return s
	}
	return strings.Join(fields[:n], " ")
}
