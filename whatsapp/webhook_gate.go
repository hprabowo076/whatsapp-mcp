package whatsapp

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// webhookCheckTimeout backstops the first/late-opener checks: both run on whatsmeow's event goroutine, so a slow
// store query would hold up every later message (2026-10-20: up to 30 min per message). Bounded queries answer in
// microseconds; on timeout or any error the message is NOT emitted and the handler logs "Webhook gate failed".
// Fail-closed on purpose: failing open while the store stays slow would emit every message of every chat —
// supplier and staff DMs included — and the app would turn those into false leads. A skipped first message (plain or
// late opener) is recovered by the app's midnight reconcile (Bani-app #509).
const webhookCheckTimeout = 2 * time.Second

// slowWebhookCheck: log any check slower than this, so a regression shows in the journal long before it stalls.
const slowWebhookCheck = 250 * time.Millisecond

// webhookGateStore is the part of storage.MessageStore the emit decision reads.
type webhookGateStore interface {
	IsFirstMessageInChat(ctx context.Context, chatJID string) (bool, error)
	IsLateCustomerOpener(ctx context.Context, chatJID, msgID string, window time.Duration, now time.Time) (bool, error)
}

// shouldEmitWebhook decides whether a just-stored message reaches the webhook: the chat's first message (either
// direction), or — in a one-to-one chat only — a customer's first message stored after the phone's auto-greeting
// (late decrypt). The late-opener check never runs for groups, status@broadcast, newsletters or unresolved @lid
// chats: the only consumer (n8n "Filter Real Leads") drops everything but inbound @s.whatsapp.net anyway.
func shouldEmitWebhook(ctx context.Context, store webhookGateStore, chatJID, msgID string, isFromMe bool, now time.Time) (emit, late bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, webhookCheckTimeout)
	defer cancel()

	isFirst, err := store.IsFirstMessageInChat(ctx, chatJID)
	if err != nil {
		return false, false, fmt.Errorf("first-message check: %w", err)
	}
	if isFirst {
		return true, false, nil
	}
	if isFromMe || !strings.HasSuffix(chatJID, "@s.whatsapp.net") {
		return false, false, nil
	}
	late, err = store.IsLateCustomerOpener(ctx, chatJID, msgID, lateOpenerWindow, now)
	if err != nil {
		return false, false, fmt.Errorf("late-opener check: %w", err)
	}
	return late, late, nil
}
