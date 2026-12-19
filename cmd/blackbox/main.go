package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"blackbox/internal/config"
	"blackbox/internal/httpapi"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 10 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		log.Fatalf("BLACKBOX stopped: %v", err)
	}
}

func run(ctx context.Context) error {
	cfg := config.Load()

	db, err := openDatabase(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	if err := applyMigrations(db, cfg.MigrationsDir); err != nil {
		return fmt.Errorf("apply database migrations: %w", err)
	}

	server := newHTTPServer(cfg.Addr, db)
	log.Printf("BLACKBOX listening on %s", cfg.Addr)
	if err := serve(ctx, server); err != nil {
		return fmt.Errorf("serve HTTP: %w", err)
	}
	return nil
}

func openDatabase(path string) (*sql.DB, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	db, err := sql.Open("sqlite", sqliteDSN(absPath))
	if err != nil {
		return nil, err
	}

	// SQLite serializes writes. A single connection also ensures connection
	// pragmas are applied consistently by the driver.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to SQLite: %w", err)
	}
	return db, nil
}

func sqliteDSN(path string) string {
	dbURL := url.URL{Scheme: "file", Path: path}
	query := dbURL.Query()
	for _, pragma := range []string{
		"foreign_keys(1)",
		"busy_timeout(5000)",
		"journal_mode(WAL)",
	} {
		query.Add("_pragma", pragma)
	}
	dbURL.RawQuery = query.Encode()
	return dbURL.String()
}

func applyMigrations(db *sql.DB, directory string) error {
	if err := goose.SetDialect("sqlite3"); err != nil {
		return err
	}
	return goose.Up(db, directory)
}

func newHTTPServer(address string, db *sql.DB) *http.Server {
	return &http.Server{
		Addr:              address,
		Handler:           httpapi.New(db),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

func serve(ctx context.Context, server *http.Server) error {
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err

	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return fmt.Errorf("graceful shutdown: %w", err)
		}

		err := <-serverErrors
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
