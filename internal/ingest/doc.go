// Package ingest walks a collection, routes files into hot/structural/slow
// queues, deduplicates by doc_id and content_id, and emits chunks.
package ingest
