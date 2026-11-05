package storage

import (
	"database/sql"
	"encoding/json"
	"testing"
	"time"
)

var testRef = &ReferralInfo{CtwaClid: "clid-test", SourceID: "src-test", SourceType: "ad", Headline: "Headline Test"}

func refMsg(t *testing.T, db *sql.DB, id string, ref *ReferralInfo) Message {
	t.Helper()
	if _, err := db.Exec(`INSERT OR IGNORE INTO chats (jid, push_name, contact_name, last_message_time, is_group)
		VALUES ('100@s.whatsapp.net', 'T', 'T', 1, 0)`); err != nil {
		t.Fatal(err)
	}
	return Message{ID: id, ChatJID: "100@s.whatsapp.net", SenderJID: "100@s.whatsapp.net", Text: "hi",
		Timestamp: time.Unix(1700000000, 0), MessageType: "text", Referral: ref}
}

// raw returns the stored referral column; Valid=false means SQL NULL.
func raw(t *testing.T, db *sql.DB, id string) sql.NullString {
	t.Helper()
	var s sql.NullString
	if err := db.QueryRow("SELECT referral FROM messages WHERE id = ?", id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func wantRef(t *testing.T, got sql.NullString) {
	t.Helper()
	if !got.Valid {
		t.Fatal("referral is NULL, want stored JSON")
	}
	var r ReferralInfo
	if err := json.Unmarshal([]byte(got.String), &r); err != nil {
		t.Fatal(err)
	}
	if r != *testRef {
		t.Fatalf("round trip = %+v, want %+v", r, *testRef)
	}
}

func TestSaveMessagePersistsReferral(t *testing.T) {
	db, s := setupTestDB(t)
	defer db.Close()
	if err := s.SaveMessage(refMsg(t, db, "m1", testRef)); err != nil {
		t.Fatal(err)
	}
	got := raw(t, db, "m1")
	wantRef(t, got)
	if got.String != `{"ctwa_clid":"clid-test","source_id":"src-test","source_type":"ad","headline":"Headline Test"}` {
		t.Fatalf("contract JSON (omitempty keys) drifted: %s", got.String)
	}
}

func TestSaveWithoutReferralIsNull(t *testing.T) {
	db, s := setupTestDB(t)
	defer db.Close()
	if err := s.SaveMessage(refMsg(t, db, "m1", nil)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveBulk([]Message{refMsg(t, db, "m2", nil)}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"m1", "m2"} {
		if raw(t, db, id).Valid {
			t.Fatalf("%s: want SQL NULL", id)
		}
		var typ string
		db.QueryRow("SELECT typeof(referral) FROM messages WHERE id = ?", id).Scan(&typ)
		if typ != "null" {
			t.Fatalf("%s: typeof = %s, want null (never the string 'null')", id, typ)
		}
	}
}

func TestSaveBulkPersistsReferral(t *testing.T) {
	db, s := setupTestDB(t)
	defer db.Close()
	if err := s.SaveBulk([]Message{refMsg(t, db, "m1", testRef), refMsg(t, db, "m2", nil)}); err != nil {
		t.Fatal(err)
	}
	wantRef(t, raw(t, db, "m1"))
	if raw(t, db, "m2").Valid {
		t.Fatal("m2 must stay NULL")
	}
}

func TestResaveWithoutReferralKeepsIt(t *testing.T) {
	db, s := setupTestDB(t)
	defer db.Close()
	if err := s.SaveMessage(refMsg(t, db, "m1", testRef)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveMessage(refMsg(t, db, "m1", nil)); err != nil {
		t.Fatal(err)
	}
	wantRef(t, raw(t, db, "m1"))
	if err := s.SaveBulk([]Message{refMsg(t, db, "m1", nil)}); err != nil {
		t.Fatal(err)
	}
	wantRef(t, raw(t, db, "m1"))
}
