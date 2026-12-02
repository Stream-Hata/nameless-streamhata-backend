package music

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/p7x-dev/nameless-streamhata-backend/media"
	"github.com/p7x-dev/nameless-streamhata-backend/netcfg"
)

// Deps — минимальный контракт сервера.
type Deps interface {
	ServeEndpoint(name string, handler http.HandlerFunc)
}

type listResponse struct {
	Tracks           []Track          `json:"tracks"`
	Stats            Stats            `json:"stats"`
	Enabled          bool             `json:"enabled"`
	StreamerPlaylist StreamerPlaylist `json:"streamerPlaylist"`
	Favorites        []Track          `json:"favorites"`
}

func RegisterRoutes(srv Deps, resolve func(http.ResponseWriter, *http.Request) *Service) {
	serve := func(path string, handler func(*Service, http.ResponseWriter, *http.Request)) {
		srv.ServeEndpoint(path, func(response http.ResponseWriter, request *http.Request) {
			if service := resolve(response, request); service != nil {
				handler(service, response, request)
			}
		})
	}
	serve("/rgg-sync/music/search-audio", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		response.Header().Set("Cache-Control", "no-store")
		sources, err := media.SearchAudio(request.Context(), request.URL.Query().Get("title"), request.URL.Query().Get("author"), request.URL.Query().Get("exclude"))
		if err != nil {
			emitRouteEvent(service, "audio_search", "audio-search", "", "failure", err)
			writeJSON(response, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		emitRouteEvent(service, "audio_search", "audio-search", "", "success", nil)
		writeJSON(response, http.StatusOK, map[string]any{"sources": sources})
	})

	serve("/rgg-sync/music", func(service *Service, response http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet:
			response.Header().Set("Cache-Control", "no-store")
			writeJSON(response, http.StatusOK, listResponse{
				Tracks: service.List(), Stats: service.Stats(), Enabled: service.Enabled(),
				StreamerPlaylist: service.StreamerPlaylist(), Favorites: service.Favorites(),
			})
		case http.MethodPost:
			var body struct {
				URL     string `json:"url"`
				AddedBy string `json:"addedBy"`
			}

			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid json"})

				return
			}

			if videoID, ok := ExtractVideoID(body.URL); ok {
				track, err := service.Add(request.Context(), videoID, body.URL, body.AddedBy)
				if err != nil {
					emitRouteEvent(service, "viewer_request", "youtube", videoID, "failure", err)
					writeJSON(response, http.StatusBadRequest, map[string]string{"error": err.Error()})

					return
				}

				emitRouteEvent(service, "viewer_request", track.Kind, track.VideoID, "success", nil)
				writeJSON(response, http.StatusOK, track)

				return
			}

			mediaURL, kind, ok := ExtractLink(body.URL)
			if !ok {
				writeJSON(response, http.StatusBadRequest, map[string]string{"error": "нужна ссылка YouTube или прямой аудио/видео URL"})

				return
			}
			track, err := service.AddMedia(mediaURL, kind, body.AddedBy)
			if err != nil {
				writeJSON(response, http.StatusBadRequest, map[string]string{"error": err.Error()})

				return
			}

			writeJSON(response, http.StatusOK, track)
		default:
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	serve("/rgg-sync/music/streamer-playlist", func(service *Service, response http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet:
			writeJSON(response, http.StatusOK, service.StreamerPlaylist())
		case http.MethodPost:
			var body struct {
				URL string `json:"url"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, 4096)).Decode(&body); err != nil {
				writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid json"})
				return
			}
			provider := "youtube"
			if _, parseErr := parseYandexPlaylistURL(body.URL); parseErr == nil {
				provider = "yandex"
			}
			playlist, err := service.ImportStreamerPlaylist(request.Context(), body.URL)
			if err != nil {
				emitRouteEvent(service, "playlist_import", provider, "", "failure", err)
				writeJSON(response, http.StatusBadGateway, map[string]string{"error": err.Error()})
				return
			}
			emitRouteEvent(service, "playlist_import", provider, "", "success", nil)
			writeJSON(response, http.StatusOK, playlist)
		default:
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	serve("/rgg-sync/music/streamer-playlist/track", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, 4096)).Decode(&body); err != nil {
			writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		playlist, err := service.AddStreamerTrack(request.Context(), body.URL)
		if err != nil {
			emitRouteEvent(service, "playlist_track_add", "unknown", "", "failure", err)
			writeJSON(response, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		provider := "youtube"
		if _, parseErr := parseYandexPlaylistURL(body.URL); parseErr == nil {
			provider = "yandex"
		}
		emitRouteEvent(service, "playlist_track_add", provider, "", "success", nil)
		writeJSON(response, http.StatusOK, playlist)
	})

	serve("/rgg-sync/music/streamer-playlist/index", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Index int `json:"index"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, 1024)).Decode(&body); err != nil {
			writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		index := service.SetStreamerPlaylistIndex(body.Index)
		emitRouteEvent(service, "playlist_index", "", strconv.Itoa(index), "success", nil)
		writeJSON(response, http.StatusOK, map[string]any{"ok": true, "index": index})
	})

	serve("/rgg-sync/music/streamer-playlist/", func(service *Service, response http.ResponseWriter, request *http.Request) {
		videoID := strings.TrimPrefix(request.URL.Path, "/rgg-sync/music/streamer-playlist/")
		if request.Method != http.MethodDelete || videoID == "" {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !service.RemoveStreamerTrack(videoID) {
			service.EmitEvent(Event{Action: "playlist_track_remove", TrackID: videoID, Outcome: "not_found"})
			http.Error(response, "track not found", http.StatusNotFound)
			return
		}
		emitRouteEvent(service, "playlist_track_remove", "", videoID, "success", nil)
		response.WriteHeader(http.StatusNoContent)
	})

	serve("/rgg-sync/music/favorites", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodGet {
			writeJSON(response, http.StatusOK, map[string]any{"tracks": service.Favorites()})
			return
		}
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			VideoID string `json:"videoId"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, 2048)).Decode(&body); err != nil {
			writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		if err := service.SetFavoriteByID(strings.TrimSpace(body.VideoID), true); err != nil {
			service.EmitEvent(Event{Action: "favorite", TrackID: strings.TrimSpace(body.VideoID), Outcome: "not_found", Error: err.Error()})
			writeJSON(response, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		emitRouteEvent(service, "favorite", "", strings.TrimSpace(body.VideoID), "success", nil)
		response.WriteHeader(http.StatusNoContent)
	})

	serve("/rgg-sync/music/favorites/", func(service *Service, response http.ResponseWriter, request *http.Request) {
		videoID := strings.TrimPrefix(request.URL.Path, "/rgg-sync/music/favorites/")
		if request.Method != http.MethodDelete || videoID == "" {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := service.SetFavoriteByID(videoID, false); err != nil {
			service.EmitEvent(Event{Action: "favorite", TrackID: videoID, Outcome: "not_found", Error: err.Error()})
			http.Error(response, "track not found", http.StatusNotFound)
			return
		}
		emitRouteEvent(service, "favorite", "", videoID, "success", nil)
		response.WriteHeader(http.StatusNoContent)
	})

	serve("/rgg-sync/music/", func(service *Service, response http.ResponseWriter, request *http.Request) {
		videoID := strings.TrimPrefix(request.URL.Path, "/rgg-sync/music/")

		if request.Method != http.MethodDelete || videoID == "" {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)

			return
		}

		if !service.Delete(videoID) {
			service.EmitEvent(Event{Action: "viewer_request", TrackID: videoID, Outcome: "not_found"})
			http.Error(response, "track not found", http.StatusNotFound)

			return
		}
		emitRouteEvent(service, "viewer_request", "", videoID, "success", nil)

		response.WriteHeader(http.StatusNoContent)
	})

	serve("/rgg-sync/music/source", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			VideoID string `json:"videoId"`
			URL     string `json:"url"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, 4096)).Decode(&body); err != nil {
			writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		if !service.ReplaceSource(body.VideoID, body.URL) {
			writeJSON(response, http.StatusNotFound, map[string]string{"error": "track or source not found"})
			return
		}
		writeJSON(response, http.StatusOK, map[string]bool{"ok": true})
	})

	serve("/rgg-sync/music/current", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodGet {
			response.Header().Set("Cache-Control", "no-store")
			revision, action := service.PlaybackCommand()
			commands := []PlaybackControl{}
			if rawAfter := request.URL.Query().Get("after"); rawAfter != "" {
				after, err := strconv.ParseUint(rawAfter, 10, 64)
				if err != nil {
					writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid command revision"})
					return
				}
				commands = service.PlaybackCommands(after)
			}
			writeJSON(response, http.StatusOK, map[string]any{
				"track": service.Current(), "playbackPosition": service.PlaybackPosition(), "commandRevision": revision, "commandAction": action, "commands": commands,
			})

			return
		}

		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)

			return
		}

		var body struct {
			VideoID string `json:"videoId"`
		}

		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid json"})

			return
		}

		videoID := strings.TrimSpace(body.VideoID)
		service.SetCurrent(videoID)
		emitRouteEvent(service, "playback", "", videoID, "success", nil)
		writeJSON(response, http.StatusOK, map[string]any{"ok": true})
	})

	serve("/rgg-sync/music/control", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Action          string  `json:"action"`
			PositionSeconds float64 `json:"positionSeconds"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, 4096)).Decode(&body); err != nil {
			writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		revision, ok := service.SetPlaybackCommand(strings.TrimSpace(body.Action), body.PositionSeconds)
		if !ok {
			writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid music control action"})
			return
		}
		emitRouteEvent(service, "playback_control", body.Action, "", "success", nil)
		writeJSON(response, http.StatusOK, map[string]any{"ok": true, "commandRevision": revision})
	})

	serve("/rgg-sync/music/progress", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			VideoID         string  `json:"videoId"`
			PositionSeconds float64 `json:"positionSeconds"`
			DurationSeconds float64 `json:"durationSeconds"`
			Paused          bool    `json:"paused"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, 4096)).Decode(&body); err != nil {
			writeJSON(response, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		if !service.SetPlaybackPosition(body.VideoID, body.PositionSeconds, body.DurationSeconds, body.Paused) {
			writeJSON(response, http.StatusConflict, map[string]string{"error": "track changed or invalid playback position"})
			return
		}
		writeJSON(response, http.StatusOK, map[string]bool{"ok": true})
	})

	serve("/rgg-sync/music/thumbnail", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)

			return
		}

		videoID := strings.TrimSpace(request.URL.Query().Get("id"))

		if !validVideoID(videoID) {
			http.Error(response, "invalid video id", http.StatusBadRequest)

			return
		}

		target := "https://i.ytimg.com/vi/" + videoID + "/hqdefault.jpg"
		upstream, err := http.NewRequestWithContext(request.Context(), http.MethodGet, target, nil)

		if err != nil {
			http.Error(response, "invalid thumbnail url", http.StatusBadRequest)

			return
		}

		upstream.Header.Set("User-Agent", "Mozilla/5.0 (compatible; NamelessStreamHata/1.0)")

		result, err := netcfg.NewHTTPClient(12 * time.Second).Do(upstream)

		if err != nil {
			http.Error(response, "thumbnail fetch failed", http.StatusBadGateway)

			return
		}

		defer func() {
			_ = result.Body.Close()
		}()

		if result.StatusCode != http.StatusOK {
			response.WriteHeader(http.StatusNotFound)

			return
		}

		contentType := result.Header.Get("Content-Type")

		if contentType == "" {
			contentType = "image/jpeg"
		}

		response.Header().Set("Content-Type", contentType)
		response.Header().Set("Cache-Control", "public, max-age=604800, immutable")
		_, _ = io.Copy(response, io.LimitReader(result.Body, 10<<20))
	})

	serve("/rgg-sync/music/telegram", func(service *Service, response http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			http.Error(response, "method not allowed", http.StatusMethodNotAllowed)

			return
		}

		chunks, err := service.ExportToTelegram(request.Context())
		if err != nil {
			writeJSON(response, http.StatusBadGateway, map[string]string{"error": err.Error()})

			return
		}

		writeJSON(response, http.StatusOK, map[string]any{
			"ok":     true,
			"chunks": chunks,
			"tracks": len(service.List()),
		})
	})

	serve("/rgg-sync/music/export", func(service *Service, response http.ResponseWriter, _ *http.Request) {
		response.Header().Set("Content-Type", "text/csv; charset=utf-8")
		response.Header().Set("Content-Disposition", `attachment; filename="jurykit-tracks.csv"`)

		if err := service.WriteCSV(response); err != nil {
			http.Error(response, err.Error(), http.StatusInternalServerError)
		}
	})
}

func writeJSON(response http.ResponseWriter, status int, payload any) {
	response.Header().Set("Content-Type", "application/json; charset=utf-8")
	response.WriteHeader(status)

	_ = json.NewEncoder(response).Encode(payload)
}

func validVideoID(value string) bool {
	if len(value) != 11 {
		return false
	}

	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '-' && char != '_' {
			return false
		}
	}

	return true
}

func emitRouteEvent(service *Service, action, provider, trackID, outcome string, err error) {
	event := Event{Action: action, Provider: provider, TrackID: trackID, Outcome: outcome}
	if err != nil {
		event.Error = err.Error()
	}
	service.EmitEvent(event)
}
