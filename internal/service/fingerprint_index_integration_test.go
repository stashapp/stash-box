//go:build integration

package service

import (
	"context"
	"fmt"
	"maps"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stashapp/stash-box/internal/mihamming"
	"github.com/stashapp/stash-box/internal/queries"
)

func TestFingerprintIndexLifecycle(t *testing.T) {
	dsn := os.Getenv("POSTGRES_DB")
	if dsn == "" {
		dsn = "postgres@localhost/stash-box-test?sslmode=disable"
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg, err := pgxpool.ParseConfig("postgres://" + dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("phash_test_%d", time.Now().UnixNano())
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.ConnConfig.RuntimeParams["application_name"] = schema
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec(`CREATE TABLE fingerprints(id serial PRIMARY KEY,hash bigint NOT NULL,algorithm text NOT NULL);
 CREATE TABLE scenes(id int PRIMARY KEY);
 CREATE TABLE scene_fingerprints(scene_id int REFERENCES scenes ON DELETE CASCADE, fingerprint_id int REFERENCES fingerprints);
 INSERT INTO fingerprints VALUES(1,10,'PHASH');
 INSERT INTO scenes VALUES(1);
 INSERT INTO scene_fingerprints VALUES(1,1)`)
	migration := func(file string) string {
		t.Helper()
		data, err := os.ReadFile("../database/migrations/postgres/" + file + ".up.sql")
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	exec(migration("62_cleanup_orphan_fingerprints"))
	notify := migration("80_notify_phash_changes")
	exec(notify)
	store := mihamming.NewStore(db, 4)
	if err := store.Listen(ctx); err != nil {
		t.Fatal(err)
	}
	check := func(want map[int]int64) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			got := map[int]int64{}
			err := store.Read(ctx, func(_ *queries.Queries, s mihamming.Snapshot) error {
				return s.Search(ctx, []int64{10, 20, 30, 40}, 0, func(_ int64, e mihamming.Entry) { got[e.ID] = e.Hash })
			})
			if err != nil {
				t.Fatal(err)
			}
			if maps.Equal(want, got) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("got %v, want %v", got, want)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	check(map[int]int64{1: 10})
	// Deliver foreign changes before a local insert. Seeing the local row
	// confirms that the listener has processed any earlier notifications.
	other := schema + "_other"
	exec("CREATE SCHEMA " + other)
	defer exec("DROP SCHEMA " + other + " CASCADE")
	exec("BEGIN; SET LOCAL search_path = " + other + "; CREATE TABLE fingerprints (id int PRIMARY KEY, hash bigint NOT NULL, algorithm text NOT NULL);" + notify + "COMMIT")
	exec("TRUNCATE " + other + ".fingerprints; INSERT INTO " + other + ".fingerprints VALUES(2,20,'PHASH')")
	exec("BEGIN; INSERT INTO fingerprints VALUES(2,20,'PHASH'); ROLLBACK")
	exec("BEGIN; INSERT INTO fingerprints VALUES(3,30,'PHASH'); UPDATE fingerprints SET hash=40 WHERE id=3; UPDATE fingerprints SET hash=30 WHERE id=3; COMMIT")
	check(map[int]int64{1: 10, 3: 30})
	exec("DELETE FROM scenes WHERE id=1")
	check(map[int]int64{3: 30})
	exec("UPDATE fingerprints SET algorithm='OSHASH' WHERE id=3")
	check(map[int]int64{})
	exec("BEGIN; TRUNCATE fingerprints CASCADE; INSERT INTO fingerprints VALUES(3,30,'PHASH'); TRUNCATE fingerprints CASCADE; INSERT INTO fingerprints VALUES(4,40,'PHASH'); COMMIT")
	check(map[int]int64{4: 40})
	var killed bool
	err = db.QueryRow(ctx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE application_name=$1", schema+"-phash-listener").Scan(&killed)
	if err != nil || !killed {
		t.Fatalf("disconnect listener: %v", err)
	}
	exec("UPDATE fingerprints SET hash=10 WHERE id=4")
	check(map[int]int64{4: 10})
}
