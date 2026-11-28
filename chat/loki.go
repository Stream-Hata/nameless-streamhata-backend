package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/p7x-dev/nameless-streamhata-backend/music"
	"github.com/p7x-dev/nameless-streamhata-backend/netcfg"
)

type lokiEntry struct {
	Timestamp    string `json:"ts"`
	EventType    string `json:"event_type,omitempty"`
	ChannelID    string `json:"channel_id,omitempty"`
	ChannelLogin string `json:"channel_login,omitempty"`
	UserID       string `json:"user_id,omitempty"`
	UserLogin    string `json:"user_login,omitempty"`
	Action       string `json:"action,omitempty"`
	Provider     string `json:"provider,omitempty"`
	TrackID      string `json:"track_id,omitempty"`
	Outcome      string `json:"outcome,omitempty"`
	Error        string `json:"error,omitempty"`
	Job          string `json:"-"`
	ChatEvent
}

type lokiPush struct {
	Streams []struct {
		Stream map[string]string `json:"stream"`
		Values [][2]string       `json:"values"`
	} `json:"streams"`
}

// LokiLogger buffers chat events and ships them directly to Loki, bypassing journald.
type LokiLogger struct {
	url          string
	token        string
	client       *http.Client
	queue        chan lokiEntry
	dropped      atomic.Uint64
	failed       atomic.Uint64
	musicDropped atomic.Uint64
	musicFailed  atomic.Uint64
}

func NewLokiLogger() *LokiLogger {
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("LOKI_URL")), "/")
	if baseURL == "" {
		baseURL = "http://10.66.0.2:3100"
	}
	logger := &LokiLogger{
		url:    baseURL + "/loki/api/v1/push",
		token:  strings.TrimSpace(os.Getenv("LOKI_BEARER_TOKEN")),
		client: netcfg.NewDirectHTTPClient(4 * time.Second),
		queue:  make(chan lokiEntry, 2048),
	}
	go logger.run()
	return logger
}

func (logger *LokiLogger) Observe(event ChatEvent) {
	entry := lokiEntry{Timestamp: time.Now().UTC().Format(time.RFC3339Nano), EventType: "chat", ChannelID: event.ChannelID, ChannelLogin: event.ChannelLogin, UserID: event.AuthorID, UserLogin: event.AuthorLogin, Outcome: event.Outcome, Job: "streamhata-chat", ChatEvent: event}
	select {
	case logger.queue <- entry:
	default:
		logger.dropped.Add(1)
	}
}

func (logger *LokiLogger) Metrics() (dropped, failed uint64) {
	return logger.dropped.Load(), logger.failed.Load()
}

// ObserveMusic sends structured music events to Loki on the same buffered
// pipeline while keeping them in a separate, bounded-label stream.
func (logger *LokiLogger) ObserveMusic(event music.Event) {
	entry := lokiEntry{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano), EventType: "music",
		ChannelID: event.ChannelID, ChannelLogin: event.ChannelLogin,
		UserID: event.UserID, UserLogin: event.UserLogin, Action: event.Action,
		Provider: event.Provider, TrackID: event.TrackID, Outcome: event.Outcome,
		Error: event.Error, Job: "streamhata-music",
	}
	select {
	case logger.queue <- entry:
	default:
		logger.musicDropped.Add(1)
	}
}

func (logger *LokiLogger) MusicMetrics() (dropped, failed uint64) {
	return logger.musicDropped.Load(), logger.musicFailed.Load()
}

func (logger *LokiLogger) run() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	batch := make([]lokiEntry, 0, 128)
	for {
		select {
		case entry := <-logger.queue:
			batch = append(batch, entry)
			if len(batch) >= 128 {
				logger.push(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			if len(batch) > 0 {
				logger.push(batch)
				batch = batch[:0]
			}
		}
	}
}

func (logger *LokiLogger) push(entries []lokiEntry) {
	byJob := make(map[string][]lokiEntry)
	for _, entry := range entries {
		job := entry.Job
		if job == "" {
			job = "streamhata-chat"
		}
		byJob[job] = append(byJob[job], entry)
	}
	for job, batch := range byJob {
		logger.pushStream(job, batch)
	}
}

func (logger *LokiLogger) pushStream(job string, entries []lokiEntry) {
	var payload lokiPush
	values := make([][2]string, 0, len(entries))
	for _, entry := range entries {
		line, err := json.Marshal(entry)
		if err != nil {
			logger.markFailed(job)
			continue
		}
		timestamp, err := time.Parse(time.RFC3339Nano, entry.Timestamp)
		if err != nil {
			timestamp = time.Now().UTC()
		}
		values = append(values, [2]string{strconv.FormatInt(timestamp.UnixNano(), 10), string(line)})
	}
	if len(values) == 0 {
		return
	}
	payload.Streams = append(payload.Streams, struct {
		Stream map[string]string `json:"stream"`
		Values [][2]string       `json:"values"`
	}{Stream: map[string]string{"job": job, "service": "backend", "host": "streamhata-main"}, Values: values})
	body, err := json.Marshal(payload)
	if err != nil {
		logger.markFailed(job)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, logger.url, bytes.NewReader(body))
	if err != nil {
		logger.markFailed(job)
		return
	}
	request.Header.Set("Content-Type", "application/json")
	if logger.token != "" {
		request.Header.Set("Authorization", "Bearer "+logger.token)
	}
	response, err := logger.client.Do(request)
	if err != nil {
		logger.markFailed(job)
		return
	}
	_ = response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		logger.markFailed(job)
	}
}

func (logger *LokiLogger) markFailed(job string) {
	if job == "streamhata-music" {
		logger.musicFailed.Add(1)
		return
	}
	logger.failed.Add(1)
}
