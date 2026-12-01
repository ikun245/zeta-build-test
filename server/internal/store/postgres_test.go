package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestPostgresLifecycle(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	app := App{
		ID: fmt.Sprintf("com.example.test%d", time.Now().UnixNano()), Name: "Example",
		Domains: []Domain{{URL: "https://first.example", Enabled: true}, {URL: "https://second.example"}},
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := db.pool.Exec(ctx, "DELETE FROM builds WHERE app_id=$1", app.ID); err != nil {
			t.Errorf("cleanup builds: %v", err)
		}
		if _, err := db.pool.Exec(ctx, "DELETE FROM audit_log WHERE app_id=$1", app.ID); err != nil {
			t.Errorf("cleanup audit: %v", err)
		}
		if _, err := db.pool.Exec(ctx, "DELETE FROM apps WHERE id=$1", app.ID); err != nil {
			t.Errorf("cleanup app: %v", err)
		}
	})
	created, err := db.Create(ctx, app, "tester")
	if err != nil || created.Version != 1 || len(created.Domains) != 2 || created.Domains[1].Enabled {
		t.Fatalf("create: %+v, %v", created, err)
	}
	if _, err := db.Create(ctx, app, "tester"); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate create: %v", err)
	}
	created.Domains[0].Enabled = false
	created.Domains[1].Enabled = true
	updated, err := db.Update(ctx, created, "tester")
	if err != nil || updated.Version != 2 {
		t.Fatalf("update: %+v, %v", updated, err)
	}
	if _, err := db.Update(ctx, created, "tester"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale update: %v", err)
	}
	if err := db.Delete(ctx, app.ID, 2, "tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Get(ctx, app.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted app returned: %v", err)
	}
	recreated, err := db.Create(ctx, app, "tester")
	if err != nil || recreated.Version != 4 {
		t.Fatalf("recreate: %+v, %v", recreated, err)
	}
	build, err := db.CreateBuild(ctx, app.ID, "android", "tester")
	if err != nil || build.RunID != nil {
		t.Fatalf("create build: %+v, %v", build, err)
	}
	if err := db.SetBuildRun(ctx, build.ID, 42); err != nil {
		t.Fatal(err)
	}
	records, err := db.ListBuilds(ctx, app.ID)
	if err != nil || len(records) != 1 || records[0].RunID == nil || *records[0].RunID != 42 {
		t.Fatalf("list builds: %+v, %v", records, err)
	}
	var auditCount int
	if err := db.pool.QueryRow(ctx, "SELECT count(*) FROM audit_log WHERE app_id=$1", app.ID).Scan(&auditCount); err != nil || auditCount != 5 {
		t.Fatalf("audit count: %d, %v", auditCount, err)
	}
}
