// This standalone experiment is not a production repository implementation.
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"modernc.org/sqlite"
)

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func exec(db *sql.DB, q string) { _, err := db.Exec(q); must(err) }

// SQLite reports current cache use, not its peak. Sampling happens at phase
// boundaries and after each backup step, not concurrently inside SQLite calls.
func cache(db *sql.DB, label string) {
	conn, err := db.Conn(context.Background())
	must(err)
	must(conn.Raw(func(raw any) error {
		status, ok := raw.(sqlite.DBStatus)
		if !ok {
			return fmt.Errorf("driver lacks DBStatus")
		}
		used, _, err := status.Status(sqlite.DBStatusCacheUsed, false)
		if err == nil {
			fmt.Printf("cache phase=%s bytes=%d\n", label, used)
		}
		return err
	}))
	must(conn.Close())
}

type monitor struct {
	stop                       chan struct{}
	done                       chan struct{}
	mu                         sync.Mutex
	peak, files, bytes, blocks int64
	dirty, writeback           int64
	journal                    int64
	goroutines, fds            int
}

// Polling can miss short-lived peaks; memory.peak is the kernel high-water mark.
func startMonitor(dir string) *monitor {
	m := &monitor{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(m.done)
		tick := time.NewTicker(5 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-m.stop:
				return
			case <-tick.C:
			}
			var current int64
			b, err := os.ReadFile("/sys/fs/cgroup/memory.current")
			if err == nil {
				_, _ = fmt.Sscan(string(b), &current)
			}
			var dirty, writeback int64
			stat, err := os.ReadFile("/sys/fs/cgroup/memory.stat")
			if err == nil {
				for _, line := range strings.Split(string(stat), "\n") {
					if strings.HasPrefix(line, "file_dirty ") {
						_, _ = fmt.Sscan(line, new(string), &dirty)
					}
					if strings.HasPrefix(line, "file_writeback ") {
						_, _ = fmt.Sscan(line, new(string), &writeback)
					}
				}
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			var size, count, allocated, journal int64
			for _, entry := range entries {
				info, err := entry.Info()
				if err == nil && info.Mode().IsRegular() {
					size += info.Size()
					if strings.HasSuffix(entry.Name(), "-journal") {
						journal += info.Size()
					}
					count++
					if stat, ok := info.Sys().(*syscall.Stat_t); ok {
						allocated += stat.Blocks * 512
					}
				}
			}
			fds, _ := os.ReadDir("/proc/self/fd")
			goroutines := runtime.NumGoroutine()
			m.mu.Lock()
			if journal > m.journal {
				m.journal = journal
			}
			if goroutines > m.goroutines {
				m.goroutines = goroutines
			}
			if len(fds) > m.fds {
				m.fds = len(fds)
			}
			if current > m.peak {
				m.peak = current
			}
			if size > m.bytes {
				m.bytes = size
			}
			if count > m.files {
				m.files = count
			}
			if allocated > m.blocks {
				m.blocks = allocated
			}
			if dirty > m.dirty {
				m.dirty = dirty
			}
			if writeback > m.writeback {
				m.writeback = writeback
			}
			m.mu.Unlock()
		}
	}()
	return m
}

func (m *monitor) finish() {
	close(m.stop)
	<-m.done
	fmt.Printf("sampled_peak_memory=%d sampled_peak_file_bytes=%d sampled_peak_allocated_bytes=%d sampled_peak_files=%d sampled_dirty=%d sampled_writeback=%d\n", m.peak, m.bytes, m.blocks, m.files, m.dirty, m.writeback)
	fmt.Printf("sampled_journal_bytes=%d sampled_goroutines=%d sampled_fds=%d\n", m.journal, m.goroutines, m.fds)
}

func printCgroup(label string) {
	for _, name := range []string{"memory.current", "memory.peak", "memory.events", "memory.stat"} {
		b, err := os.ReadFile("/sys/fs/cgroup/" + name)
		if err != nil {
			fmt.Printf("%s %s unavailable: %v\n", label, name, err)
			continue
		}
		if name == "memory.stat" {
			for _, line := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(line, "anon ") || strings.HasPrefix(line, "file ") || strings.HasPrefix(line, "file_dirty ") || strings.HasPrefix(line, "file_writeback ") || strings.HasPrefix(line, "kernel ") {
					fmt.Printf("%s %s\n", label, line)
				}
			}
		} else {
			fmt.Printf("%s %s=%q\n", label, name, strings.TrimSpace(string(b)))
		}
	}
}

