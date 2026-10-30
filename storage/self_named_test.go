package storage

import (
	"database/sql"
	"testing"
	"time"
)

func TestSelfNamedDMChatsAndSetChatPushName(t *testing.T) {
	db, store := setupTestDB(t)
	defer db.Close()

	now := time.Now()
	for _, c := range []Chat{
		{JID: "1@s.whatsapp.net", PushName: "Bani Aqiqah", LastMessageTime: now},
		{JID: "2@s.whatsapp.net", PushName: "Bani Aqiqah", LastMessageTime: now},
		{JID: "3@s.whatsapp.net", PushName: "Siti", LastMessageTime: now},
		{JID: "g@g.us", PushName: "Bani Aqiqah", IsGroup: true, LastMessageTime: now},
		{JID: "4@s.whatsapp.net", PushName: "Bani Aqiqah Jakarta", LastMessageTime: now},
	} {
		if err := store.SaveChat(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SavePushNames(map[string]string{"1@s.whatsapp.net": "Budi"}); err != nil {
		t.Fatal(err)
	}

	got, err := store.SelfNamedDMChats("Bani Aqiqah")
	if err != nil {
		t.Fatal(err)
	}
	// exact name, DMs only: not the group, not the longer name, not the other chat
	if len(got) != 2 || got["1@s.whatsapp.net"] != "Budi" || got["2@s.whatsapp.net"] != "" {
		t.Fatalf("SelfNamedDMChats = %v", got)
	}

	if ok, err := store.SetChatPushName("1@s.whatsapp.net", "Bani Aqiqah", "Budi"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := store.SetChatPushName("2@s.whatsapp.net", "Bani Aqiqah", ""); err != nil || !ok {
		t.Fatal(ok, err)
	}
	// guard: a name written meanwhile (no longer the expected one) is not overwritten
	if ok, err := store.SetChatPushName("3@s.whatsapp.net", "Bani Aqiqah", ""); err != nil || ok {
		t.Fatalf("guarded update overwrote a live name: %v %v", ok, err)
	}
	var n1 string
	var n2 sql.NullString
	db.QueryRow(`SELECT push_name FROM chats WHERE jid='1@s.whatsapp.net'`).Scan(&n1)
	db.QueryRow(`SELECT push_name FROM chats WHERE jid='2@s.whatsapp.net'`).Scan(&n2)
	if n1 != "Budi" || n2.Valid {
		t.Fatalf("after SetChatPushName: %q, %v", n1, n2)
	}

	// the fix's contract: an empty incoming push name never overwrites a stored one
	if err := store.SaveChat(Chat{JID: "3@s.whatsapp.net", PushName: "", LastMessageTime: now}); err != nil {
		t.Fatal(err)
	}
	var n3 string
	db.QueryRow(`SELECT push_name FROM chats WHERE jid='3@s.whatsapp.net'`).Scan(&n3)
	if n3 != "Siti" {
		t.Fatalf("SaveChat with empty push name overwrote it: %q", n3)
	}
}

func TestPushNameForUserMatchesDeviceForms(t *testing.T) {
	db, store := setupTestDB(t)
	defer db.Close()
	if err := store.SavePushNames(map[string]string{"77:5@lid": "Rina", "770@lid": "Not Rina"}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.PushNameForUser("77", "lid"); err != nil || got != "Rina" {
		t.Fatalf("device form: %q %v", got, err)
	}
	if got, err := store.PushNameForUser("7", "lid"); err != nil || got != "" {
		t.Fatalf("prefix must not match another user: %q %v", got, err)
	}
}
