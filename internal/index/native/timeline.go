package native

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/armorking/sepia/internal/evidence"
)

type TimelineQuery struct {
	From, To  *time.Time
	Types     []string
	Entities  []string
	DocIDs    []string
	MinConf   float64
	Order     string
	Limit     int
	Offset    int
}

func (s *Store) PutEvents(ctx context.Context, events []evidence.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return errors.New("native: not open")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	ins, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO timeline_events(
		event_id, doc_id, chunk_id, event_date_start, event_date_end,
		date_precision, tz_source, event_type, event_summary, evidence_text, confidence, provenance
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer ins.Close()
	insEnt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO timeline_event_entities(event_id, entity_norm, event_date_start) VALUES (?,?,?)`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer insEnt.Close()
	for _, ev := range events {
		prov, err := json.Marshal(ev.Provenance)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		var end any
		if ev.DateEnd != nil {
			end = ev.DateEnd.UTC().Unix()
		}
		start := ev.DateStart.UTC().Unix()
		if _, err := ins.ExecContext(ctx, ev.EventID, ev.DocID, ev.ChunkID, start, end,
			ev.Precision, ev.TZSource, ev.EventType, ev.Summary, ev.Evidence, ev.Confidence, string(prov)); err != nil {
			_ = tx.Rollback()
			return err
		}
		for _, ent := range ev.Entities {
			norm := ent.Norm
			if norm == "" {
				norm = ent.Value
			}
			if _, err := insEnt.ExecContext(ctx, ev.EventID, norm, start); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) QueryEvents(ctx context.Context, q TimelineQuery) ([]evidence.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil, errors.New("native: not open")
	}
	if q.Limit <= 0 {
		q.Limit = 100
	}
	order := "ASC"
	if strings.EqualFold(q.Order, "desc") {
		order = "DESC"
	}
	sqlq := `SELECT event_id, doc_id, chunk_id, event_date_start, event_date_end,
		date_precision, tz_source, event_type, event_summary, evidence_text, confidence, provenance
		FROM timeline_events WHERE confidence >= ?`
	args := []any{q.MinConf}
	if q.From != nil {
		sqlq += ` AND event_date_start >= ?`
		args = append(args, q.From.UTC().Unix())
	}
	if q.To != nil {
		sqlq += ` AND event_date_start <= ?`
		args = append(args, q.To.UTC().Unix())
	}
	if len(q.Types) == 1 {
		sqlq += ` AND event_type = ?`
		args = append(args, q.Types[0])
	}
	if len(q.DocIDs) == 1 {
		sqlq += ` AND doc_id = ?`
		args = append(args, q.DocIDs[0])
	}
	if len(q.Entities) == 1 {
		sqlq += ` AND event_id IN (SELECT event_id FROM timeline_event_entities WHERE entity_norm = ?)`
		args = append(args, q.Entities[0])
	}
	sqlq += ` ORDER BY event_date_start ` + order + `, event_id LIMIT ? OFFSET ?`
	args = append(args, q.Limit, q.Offset)
	rows, err := s.db.QueryContext(ctx, sqlq, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []evidence.Event
	for rows.Next() {
		var ev evidence.Event
		var start int64
		var end sql.NullInt64
		var prov string
		if err := rows.Scan(&ev.EventID, &ev.DocID, &ev.ChunkID, &start, &end,
			&ev.Precision, &ev.TZSource, &ev.EventType, &ev.Summary, &ev.Evidence, &ev.Confidence, &prov); err != nil {
			return nil, err
		}
		ev.DateStart = time.Unix(start, 0).UTC()
		if end.Valid {
			t := time.Unix(end.Int64, 0).UTC()
			ev.DateEnd = &t
		}
		_ = json.Unmarshal([]byte(prov), &ev.Provenance)
		out = append(out, ev)
	}
	return out, rows.Err()
}
