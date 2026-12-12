package widgets

import (
	"database/sql"
	"os"
	"strconv"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

func TestFailedSaveKeepsPreviousModel(t *testing.T) {
	s := New(nil)
	if _, err := s.SetConfig("chat-dwellers", map[string]any{"dwellersModel": "robot"}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	s.db = db
	if _, err := s.SetConfig("chat-dwellers", map[string]any{"dwellersModel": "ghost"}); err == nil {
		t.Fatal("expected write error")
	}
	if got := s.GetConfig("chat-dwellers")["dwellersModel"]; got != "robot" {
		t.Fatalf("cached model = %v", got)
	}
}

func TestReloadModelWithoutToggleSettings(t *testing.T) {
	dsn := os.Getenv("STREAMHATA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL with migrations applied")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	id := strconv.FormatInt(time.Now().UnixNano(), 10)
	s := NewForChannel(db, id)
	defer db.Exec("DELETE FROM app_setting WHERE key = $1", s.scopedKey(configsKey))
	if _, err := s.SetConfig("chat-dwellers", map[string]any{"dwellersModel": "ghost"}); err != nil {
		t.Fatal(err)
	}
	if got := NewForChannel(db, id).GetConfig("chat-dwellers")["dwellersModel"]; got != "ghost" {
		t.Fatalf("reloaded model = %v", got)
	}
}