// Backup is an experiment, not a migration/publish protocol. Flush and request
// eviction of clean pages after each step; fadvise is advisory, not a limit.
func backup(db *sql.DB, source, dest string) {
	conn, err := db.Conn(context.Background())
	must(err)
	must(conn.Raw(func(raw any) error {
		b, err := raw.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		}).NewBackup(dest)
		if err != nil {
			return err
		}
		finished := false
		defer func() {
			if !finished {
				_ = b.Finish()
			}
		}()
		src, err := os.Open(source)
		if err != nil {
			return err
		}
		defer func() {
			if err := src.Close(); err != nil {
				log.Printf("close source: %v", err)
			}
		}()
		dst, err := os.OpenFile(dest, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		defer func() {
			if err := dst.Close(); err != nil {
				log.Printf("close copy: %v", err)
			}
		}()
		var steps, maxCache int
		for {
			more, err := b.Step(128)
			if err != nil {
				return err
			}
			steps++
			used, _, err := raw.(sqlite.DBStatus).Status(sqlite.DBStatusCacheUsed, false)
			if err != nil {
				return err
			}
			if used > maxCache {
				maxCache = used
			}
			if err = dst.Sync(); err != nil {
				return err
			}
			if err = dropFileCache(dst); err != nil {
				return err
			}
			if err = dropFileCache(src); err != nil {
				return err
			}
			if !more {
				break
			}
		}
		err = b.Finish()
		finished = true
		fmt.Printf("backup_steps=%d source_cache_max_sampled=%d\n", steps, maxCache)
		return err
	}))
	must(conn.Close())
}

func report(label string, start time.Time) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	peak, _ := os.ReadFile("/sys/fs/cgroup/memory.peak")
	events, _ := os.ReadFile("/sys/fs/cgroup/memory.events")
	status, _ := os.ReadFile("/proc/self/status")
	for _, line := range strings.Split(string(status), "\n") {
		if strings.HasPrefix(line, "VmHWM:") {
			fmt.Printf("%s ", line)
		}
	}
	fmt.Printf("phase=%s elapsed=%s go_heap=%d cgroup_peak=%s events=%q\n", label, time.Since(start).Round(time.Millisecond), m.HeapAlloc, strings.TrimSpace(string(peak)), strings.TrimSpace(string(events)))
}

