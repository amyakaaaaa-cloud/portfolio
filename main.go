package main

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrations embed.FS

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "set-password":
		err = setPasswordCmd(ctx, os.Getenv("DATABASE_URL"), os.Args[2:], os.Stdin)
	case "set-agent-key":
		err = setAgentKeyCmd(ctx, os.Getenv("DATABASE_URL"), os.Stdout)
	case "migrate": // a deploy runs it before the new image replaces the old one
		var pool *pgxpool.Pool
		if pool, err = openDB(ctx, os.Getenv("DATABASE_URL")); err == nil {
			pool.Close()
		}
	case "agent":
		err = agentCmd(ctx, agentEnv(), os.Args[2:], os.Stdout)
	default:
		err = run(ctx)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	h, closeApp, err := newApp(ctx, dbURL, cmp.Or(os.Getenv("IMAGES_DIR"), "images"))
	if err != nil {
		return err
	}
	defer closeApp()

	srv := &http.Server{Addr: cmp.Or(os.Getenv("ADDR"), ":8080"), Handler: h, ReadHeaderTimeout: 10 * time.Second}
	shutdown := make(chan struct{})
	go func() {
		defer close(shutdown)
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	log.Printf("listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-shutdown // let in-flight requests finish before the pool closes
	return nil
}

// newApp connects to the database, applies migrations and returns the whole site as one handler.
// Uploaded pictures live in imagesDir.
func newApp(ctx context.Context, dbURL, imagesDir string) (http.Handler, func(), error) {
	pool, err := openDB(ctx, dbURL)
	if err != nil {
		return nil, nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			log.Printf("healthz: %v", err)
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		// Set only in production: the backup container touches this file after every good backup.
		if stamp := os.Getenv("BACKUP_STAMP"); stamp != "" {
			if info, err := os.Stat(stamp); err != nil || time.Since(info.ModTime()) > 26*time.Hour {
				http.Error(w, "last backup is older than 26 hours", http.StatusServiceUnavailable)
				return
			}
		}
		fmt.Fprintln(w, "ok")
	})
	pictures := images{imagesDir, &sync.Mutex{}}
	mux.HandleFunc("GET /img/{name}", pictures.serve)
	mux.Handle("/admin/", adminHandler(auth{pool}, content{pool, roleOwner, pictures}, pictures))
	mux.Handle("/api/agent/", agentAPI(auth{pool}, content{pool, roleAgent, pictures}))
	siteHandler(mux, content{pool, roleVisitor, pictures})
	return mux, pool.Close, nil
}

// openDB connects to the database and applies migrations.
func openDB(ctx context.Context, dbURL string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		return nil, err
	}
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return pool, nil
}

func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	fsys, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	// Neither the sql.DB nor the provider is closed: closing them could close the shared pool.
	p, err := goose.NewProvider(goose.DialectPostgres, stdlib.OpenDBFromPool(pool), fsys)
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}
