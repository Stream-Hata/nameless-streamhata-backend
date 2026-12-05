package chatruntime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/p7x-dev/nameless-streamhata-backend/twitch"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (roundTrip roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTrip(request)
}

func TestSendAsBroadcasterUsesSessionCredentials(t *testing.T) {
	runtime := &Runtime{
		broadcaster: twitch.ChatUser{ID: "owner"},
		activeToken: "owner-token",
		sent:        make(map[string]time.Time),
		http: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			var payload map[string]string
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if request.Header.Get("Authorization") != "Bearer viewer-token" ||
				payload["broadcaster_id"] != "viewer" || payload["sender_id"] != "viewer" {
				t.Fatalf("message routed to the wrong account: %+v", payload)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"data":[{"is_sent":true}]}`)),
			}, nil
		})},
	}
	if err := runtime.SendAsBroadcaster(context.Background(), "viewer-token", "viewer", "hello"); err != nil {
		t.Fatal(err)
	}
	if runtime.IsOwnText("hello") {
		t.Fatal("another account's message was marked as sent by the primary account")
	}
}

func TestReplySendsParentMessageID(t *testing.T) {
	called := false
	runtime := &Runtime{
		broadcaster: twitch.ChatUser{ID: "channel-id"},
		activeToken: "channel-token",
		sent:        make(map[string]time.Time),
		http: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			called = true
			var payload map[string]string
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if payload["reply_parent_message_id"] != "original-id" || payload["message"] != "Перевод сообщения: привет" {
				t.Fatalf("unexpected Twitch reply: %+v", payload)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"data":[{"is_sent":true}]}`)),
			}, nil
		})},
	}
	if err := runtime.Reply("original-id", "Перевод сообщения: привет"); err != nil || !called {
		t.Fatalf("reply was not sent: %v", err)
	}
}

func TestReplyDoesNotRetryAmbiguousHelixFailure(t *testing.T) {
	if canFallbackToIRC(context.DeadlineExceeded, true) {
		t.Fatal("a timed-out reply could already be visible in Twitch")
	}
	if canFallbackToIRC(chatMessageHTTPError(http.StatusBadGateway), true) {
		t.Fatal("a gateway could fail after Twitch accepted the reply")
	}
	if !canFallbackToIRC(chatMessageHTTPError(http.StatusForbidden), true) {
		t.Fatal("an explicitly unauthorized request never sent the reply")
	}
}

func TestOwnTranslationEchoWithTwitchMention(t *testing.T) {
	runtime := &Runtime{}
	if !runtime.IsOwnText("@grep_ban Перевод сообщения: привет") {
		t.Fatal("Twitch reply echo would be translated again")
	}
}

