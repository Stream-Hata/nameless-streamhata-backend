package music

import (
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Event is a structured music operation log. User and channel identities are
// JSON fields in Loki, not Loki labels, to keep label cardinality bounded.
type Event struct {
	ChannelID    string `json:"channel_id,omitempty"`
	ChannelLogin string `json:"channel_login,omitempty"`
	UserID       string `json:"user_id,omitempty"`
	UserLogin    string `json:"user_login,omitempty"`
	Action       string `json:"action"`
	Provider     string `json:"provider,omitempty"`
	TrackID      string `json:"track_id,omitempty"`
	Outcome      string `json:"outcome"`
	Error        string `json:"error,omitempty"`
}

type MetricSample struct {
	Action  string
	Outcome string
	Value   uint64
}

type metricKey struct {
	action  string
	outcome string
}

var (
	musicURLPattern    = regexp.MustCompile(`(?i)https?://[^\s]+`)
	musicBearerPattern = regexp.MustCompile(`(?i)\bBearer\s+[^\s]+`)
	musicSecretPattern = regexp.MustCompile(`(?i)([?&](?:access_token|refresh_token|token|key|code|secret|password)=)[^&\s]+`)
)

var musicMonitor = struct {
	sync.RWMutex
	observer func(Event)
	counts   map[metricKey]uint64
}{counts: make(map[metricKey]uint64)}

var metricActions = map[string]struct{}{
	"viewer_request":        {},
	"audio_search":          {},
	"playlist_import":       {},
	"playlist_track_add":    {},
	"playlist_track_remove": {},
	"playlist_index":        {},
	"playback":              {},
	"favorite":              {},
	"other":                 {},
}

// SetObserver installs a process-wide sink used by all per-channel music
// services. Loki labels remain static; identity is carried in the JSON body.
func SetObserver(observer func(Event)) {
	musicMonitor.Lock()
	musicMonitor.observer = observer
	musicMonitor.Unlock()
}

// RecordEvent increments a bounded-cardinality counter and emits the event to
// the configured log sink.
func RecordEvent(event Event) {
	action := strings.TrimSpace(event.Action)
	if _, ok := metricActions[action]; !ok {
		action = "other"
	}
	outcome := strings.TrimSpace(event.Outcome)
	if outcome != "success" && outcome != "failure" && outcome != "not_found" {
		outcome = "failure"
	}
	event.Action = action
	event.Outcome = outcome
	event.UserLogin = strings.ToLower(strings.TrimSpace(event.UserLogin))
	event.ChannelLogin = strings.ToLower(strings.TrimSpace(event.ChannelLogin))
	event.Error = sanitizeMusicError(event.Error)

	musicMonitor.Lock()
	musicMonitor.counts[metricKey{action: action, outcome: outcome}]++
	observer := musicMonitor.observer
	musicMonitor.Unlock()
	if observer != nil {
		observer(event)
	}
}

// Metrics returns a stable snapshot with bounded action/outcome labels.
func Metrics() []MetricSample {
	musicMonitor.RLock()
	result := make([]MetricSample, 0, len(musicMonitor.counts))
	for key, value := range musicMonitor.counts {
		result = append(result, MetricSample{Action: key.action, Outcome: key.outcome, Value: value})
	}
	musicMonitor.RUnlock()
	sort.Slice(result, func(i, j int) bool {
		if result[i].Action == result[j].Action {
			return result[i].Outcome < result[j].Outcome
		}
		return result[i].Action < result[j].Action
	})
	return result
}

// EmitEvent attaches this channel service's authenticated streamer identity.
func (s *Service) EmitEvent(event Event) {
	if s == nil {
		return
	}
	if event.ChannelID == "" {
		event.ChannelID = s.channelID
	}
	s.mu.RLock()
	if event.ChannelLogin == "" {
		event.ChannelLogin = s.channelLogin
	}
	if event.UserLogin == "" {
		event.UserLogin = event.ChannelLogin
	}
	if event.UserID == "" {
		event.UserID = event.ChannelID
	}
	s.mu.RUnlock()
	RecordEvent(event)
}

func sanitizeMusicError(value string) string {
	value = musicBearerPattern.ReplaceAllString(value, "Bearer [REDACTED]")
	value = musicSecretPattern.ReplaceAllString(value, "${1}[REDACTED]")
	value = musicURLPattern.ReplaceAllString(value, "[URL]")
	runes := []rune(value)
	if len(runes) > 240 {
		value = string(runes[:240]) + "…"
	}
	return strings.TrimSpace(value)
}
