package music

import (
	"strings"
	"testing"
)

func TestRecordEventUsesBoundedLabelsAndRedactsErrors(t *testing.T) {
	var observed Event
	SetObserver(func(event Event) { observed = event })
	defer SetObserver(nil)

	before := uint64(0)
	for _, sample := range Metrics() {
		if sample.Action == "other" && sample.Outcome == "success" {
			before = sample.Value
		}
	}
	RecordEvent(Event{
		ChannelID: "123", ChannelLogin: "Streamer", UserID: "456", UserLogin: "Viewer",
		Action: "unbounded-user-input", Outcome: "success",
		Error: "request https://example.test/api?token=secret-token failed Bearer secret-bearer",
	})

	if observed.Action != "other" || observed.Outcome != "success" {
		t.Fatalf("unexpected bounded labels: %+v", observed)
	}
	if observed.UserLogin != "viewer" || observed.ChannelLogin != "streamer" {
		t.Fatalf("logins must be normalized: %+v", observed)
	}
	if strings.Contains(observed.Error, "secret-token") || strings.Contains(observed.Error, "secret-bearer") || strings.Contains(observed.Error, "example.test") {
		t.Fatalf("music event leaked a URL or secret: %+v", observed)
	}
	found := false
	for _, sample := range Metrics() {
		if sample.Action == "other" && sample.Outcome == "success" {
			found = sample.Value == before+1
		}
	}
	if !found {
		t.Fatal("bounded operation counter was not incremented")
	}
}
