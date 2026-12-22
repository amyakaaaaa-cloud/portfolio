package main

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// startApp runs the whole app over real HTTP on its own fresh database.
// It returns the base URL, the database URL and a func that drops the database under the running app.
func startApp(t *testing.T) (string, string, func()) {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL is not set")
		}
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(ctx) })

	name := "t_" + strings.ToLower(rand.Text())
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatal(err)
	}
	drop := func() {
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(drop)

	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	h, closeApp, err := newApp(ctx, u.String(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeApp)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL, u.String(), drop
}

func status(t *testing.T, url string) int {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestHealthOK(t *testing.T) {
	base, _, _ := startApp(t)
	if got := status(t, base+"/healthz"); got != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", got)
	}
}

func TestHealthFailsWhenDatabaseIsGone(t *testing.T) {
	base, _, dropDB := startApp(t)
	dropDB()
	if got := status(t, base+"/healthz"); got != http.StatusServiceUnavailable {
		t.Fatalf("GET /healthz = %d, want 503", got)
	}
}

func TestHealthFailsWithoutFreshBackup(t *testing.T) {
	stamp := filepath.Join(t.TempDir(), "ok")
	t.Setenv("BACKUP_STAMP", stamp)
	base, _, _ := startApp(t)
	if got := status(t, base+"/healthz"); got != http.StatusServiceUnavailable {
		t.Fatalf("no backup yet: GET /healthz = %d, want 503", got)
	}
	if err := os.WriteFile(stamp, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for age, want := range map[time.Duration]int{25 * time.Hour: http.StatusOK, 27 * time.Hour: http.StatusServiceUnavailable} {
		at := time.Now().Add(-age)
		if err := os.Chtimes(stamp, at, at); err != nil {
			t.Fatal(err)
		}
		if got := status(t, base+"/healthz"); got != want {
			t.Fatalf("backup is %v old: GET /healthz = %d, want %d", age, got, want)
		}
	}
}

// A failed deploy brings the previous image back on a database that already has newer migrations.
func TestStartsOnDatabaseWithNewerMigration(t *testing.T) {
	_, dbURL, _ := startApp(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.Exec(ctx, "INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true)")
	conn.Close(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h, closeApp, err := newApp(ctx, dbURL, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeApp)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	if got := status(t, srv.URL+"/healthz"); got != http.StatusOK {
		t.Fatalf("GET /healthz = %d, want 200", got)
	}
}