func TestReplyClaimIsSharedAcrossWorkers(t *testing.T) {
	dsn := os.Getenv("STREAMHATA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires a disposable PostgreSQL database with migrations applied")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	channelID := strconv.FormatInt(time.Now().UnixNano(), 10)
	const parentID = "parent-message"
	results := make(chan error, 2)
	claimed := make(chan bool, 2)
	for range 2 {
		go func() {
			ok, err := claimTranslationReply(ctx, db, channelID, parentID)
			claimed <- ok
			results <- err
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	first, second := <-claimed, <-claimed
	if first == second {
		t.Fatal("exactly one worker should be allowed to reply")
	}
	if ok, err := claimTranslationReply(ctx, db, channelID+"-other", parentID); err != nil || !ok {
		t.Fatalf("another channel's reply was blocked: %v", err)
	}
}

func TestCheckChatMessageSent(t *testing.T) {
	sent := strings.NewReader(`{"data":[{"is_sent":true,"drop_reason":null}]}`)
	if err := checkChatMessageSent(sent); err != nil {
		t.Fatalf("sent message: %v", err)
	}

	dropped := strings.NewReader(`{"data":[{"is_sent":false,"drop_reason":{"code":"automod_held","message":"Held for review"}}]}`)
	var rejected *chatMessageRejected
	if err := checkChatMessageSent(dropped); !errors.As(err, &rejected) ||
		rejected.Code != "automod_held" || rejected.Message != "Held for review" {
		t.Fatalf("expected Twitch drop reason, got %v", err)
	}
}

func TestNormalizeChannelName(t *testing.T) {
	cases := map[string]string{
		"grep_ban":    "grep_ban",
		" @grep_ban ": "grep_ban",
		"#grep_ban":   "grep_ban",
		"@#grep_ban":  "grep_ban",
		"  ":          "",
		"@#":          "",
	}
	for input, want := range cases {
		if got := NormalizeChannelName(input); got != want {
			t.Errorf("NormalizeChannelName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSayToResolvesAtPrefixedLoginAndSendsToThatChannel(t *testing.T) {
	requests := 0
	runtime := &Runtime{
		clientID:    "client-id",
		broadcaster: twitch.ChatUser{ID: "sender-id"},
		activeToken: "access-token",
		sent:        make(map[string]time.Time),
		http: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			requests++
			if request.Header.Get("Authorization") != "Bearer access-token" || request.Header.Get("Client-Id") != "client-id" {
				t.Fatalf("unexpected Twitch auth headers: %v", request.Header)
			}
			switch request.Method {
			case http.MethodGet:
				if request.URL.Query().Get("login") != "grep_ban" {
					t.Fatalf("Helix received login %q, want normalized login", request.URL.Query().Get("login"))
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"channel-id","login":"grep_ban"}]}`))}, nil
			case http.MethodPost:
				var payload map[string]string
				if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				if payload["broadcaster_id"] != "channel-id" || payload["sender_id"] != "sender-id" || payload["message"] != "hello from StreamHata" {
					t.Fatalf("message routed incorrectly: %+v", payload)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":[{"is_sent":true}]}`))}, nil
			default:
				t.Fatalf("unexpected Twitch request method %s", request.Method)
				return nil, nil
			}
		})},
	}

	if err := runtime.SayTo(context.Background(), "@grep_ban", "hello from StreamHata"); err != nil {
		t.Fatalf("SayTo failed: %v", err)
	}
	if requests != 2 {
		t.Fatalf("Twitch requests = %d, want resolve + send", requests)
	}
}

func TestSayToDoesNotSendWhenChannelCannotBeResolved(t *testing.T) {
	posted := false
	runtime := &Runtime{
		clientID:    "client-id",
		broadcaster: twitch.ChatUser{ID: "sender-id"},
		activeToken: "access-token",
		sent:        make(map[string]time.Time),
		http: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			if request.Method == http.MethodPost {
				posted = true
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"data":[]}`))}, nil
		})},
	}

	err := runtime.SayTo(context.Background(), "@missing_channel", "hello")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected unresolved-channel error, got %v", err)
	}
	if posted {
		t.Fatal("message was posted without resolving the target channel")
	}
}

func TestChannelRewardBodyIncludesConfiguredLimits(t *testing.T) {
	required, cooldown, perStream, perViewer := true, 60, 0, 3
	body := channelRewardBody("Wheel", "Enter a lot", 100, true, twitch.ChannelRewardOptions{
		InputRequired: &required, CooldownSeconds: &cooldown, PerStream: &perStream, PerViewer: &perViewer,
	})
	want := map[string]any{
		"is_user_input_required": true, "is_global_cooldown_enabled": true, "global_cooldown_seconds": 60,
		"is_max_per_stream_enabled": false, "is_max_per_user_per_stream_enabled": true, "max_per_user_per_stream": 3,
	}
	for key, expected := range want {
		if got := body[key]; got != expected {
			t.Errorf("%s = %v, want %v", key, got, expected)
		}
	}
	if _, ok := body["max_per_stream"]; ok {
		t.Error("disabled per-stream limit must not send a zero limit")
	}
}
