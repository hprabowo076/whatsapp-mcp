package whatsapp

import (
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"whatsapp-mcp/storage"
)

func extWithAd(ad *waE2E.ContextInfo_ExternalAdReplyInfo) *waE2E.Message {
	return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		Text: proto.String("hi"), ContextInfo: &waE2E.ContextInfo{ExternalAdReply: ad}}}
}

func TestExtractReferral(t *testing.T) {
	got := extractReferral(extWithAd(&waE2E.ContextInfo_ExternalAdReplyInfo{
		CtwaClid: proto.String("clid-test"), SourceID: proto.String("src-test"),
		SourceType: proto.String("ad"), SourceURL: proto.String("https://example.invalid/x"), Title: proto.String("Headline Test")}))
	if got == nil || got.CtwaClid != "clid-test" || got.SourceID != "src-test" || got.SourceType != "ad" ||
		got.SourceURL != "https://example.invalid/x" || got.Headline != "Headline Test" {
		t.Fatalf("got %+v", got)
	}
	if extractReferral(&waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("hi")}}) != nil {
		t.Fatal("no ad reply must be nil")
	}
	if extractReferral(extWithAd(&waE2E.ContextInfo_ExternalAdReplyInfo{Title: proto.String("t")})) != nil {
		t.Fatal("clid and source_id both empty must be nil")
	}
}

// Either identifier alone is enough; pins && (not ||) in the guard.
func TestExtractReferralNeedsOnlyOneIdentifier(t *testing.T) {
	if r := extractReferral(extWithAd(&waE2E.ContextInfo_ExternalAdReplyInfo{CtwaClid: proto.String("clid-test")})); r == nil || r.CtwaClid != "clid-test" {
		t.Fatalf("clid only: %+v", r)
	}
	if r := extractReferral(extWithAd(&waE2E.ContextInfo_ExternalAdReplyInfo{SourceID: proto.String("src-test")})); r == nil || r.SourceID != "src-test" {
		t.Fatalf("source_id only: %+v", r)
	}
}

var adTest = &waE2E.ContextInfo_ExternalAdReplyInfo{CtwaClid: proto.String("clid-test"), SourceID: proto.String("src-test")}

func TestToStorageMessageCarriesEveryField(t *testing.T) {
	ref := &storage.ReferralInfo{CtwaClid: "clid-test"}
	ts := time.Unix(1700000000, 0)
	d := messageData{MessageID: "m1", Text: "hi", Timestamp: ts, IsFromMe: true, MessageType: "text", ReplyToID: "r1", Referral: ref}
	want := storage.Message{ID: "m1", ChatJID: "c", SenderJID: "s", Text: "hi", Timestamp: ts, IsFromMe: true,
		MessageType: "text", ReplyToID: "r1", Referral: ref}
	if got := d.toStorageMessage("c", "s"); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// parseHistoryMessage with a zero whatsmeow client: only the DM / no-self paths used here never touch the store.
func TestParseHistoryMessageCarriesReferral(t *testing.T) {
	c := &Client{wa: &whatsmeow.Client{}, log: waLog.Noop}
	dm := types.JID{User: "100", Server: types.DefaultUserServer}
	grp := types.JID{User: "120363000000000001", Server: types.GroupServer}
	mk := func(remote string, m *waE2E.Message) *waWeb.WebMessageInfo {
		return &waWeb.WebMessageInfo{Key: &waCommon.MessageKey{RemoteJID: proto.String(remote), ID: proto.String("m1")}, Message: m}
	}
	text := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("hi"),
		ContextInfo: &waE2E.ContextInfo{ExternalAdReply: adTest}}}
	media := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{ContextInfo: &waE2E.ContextInfo{ExternalAdReply: adTest}}}
	cases := []struct {
		name string
		jid  types.JID
		msg  *waE2E.Message
		text string
	}{
		{"parsed path, text", dm, text, "hi"},
		{"parsed path, media without text", dm, media, "[Image]"},
		// a group message without a participant makes ParseWebMessage fail -> manual fallback path
		{"fallback path, text", grp, text, "hi"},
		{"fallback path, media without text", grp, media, "[Media or unknown]"},
	}
	for _, tc := range cases {
		got := c.parseHistoryMessage(tc.jid, mk(tc.jid.String(), tc.msg), nil)
		if got == nil || got.Text != tc.text {
			t.Fatalf("%s: got %+v, want text %q", tc.name, got, tc.text)
		}
		if got.Referral == nil || got.Referral.CtwaClid != "clid-test" || got.Referral.SourceID != "src-test" {
			t.Fatalf("%s: referral = %+v", tc.name, got.Referral)
		}
	}
	if got := c.parseHistoryMessage(dm, mk(dm.String(), &waE2E.Message{Conversation: proto.String("hi")}), nil); got == nil || got.Referral != nil {
		t.Fatalf("no ad reply must give nil referral: %+v", got)
	}
}

// extractReferral -> toStorageMessage -> SaveMessage -> raw column, JSON pinned.
func TestExtractedReferralIsStoredAsPinnedJSON(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := storage.NewMigrator(db).Migrate(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO chats (jid, push_name, contact_name, last_message_time, is_group) VALUES ('100@s.whatsapp.net','T','T',1,0)`); err != nil {
		t.Fatal(err)
	}
	ad := &waE2E.ContextInfo_ExternalAdReplyInfo{CtwaClid: proto.String("clid-test"), SourceID: proto.String("src-test"),
		SourceType: proto.String("ad"), SourceURL: proto.String("https://example.invalid/x"), Title: proto.String("Headline Test")}
	d := messageData{MessageID: "m1", Text: "hi", Timestamp: time.Unix(1700000000, 0), MessageType: "text",
		Referral: extractReferral(extWithAd(ad))}
	if err := storage.NewMessageStore(db).SaveMessage(d.toStorageMessage("100@s.whatsapp.net", "100@s.whatsapp.net")); err != nil {
		t.Fatal(err)
	}
	var raw sql.NullString
	if err := db.QueryRow("SELECT referral FROM messages WHERE id = 'm1'").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	const want = `{"ctwa_clid":"clid-test","source_id":"src-test","source_type":"ad","source_url":"https://example.invalid/x","headline":"Headline Test"}`
	if !raw.Valid || raw.String != want {
		t.Fatalf("stored %q, want %s", raw.String, want)
	}
}

// handleMessage needs a live client, so lock the live wiring at source level: the messageData built there must
// take Referral from extractReferral(evt.Message). Comment lines are dropped so a mention in one cannot satisfy it.
func TestHandleMessageSetsReferralFromEvent(t *testing.T) {
	b, err := os.ReadFile("handlers.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "func (c *Client) handleMessage(")
	if i < 0 {
		t.Fatal("handleMessage not found")
	}
	body := src[i:]
	if j := strings.Index(body, "\nfunc "); j >= 0 {
		body = body[:j]
	}
	var code []string
	for _, l := range strings.Split(body, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "//") {
			code = append(code, l)
		}
	}
	if !regexp.MustCompile(`Referral:\s*extractReferral\(\s*evt\.Message\s*\)`).MatchString(strings.Join(code, "\n")) {
		t.Fatal("handleMessage must set Referral: extractReferral(evt.Message)")
	}
}
