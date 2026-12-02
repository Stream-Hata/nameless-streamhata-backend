// Package featurestatus exposes the app-wide list of features that may be unstable.
package featurestatus

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/p7x-dev/nameless-streamhata-backend/access"
)

const settingKey = "feature_status"

type Deps interface {
	ServeEndpoint(name string, handler http.HandlerFunc)
}

type Feature struct {
	ID string `json:"id"`
}

type Snapshot struct {
	Features []Feature           `json:"features"`
	Stages   map[string][]string `json:"stages"`
	Statuses map[string]string   `json:"statuses,omitempty"`
	Unstable []string            `json:"unstable,omitempty"`
}

type Service struct {
	db     *sql.DB
	access *access.Service
	mu     sync.Mutex
}

var catalog = []Feature{
	{ID: "streamer-sites"},
	{ID: "viewer-playlists"},
	{ID: "streamer-playlists"},
	{ID: "yandex-music"},
	{ID: "chat-external-send"},
	{ID: "tui-editor-plugins"},
	{ID: "android-tui-editor"},
	{ID: "webgl-3d"},
	{ID: "faq-documentation"},
	{ID: "obs-preview"},
	{ID: "site-page-editor"},
	{ID: "site-theme-editor"},
	{ID: "site-custom-domain"},
	{ID: "site-screenshot-slider"},
	{ID: "music-viewer-requests"},
	{ID: "music-play-next"},
	{ID: "music-yandex-import"},
	{ID: "music-favorites"},
	{ID: "music-audio-recovery"},
	{ID: "game-public-catalog"},
	{ID: "game-details"},
	{ID: "game-discussions"},
	{ID: "event-reminders"},
	{ID: "obs-widgets"},
	{ID: "chat-widget-customization"},
	{ID: "steam-auth"},
	{ID: "music-playback-controls"},
	{ID: "music-hotkeys"},
	{ID: "page-guides"},
	{ID: "webgl-custom-backgrounds"},
}

var defaultUnstable = []string{
	"streamer-sites",
	"viewer-playlists",
	"streamer-playlists",
	"yandex-music",
	"chat-external-send",
	"tui-editor-plugins",
	"android-tui-editor",
	"webgl-3d",
	"faq-documentation",
	"obs-preview",
}

var defaultExperimental = []string{
	"chat-widget-customization",
	"steam-auth",
	"music-playback-controls",
	"music-hotkeys",
	"webgl-custom-backgrounds",
}

var featureIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)
var validStatuses = map[string]bool{"untested": true, "unstable": true, "experimental": true, "maintenance": true}
var statusPriority = []string{"maintenance", "unstable", "experimental", "untested"}

func New(db *sql.DB, accessService *access.Service) *Service {
	return &Service{db: db, access: accessService}
}

func (s *Service) RegisterRoutes(server Deps) {
	server.ServeEndpoint("/rgg-sync/features", s.publicRoute)
	server.ServeEndpoint("/rgg-sync/features/admin", s.adminRoute)
	server.ServeEndpoint("/rgg-sync/features/register", s.registerRoute)
}