func main() {
	small := flag.Int("small", 200000, "number of synthetic small-file records")
	reserve := flag.Int("service-mib", 0, "synthetic touched anonymous service reserve")
	maintenance := flag.String("maintenance", "backup", "maintenance experiment: backup, vacuum, churn or generation")
	cycles := flag.Int("cycles", 5, "full observation/churn cycles in churn mode")
	cacheMiB := flag.Int("cache-mib", 16, "SQLite suggested cache size in MiB")
	softMiB := flag.Int("go-mib", 160, "Go soft memory limit in MiB")
	crashDir := flag.String("crash-dir", "", "internal process-termination fixture directory")
	crashName := flag.String("crash-name", "", "internal generation pointer value")
	crashPhase := flag.String("crash-phase", "", "internal crash phase: before-publish or after-rename")
	flag.Parse()
	if *crashPhase != "" {
		crashChild(*crashDir, *crashName, *crashPhase)
	}
	if *small < 1 || *reserve < 0 || *cycles < 1 || *cacheMiB < 1 || *softMiB < 1 || (*maintenance != "backup" && *maintenance != "vacuum" && *maintenance != "churn" && *maintenance != "generation") {
		log.Fatal("invalid workload")
	}
	runtime.GOMAXPROCS(1)
	debug.SetMemoryLimit(int64(*softMiB) << 20)
	service := make([]byte, *reserve<<20)
	for i := 0; i < len(service); i += 4096 {
		service[i] = 1
	}
	dir, err := os.MkdirTemp("", "ncsync-store-experiment-")
	must(err)
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			log.Printf("remove disposable directory: %v", err)
		}
	}()
	source, dest := filepath.Join(dir, "experiment.db"), filepath.Join(dir, "copy.db")
	m := startMonitor(dir)
	start := time.Now()
	var stopService func()
	if *maintenance == "churn" || *maintenance == "generation" {
		stopService = startService()
	}
	db, err := sql.Open("sqlite", source)
	must(err)
	db.SetMaxOpenConns(1)
	exec(db, "PRAGMA journal_mode=DELETE")
	exec(db, "PRAGMA synchronous=FULL")
	exec(db, fmt.Sprintf("PRAGMA cache_size=-%d", *cacheMiB*1024))
	exec(db, "PRAGMA mmap_size=0")
	exec(db, "PRAGMA temp_store=FILE")
	exec(db, "PRAGMA auto_vacuum=INCREMENTAL")
	if *maintenance == "churn" || *maintenance == "generation" {
		exec(db, "PRAGMA max_page_count=65536") // 256 MiB at the verified 4-KiB page size.
		var pageSize int
		must(db.QueryRow("PRAGMA page_size").Scan(&pageSize))
		if pageSize != 4096 {
			log.Fatal("unexpected page size")
		}
		if *maintenance == "churn" {
			fmt.Printf("churn_limits service_mib=%d go_soft_mib=%d cache_mib=%d transaction_ids=128 vacuum_pages=32 db_cap_bytes=268435456\n", *reserve, *softMiB, *cacheMiB)
		} else {
			fmt.Printf("generation_limits service_mib=%d go_soft_mib=%d cache_mib=%d transaction_ids=128 db_cap_bytes=268435456\n", *reserve, *softMiB, *cacheMiB)
		}
	}
	var cacheSetting, mmapSetting, autoVacuum int64
	var journal string
	must(db.QueryRow("PRAGMA cache_size").Scan(&cacheSetting))
	must(db.QueryRow("PRAGMA mmap_size").Scan(&mmapSetting))
	must(db.QueryRow("PRAGMA auto_vacuum").Scan(&autoVacuum))
	must(db.QueryRow("PRAGMA journal_mode").Scan(&journal))
	if cacheSetting != -int64(*cacheMiB)*1024 || mmapSetting != 0 || autoVacuum != 2 || journal != "delete" {
		log.Fatal("unexpected SQLite settings")
	}
	exec(db, `CREATE TABLE entries(id INTEGER PRIMARY KEY, parent INTEGER NOT NULL, name TEXT NOT NULL, kind INTEGER NOT NULL, size INTEGER NOT NULL, etag TEXT NOT NULL, digest TEXT NOT NULL, generation INTEGER NOT NULL, due INTEGER NOT NULL, flags INTEGER NOT NULL, mtime INTEGER NOT NULL, remote_id TEXT NOT NULL)`)
	exec(db, `CREATE UNIQUE INDEX names ON entries(parent,name)`)
	exec(db, `CREATE INDEX entry_work ON entries(flags,due,id)`)
	exec(db, `CREATE INDEX generation ON entries(generation,id)`)
	exec(db, `CREATE TABLE observations(id INTEGER PRIMARY KEY, generation INTEGER NOT NULL, parent INTEGER NOT NULL, etag TEXT NOT NULL, size INTEGER NOT NULL, remote_id TEXT NOT NULL)`)
	exec(db, `CREATE INDEX observations_parent ON observations(generation,parent,id)`)
	exec(db, `CREATE TABLE work(id INTEGER PRIMARY KEY, class INTEGER NOT NULL, due INTEGER NOT NULL, generation INTEGER NOT NULL)`)
	exec(db, `CREATE INDEX work_due ON work(class,due,id)`)
	exec(db, `CREATE TABLE candidates(id INTEGER PRIMARY KEY, first_seen INTEGER NOT NULL, generation INTEGER NOT NULL)`)
	if *maintenance == "generation" {
		exec(db, `CREATE TABLE intents(id INTEGER PRIMARY KEY,version INTEGER NOT NULL,payload TEXT NOT NULL)`)
		exec(db, `CREATE TABLE checkpoints(id INTEGER PRIMARY KEY,offset INTEGER NOT NULL,digest TEXT NOT NULL)`)
		exec(db, `CREATE TABLE schema_meta(version INTEGER NOT NULL)`)
		exec(db, `INSERT INTO schema_meta(version) VALUES(1)`)
	}
	total := *small + 20000 + 1024
	batch := 500
	if *maintenance == "churn" || *maintenance == "generation" {
		batch = 128
	}
	for base := 0; base < total; base += batch {
		tx, err := db.Begin()
		must(err)
		stmt, err := tx.Prepare(`INSERT INTO entries VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`)
		must(err)
		for i := base; i < base+batch && i < total; i++ {
			e := sourceEntry(i, *small)
			if *maintenance == "churn" {
				e.name = fmt.Sprintf("item-%08d-%s", i, strings.Repeat("x", 24+(i%200)))
				if i >= 20000 && i < 30000 {
					e.parent = 1 // One wide directory in addition to the distributed tree.
				}
				if i >= 19976 && i < 20000 {
					e.parent = int64(i) // A 24-directory chain, represented by parent IDs.
					e.name = fmt.Sprintf("item-%08d-%s", i, strings.Repeat("x", 24))
				}
			}
			_, err = stmt.Exec(e.id, e.parent, e.name, e.kind, e.size, e.etag, e.digest, e.generation, e.due, e.flags, e.mtime, e.remoteID)
			must(err)
		}
		must(stmt.Close())
		must(tx.Commit())
	}
	for base := 0; base < total; base += batch {
		tx, err := db.Begin()
		must(err)
		_, err = tx.Exec(`INSERT INTO observations SELECT id,generation,parent,etag,size,remote_id FROM entries WHERE id>? AND id<=?`, base, base+batch)
		must(err)
		_, err = tx.Exec(`INSERT INTO work SELECT id,flags,due,generation FROM entries WHERE id>? AND id<=? AND id%10=0`, base, base+batch)
		must(err)
		_, err = tx.Exec(`INSERT INTO candidates SELECT id,mtime,generation FROM entries WHERE id>? AND id<=? AND id%40=0`, base, base+batch)
		must(err)
		must(tx.Commit())
	}
	report("populate", start)
	cache(db, "populate")
	last, count := 0, 0
	for {
		rows, err := db.Query(`SELECT id,name,size,digest FROM entries WHERE id>? ORDER BY id LIMIT 256`, last)
		must(err)
		n := 0
		for rows.Next() {
			var name, digest string
			var size int64
			must(rows.Scan(&last, &name, &size, &digest))
			n++
			count++
		}
		must(rows.Err())
		must(rows.Close())
		if n == 0 {
			break
		}
	}
	if count != total {
		log.Fatalf("count %d != %d", count, total)
	}
	var actual int
	must(db.QueryRow(`SELECT count(*) FROM entries WHERE size=4294967296`).Scan(&actual))
	if actual != 1024 {
		log.Fatalf("large records %d", actual)
	}
	var observations, work, candidates int
	must(db.QueryRow(`SELECT count(*) FROM observations`).Scan(&observations))
	must(db.QueryRow(`SELECT count(*) FROM work`).Scan(&work))
	must(db.QueryRow(`SELECT count(*) FROM candidates`).Scan(&candidates))
	if observations != total || work != total/10 || candidates != total/40 {
		log.Fatalf("unexpected auxiliary counts: %d %d %d", observations, work, candidates)
	}
	fmt.Printf("observations=%d work=%d candidates=%d\n", observations, work, candidates)
	fmt.Printf("records=%d large_4GiB=%d batch=256\n", count, actual)
	report("iterate", start)
	cache(db, "iterate")
	if *maintenance == "churn" {
		runChurn(db, dir, total, *cycles, start)
		before := fingerprint(db)
		must(db.Close())
		db, err = sql.Open("sqlite", source)
		must(err)
		db.SetMaxOpenConns(1)
		exec(db, fmt.Sprintf("PRAGMA cache_size=-%d", *cacheMiB*1024))
		exec(db, "PRAGMA mmap_size=0")
		if fingerprint(db) != before {
			log.Fatal("clean reopen fingerprint mismatch")
		}
		fmt.Printf("clean_reopen_sha256=%s\n", before)
		must(db.Close())
		stopService()
		printCgroup("churn-final")
		m.finish()
		checkHeadroom()
		runtime.KeepAlive(service)
		return
	}
	if *maintenance == "generation" {
		runGeneration(db, source, dir, total, *small, *cacheMiB, start)
		if stopService != nil {
			stopService()
		}
		printCgroup("generation-final")
		m.finish()
		checkHeadroom()
		runtime.KeepAlive(service)
		return
	}
	// Model bounded reclamation of old observations, not a production retention policy.
	for base := 0; base < 40000; base += 500 {
		_, err := db.Exec(`DELETE FROM observations WHERE id>? AND id<=?`, base, base+500)
		must(err)
	}
	var freeBefore, freeAfter int
	must(db.QueryRow("PRAGMA freelist_count").Scan(&freeBefore))
	for i := 0; i < freeBefore+1; i++ {
		exec(db, "PRAGMA incremental_vacuum(128)")
		must(db.QueryRow("PRAGMA freelist_count").Scan(&freeAfter))
		if freeAfter == 0 {
			break
		}
	}
	if freeBefore == 0 || freeAfter != 0 {
		log.Fatalf("incremental reclamation incomplete: before=%d after=%d", freeBefore, freeAfter)
	}
	fmt.Printf("reclamation_freelist_before=%d after=%d\n", freeBefore, freeAfter)
	report("incremental-reclamation", start)
	cache(db, "incremental-reclamation")
	var check string
	must(db.QueryRow("PRAGMA quick_check").Scan(&check))
	if check != "ok" {
		log.Fatal(check)
	}
	var sourceCount, sourceIDs, sourceSizes, sourceObservations int64
	must(db.QueryRow("SELECT count(*), sum(id), sum(size) FROM entries").Scan(&sourceCount, &sourceIDs, &sourceSizes))
	must(db.QueryRow("SELECT count(*) FROM observations").Scan(&sourceObservations))
	cache(db, "quick-check")
	if *maintenance == "vacuum" {
		printCgroup("before-vacuum")
		exec(db, "VACUUM")
		report("vacuum", start)
		cache(db, "vacuum")
		printCgroup("after-vacuum")
		must(db.QueryRow("PRAGMA quick_check").Scan(&check))
		if check != "ok" {
			log.Fatal(check)
		}
		var count, ids, sizes, observations int64
		must(db.QueryRow("SELECT count(*), sum(id), sum(size) FROM entries").Scan(&count, &ids, &sizes))
		must(db.QueryRow("SELECT count(*) FROM observations").Scan(&observations))
		if count != sourceCount || ids != sourceIDs || sizes != sourceSizes || observations != sourceObservations {
			log.Fatal("vacuum aggregate mismatch")
		}
		fmt.Printf("vacuum_entries=%d vacuum_observations=%d id_sum=%d size_sum=%d\n", count, observations, ids, sizes)
		must(db.Close())
		printCgroup("after-vacuum-check")
		m.finish()
		runtime.KeepAlive(service)
		return
	}
	printCgroup("before-backup")
	backup(db, source, dest)
	printCgroup("after-backup")
	for _, path := range []string{source, dest} {
		info, err := os.Stat(path)
		must(err)
		fmt.Printf("file=%s bytes=%d\n", path, info.Size())
	}
	report("quick-check-and-backup", start)
	// Quiesce the source before verification to avoid overlapping two caches.
	must(db.Close())
	printCgroup("after-source-close")
	copyDB, err := sql.Open("sqlite", dest)
	must(err)
	copyDB.SetMaxOpenConns(1)
	exec(copyDB, "PRAGMA cache_size=-16384")
	exec(copyDB, "PRAGMA mmap_size=0")
	must(copyDB.QueryRow("PRAGMA quick_check").Scan(&check))
	if check != "ok" {
		log.Fatal(check)
	}
	var copied, ids, sizes, copiedObservations int64
	must(copyDB.QueryRow("SELECT count(*), sum(id), sum(size) FROM entries").Scan(&copied, &ids, &sizes))
	must(copyDB.QueryRow("SELECT count(*) FROM observations").Scan(&copiedObservations))
	if copied != sourceCount || ids != sourceIDs || sizes != sourceSizes || copiedObservations != sourceObservations {
		log.Fatal("copy aggregate mismatch")
	}
	fmt.Printf("copy_entries=%d copy_observations=%d id_sum=%d size_sum=%d\n", copied, copiedObservations, ids, sizes)
	cache(copyDB, "copy-check")
	must(copyDB.Close())
	printCgroup("after-copy-check")
	m.finish()
	runtime.KeepAlive(service)
}
