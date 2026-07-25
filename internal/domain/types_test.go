package domain

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEventSchemaVersionConstant(t *testing.T) {
	if EventSchemaVersion != "sepia-event-v1" {
		t.Fatalf("unexpected schema version: %s", EventSchemaVersion)
	}
	if ReceiptSchemaVersion != "sepia-receipt-v1" {
		t.Fatalf("unexpected receipt version: %s", ReceiptSchemaVersion)
	}
}

func TestIntegrityStateValues(t *testing.T) {
	cases := []struct {
		state IntegrityState
		want  string
	}{
		{IntegrityUnknown, "unknown"},
		{IntegrityVerified, "verified"},
		{IntegrityPartial, "partial_verified"},
		{IntegrityCorrupt, "corrupted"},
	}
	for _, c := range cases {
		if string(c.state) != c.want {
			t.Fatalf("expected %s, got %s", c.want, c.state)
		}
	}
	unique := map[string]bool{}
	for _, c := range cases {
		if unique[string(c.state)] {
			t.Fatalf("duplicate state %s", c.state)
		}
		unique[string(c.state)] = true
	}
}

func TestTrustStateValues(t *testing.T) {
	cases := []TrustState{TrustUnknown, TrustTOFUNew, TrustTOFUTrusted, TrustTOFUConflict}
	for _, state := range cases {
		if state == "" {
			t.Fatal("trust state must not be empty")
		}
	}
	unique := map[string]bool{}
	for _, state := range cases {
		if unique[string(state)] {
			t.Fatalf("duplicate trust state %s", state)
		}
		unique[string(state)] = true
	}
}

func TestJobStateHappyPath(t *testing.T) {
	happy := []JobState{JobCreated, JobPreflight, JobValidating, JobInventory, JobParsing, JobNormalizing, JobFiltering, JobEncoding, JobCorrelating, JobExporting, JobComplete}
	for i, state := range happy[:len(happy)-1] {
		if string(state) == "" {
			t.Fatalf("job state at index %d is empty", i)
		}
	}
	if JobCreated != "CREATED" || JobComplete != "COMPLETE" {
		t.Fatal("job state string values changed")
	}
}

func TestJobStateTerminalValues(t *testing.T) {
	terminal := []JobState{JobComplete, JobPaused, JobCancelledSafe, JobFailedRecoverable, JobFailedFatal, JobQuarantined}
	for _, state := range terminal {
		if state == "" {
			t.Fatal("terminal job state must not be empty")
		}
	}
}

func TestEventRecordJSONRoundTrip(t *testing.T) {
	now := time.Date(2026, 7, 24, 19, 7, 18, 0, time.UTC)
	e := EventRecord{
		SchemaVersion: EventSchemaVersion, EventID: "EVT-001", BundleID: "BNDL", HostID: "HOST-A",
		TimestampUTC: &now, Description: "test event", SourceSHA256: "abc", ParserID: "test",
		VerificationState: string(IntegrityVerified), ParserVersion: "1",
	}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var restored EventRecord
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.EventID != "EVT-001" {
		t.Fatalf("expected EVT-001, got %s", restored.EventID)
	}
	if restored.TimestampUTC == nil || !restored.TimestampUTC.Equal(now) {
		t.Fatal("timestamp round trip failed")
	}
}

func TestArtifactRecordDefaults(t *testing.T) {
	var a ArtifactRecord
	if a.Status != "" || a.VerificationState != "" {
		t.Fatal("zero value fields should be empty")
	}
	a.Status = "collected"
	a.VerificationState = "verified"
	data, _ := json.Marshal(a)
	var restored ArtifactRecord
	json.Unmarshal(data, &restored)
	if restored.Status != "collected" || restored.VerificationState != "verified" {
		t.Fatal("round trip failed")
	}
}

func TestReceiptRecordHasSchemaVersion(t *testing.T) {
	r := ReceiptRecord{ReceiptID: "R-001", JobID: "JOB-1", Stage: "parsing", Status: "committed"}
	if r.SchemaVersion == "" {
		r.SchemaVersion = ReceiptSchemaVersion
	}
	if r.SchemaVersion != "sepia-receipt-v1" {
		t.Fatalf("unexpected schema: %s", r.SchemaVersion)
	}
}

func TestFilterDecisionNonEmptyIDs(t *testing.T) {
	d := FilterDecision{EventID: "EVT-001", Selected: true, ReasonCodes: []string{"rule-match"}}
	if d.EventID == "" {
		t.Fatal("event ID must not be empty")
	}
	if len(d.ReasonCodes) == 0 {
		t.Fatal("reason codes must not be empty")
	}
}

func TestEpisodeRecordDeterministicScoreBounds(t *testing.T) {
	e := EpisodeRecord{EpisodeID: "EP-001", DeterministicScore: 0.75}
	if e.DeterministicScore < 0 || e.DeterministicScore > 1 {
		t.Fatal("score out of [0,1]")
	}
}

func TestInsightRecordFields(t *testing.T) {
	i := InsightRecord{InsightID: "INS-001", Severity: "high", Confidence: 0.85, Status: "open"}
	if i.InsightID != "INS-001" || i.Severity != "high" || i.Status != "open" {
		t.Fatal("field mismatch")
	}
}

func TestEnrichmentRecordStatusValues(t *testing.T) {
	e := EnrichmentRecord{EventID: "EVT-001", Status: "completed"}
	data, _ := json.Marshal(e)
	var restored EnrichmentRecord
	json.Unmarshal(data, &restored)
	if restored.Status != "completed" || restored.EventID != "EVT-001" {
		t.Fatal("round trip failed")
	}
}

func TestRawReferenceOptionalFields(t *testing.T) {
	r := RawReference{ArtifactID: "ART-001"}
	if r.Line != 0 || r.Offset != 0 {
		t.Fatal("optional fields should be zero")
	}
	r.Line = 42
	if r.Line != 42 {
		t.Fatal("line assignment failed")
	}
}
