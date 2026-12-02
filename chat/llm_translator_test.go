package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/p7x-dev/nameless-streamhata-backend/twitch"
)

func TestTranslateChatMessagePreservesEmoteUsernameCommandAndCatalogTerm(t *testing.T) {
	const original = "@grep_ban hello Kappa !yea PogChamp"
	emoteStart := len([]rune(original[:strings.Index(original, "PogChamp")]))
	message := twitch.TwitchChatMessage{
		Text:   original,
		Emotes: []twitch.ChatEmote{{Name: "PogChamp", Start: emoteStart, End: emoteStart + len([]rune("PogChamp")) - 1}},
	}
	translator := newCachedTranslator(context.Background(), func(_ context.Context, input string) (string, error) {
		for _, protected := range []string{"grep_ban", "Kappa", "!yea", "PogChamp"} {
			if strings.Contains(input, protected) {
				t.Fatalf("protected text %q leaked into translation input %q", protected, input)
			}
		}
		return strings.Replace(input, "hello", "привет", 1), nil
	})
	translator.SetProtectedTerms([]string{"Kappa"})

	got, err := translator.TranslateChatMessage(message)
	if err != nil {
		t.Fatalf("TranslateChatMessage failed: %v", err)
	}
	if got != "@grep_ban привет Kappa !yea PogChamp" {
		t.Fatalf("protected chat content changed: got %q", got)
	}
}

func TestTranslateChatMessageFailsClosedWhenModelDropsProtectedMarkers(t *testing.T) {
	const original = "hello PogChamp"
	emoteStart := len([]rune("hello "))
	message := twitch.TwitchChatMessage{
		Text:   original,
		Emotes: []twitch.ChatEmote{{Name: "PogChamp", Start: emoteStart, End: emoteStart + len([]rune("PogChamp")) - 1}},
	}
	translator := newCachedTranslator(context.Background(), func(context.Context, string) (string, error) {
		return "привет", nil
	})

	got, err := translator.TranslateChatMessage(message)
	if err != nil {
		t.Fatalf("TranslateChatMessage failed: %v", err)
	}
	if got != original {
		t.Fatalf("message with a dropped emote marker must remain unchanged, got %q", got)
	}
}

func TestNeedsTranslationIgnoresOnlyUsernameAndProtectedEmote(t *testing.T) {
	translator := newCachedTranslator(context.Background(), func(context.Context, string) (string, error) {
		t.Fatal("fully protected Russian text should not reach the model")
		return "", nil
	})
	translator.SetProtectedTerms([]string{"Kappa"})
	message := twitch.TwitchChatMessage{Text: "@grep_ban Kappa привет"}

	if translator.NeedsTranslation(message) {
		t.Fatal("username and 7TV emote must not make Russian text look foreign")
	}
}