func (s *Service) publicRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	snapshot, err := s.load(r)
	if err != nil {
		http.Error(w, "failed to load feature status", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

// registerRoute adds a feature ID when its specific UI badge first renders.
func (s *Service) registerRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input struct {
		Features []string `json:"features"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || len(input.Features) == 0 || len(input.Features) > 128 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid feature registration"})
		return
	}
	if s.db == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database unavailable"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot, err := s.load(r)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load feature catalog"})
		return
	}
	stages := snapshot.Stages
	changed := false
	for _, rawID := range input.Features {
		id := strings.TrimSpace(rawID)
		if !featureIDPattern.MatchString(id) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid feature id"})
			return
		}
		if _, exists := stages[id]; !exists {
			stages[id] = []string{}
			changed = true
		}
	}
	if len(stages) > 500 {
		writeJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "feature catalog limit reached"})
		return
	}
	if changed {
		if err := s.saveStages(r, stages); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to register feature"})
			return
		}
	}
	writeJSON(w, http.StatusOK, makeSnapshot(stages))
}

func (s *Service) adminRoute(w http.ResponseWriter, r *http.Request) {
	login := ""
	if s.access != nil {
		login = s.access.LoginFromRequest(r)
	}
	if login == "" || !s.access.IsAdmin(login) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin access required"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		snapshot, err := s.load(r)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load feature status"})
			return
		}
		writeJSON(w, http.StatusOK, snapshot)
	case http.MethodPut:
		s.update(w, r)
	default:
		w.Header().Set("Allow", "GET, PUT")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Service) load(r *http.Request) (Snapshot, error) {
	stages := defaultStages()
	if s.db == nil {
		return makeSnapshot(stages), nil
	}
	var raw []byte
	err := s.db.QueryRowContext(r.Context(), `SELECT value FROM app_setting WHERE key = $1`, settingKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return makeSnapshot(stages), nil
	}
	if err != nil {
		return Snapshot{}, err
	}
	var stored struct {
		Stages   map[string][]string        `json:"stages"`
		Statuses map[string]json.RawMessage `json:"statuses"`
		Unstable []string                   `json:"unstable"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return Snapshot{}, err
	}
	if stored.Stages != nil {
		for id, values := range stored.Stages {
			if featureIDPattern.MatchString(id) {
				stages[id] = normalizeStages(values)
			}
		}
	} else if stored.Statuses != nil {
		for id, raw := range stored.Statuses {
			if !featureIDPattern.MatchString(id) {
				continue
			}
			var single string
			if json.Unmarshal(raw, &single) == nil {
				stages[id] = normalizeStages([]string{single})
				continue
			}
			var multiple []string
			if json.Unmarshal(raw, &multiple) == nil {
				stages[id] = normalizeStages(multiple)
			}
		}
	} else {
		for _, id := range stored.Unstable {
			id = strings.TrimSpace(id)
			if featureIDPattern.MatchString(id) {
				stages[id] = []string{"unstable"}
			}
		}
	}
	return makeSnapshot(stages), nil
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	if s.db == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database unavailable"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input struct {
		Stages   map[string][]string        `json:"stages"`
		Statuses map[string]json.RawMessage `json:"statuses"`
		Unstable []string                   `json:"unstable"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid feature status"})
		return
	}
	stages := make(map[string][]string)
	if input.Stages != nil {
		for rawID, values := range input.Stages {
			id := strings.TrimSpace(rawID)
			if !featureIDPattern.MatchString(id) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid feature id: " + rawID})
				return
			}
			for _, value := range values {
				if !validStatuses[value] {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid status for feature: " + id})
					return
				}
			}
			stages[id] = normalizeStages(values)
		}
	} else if input.Statuses != nil {
		for rawID, raw := range input.Statuses {
			id := strings.TrimSpace(rawID)
			if !featureIDPattern.MatchString(id) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid feature id: " + rawID})
				return
			}
			var single string
			values := []string{}
			if json.Unmarshal(raw, &single) == nil {
				if single != "" {
					values = append(values, single)
				}
			} else if err := json.Unmarshal(raw, &values); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid statuses for feature: " + id})
				return
			}
			for _, value := range values {
				if !validStatuses[value] {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid status for feature: " + id})
					return
				}
			}
			stages[id] = normalizeStages(values)
		}
	} else {
		for _, id := range input.Unstable {
			id = strings.TrimSpace(id)
			if !featureIDPattern.MatchString(id) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid feature id: " + id})
				return
			}
			stages[id] = []string{"unstable"}
		}
	}
	if len(stages) > 500 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "feature catalog limit reached"})
		return
	}
	s.mu.Lock()
	err := s.saveStages(r, stages)
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to save feature status"})
		return
	}
	writeJSON(w, http.StatusOK, makeSnapshot(stages))
}

func (s *Service) saveStages(r *http.Request, stages map[string][]string) error {
	raw, err := json.Marshal(struct {
		Stages map[string][]string `json:"stages"`
	}{Stages: stages})
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(r.Context(), `INSERT INTO app_setting (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, settingKey, string(raw))
	return err
}

func normalizeStages(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if validStatuses[value] && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return stagePriority(result[i]) < stagePriority(result[j])
	})
	return result
}

func stagePriority(value string) int {
	for index, status := range statusPriority {
		if value == status {
			return index
		}
	}
	return len(statusPriority)
}

func defaultStages() map[string][]string {
	stages := make(map[string][]string, len(defaultUnstable)+len(defaultExperimental))
	for _, id := range defaultUnstable {
		stages[id] = []string{"unstable"}
	}
	for _, id := range defaultExperimental {
		stages[id] = []string{"experimental"}
	}
	return stages
}

func makeSnapshot(stages map[string][]string) Snapshot {
	idsSet := make(map[string]bool, len(catalog)+len(stages))
	for _, feature := range catalog {
		idsSet[feature.ID] = true
	}
	for id := range stages {
		idsSet[id] = true
	}
	ids := make([]string, 0, len(idsSet))
	for id := range idsSet {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	features := make([]Feature, 0, len(ids))
	for _, id := range ids {
		features = append(features, Feature{ID: id})
	}
	legacy := make(map[string]string)
	unstable := make([]string, 0)
	for id, values := range stages {
		for _, value := range values {
			if _, exists := legacy[id]; !exists {
				legacy[id] = value
			}
			if value == "unstable" {
				unstable = append(unstable, id)
			}
		}
	}
	sort.Strings(unstable)
	return Snapshot{Features: features, Stages: stages, Statuses: legacy, Unstable: unstable}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
