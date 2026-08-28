package ingest

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
)

var (
	errInvalidPDF       = errors.New("ingest: invalid pdf")
	errNoStructuredText = errors.New("ingest: no structured text")
	errNilStore         = errors.New("ingest: nil store")
	errNilEmbedder      = errors.New("ingest: nil embedder")
)

type readerParser func(io.Reader) (ParsedDoc, error)

var extParsers = map[string]readerParser{
	".txt":      parseText,
	".log":      parseText,
	".json":     parseText,
	".jsonl":    parseText,
	".eml":      parseText,
	".evtx":     parseText,
	".md":       parseMarkdown,
	".markdown": parseMarkdown,
	".html":     parseHTML,
	".htm":      parseHTML,
	".csv":      parseCSV,
	".tsv":      parseTSV,
	".docx":     parseDocx,
	".xlsx":     parseXlsx,
	".pptx":     parsePptx,
	".odt":      parseDocx,
	".ods":      parseXlsx,
	".odp":      parsePptx,
	".pdf":      parsePDF,
	".mbox":     parseMbox,
	".doc":      parseLegacyOffice,
	".xls":      parseLegacyOffice,
	".ppt":      parseLegacyOffice,
}

var slowItemHook func(context.Context, string) error

func parseOpened(path string, r io.Reader) (ParsedDoc, error) {
	ext := strings.ToLower(filepath.Ext(path))
	fn := extParsers[ext]
	if fn == nil {
		return parseText(r)
	}
	return fn(r)
}

func parseSlow(ctx context.Context, path string) (ParsedDoc, error) {
	if h := slowItemHook; h != nil {
		if err := h(ctx, path); err != nil {
			return ParsedDoc{}, err
		}
	}
	return ParsedDoc{ParserID: "slow-meta"}, nil
}

func parseText(r io.Reader) (ParsedDoc, error) {
	blocks, err := readBlocks(r)
	return ParsedDoc{ParserID: "hot-text", Sections: []Section{{Page: 1, Kind: "text", Blocks: blocks}}}, err
}

func parseMarkdown(r io.Reader) (ParsedDoc, error) {
	blocks, err := readBlocks(r)
	return ParsedDoc{ParserID: "hot-md", Sections: splitMarkdownSections(blocks)}, err
}

func parseHTML(r io.Reader) (ParsedDoc, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return ParsedDoc{}, err
	}
	pd, err := parseMarkdown(strings.NewReader(stripXMLTags(string(data))))
	if err != nil {
		return pd, err
	}
	pd.ParserID = "hot-html"
	return pd, nil
}

func parseCSV(r io.Reader) (ParsedDoc, error) {
	return parseTable(r, "hot-csv")
}

func parseTSV(r io.Reader) (ParsedDoc, error) {
	return parseTable(r, "hot-tsv")
}

func parseTable(r io.Reader, parserID string) (ParsedDoc, error) {
	blocks, err := readBlocks(r)
	header := ""
	if len(blocks) > 0 {
		header = blocks[0].Text
	}
	return ParsedDoc{
		ParserID: parserID,
		Sections: []Section{{Title: header, Page: 1, Kind: "table", Header: header, Blocks: blocks}},
	}, err
}

func parseLegacyOffice(io.Reader) (ParsedDoc, error) {
	return ParsedDoc{}, errNoStructuredText
}

func parseDocx(r io.Reader) (ParsedDoc, error) {
	return parseZipXML(r, []string{"word/document.xml", "content.xml"}, "struct-docx")
}

func parseXlsx(r io.Reader) (ParsedDoc, error) {
	return parseZipXML(r, []string{"xl/sharedStrings.xml", "xl/worksheets/", "content.xml"}, "struct-xlsx")
}

func parsePptx(r io.Reader) (ParsedDoc, error) {
	return parseZipXML(r, []string{"ppt/slides/", "content.xml"}, "struct-pptx")
}

func parsePDF(r io.Reader) (ParsedDoc, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return ParsedDoc{}, err
	}
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		return ParsedDoc{}, errInvalidPDF
	}
	text := extractPrintable(data)
	if strings.TrimSpace(text) == "" {
		return ParsedDoc{}, errNoStructuredText
	}
	blocks := mustBlocks(text)
	return ParsedDoc{ParserID: "struct-pdf", Sections: []Section{{Page: 1, Kind: "text", Blocks: blocks}}}, nil
}

