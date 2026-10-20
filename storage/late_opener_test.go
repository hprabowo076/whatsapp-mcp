package storage

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// IsLateCustomerOpener: the phone's auto-greeting stored before a late-decrypted customer message must still let
// that customer message reach the webhook; a chat CS opened must not.
func TestIsLateCustomerOpener(t *testing.T) {
	db, store := setupTestDB(t)
	defer db.Close()

	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format("2006-01-02 15:04:05") }
	sent := now.Truncate(time.Second).Add(-5 * time.Second).Unix()
	insert := func(id, chat string, fromMe bool, ts int64, stored string) {
		t.Helper()
		if _, err := db.Exec(`INSERT OR IGNORE INTO chats (jid, push_name, contact_name, last_message_time, is_group)
			VALUES (?, 'T', 'T', ?, 0)`, chat, ts); err != nil {
			t.Fatalf("chat %s: %v", chat, err)
		}
		if _, err := db.Exec(`INSERT INTO messages (id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type, created_at)
			VALUES (?, ?, ?, 'x', ?, ?, 'text', ?)`, id, chat, chat, ts, fromMe, stored); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	check := func(name, chat, id string, want bool) {
		t.Helper()
		got, err := store.IsLateCustomerOpener(context.Background(), chat, id, 10*time.Minute, now)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != want {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}

	// 10-17: greeting and customer share the second; the greeting was stored first.
	insert("g1", "c1@s.whatsapp.net", true, sent, at(-3*time.Second))
	insert("m1", "c1@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("same-second tie, greeting stored first", "c1@s.whatsapp.net", "m1", true)

	// 10-19: the customer sent a second earlier than the greeting.
	insert("g2", "c2@s.whatsapp.net", true, sent+1, at(-3*time.Second))
	insert("m2", "c2@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("customer sent first", "c2@s.whatsapp.net", "m2", true)

	// CS opened the chat (sent 30 s before the customer's reply): not a lead.
	insert("g3", "c3@s.whatsapp.net", true, sent-30, at(-40*time.Second))
	insert("m3", "c3@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("CS opened the chat", "c3@s.whatsapp.net", "m3", false)

	// Only the FIRST inbound message: a second one never fires.
	insert("m4", "c2@s.whatsapp.net", false, sent+5, at(0))
	check("second inbound message", "c2@s.whatsapp.net", "m4", false)

	// Two customer messages, both sent before the greeting: only the first one may fire.
	insert("g8", "c8@s.whatsapp.net", true, sent+2, at(-3*time.Second))
	insert("m8a", "c8@s.whatsapp.net", false, sent, at(-2*time.Second))
	insert("m8b", "c8@s.whatsapp.net", false, sent+1, at(-1*time.Second))
	check("second inbound, both before the greeting", "c8@s.whatsapp.net", "m8b", false)

	// An outbound stored long ago (an old chat / history sync), even with a later send time: not this race.
	insert("g5", "c5@s.whatsapp.net", true, sent+1, at(-2*time.Hour))
	insert("m5", "c5@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("outbound stored outside the window", "c5@s.whatsapp.net", "m5", false)

	// No outbound at all: IsFirstMessageInChat already covers it.
	insert("m6", "c6@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("no outbound", "c6@s.whatsapp.net", "m6", false)

	// The inbound row itself stored outside the window (a later re-save of an old message): never.
	insert("g7", "c7@s.whatsapp.net", true, sent+1, at(-3*time.Second))
	insert("m7", "c7@s.whatsapp.net", false, sent, at(-1*time.Hour))
	check("inbound stored outside the window", "c7@s.whatsapp.net", "m7", false)

	// An outbound id passed in: never.
	check("outbound id", "c1@s.whatsapp.net", "g1", false)

	// 10-19 12:00 (…5806): the greeting is stamped BEFORE the customer's message — 1 s live, up to 5 s seen.
	insert("g9", "c9@s.whatsapp.net", true, sent-1, at(-3*time.Second))
	insert("m9", "c9@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("greeting sent 1 s before the customer", "c9@s.whatsapp.net", "m9", true)

	insert("g10", "c10@s.whatsapp.net", true, sent-10, at(-3*time.Second))
	insert("m10", "c10@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("greeting sent exactly greetingLeadTolerance before", "c10@s.whatsapp.net", "m10", true)

	insert("g11", "c11@s.whatsapp.net", true, sent-11, at(-3*time.Second))
	insert("m11", "c11@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("outbound sent 11 s before: CS opened it", "c11@s.whatsapp.net", "m11", false)

	// Size cap: a multi-part greeting up to lateOpenerMaxRows rows in total still counts; one more row does not.
	for i := 0; i < lateOpenerMaxRows-1; i++ {
		insert(fmt.Sprintf("g12-%d", i), "c12@s.whatsapp.net", true, sent, at(-3*time.Second))
	}
	insert("m12", "c12@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("chat of exactly lateOpenerMaxRows rows", "c12@s.whatsapp.net", "m12", true)
	for i := 0; i < lateOpenerMaxRows; i++ {
		insert(fmt.Sprintf("g13-%d", i), "c13@s.whatsapp.net", true, sent, at(-3*time.Second))
	}
	insert("m13", "c13@s.whatsapp.net", false, sent, at(-1*time.Second))
	check("chat of lateOpenerMaxRows+1 rows", "c13@s.whatsapp.net", "m13", false)
}

// The window is measured from the caller's `now`, not SQLite's clock: a replay can judge a past message as of the
// moment it was stored.
func TestIsLateCustomerOpenerUsesCallerNow(t *testing.T) {
	db, store := setupTestDB(t)
	defer db.Close()
	past := time.Date(2026, 10, 19, 5, 0, 33, 0, time.UTC)
	stored := past.Format("2006-01-02 15:04:05")
	for _, q := range []string{
		`INSERT INTO chats (jid, push_name, contact_name, last_message_time, is_group) VALUES ('p@s.whatsapp.net','T','T',0,0)`,
		fmt.Sprintf(`INSERT INTO messages (id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type, created_at)
			VALUES ('pg','p@s.whatsapp.net','p@s.whatsapp.net','x',%d,1,'text','%s')`, past.Unix()-1, stored),
		fmt.Sprintf(`INSERT INTO messages (id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type, created_at)
			VALUES ('pm','p@s.whatsapp.net','p@s.whatsapp.net','x',%d,0,'text','%s')`, past.Unix(), stored),
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name string
		now  time.Time
		want bool
	}{
		{"as of storage time", past.Add(time.Second), true},
		{"a day later", past.Add(24 * time.Hour), false},
	} {
		got, err := store.IsLateCustomerOpener(context.Background(), "p@s.whatsapp.net", "pm", 10*time.Minute, c.now)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestIsFirstMessageInChat(t *testing.T) {
	db, store := setupTestDB(t)
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO chats (jid, push_name, contact_name, last_message_time, is_group) VALUES ('f@s.whatsapp.net','T','T',0,0)`); err != nil {
		t.Fatal(err)
	}
	for n, want := range map[int]bool{1: true, 2: false, 5: false} {
		if _, err := db.Exec(`DELETE FROM messages`); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < n; i++ {
			if _, err := db.Exec(`INSERT INTO messages (id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type)
				VALUES (?, 'f@s.whatsapp.net', 'f@s.whatsapp.net', 'x', ?, 0, 'text')`, fmt.Sprintf("f%d", i), i); err != nil {
				t.Fatal(err)
			}
		}
		got, err := store.IsFirstMessageInChat(context.Background(), "f@s.whatsapp.net")
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%d rows: got %v, want %v", n, got, want)
		}
	}
}
