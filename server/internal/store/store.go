package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrConflict = errors.New("app already exists or was changed")
var ErrNotFound = errors.New("app not found")

type Domain struct {
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

type App struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Version int64    `json:"version"`
	Domains []Domain `json:"domains"`
}

type Store interface {
	Ping(context.Context) error
	List(context.Context) ([]App, error)
	Get(context.Context, string) (App, error)
	Create(context.Context, App, string) (App, error)
	Update(context.Context, App, string) (App, error)
	Delete(context.Context, string, int64, string) error
}

type Build struct {
	ID        int64     `json:"id"`
	AppID     string    `json:"appId"`
	Platform  string    `json:"platform"`
	RunID     *int64    `json:"runId"`
	CreatedAt time.Time `json:"createdAt"`
}

type BuildStore interface {
	CreateBuild(context.Context, string, string, string) (Build, error)
	SetBuildRun(context.Context, int64, int64) error
	ListBuilds(context.Context, string) ([]Build, error)
}

type Postgres struct{ pool *pgxpool.Pool }

func Open(ctx context.Context, dsn string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("configure database: %w", err)
	}
	s := &Postgres{pool: pool}
	if err := s.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect database: %w", err)
	}
	_, err = pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS apps (
			id text PRIMARY KEY, name text NOT NULL,
			version bigint NOT NULL CHECK (version > 0),
			domains jsonb NOT NULL, deleted boolean NOT NULL DEFAULT false,
			created_at timestamptz NOT NULL DEFAULT now()
		);
		ALTER TABLE apps ADD COLUMN IF NOT EXISTS deleted boolean NOT NULL DEFAULT false;
		CREATE TABLE IF NOT EXISTS audit_log (
			id bigserial PRIMARY KEY, actor text NOT NULL, action text NOT NULL,
			app_id text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
		);
		CREATE TABLE IF NOT EXISTS builds (
			id bigserial PRIMARY KEY, app_id text NOT NULL, platform text NOT NULL,
			run_id bigint, created_at timestamptz NOT NULL DEFAULT now()
		)`)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("initialize database: %w", err)
	}
	return s, nil
}

func (s *Postgres) CreateBuild(ctx context.Context, appID, platform, actor string) (Build, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Build{}, err
	}
	defer tx.Rollback(ctx)
	var build Build
	err = tx.QueryRow(ctx, `INSERT INTO builds(app_id,platform) VALUES ($1,$2)
		RETURNING id,app_id,platform,run_id,created_at`, appID, platform).
		Scan(&build.ID, &build.AppID, &build.Platform, &build.RunID, &build.CreatedAt)
	if err != nil {
		return Build{}, err
	}
	if err := audit(ctx, tx, actor, "build:"+platform, appID); err != nil {
		return Build{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Build{}, err
	}
	return build, nil
}

func (s *Postgres) SetBuildRun(ctx context.Context, id, runID int64) error {
	result, err := s.pool.Exec(ctx, `UPDATE builds SET run_id=$2 WHERE id=$1 AND run_id IS NULL`, id, runID)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return errors.New("build record not found or already updated")
	}
	return nil
}

func (s *Postgres) ListBuilds(ctx context.Context, appID string) ([]Build, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,app_id,platform,run_id,created_at
		FROM builds WHERE app_id=$1 ORDER BY id DESC LIMIT 100`, appID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Build{}
	for rows.Next() {
		var build Build
		if err := rows.Scan(&build.ID, &build.AppID, &build.Platform, &build.RunID, &build.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, build)
	}
	return result, rows.Err()
}

func (s *Postgres) Close()                         { s.pool.Close() }
func (s *Postgres) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func scanApp(row pgx.Row) (App, error) {
	var app App
	var domains []byte
	if err := row.Scan(&app.ID, &app.Name, &app.Version, &domains); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return App{}, ErrNotFound
		}
		return App{}, err
	}
	if err := json.Unmarshal(domains, &app.Domains); err != nil {
		return App{}, fmt.Errorf("decode stored domains: %w", err)
	}
	return app, nil
}

func (s *Postgres) List(ctx context.Context) ([]App, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, version, domains FROM apps WHERE NOT deleted ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	apps := []App{}
	for rows.Next() {
		app, err := scanApp(rows)
		if err != nil {
			return nil, err
		}
		apps = append(apps, app)
	}
	return apps, rows.Err()
}

func (s *Postgres) Get(ctx context.Context, id string) (App, error) {
	return scanApp(s.pool.QueryRow(ctx, `SELECT id, name, version, domains FROM apps WHERE id=$1 AND NOT deleted`, id))
}

func audit(ctx context.Context, tx pgx.Tx, actor, action, appID string) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_log(actor, action, app_id) VALUES ($1,$2,$3)`, actor, action, appID)
	return err
}

func (s *Postgres) Create(ctx context.Context, app App, actor string) (App, error) {
	domains, err := json.Marshal(app.Domains)
	if err != nil {
		return App{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return App{}, err
	}
	defer tx.Rollback(ctx)
	result, err := scanApp(tx.QueryRow(ctx, `INSERT INTO apps(id,name,version,domains)
		VALUES ($1,$2,1,$3)
		ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name, domains=EXCLUDED.domains,
			version=apps.version+1, deleted=false WHERE apps.deleted
		RETURNING id,name,version,domains`, app.ID, app.Name, domains))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return App{}, ErrConflict
		}
		var pgerr *pgconn.PgError
		if errors.As(err, &pgerr) && pgerr.Code == "23505" {
			return App{}, ErrConflict
		}
		return App{}, err
	}
	if err := audit(ctx, tx, actor, "create", app.ID); err != nil {
		return App{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return App{}, err
	}
	return result, nil
}

func (s *Postgres) Update(ctx context.Context, app App, actor string) (App, error) {
	domains, err := json.Marshal(app.Domains)
	if err != nil {
		return App{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return App{}, err
	}
	defer tx.Rollback(ctx)
	result, err := scanApp(tx.QueryRow(ctx, `UPDATE apps SET name=$2,domains=$3,version=version+1
		WHERE id=$1 AND version=$4 AND NOT deleted RETURNING id,name,version,domains`, app.ID, app.Name, domains, app.Version))
	if errors.Is(err, ErrNotFound) {
		return App{}, ErrConflict
	}
	if err != nil {
		return App{}, err
	}
	if err := audit(ctx, tx, actor, "update", app.ID); err != nil {
		return App{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return App{}, err
	}
	return result, nil
}

func (s *Postgres) Delete(ctx context.Context, id string, version int64, actor string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	result, err := tx.Exec(ctx, `UPDATE apps SET deleted=true, version=version+1 WHERE id=$1 AND version=$2 AND NOT deleted`, id, version)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrConflict
	}
	if err := audit(ctx, tx, actor, "delete", id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
