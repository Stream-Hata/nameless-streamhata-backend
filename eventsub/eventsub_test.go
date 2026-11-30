package eventsub

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/p7x-dev/nameless-streamhata-backend/twitch"
)

func TestSubscriptionGroupsStayWithinWebSocketCostBudget(t *testing.T) {
	groups := subscriptionGroups(subscriptionSpecs)
	if len(groups) != 3 {
		t.Fatalf("expected 3 WebSocket groups for %d subscriptions, got %d", len(subscriptionSpecs), len(groups))
	}

	seen := make(map[string]bool, len(subscriptionSpecs))
	count := 0
	for index, group := range groups {
		if len(group) > subscriptionGroupSize {
			t.Fatalf("group %d has %d subscriptions, limit is %d", index, len(group), subscriptionGroupSize)
		}
		for _, spec := range group {
			if seen[spec.Type] {
				t.Fatalf("subscription %q appears in multiple groups", spec.Type)
			}
			seen[spec.Type] = true
			count++
		}
	}
	if count != len(subscriptionSpecs) {
		t.Fatalf("grouped %d of %d subscriptions", count, len(subscriptionSpecs))
	}
}

func TestRetryDelayUsesRetryAfter(t *testing.T) {
	now := time.Unix(1000, 0)
	headers := http.Header{"Retry-After": []string{"5"}}
	if got := retryDelay(headers, now); got != 5*time.Second {
		t.Fatalf("retryDelay() = %s, want 5s", got)
	}
}

func TestRetryDelayUsesTwitchRateLimitReset(t *testing.T) {
	now := time.Unix(1000, 0)
	headers := http.Header{"Ratelimit-Reset": []string{"1007"}}
	if got := retryDelay(headers, now); got != 7*time.Second {
		t.Fatalf("retryDelay() = %s, want 7s", got)
	}
}

func TestMapNotification(t *testing.T) {
	raw := json.RawMessage(`{
		"broadcaster_user_id": "1",
		"broadcaster_user_login": "kira_plays",
		"broadcaster_user_name": "Kira",
		"chatter_user_id": "42",
		"chatter_user_login": "nameless",
		"chatter_user_name": "Namel3ss",
		"message_id": "msg-1",
		"message": {"text": "спрячьтесь за бочкой"},
		"sent_at": "2026-05-12T18:00:01.123Z"
	}`)

	message, ok := mapNotification(raw, twitch.ChatUser{ID: "1", Login: "kira_plays"})

	if !ok {
		t.Fatal("expected notification to be mapped")
	}

	if message.MessageID != "msg-1" || message.Text != "спрячьтесь за бочкой" {
		t.Fatalf("unexpected message: %+v", message)
	}

	if message.Author.Login != "nameless" || message.Author.DisplayName != "Namel3ss" {
		t.Fatalf("unexpected author: %+v", message.Author)
	}

	if message.SentAt != "2026-05-12T18:00:01.123Z" {
		t.Fatalf("unexpected sent_at: %q", message.SentAt)
	}
}

func TestMapNotificationRejectsEmpty(t *testing.T) {
	if _, ok := mapNotification(json.RawMessage(`{}`), twitch.ChatUser{}); ok {
		t.Fatal("expected empty event to be rejected")
	}

	if _, ok := mapNotification(json.RawMessage(`not-json`), twitch.ChatUser{}); ok {
		t.Fatal("expected invalid json to be rejected")
	}
}
