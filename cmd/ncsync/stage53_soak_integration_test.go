//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"ncsync/internal/audit"
	"ncsync/internal/config"
	"ncsync/internal/dav"
	"ncsync/internal/diagnostics"
	"ncsync/internal/reconcile"
	"ncsync/internal/state"
	"ncsync/internal/volume"
)

const (
	stage53SeedFiles       = 8
	stage53ProducerFiles   = 24
	stage53OutageDuration  = 10 * time.Second
	stage53MetricsInterval = time.Second
)

// TestStage53MixedWorkOutageRecoveryAgainstNextcloud is the bounded mixed-work
// soak runner. The integration script runs it in separate cgroups at 256 MiB,
// 1 GiB and 2 GiB; simulated audit time advances across 72 hours.
func TestStage53MixedWorkOutageRecoveryAgainstNextcloud(t *testing.T) {
	proxyURL := os.Getenv("NCSYNC_STAGE53_URL")
	directURL := os.Getenv("NCSYNC_STAGE53_DIRECT_URL")
	proxyAPI := os.Getenv("NCSYNC_STAGE53_PROXY_API")
	account := os.Getenv("NCSYNC_STAGE53_USER")
	password := os.Getenv("NCSYNC_STAGE53_PASSWORD")
	budget := os.Getenv("NCSYNC_STAGE53_BUDGET")
	storageMode := os.Getenv("NCSYNC_STAGE53_MODE")
	if storageMode == "" {
		storageMode = "dedicated"
	}
	if proxyURL == "" || directURL == "" || proxyAPI == "" || account == "" || password == "" || budget == "" {
		t.Skip("set the disposable stage-5.3 integration environment")
	}
	if storageMode != "dedicated" && storageMode != "directory" {
		t.Fatalf("unsupported stage-5.3 storage mode %q", storageMode)
	}
	budgetBytes, err := stage53BudgetBytes(budget)
	if err != nil {
		t.Fatal(err)
	}
	logs := &stage53LogBuffer{maxBytes: 32 << 10}
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	baselineGoroutines := runtime.NumGoroutine()

	const volumeRoot = "/service-volume"
	storage := map[string]any{"mode": storageMode, "root": volumeRoot}
	if storageMode == "dedicated" {
		storage["mount_identity"] = mountedVolumeIdentity(t, volumeRoot)
	}
	profile := strings.NewReplacer("/", "-", ":", "-").Replace(storageMode + "-" + budget)
	remoteRoot := "fixtures/soak-" + profile
	secretPath := filepath.Join(t.TempDir(), "app-password")
	if err := os.WriteFile(secretPath, []byte(password), 0o600); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "ncsync.json")
	capped := os.Getenv("NCSYNC_STAGE53_CAPPED") == "1"
	resources := map[string]any{"memory_budget": budget, "worker_limit": 4, "http_request_limit": 4, "tcp_connection_limit": 5}
	if capped {
		resources["network_bandwidth"] = "2MiB/s"
		resources["audit_bandwidth"] = "512KiB/s"
	}
	data, err := json.Marshal(map[string]any{
		"schema_version": 2,
		"source":         map[string]any{"url": proxyURL, "account": account, "root": remoteRoot, "secret_file": secretPath},
		"storage":        storage,
		"policy":         map[string]any{"delete_remote": false},
		"resources":      resources,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, output := invokeCLI(t, "enroll", configPath); code != 0 {
		t.Fatalf("enroll isolated soak volume: code=%d output=%q", code, output)
	}
	requestDAV(t, directURL, account, password, "MKCOL", "/fixtures", nil, nil, http.StatusCreated, http.StatusMethodNotAllowed)
	requestDAV(t, directURL, account, password, "MKCOL", "/"+remoteRoot, nil, nil, http.StatusCreated, http.StatusMethodNotAllowed)
	for index := range stage53SeedFiles {
		name := fmt.Sprintf("seed-%02d.bin", index)
		requestDAV(t, directURL, account, password, "PUT", "/"+remoteRoot+"/"+name,
			bytes.NewReader(bytes.Repeat([]byte{byte(index + 1)}, 24<<10)), nil, http.StatusCreated, http.StatusNoContent)
	}
	generation, err := config.LoadGeneration(configPath)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := openEngine(context.Background(), generation)
	if err != nil {
		t.Fatalf("open isolated mixed-work engine: %v", err)
	}
	engineClosed := false
	defer func() {
		if !engineClosed {
			if err := engine.close(); err != nil {
				t.Error(err)
			}
		}
	}()
	if err := engine.reconciler.Run(context.Background()); err != nil {
		t.Fatalf("initial bounded soak population: %v", err)
	}
	// An unowned non-empty directory blocks publication. Its child must survive
	// failed retries until the injected test fault is removed during recovery.
	failureName := "permanent-publication-failure.bin"
	requestDAV(t, directURL, account, password, "PUT", "/"+remoteRoot+"/"+failureName,
		bytes.NewReader(bytes.Repeat([]byte("failure-case"), 2048)), nil, http.StatusCreated, http.StatusNoContent)
	localFailure := filepath.Join(volumeRoot, "mirror", failureName)
	if err := os.Remove(localFailure); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Mkdir(localFailure, 0o700); err != nil {
		t.Fatal(err)
	}
	foreignFile := filepath.Join(localFailure, "foreign-data")
	if err := os.WriteFile(foreignFile, []byte("preserve-unowned-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := engine.reconciler.ScheduleFullScan(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = engine.reconciler.Run(context.Background())
	if work, found, workErr := engine.repository.GetWork(context.Background(), failureName); workErr != nil || !found || work.State != state.WorkContent {
		t.Fatalf("local publication conflict did not remain durable: work=%+v found=%t err=%v", work, found, workErr)
	}
	if content, err := os.ReadFile(foreignFile); err != nil || string(content) != "preserve-unowned-data" {
		t.Fatalf("failed publication altered unowned local data: data=%q err=%v", content, err)
	}
	if err := setStage53ProxyEnabled(t, proxyAPI, false); err != nil {
		t.Fatal(err)
	}

	metrics := newStage53Sampler(t, engine, budgetBytes, logs)
	soakCtx, stopSoak := context.WithCancel(context.Background())
	var soakWorkers sync.WaitGroup
	startStage53Workers(soakCtx, &soakWorkers, engine)
	producerErr := make(chan error, 1)
	go func() {
		for index := range stage53ProducerFiles {
			name := fmt.Sprintf("arriving-%03d.bin", index)
			body := bytes.Repeat([]byte{byte(index)}, 48<<10)
			if err := stage53RequestDAV(directURL, account, password, "PUT", "/"+remoteRoot+"/"+name,
				bytes.NewReader(body), http.StatusCreated, http.StatusNoContent); err != nil {
				producerErr <- err
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		producerErr <- nil
	}()
	metrics.Start(soakCtx)
	outageUntil := time.Now().Add(stage53OutageDuration)
	for time.Now().Before(outageUntil) {
		_ = engine.reconciler.Run(soakCtx)
		time.Sleep(200 * time.Millisecond)
	}
	if err := <-producerErr; err != nil {
		stopSoak()
		soakWorkers.Wait()
		metrics.Stop()
		t.Fatalf("produce new remote work directly during the client outage: %v", err)
	}
	queueAtRestart, err := stage53QueueCount(context.Background(), engine.repository)
	if err != nil || queueAtRestart == 0 {
		stopSoak()
		soakWorkers.Wait()
		metrics.Stop()
		t.Fatalf("outage did not retain durable backlog: queued=%d err=%v", queueAtRestart, err)
	}
	if work, found, workErr := engine.repository.GetWork(context.Background(), failureName); workErr != nil || !found || work.Attempts < 2 {
		stopSoak()
		soakWorkers.Wait()
		metrics.Stop()
		t.Fatalf("permanent local failure did not remain due across retries: work=%+v found=%t err=%v", work, found, workErr)
	}
	stopSoak()
	soakWorkers.Wait()
	metrics.Stop()
	metrics.Log("outage", engine)
	if err := engine.close(); err != nil {
		t.Fatal(err)
	}
	engineClosed = true
	if err := rebuildStage53Repository(generation, directURL, account, password); err != nil {
		t.Fatalf("rebuild state from complete source observations after outage: %v", err)
	}
	if err := setStage53ProxyEnabled(t, proxyAPI, true); err != nil {
		t.Fatal(err)
	}

	// Reopen from the source-rebuilt index and recover unowned rows through normal
	// reconciliation. Audit cycles span 72 simulated hours, not wall-clock days.
	recoveryStarted := time.Now()
	engine, err = openEngine(context.Background(), generation)
	if err != nil {
		t.Fatalf("reopen engine with outage backlog: %v", err)
	}
	engineClosed = false
	abandonedScanID, err := seedStage53Reclamation(t, engine)
	if err != nil {
		t.Fatal(err)
	}
	for index := range stage53ProducerFiles {
		name := fmt.Sprintf("arriving-%03d.bin", index)
		entry, found, entryErr := engine.repository.GetEntry(context.Background(), name)
		if entryErr != nil || !found || entry.Owned || len(entry.Digest) != 0 {
			t.Fatalf("rebuilt source observation %q was not retained as unowned: entry=%+v found=%t err=%v", name, entry, found, entryErr)
		}
	}
	recoveryMetrics := newStage53Sampler(t, engine, budgetBytes, logs)
	recoveryMetrics.Start(context.Background())
	if err := os.RemoveAll(localFailure); err != nil {
		t.Fatalf("remove disposable local conflict during recovery: %v", err)
	}
	baseClock := time.Now().Add(2 * time.Hour)
	fakeClock := baseClock
	soakAuditor, err := audit.New(engine.repository, audit.GuardedLocalFiles{Guard: engine.guard}, engine.client,
		audit.Options{Admission: engine.admission, BatchSize: 16, Monitor: engine.monitor,
			Now: func() time.Time { return fakeClock }, TargetAge: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if err := stage53DriveRecovery(engine, stage53ProducerFiles, failureName); err != nil {
		t.Fatal(err)
	}
	for day := range 4 {
		fakeClock = baseClock.Add(time.Duration(day) * 24 * time.Hour)
		if day > 0 {
			fakeClock = fakeClock.Add(time.Hour)
		}
		for _, kind := range []int{state.AuditLocal, state.AuditRemote} {
			complete := false
			for batch := 0; batch < 256 && !complete; batch++ {
				result, auditErr := soakAuditor.RunBatch(context.Background(), kind)
				if auditErr != nil {
					t.Fatalf("simulated day %d audit kind %d batch %d: %v", day, kind, batch, auditErr)
				}
				complete = result.CycleComplete
				if result.Examined == 0 && !complete {
					break
				}
			}
			if !complete {
				t.Fatalf("simulated day %d audit kind %d did not complete a bounded cycle", day, kind)
			}
		}
		if _, err := engine.runMaintenanceBatch(context.Background()); err != nil {
			t.Fatalf("simulated day %d bounded maintenance: %v", day, err)
		}
		if err := engine.reconciler.Run(context.Background()); err != nil {
			t.Fatalf("simulated day %d reconciliation: %v", day, err)
		}
		localProgress, remoteProgress, err := engine.auditProgress(context.Background())
		if err != nil {
			t.Fatalf("read simulated day %d audit status: %v", day, err)
		}
		if auditCoverage(localProgress, fakeClock) != "current" || auditCoverage(remoteProgress, fakeClock) != "current" {
			t.Fatalf("simulated day %d coverage is not truthfully current: local=%+v remote=%+v", day, localProgress, remoteProgress)
		}
		for _, worker := range engine.monitor.Snapshot(fakeClock).Workers {
			if worker.State == diagnostics.WorkerStalled {
				t.Fatalf("simulated day %d reports false watchdog stall: %+v", day, worker)
			}
		}
	}
	if hasWork, err := engine.repository.HasWork(context.Background()); err != nil || hasWork {
		t.Fatalf("recovery did not drain durable reconciliation work: hasWork=%t err=%v", hasWork, err)
	}
	if _, found, err := engine.repository.GetWork(context.Background(), failureName); err != nil || found {
		t.Fatalf("recovered publication failure remains queued: found=%t err=%v", found, err)
	}
	for index := range stage53ProducerFiles {
		name := fmt.Sprintf("arriving-%03d.bin", index)
		if _, err := os.Stat(filepath.Join(volumeRoot, "mirror", name)); err != nil {
			t.Fatalf("new remote work %q was not recovered: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(volumeRoot, "control", "staging", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("aged owned orphan was not reclaimed during the soak: %v", err)
	}
	if _, found, err := engine.repository.GetScan(context.Background(), abandonedScanID); err != nil || found {
		t.Fatalf("abandoned scan was not reclaimed during the soak: found=%t err=%v", found, err)
	}
	if _, err := engine.runMaintenanceBatch(context.Background()); err != nil {
		t.Fatalf("final reclamation/compaction batch: %v", err)
	}
	finalQueue, err := stage53QueueCount(context.Background(), engine.repository)
	if err != nil || finalQueue != 0 {
		t.Fatalf("recovery queue is not empty: queued=%d err=%v", finalQueue, err)
	}
	recoveryMetrics.Stop()
	recoveryMetrics.Log("complete", engine)
	t.Logf("stage53 recovery_duration=%s storage_mode=%s", time.Since(recoveryStarted), storageMode)
	if maxRSS := max(metrics.MaxRSSBytes(), recoveryMetrics.MaxRSSBytes()); maxRSS > budgetBytes {
		t.Fatalf("cgroup memory peak exceeded selected profile: peak=%d budget=%d", maxRSS, budgetBytes)
	}
	wantContent := bytes.Repeat([]byte("failure-case"), 2048)
	content, err := os.ReadFile(localFailure)
	if err != nil || !bytes.Equal(content, wantContent) {
		t.Fatalf("recovered publication differs: size=%d err=%v", len(content), err)
	}
	if logs.TotalBytes() > 4<<20 || logs.RetainedBytes() > 32<<10 {
		t.Fatalf("soak runtime logs exceed bound: total=%d retained=%d", logs.TotalBytes(), logs.RetainedBytes())
	}
	for _, sample := range append(append([]stage53Sample(nil), metrics.Samples()...), recoveryMetrics.Samples()...) {
		if sample.Queue > 512 || sample.Goroutines > 64 || sample.Threads > 32 || sample.Descriptors > 64 ||
			sample.Sockets > 12 || sample.Artifacts > 1<<30 || sample.ArtifactN > 100_000 ||
			sample.TreeBytes > 1<<30 || sample.TreeInodes > 100_000 {
			t.Fatalf("sample exceeded bounded runtime envelope: %+v", sample)
		}
	}
	if err := engine.close(); err != nil {
		t.Fatal(err)
	}
	engineClosed = true
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baselineGoroutines+12 && time.Now().Before(deadline) {
		runtime.GC()
		time.Sleep(50 * time.Millisecond)
	}
	if count := runtime.NumGoroutine(); count > baselineGoroutines+12 {
		t.Fatalf("goroutines did not return near baseline: baseline=%d current=%d", baselineGoroutines, count)
	}
	if descriptors, sockets := stage53DescriptorCounts(); descriptors > 64 || sockets > 8 {
		t.Fatalf("post-shutdown descriptor/socket count exceeds bound: fds=%d sockets=%d", descriptors, sockets)
	}
}

func stage53BudgetBytes(value string) (int64, error) {
	switch value {
	case "256MiB":
		return 256 << 20, nil
	case "1GiB":
		return 1 << 30, nil
	case "2GiB":
		return 2 << 30, nil
	default:
		return 0, fmt.Errorf("unsupported stage-5.3 profile %q", value)
	}
}

func seedStage53Reclamation(t *testing.T, engine *engine) (int64, error) {
	t.Helper()
	cutoff := time.Now().Add(-8 * 24 * time.Hour)
	ref := "control/staging/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	createPrivateStagingFile(t, engine, ref, []byte("aged soak orphan"), cutoff)
	scan, err := engine.repository.StartScan(context.Background(), "abandoned-soak", cutoff.UnixNano())
	if err != nil {
		return 0, err
	}
	if err := engine.repository.PutScanObservation(context.Background(), state.ScanObservation{
		ScanID: scan.ID, Entry: state.Entry{Path: "abandoned-soak/child", Kind: state.EntryFile, RemoteID: "old-observation"},
	}); err != nil {
		return 0, err
	}
	return scan.ID, nil
}

func rebuildStage53Repository(generation config.Generation, directURL, account, password string) (retErr error) {
	guard, err := volume.Open(generation)
	if err != nil {
		return fmt.Errorf("open enrolled volume for source rebuild: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, guard.Close()) }()

	client, err := dav.New(dav.Options{
		BaseURL: directURL, User: account, Password: password,
		RemotePath: generation.Source().Root, Conns: 2,
	})
	if err != nil {
		return fmt.Errorf("create direct source client for rebuild: %w", err)
	}
	defer client.CloseIdleConnections()

	byPath := make(map[string]state.Entry)
	queued := []string{""}
	visited := make(map[string]struct{})
	for len(queued) != 0 {
		if len(byPath) > 16_384 {
			return errors.New("source rebuild fixture exceeds the bounded observation limit")
		}
		directory := queued[0]
		queued = queued[1:]
		if _, exists := visited[directory]; exists {
			continue
		}
		visited[directory] = struct{}{}
		if err := client.ListTo(context.Background(), directory, 1, func(remote dav.Entry) error {
			kind := state.EntryFile
			if remote.IsDir {
				kind = state.EntryDirectory
			}
			remoteSizeKnown := remote.Size >= 0
			remoteSize := remote.Size
			if !remoteSizeKnown {
				remoteSize = 0
			}
			validator := remote.HTTPETag
			if validator == "" {
				validator = remote.ETag
			}
			var modifiedNS int64
			if remote.MTime > 0 {
				modifiedNS = time.Unix(remote.MTime, 0).UnixNano()
			}
			entry := state.Entry{
				Path: remote.Path, Kind: kind, RemoteID: remote.FileID, Validator: validator,
				RemoteSize: remoteSize, RemoteSizeKnown: remoteSizeKnown, RemoteChecksum: remote.Checksum,
				Encrypted: remote.Encrypted, ModifiedUnixNano: modifiedNS, ObservedUnixNano: time.Now().UnixNano(),
			}
			byPath[entry.Path] = entry
			if remote.IsDir && remote.Path != directory {
				queued = append(queued, remote.Path)
			}
			return nil
		}); err != nil {
			return fmt.Errorf("enumerate source directory %q for rebuild: %w", directory, err)
		}
	}
	if len(byPath) > 16_384 {
		return errors.New("source rebuild fixture exceeds the bounded observation limit")
	}
	observations := make([]state.Entry, 0, len(byPath))
	for _, entry := range byPath {
		observations = append(observations, entry)
	}
	sort.Slice(observations, func(i, j int) bool { return observations[i].Path < observations[j].Path })
	source := func(ctx context.Context, after *string, limit int) ([]state.Entry, bool, error) {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		start := 0
		if after != nil {
			start = sort.Search(len(observations), func(i int) bool { return observations[i].Path > *after })
		}
		end := min(start+limit, len(observations))
		page := append([]state.Entry(nil), observations[start:end]...)
		return page, end == len(observations), nil
	}
	return state.RebuildRepository(context.Background(), guard, 0, source, state.Options{})
}

func setStage53ProxyEnabled(t *testing.T, proxyAPI string, enabled bool) error {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"name": "ncsync-cloud-tls", "listen": "0.0.0.0:8443", "upstream": "caddy:443", "enabled": enabled})
	if err != nil {
		return err
	}
	method, endpoint, status := http.MethodDelete, strings.TrimRight(proxyAPI, "/")+"/proxies/ncsync-cloud-tls", http.StatusNoContent
	var body io.Reader
	if enabled {
		method, endpoint, status = http.MethodPost, strings.TrimRight(proxyAPI, "/")+"/proxies", http.StatusCreated
		body = bytes.NewReader(payload)
	}
	request, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return err
	}
	if enabled {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("set isolated DAV proxy enabled=%t: %w", enabled, err)
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	closeErr := response.Body.Close()
	if response.StatusCode != status || readErr != nil || closeErr != nil {
		return fmt.Errorf("set isolated DAV proxy enabled=%t: HTTP %d read=%v close=%v", enabled, response.StatusCode, readErr, closeErr)
	}
	return nil
}

func stage53RequestDAV(baseURL, account, password, method, remotePath string, body io.Reader, accepted ...int) error {
	request, err := http.NewRequest(method, strings.TrimRight(baseURL, "/")+"/remote.php/dav/files/"+account+remotePath, body)
	if err != nil {
		return err
	}
	request.SetBasicAuth(account, password)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	_, readErr := io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
	closeErr := response.Body.Close()
	if readErr != nil || closeErr != nil {
		return errors.Join(readErr, closeErr)
	}
	for _, expected := range accepted {
		if response.StatusCode == expected {
			return nil
		}
	}
	return fmt.Errorf("DAV %s %s returned HTTP %d", method, remotePath, response.StatusCode)
}

func startStage53Workers(ctx context.Context, workers *sync.WaitGroup, instance *engine) {
	workers.Add(2)
	go func() {
		defer workers.Done()
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = instance.runMaintenanceBatch(ctx)
			}
		}
	}()
	go func() {
		defer workers.Done()
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = instance.auditor.RunBatch(ctx, state.AuditLocal)
				_, _ = instance.auditor.RunBatch(ctx, state.AuditRemote)
			}
		}
	}()
}

func stage53DriveRecovery(instance *engine, producerFiles int, failureName string) error {
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if err := instance.reconciler.Run(context.Background()); err != nil && !errors.Is(err, reconcile.ErrIncomplete) {
			// Durable item failures stay queued; final state determines convergence.
		}
		if _, err := instance.runMaintenanceBatch(context.Background()); err != nil {
			return err
		}
		complete := true
		for index := range producerFiles {
			path := filepath.Join(instance.generation.Volume().Root, "mirror", fmt.Sprintf("arriving-%03d.bin", index))
			if _, err := os.Stat(path); err != nil {
				complete = false
				break
			}
		}
		if complete {
			if _, found, err := instance.repository.GetWork(context.Background(), failureName); err != nil {
				return err
			} else if found {
				_ = instance.reconciler.Run(context.Background())
				if _, found, _ := instance.repository.GetWork(context.Background(), failureName); found {
					complete = false
				}
			}
		}
		if complete {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("recovery did not publish all %d arriving files before deadline", producerFiles)
}

func stage53QueueCount(ctx context.Context, repository *state.Repository) (int, error) {
	count := 0
	for workState := state.WorkDirectoryScan; workState <= state.WorkFullScan; workState++ {
		cursor := state.WorkCursor{}
		for pages := 0; pages < 1024; pages++ {
			items, err := repository.DueWork(ctx, workState, time.Now().Add(365*24*time.Hour).UnixNano(), cursor, 128)
			if err != nil {
				return 0, err
			}
			count += len(items)
			if len(items) < 128 {
				break
			}
			last := items[len(items)-1]
			cursor = state.WorkCursor{DueNS: last.DueNS, Path: last.Path, Valid: true}
			if pages == 1023 {
				return 0, errors.New("durable queue sampling exceeded bounded page count")
			}
		}
	}
	return count, nil
}

type stage53Sample struct {
	Queue, Goroutines, Threads, Descriptors, Sockets, ArtifactN int
	TreeInodes                                                  int
	RSSBytes, CgroupBytes, Artifacts, IndexBytes                int64
	TreeBytes, CapacityBytes, CapacityInodes                    int64
	HeapBytes                                                   uint64
	CPUUserNS, CPUSystemNS, ReadBytes, WriteBytes               int64
}

type stage53Sampler struct {
	t       *testing.T
	engine  *engine
	budget  int64
	logs    *stage53LogBuffer
	mu      sync.Mutex
	stop    chan struct{}
	done    chan struct{}
	samples []stage53Sample
	maxRSS  int64
}

func newStage53Sampler(t *testing.T, engine *engine, budget int64, logs *stage53LogBuffer) *stage53Sampler {
	return &stage53Sampler{t: t, engine: engine, budget: budget, logs: logs, stop: make(chan struct{}), done: make(chan struct{})}
}

func (s *stage53Sampler) Start(ctx context.Context) {
	go func() {
		defer close(s.done)
		ticker := time.NewTicker(stage53MetricsInterval)
		defer ticker.Stop()
		for {
			select {
			case <-s.stop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				sample, err := s.sample()
				if err != nil {
					continue
				}
				s.mu.Lock()
				if len(s.samples) < 512 {
					s.samples = append(s.samples, sample)
				}
				if sample.CgroupBytes > s.maxRSS {
					s.maxRSS = sample.CgroupBytes
				}
				s.mu.Unlock()
			}
		}
	}()
}

func (s *stage53Sampler) Stop() {
	select {
	case <-s.done:
	default:
		close(s.stop)
		<-s.done
	}
}

func (s *stage53Sampler) Samples() []stage53Sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]stage53Sample(nil), s.samples...)
}

func (s *stage53Sampler) MaxRSSBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if peak, err := os.ReadFile("/sys/fs/cgroup/memory.peak"); err == nil {
		if value, parseErr := strconv.ParseInt(strings.TrimSpace(string(peak)), 10, 64); parseErr == nil && value > s.maxRSS {
			return value
		}
	}
	return s.maxRSS
}

func (s *stage53Sampler) sample() (stage53Sample, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	queue, err := stage53QueueCount(ctx, s.engine.repository)
	if err != nil {
		return stage53Sample{}, err
	}
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	status, _ := os.ReadFile("/proc/self/status")
	descriptors, sockets := stage53DescriptorCounts()
	cgroup, _ := os.ReadFile("/sys/fs/cgroup/memory.current")
	cgroupBytes, _ := strconv.ParseInt(strings.TrimSpace(string(cgroup)), 10, 64)
	root := s.engine.generation.Volume().Root
	artifacts, artifactCount := stage53ArtifactSize(filepath.Join(root, "control"))
	indexBytes := int64(0)
	if info, statErr := os.Stat(filepath.Join(root, "control", "index.sqlite")); statErr == nil {
		indexBytes = info.Size()
	}
	treeBytes, treeInodes, err := stage53TreeUsage(root)
	if err != nil {
		return stage53Sample{}, err
	}
	capacity, err := s.engine.guard.Capacity()
	if err != nil {
		return stage53Sample{}, err
	}
	var usage syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &usage)
	readBytes, writeBytes := stage53IOBytes()
	return stage53Sample{
		Queue: queue, Goroutines: runtime.NumGoroutine(), Threads: metricFromStatus(string(status), "Threads"),
		Descriptors: descriptors, Sockets: sockets, RSSBytes: int64(metricFromStatus(string(status), "VmRSS")) * 1024,
		CgroupBytes: cgroupBytes, Artifacts: artifacts, ArtifactN: artifactCount, IndexBytes: indexBytes,
		TreeBytes: treeBytes, TreeInodes: treeInodes, CapacityBytes: capacity.AvailableBytes,
		CapacityInodes: capacity.AvailableInodes, HeapBytes: memory.HeapAlloc,
		CPUUserNS: usage.Utime.Sec*1e9 + usage.Utime.Usec*1e3, CPUSystemNS: usage.Stime.Sec*1e9 + usage.Stime.Usec*1e3,
		ReadBytes: readBytes, WriteBytes: writeBytes,
	}, nil
}

func (s *stage53Sampler) Log(phase string, instance *engine) {
	sample, err := s.sample()
	if err != nil {
		s.t.Logf("stage53 phase=%s metrics unavailable: %v", phase, err)
		return
	}
	s.t.Logf("stage53 phase=%s budget=%d plan=%+v queue=%d goroutines=%d threads=%d fds=%d sockets=%d rss=%d cgroup=%d cgroup_peak=%d heap=%d index=%d artifacts=%d artifact_files=%d tree_bytes=%d tree_inodes=%d available_bytes=%d available_inodes=%d cpu_user_ns=%d cpu_system_ns=%d read_bytes=%d write_bytes=%d logs_total=%d logs_retained=%d samples=%d",
		phase, s.budget, instance.admission.Plan(), sample.Queue, sample.Goroutines, sample.Threads, sample.Descriptors, sample.Sockets,
		sample.RSSBytes, sample.CgroupBytes, s.MaxRSSBytes(), sample.HeapBytes, sample.IndexBytes, sample.Artifacts,
		sample.ArtifactN, sample.TreeBytes, sample.TreeInodes, sample.CapacityBytes, sample.CapacityInodes,
		sample.CPUUserNS, sample.CPUSystemNS, sample.ReadBytes, sample.WriteBytes, s.logs.TotalBytes(),
		s.logs.RetainedBytes(), len(s.Samples()))
}

func stage53TreeUsage(root string) (int64, int, error) {
	var bytes int64
	inodes := 0
	err := filepath.WalkDir(root, func(_ string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		inodes++
		if info.Mode().IsRegular() {
			bytes += info.Size()
		}
		return nil
	})
	return bytes, inodes, err
}

type stage53LogBuffer struct {
	mu       sync.Mutex
	maxBytes int
	total    int64
	retained []byte
}

func (w *stage53LogBuffer) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.total += int64(len(data))
	remaining := w.maxBytes - len(w.retained)
	if remaining > 0 {
		w.retained = append(w.retained, data[:min(len(data), remaining)]...)
	}
	return len(data), nil
}

