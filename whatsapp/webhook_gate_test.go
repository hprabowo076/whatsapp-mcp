package whatsapp

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeGateStore struct {
	first, late       bool
	firstErr, lateErr error
	lateCalls         int
}

func (f *fakeGateStore) IsFirstMessageInChat(context.Context, string) (bool, error) {
	return f.first, f.firstErr
}

func (f *fakeGateStore) IsLateCustomerOpener(context.Context, string, string, time.Duration, time.Time) (bool, error) {
	f.lateCalls++
	return f.late, f.lateErr
}

// The late-opener query must never run for chats that cannot be a lead: status@broadcast alone gets a message
// every few seconds, and on 2026-10-20 that query stalled event handling for up to 30 min.
func TestShouldEmitWebhookGatesTheLateOpenerToOneToOneChats(t *testing.T) {
	now := time.Now()
	for _, chat := range []string{"status@broadcast", "120363000000000001@g.us", "120363000000000002@newsletter", "99999999@lid"} {
		f := &fakeGateStore{late: true}
		emit, _, err := shouldEmitWebhook(context.Background(), f, chat, "m", false, now)
		if err != nil || emit || f.lateCalls != 0 {
			t.Errorf("%s: emit=%v err=%v lateCalls=%d, want no emit and no late-opener query", chat, emit, err, f.lateCalls)
		}
	}

	f := &fakeGateStore{late: true}
	emit, late, err := shouldEmitWebhook(context.Background(), f, "628000000001@s.whatsapp.net", "m", false, now)
	if err != nil || !emit || !late || f.lateCalls != 1 {
		t.Errorf("one-to-one late opener: emit=%v late=%v err=%v lateCalls=%d", emit, late, err, f.lateCalls)
	}

	f = &fakeGateStore{late: true}
	if emit, _, _ := shouldEmitWebhook(context.Background(), f, "628000000001@s.whatsapp.net", "m", true, now); emit || f.lateCalls != 0 {
		t.Errorf("outbound: emit=%v lateCalls=%d, want neither", emit, f.lateCalls)
	}
}

func TestShouldEmitWebhookFirstMessageAnyChat(t *testing.T) {
	for _, chat := range []string{"status@broadcast", "120363000000000001@g.us", "628000000001@s.whatsapp.net"} {
		f := &fakeGateStore{first: true}
		emit, late, err := shouldEmitWebhook(context.Background(), f, chat, "m", true, time.Now())
		if err != nil || !emit || late || f.lateCalls != 0 {
			t.Errorf("%s first message: emit=%v late=%v err=%v lateCalls=%d", chat, emit, late, err, f.lateCalls)
		}
	}
}

// A failed or timed-out check must NOT emit: before 2026-10-20 a first-message error fell through to the webhook,
// which with a deadline would fire for every message of a slow chat.
func TestShouldEmitWebhookErrorsDoNotEmit(t *testing.T) {
	boom := errors.New("boom")
	for name, f := range map[string]*fakeGateStore{
		"first-message error": {firstErr: boom},
		"late-opener error":   {late: true, lateErr: boom},
	} {
		emit, _, err := shouldEmitWebhook(context.Background(), f, "628000000001@s.whatsapp.net", "m", false, time.Now())
		if emit || !errors.Is(err, boom) {
			t.Errorf("%s: emit=%v err=%v, want no emit and the error", name, emit, err)
		}
	}
}
