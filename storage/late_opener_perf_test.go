package storage

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Both webhook checks run on whatsmeow's event goroutine for every message, so their cost must not grow with the
// chat. On 2026-10-20 an unbounded count over status@broadcast (152k rows) took ~45 s per message on prod and
// stalled event handling for up to 30 min. Measured on this 200k-row fixture (in-memory, warm): unbounded
// IsFirst 23 ms, #46's late query 408 ms; bounded both ~40 µs. The 2 ms limit sits ~50x above the bounded cost
// and ~11x below the cheaper unbounded one: dropping either LIMIT fails this test.
func TestWebhookChecksAreBoundedOnAHugeChat(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 200k rows")
	}
	db, store := setupTestDB(t)
	defer db.Close()
	const chat = "status@broadcast"
	if _, err := db.Exec(`INSERT INTO chats (jid, push_name, contact_name, last_message_time, is_group) VALUES (?, 'T', 'T', 0, 0)`, chat); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	ins, err := tx.Prepare(`INSERT INTO messages (id, chat_jid, sender_jid, text, timestamp, is_from_me, message_type, created_at)
		VALUES (?, ?, 's', 'x', ?, ?, 'image', ?)`)
	if err != nil {
		t.Fatal(err)
	}
	stored := time.Now().UTC().Format("2006-01-02 15:04:05")
	for i := 0; i < 200000; i++ {
		if _, err := ins.Exec(fmt.Sprintf("s%d", i), chat, 1792000000+i, i%500 == 0, stored); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	const limit = 2 * time.Millisecond
	bestOf5 := func(f func() error) time.Duration {
		best := time.Hour
		for r := 0; r < 5; r++ {
			start := time.Now()
			if err := f(); err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); d < best {
				best = d
			}
		}
		return best
	}
	if d := bestOf5(func() error { _, err := store.IsFirstMessageInChat(ctx, chat); return err }); d > limit {
		t.Errorf("IsFirstMessageInChat on a 200k-row chat took %v (limit %v)", d, limit)
	}
	if d := bestOf5(func() error {
		_, err := store.IsLateCustomerOpener(ctx, chat, "s199999", 10*time.Minute, time.Now())
		return err
	}); d > limit {
		t.Errorf("IsLateCustomerOpener on a 200k-row chat took %v (limit %v)", d, limit)
	}
}

// Both size probes must be answered from idx_chat_timestamp alone (no table rows), or the bound is only on rows
// returned, not rows read.
func TestWebhookProbesAreIndexOnly(t *testing.T) {
	db, _ := setupTestDB(t)
	defer db.Close()
	for q, args := range map[string][]any{firstMessageProbe: {"x"}, chatSizeProbe: {"x", 9}} {
		rows, err := db.Query("EXPLAIN QUERY PLAN "+q, args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan string
		for rows.Next() {
			var id, parent, notused int
			var detail string
			if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
				t.Fatal(err)
			}
			plan += detail + "\n"
		}
		rows.Close()
		if !strings.Contains(plan, "USING COVERING INDEX idx_chat_timestamp") {
			t.Errorf("%s\nplan:\n%s", q, plan)
		}
	}
}
