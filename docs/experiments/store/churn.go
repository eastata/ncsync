package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func checkHeadroom() {
	var limit, peak int64
	for name, out := range map[string]*int64{"memory.max": &limit, "memory.peak": &peak} {
		data, err := os.ReadFile("/sys/fs/cgroup/" + name)
		must(err)
		_, err = fmt.Sscan(string(data), out)
		must(err)
	}
	data, err := os.ReadFile("/sys/fs/cgroup/memory.events")
	must(err)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var name string
		var count int64
		_, err := fmt.Sscan(line, &name, &count)
		must(err)
		if (name == "max" || name == "oom" || name == "oom_kill") && count != 0 {
			panic("cgroup memory pressure event: " + line)
		}
	}
	if limit-peak < 16<<20 {
		panic("less than 16 MiB measured cgroup headroom")
	}
	fmt.Printf("headroom_check=passed bytes=%d minimum_bytes=16777216\n", limit-peak)
}

// Hash every column in primary-key order, streaming one bounded fixture row at a
// time. This checks clean-reopen equality, not crash durability or source truth.
func fingerprint(db *sql.DB) string {
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	for _, table := range []string{"entries", "observations", "work", "candidates", "intents", "checkpoints"} {
		must(encoder.Encode(table))
		rows, err := db.Query("SELECT * FROM " + table + " ORDER BY id")
		must(err)
		columns, err := rows.Columns()
		must(err)
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		for rows.Next() {
			must(rows.Scan(pointers...))
			must(encoder.Encode(values))
		}
		must(rows.Err())
		must(rows.Close())
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

// This is a workload experiment, not an application repository or replay engine.
// Each range holds at most 128 entry IDs, not an entire directory or generation.
func runChurn(db *sql.DB, dir string, total, cycles int, start time.Time) {
	exec(db, `CREATE TABLE intents(id INTEGER PRIMARY KEY, version INTEGER NOT NULL, payload TEXT NOT NULL)`)
	exec(db, `CREATE TABLE checkpoints(id INTEGER PRIMARY KEY, offset INTEGER NOT NULL, digest TEXT NOT NULL)`)
	for cycle := 1; cycle <= cycles; cycle++ {
		begin := time.Now()
		for base := 0; base < total; base += 128 {
			tx, err := db.Begin()
			must(err)
			// Replace all observations once per scan; no overlapping unbounded history.
			_, err = tx.Exec(`DELETE FROM observations WHERE id>? AND id<=?`, base, base+128)
			must(err)
			_, err = tx.Exec(`INSERT INTO observations SELECT id,?,parent,etag,size,remote_id FROM entries WHERE id>? AND id<=?`, cycle, base, base+128)
			must(err)
			// 10% content/validator/due changes, 5% name changes, 5% delete/recreate.
			_, err = tx.Exec(`UPDATE entries SET etag=printf('changed-%d-%d',?,id),digest=printf('%064x',id+?),generation=?,due=due+1 WHERE id>? AND id<=? AND id%10=0`, cycle, cycle, cycle, base, base+128)
			must(err)
			_, err = tx.Exec(`UPDATE entries SET name=printf('rename-%d-%d',?,id) WHERE id>? AND id<=? AND id%20=1 AND kind=1`, cycle, base, base+128)
			must(err)
			_, err = tx.Exec(`INSERT INTO intents SELECT id,1,printf('%01024d',id) FROM entries WHERE id>? AND id<=? AND id%20=2`, base, base+128)
			must(err)
			_, err = tx.Exec(`INSERT OR REPLACE INTO checkpoints SELECT id,4294967296,digest FROM entries WHERE id>? AND id<=? AND id%20=2`, base, base+128)
			must(err)
			_, err = tx.Exec(`INSERT OR REPLACE INTO work SELECT id,flags,due,? FROM entries WHERE id>? AND id<=? AND id%10=0`, cycle, base, base+128)
			must(err)
			_, err = tx.Exec(`INSERT OR REPLACE INTO candidates SELECT id,mtime,? FROM entries WHERE id>? AND id<=? AND id%40=0`, cycle, base, base+128)
			must(err)
			must(tx.Commit())
			// Model a second durable publisher completion transaction, without files.
			tx, err = db.Begin()
			must(err)
			_, err = tx.Exec(`DELETE FROM entries WHERE id>? AND id<=? AND id%20=3 AND kind=1`, base, base+128)
			must(err)
			_, err = tx.Exec(`INSERT INTO entries SELECT id,parent,printf('recreated-%d-%d',?,id),1,size,etag,printf('%064x',id),?,0,0,1700000000,remote_id FROM observations WHERE id>? AND id<=? AND id%20=3 AND id>20000`, cycle, cycle, base, base+128)
			must(err)
			_, err = tx.Exec(`DELETE FROM intents WHERE id>? AND id<=?`, base, base+128)
			must(err)
			_, err = tx.Exec(`DELETE FROM checkpoints WHERE id>? AND id<=?`, base, base+128)
			must(err)
			_, err = tx.Exec(`DELETE FROM work WHERE id>? AND id<=? AND id%20=0`, base, base+128)
			must(err)
			_, err = tx.Exec(`DELETE FROM candidates WHERE id>? AND id<=? AND id%80=0`, base, base+128)
			must(err)
			must(tx.Commit())
		}
		// Free one complete observation population, then reclaim at most 32 pages
		// per call. Next cycle reconstructs it, modeling scan generation turnover.
		for base := 0; base < total; base += 128 {
			_, err := db.Exec(`DELETE FROM observations WHERE id>? AND id<=?`, base, base+128)
			must(err)
		}
		var free, pages, calls int
		must(db.QueryRow("PRAGMA freelist_count").Scan(&free))
		before := free
		for free > 0 {
			exec(db, "PRAGMA incremental_vacuum(32)")
			var next int
			must(db.QueryRow("PRAGMA freelist_count").Scan(&next))
			if next >= free {
				panic("incremental vacuum made no progress")
			}
			free = next
			calls++
		}
		must(db.QueryRow("PRAGMA page_count").Scan(&pages))
		var count, pending, checkpoints, large int
		must(db.QueryRow("SELECT count(*) FROM entries").Scan(&count))
		must(db.QueryRow("SELECT count(*) FROM intents").Scan(&pending))
		must(db.QueryRow("SELECT count(*) FROM checkpoints").Scan(&checkpoints))
		must(db.QueryRow("SELECT count(*) FROM entries WHERE size=4294967296").Scan(&large))
		if count != total || pending != 0 || checkpoints != 0 || large != 1024 {
			panic("churn invariant mismatch")
		}
		var bad, observations, work, candidates int
		must(db.QueryRow(`SELECT count(*) FROM entries WHERE id%10=0 AND (generation<>? OR etag<>printf('changed-%d-%d',?,id) OR digest<>printf('%064x',id+?))`, cycle, cycle, cycle).Scan(&bad))
		if bad != 0 {
			panic("churn changed-entry mismatch")
		}
		must(db.QueryRow(`SELECT count(*) FROM entries WHERE id>20000 AND ((id%20=1 AND name<>printf('rename-%d-%d',?,id)) OR (id%20=3 AND name<>printf('recreated-%d-%d',?,id)))`, cycle, cycle).Scan(&bad))
		must(db.QueryRow("SELECT count(*) FROM observations").Scan(&observations))
		must(db.QueryRow("SELECT count(*) FROM work").Scan(&work))
		must(db.QueryRow("SELECT count(*) FROM candidates").Scan(&candidates))
		if bad != 0 || observations != 0 || work != (total+10)/20 || candidates != (total+40)/80 {
			panic("churn name/queue/observation mismatch")
		}
		var check string
		must(db.QueryRow("PRAGMA integrity_check").Scan(&check))
		if check != "ok" {
			panic(check)
		}
		fmt.Printf("cycle=%d duration=%s entries=%d large=%d reclaimed_pages=%d vacuum_calls=%d final_pages=%d integrity=%s\n", cycle, time.Since(begin).Round(time.Millisecond), count, large, before, calls, pages, check)
		cache(db, fmt.Sprintf("churn-%d", cycle))
		report(fmt.Sprintf("churn-%d", cycle), start)
		printCgroup(fmt.Sprintf("churn-%d", cycle))
		space(dir, filepath.Join(dir, "experiment.db"))
	}
}
