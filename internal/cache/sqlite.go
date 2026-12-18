package cache

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sirupsen/logrus"
	_ "modernc.org/sqlite"
)

// Cache represents the SQLite cache
type Cache struct {
	db     *sql.DB
	logger *logrus.Logger
}

// NewCache creates a new cache instance
func NewCache(dbPath string, logger *logrus.Logger) (*Cache, error) {
	// Ensure directory exists
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create cache directory: %w", err)
	}

	// Open database
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA busy_timeout = 5000"); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to configure cache lock timeout: %w", err)
	}

	// Enable foreign keys
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to enable foreign keys: %w", err)
	}

	cache := &Cache{
		db:     db,
		logger: logger,
	}

	// Initialize schema
	if err := cache.initSchema(); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to initialize schema: %w", err)
	}

	logger.WithField("path", dbPath).Info("Cache initialized")
	return cache, nil
}

// initSchema initializes the database schema
func (c *Cache) initSchema() error {
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(Schema); err != nil {
		return fmt.Errorf("failed to create schema: %w", err)
	}
	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version == 0 {
		// External-content FTS5 needs the old column values when removing a row.
		if _, err := tx.Exec(`
			DROP TRIGGER emails_fts_update;
			DROP TRIGGER emails_fts_delete;
			CREATE TRIGGER emails_fts_update AFTER UPDATE ON emails BEGIN
				INSERT INTO emails_fts(emails_fts, rowid, subject, sender_email, sender_name, body_text)
				VALUES ('delete', old.id, old.subject, old.sender_email, old.sender_name, old.body_text);
				INSERT INTO emails_fts(rowid, subject, sender_email, sender_name, body_text)
				VALUES (new.id, new.subject, new.sender_email, new.sender_name, new.body_text);
			END;
			CREATE TRIGGER emails_fts_delete AFTER DELETE ON emails BEGIN
				INSERT INTO emails_fts(emails_fts, rowid, subject, sender_email, sender_name, body_text)
				VALUES ('delete', old.id, old.subject, old.sender_email, old.sender_name, old.body_text);
			END;
			INSERT INTO emails_fts(emails_fts) VALUES ('rebuild');
			PRAGMA user_version = 1;
		`); err != nil {
			return fmt.Errorf("failed to migrate search index: %w", err)
		}
	}
	return tx.Commit()
}

// Close closes the database connection
func (c *Cache) Close() error {
	if c.db != nil {
		return c.db.Close()
	}
	return nil
}

// DB returns the underlying database connection (for use in store.go)
func (c *Cache) DB() *sql.DB {
	return c.db
}
