package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// openDB connects using DATABASE_URL, which Laravel Cloud hands over as
// mysql://user:password@host:3306/database rather than a driver DSN.
func openDB() (*sql.DB, error) {
	raw := os.Getenv("DATABASE_URL")
	if raw == "" {
		return nil, errors.New("DATABASE_URL is not set")
	}

	// url.Parse errors quote the input, and the input holds the password.
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "mysql" || u.Host == "" {
		return nil, errors.New("DATABASE_URL is not a mysql:// URL")
	}

	cfg := mysql.NewConfig()
	cfg.Net = "tcp"
	cfg.Addr = u.Host
	cfg.User = u.User.Username()
	cfg.Passwd, _ = u.User.Password()
	cfg.DBName = strings.TrimPrefix(u.Path, "/")
	cfg.ParseTime = true
	// Laravel Cloud's public endpoint speaks TLS; a local MySQL usually does not.
	cfg.TLSConfig = "preferred"

	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, errors.New("DATABASE_URL could not be turned into a MySQL config")
	}
	db := sql.OpenDB(connector)
	// Laravel Cloud's MySQL sleeps when idle and drops our pooled connections,
	// so do not keep them long enough to hand out a dead one.
	db.SetConnMaxIdleTime(30 * time.Second)
	return db, nil
}

// One row per day. The whole paper is stored as JSON because it is always read
// and written as one piece; running the edition twice replaces the row.
const createPapers = `CREATE TABLE IF NOT EXISTS papers (
	day DATE NOT NULL PRIMARY KEY,
	paper JSON NOT NULL,
	updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
)`

func migrate() error {
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, createPapers); err != nil {
		return fmt.Errorf("create papers table: %w", err)
	}
	slog.Info("migrated", "table", "papers")
	return nil
}

func savePaper(ctx context.Context, db *sql.DB, paper Paper) error {
	data, err := json.Marshal(paper)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx,
		`INSERT INTO papers (day, paper) VALUES (?, ?) ON DUPLICATE KEY UPDATE paper = VALUES(paper)`,
		paper.Date.Format(time.DateOnly), data)
	if err != nil {
		return fmt.Errorf("save paper: %w", err)
	}
	return nil
}

// latestPaper returns nil when no paper has been made yet.
func latestPaper(ctx context.Context, db *sql.DB) (*Paper, error) {
	var data []byte
	err := db.QueryRowContext(ctx, `SELECT paper FROM papers ORDER BY day DESC LIMIT 1`).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load latest paper: %w", err)
	}
	var paper Paper
	if err := json.Unmarshal(data, &paper); err != nil {
		return nil, fmt.Errorf("decode latest paper: %w", err)
	}
	return &paper, nil
}

// papersSince lets the editor avoid stories that already went out.
func papersSince(ctx context.Context, db *sql.DB, since time.Time) ([]Paper, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT paper FROM papers WHERE day >= ? ORDER BY day DESC`, since.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("load recent papers: %w", err)
	}
	defer rows.Close()

	var papers []Paper
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var paper Paper
		if err := json.Unmarshal(data, &paper); err != nil {
			return nil, fmt.Errorf("decode paper: %w", err)
		}
		papers = append(papers, paper)
	}
	return papers, rows.Err()
}
