package timeline

const SchemaSQL = `
CREATE TABLE IF NOT EXISTS timeline_events (
  event_id TEXT PRIMARY KEY,
  doc_id TEXT NOT NULL,
  chunk_id TEXT NOT NULL,
  event_date_start INTEGER NOT NULL,
  event_date_end INTEGER,
  date_precision TEXT NOT NULL,
  tz_source TEXT NOT NULL,
  event_type TEXT NOT NULL,
  event_summary TEXT,
  evidence_text TEXT,
  confidence REAL NOT NULL
);
CREATE TABLE IF NOT EXISTS timeline_event_entities (
  event_id TEXT NOT NULL,
  entity_norm TEXT NOT NULL,
  event_date_start INTEGER NOT NULL
);
CREATE INDEX idx_ev_start ON timeline_events(event_date_start);
CREATE INDEX idx_ev_type ON timeline_events(event_type, event_date_start);
CREATE INDEX idx_ev_doc ON timeline_events(doc_id);
CREATE INDEX idx_ev_entity ON timeline_event_entities(entity_norm, event_date_start);
`