func parseMbox(r io.Reader) (ParsedDoc, error) {
	blocks, err := readBlocks(r)
	sections := splitMbox(blocks)
	if len(sections) == 0 {
		return ParsedDoc{}, errNoStructuredText
	}
	return ParsedDoc{ParserID: "struct-mbox", Sections: sections}, err
}

func parseZipXML(r io.Reader, names []string, parserID string) (ParsedDoc, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return ParsedDoc{}, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ParsedDoc{}, err
	}
	var texts []string
	for _, f := range zr.File {
		if !zipNameMatch(f.Name, names) {
			continue
		}
		t, err := readZipText(f)
		if err != nil {
			return ParsedDoc{}, err
		}
		texts = append(texts, t)
	}
	if len(texts) == 0 {
		return ParsedDoc{}, errNoStructuredText
	}
	blocks := mustBlocks(strings.Join(texts, "\n"))
	return ParsedDoc{ParserID: parserID, Sections: []Section{{Page: 1, Kind: "text", Blocks: blocks}}}, nil
}

func zipNameMatch(name string, names []string) bool {
	name = strings.ReplaceAll(name, "\\", "/")
	for _, p := range names {
		if name == p || strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

func readZipText(f *zip.File) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	b, err := io.ReadAll(rc)
	if err != nil {
		return "", err
	}
	return stripXMLTags(string(b)), nil
}

func readBlocks(r io.Reader) ([]Block, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	var blocks []Block
	var off int64
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			n := len(line)
			text := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			blocks = append(blocks, Block{Text: text, ByteStart: off, ByteEnd: off + int64(n)})
			off += int64(n)
		}
		if errors.Is(err, io.EOF) {
			return blocks, nil
		}
		if err != nil {
			return blocks, err
		}
	}
}

func mustBlocks(s string) []Block {
	blocks, _ := readBlocks(strings.NewReader(s))
	return blocks
}

func splitMarkdownSections(blocks []Block) []Section {
	var sections []Section
	cur := Section{Page: 1, Kind: "text"}
	for _, b := range blocks {
		if title, ok := markdownHeading(b.Text); ok {
			if len(cur.Blocks) > 0 || cur.Title != "" {
				sections = append(sections, cur)
			}
			cur = Section{Title: title, Page: 1, Kind: "text", Blocks: []Block{b}}
			continue
		}
		cur.Blocks = append(cur.Blocks, b)
	}
	if len(cur.Blocks) > 0 || cur.Title != "" {
		sections = append(sections, cur)
	}
	if len(sections) == 0 {
		return []Section{{Page: 1, Kind: "text"}}
	}
	return sections
}

func markdownHeading(line string) (string, bool) {
	s := strings.TrimSpace(line)
	if s == "" || s[0] != '#' {
		return "", false
	}
	n := 0
	for n < len(s) && s[n] == '#' {
		n++
		if n > 6 {
			return "", false
		}
	}
	if n >= len(s) || (s[n] != ' ' && s[n] != '\t') {
		return "", false
	}
	return strings.TrimSpace(s[n:]), true
}

func splitMbox(blocks []Block) []Section {
	var sections []Section
	for _, b := range blocks {
		if strings.HasPrefix(b.Text, "From ") {
			title := strings.TrimSpace(strings.TrimPrefix(b.Text, "From "))
			sections = append(sections, Section{Title: title, Page: 1, Kind: "text", Blocks: []Block{b}})
			continue
		}
		if len(sections) == 0 {
			sections = append(sections, Section{Page: 1, Kind: "text"})
		}
		i := len(sections) - 1
		sections[i].Blocks = append(sections[i].Blocks, b)
	}
	return sections
}

func stripXMLTags(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	in := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '<':
			in = true
		case c == '>':
			in = false
			b.WriteByte(' ')
		case !in:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func extractPrintable(data []byte) string {
	var b strings.Builder
	run := 0
	start := 0
	flush := func(end int) {
		if run >= 4 {
			b.Write(data[start:end])
			b.WriteByte('\n')
		}
		run = 0
	}
	for i, c := range data {
		if c >= 32 && c < 127 {
			if run == 0 {
				start = i
			}
			run++
			continue
		}
		flush(i)
	}
	flush(len(data))
	return b.String()
}