func (w *stage53LogBuffer) TotalBytes() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.total
}

func (w *stage53LogBuffer) RetainedBytes() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.retained)
}

func metricFromStatus(status, key string) int {
	for _, line := range strings.Split(status, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.TrimSuffix(fields[0], ":") == key {
			value, _ := strconv.Atoi(fields[1])
			return value
		}
	}
	return 0
}

func stage53IOBytes() (readBytes, writeBytes int64) {
	data, err := os.ReadFile("/proc/self/io")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		value, _ := strconv.ParseInt(fields[1], 10, 64)
		switch strings.TrimSuffix(fields[0], ":") {
		case "read_bytes":
			readBytes = value
		case "write_bytes":
			writeBytes = value
		}
	}
	return readBytes, writeBytes
}

func stage53DescriptorCounts() (descriptors, sockets int) {
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return 0, 0
	}
	for _, entry := range entries {
		descriptors++
		link, err := os.Readlink(filepath.Join("/proc/self/fd", entry.Name()))
		if err == nil && strings.HasPrefix(link, "socket:") {
			sockets++
		}
	}
	return descriptors, sockets
}

func stage53ArtifactSize(root string) (int64, int) {
	var total int64
	count := 0
	_ = filepath.WalkDir(root, func(_ string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		count++
		if !entry.IsDir() {
			if info, statErr := entry.Info(); statErr == nil {
				total += info.Size()
			}
		}
		if count >= 100_001 {
			return filepath.SkipAll
		}
		return nil
	})
	return total, count
}
