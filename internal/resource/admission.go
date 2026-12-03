// Package resource derives bounded runtime budgets and shares admission across
// transport, worker, memory and staging owners.
package resource

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"
	"golang.org/x/time/rate"
	"ncsync/internal/diagnostics"
)

const (
	minimumMemoryBytes  = int64(256 << 20)
	transferObjectCap   = int64(4 << 30)
	maxRateBurst        = 1 << 20
	maxAuditRateChunk   = 64 << 10
	controlBurstReserve = int64(64 << 10)
	reservedDescriptors = int64(32)
	maxSQLiteCacheKiB   = int64(1<<31 - 1)
)

// Requested contains optional user ceilings. Zero selects automatic behavior;
// an unlimited network rate is also represented by zero.
type Requested struct {
	MemoryBudgetBytes     int64
	GoMemoryLimitBytes    int64
	CPULimit              float64
	WorkerLimit           int
	HTTPRequestLimit      int
	TCPConnectionLimit    int
	NetworkBytesPerSecond int64
	AuditBytesPerSecond   int64
}

// Host is the allocation visible to the process. A zero hard-memory limit,
// CPU quota or descriptor limit means that the host did not provide one.
type Host struct {
	CPUs            float64
	HardMemoryBytes int64
	DescriptorLimit int64
}

// Plan contains effective ceilings. Values are computed without eagerly
// allocating buffers or permits.
type Plan struct {
	MemoryBudgetBytes     int64
	GoMemoryLimitBytes    int64
	CacheTargetBytes      int64
	CPUs                  float64
	Workers               int64
	DownloadWorkers       int64
	ListingWorkers        int64
	Queue                 int64
	Descriptors           int64
	Requests              int64
	DataRequests          int64
	Sockets               int64
	MemoryReservations    int64
	StagingBytes          int64
	StagingInodes         int64
	NetworkBytesPerSecond int64
	AuditBytesPerSecond   int64
	PushEnabled           bool
}

// Derive combines configured limits with detected allocation constraints.
// Explicit values only lower automatic ceilings; they cannot exceed the host.
func Derive(requested Requested, host Host) (Plan, error) {
	if requested.WorkerLimit < 0 || requested.HTTPRequestLimit < 0 || requested.TCPConnectionLimit < 0 || requested.NetworkBytesPerSecond < 0 || requested.AuditBytesPerSecond < 0 || requested.GoMemoryLimitBytes < 0 {
		return Plan{}, errors.New("resource ceilings must be positive when set")
	}
	budget := requested.MemoryBudgetBytes
	if budget == 0 {
		budget = 1 << 30
	}
	if host.HardMemoryBytes > 0 && host.HardMemoryBytes < budget {
		budget = host.HardMemoryBytes
	}
	if budget < minimumMemoryBytes {
		return Plan{}, fmt.Errorf("effective memory budget is below %d bytes", minimumMemoryBytes)
	}

	cpu := host.CPUs
	if cpu <= 0 || math.IsNaN(cpu) || math.IsInf(cpu, 0) {
		cpu = 1
	}
	if requested.CPULimit > 0 && requested.CPULimit < cpu {
		cpu = requested.CPULimit
	}
	if requested.CPULimit < 0 || math.IsNaN(requested.CPULimit) || math.IsInf(requested.CPULimit, 0) {
		return Plan{}, errors.New("CPU limit must be a finite positive quota when set")
	}

	fdLimit := host.DescriptorLimit
	if fdLimit <= 0 {
		fdLimit = 256
	}
	fdAvailable := fdLimit - reservedDescriptors
	if fdAvailable < 1 {
		fdAvailable = 1
	}

	// Buffers and parser state are demand-filled. This coarse allowance leaves
	// the Go/non-Go headroom selected by the configuration profile untouched.
	workerMemory := budget - max(int64(176<<20), budget/4)
	goMemoryLimit := workerMemory
	if requested.GoMemoryLimitBytes > 0 {
		if requested.GoMemoryLimitBytes > goMemoryLimit {
			return Plan{}, errors.New("go memory limit exceeds the effective budget-derived limit")
		}
		goMemoryLimit = requested.GoMemoryLimitBytes
	}
	cacheLimitKiB := min(int64(int(^uint(0)>>1)), maxSQLiteCacheKiB)
	if budget/64/1024 > cacheLimitKiB {
		return Plan{}, errors.New("effective memory budget exceeds the supported cache-target integer range")
	}
	memoryWorkers := workerMemory / (8 << 20)
	if memoryWorkers < 1 {
		memoryWorkers = 1
	}
	downloads := min(ceilBounded(2*cpu, memoryWorkers), memoryWorkers)
	listings := min(ceilBounded(cpu, memoryWorkers), memoryWorkers)
	workers := min(downloads+listings, memoryWorkers)
	if requested.WorkerLimit > 0 {
		workers = min(workers, int64(requested.WorkerLimit))
	}
	if workers < 1 {
		workers = 1
	}

	requests := workers
	if requested.HTTPRequestLimit > 0 {
		requests = min(requests, int64(requested.HTTPRequestLimit))
	}
	sockets := requests + 1 // one socket is kept available for optional push
	if requested.TCPConnectionLimit > 0 {
		sockets = min(sockets, int64(requested.TCPConnectionLimit))
	}
	sockets = min(sockets, fdAvailable)
	if sockets < 1 {
		sockets = 1
	}
	pushEnabled := sockets > 1
	if pushEnabled {
		requests = min(requests, sockets-1)
	} else {
		requests = 1
	}
	if requested.HTTPRequestLimit > 0 {
		requests = min(requests, int64(requested.HTTPRequestLimit))
	}
	if requests < 1 {
		requests = 1
	}
	dataRequests := requests
	if requests > 1 {
		dataRequests-- // keep one request slot available for control and shutdown work.
	}
	stagingBytes := int64(math.MaxInt64)
	if workers <= math.MaxInt64/transferObjectCap {
		stagingBytes = workers * transferObjectCap
	}
	return Plan{
		MemoryBudgetBytes:     budget,
		GoMemoryLimitBytes:    goMemoryLimit,
		CacheTargetBytes:      budget / 64,
		CPUs:                  cpu,
		Workers:               workers,
		DownloadWorkers:       downloads,
		ListingWorkers:        listings,
		Queue:                 max(1, workers*2),
		Descriptors:           fdAvailable,
		Requests:              requests,
		DataRequests:          dataRequests,
		Sockets:               sockets,
		MemoryReservations:    max(int64(1<<20), budget-workerMemory),
		StagingBytes:          stagingBytes,
		StagingInodes:         max(int64(1), workers*2),
		NetworkBytesPerSecond: requested.NetworkBytesPerSecond,
		AuditBytesPerSecond:   requested.AuditBytesPerSecond,
		PushEnabled:           pushEnabled,
	}, nil
}

func ceilBounded(value float64, ceiling int64) int64 {
	if value <= 1 {
		return 1
	}
	if value >= float64(ceiling) {
		return ceiling
	}
	return int64(math.Ceil(value))
}

// Class identifies one independently bounded permit pool.
type Class uint8

const (
	Worker Class = iota
	Queue
	Descriptor
	Memory
	StagingByte
	StagingInode
	Request
	ControlRequest
	Socket
)

// Admission is a shared collection of weighted permits and an optional
// aggregate application-byte limiter.
type Admission struct {
	plan         Plan
	pools        map[Class]*semaphore.Weighted
	limiter      *priorityLimiter
	auditLimiter *rate.Limiter
	throttle     atomic.Int64
}

func NewAdmission(plan Plan) *Admission {
	limits := map[Class]int64{
		Worker: plan.Workers, Queue: plan.Queue, Descriptor: plan.Descriptors,
		Memory: plan.MemoryReservations, StagingByte: plan.StagingBytes,
		StagingInode: plan.StagingInodes, Request: plan.DataRequests,
		ControlRequest: min(int64(1), plan.Requests), Socket: plan.Sockets,
	}
	admission := &Admission{plan: plan, pools: make(map[Class]*semaphore.Weighted, len(limits))}
	if plan.Requests == 1 {
		shared := semaphore.NewWeighted(1)
		admission.pools[Request] = shared
		admission.pools[ControlRequest] = shared
	}
	for class, limit := range limits {
		if plan.Requests == 1 && (class == Request || class == ControlRequest) {
			continue
		}
		if limit < 1 {
			limit = 1
		}
		admission.pools[class] = semaphore.NewWeighted(limit)
	}
	if plan.NetworkBytesPerSecond > 0 {
		admission.limiter = newPriorityLimiter(plan.NetworkBytesPerSecond, maxRateBurst)
	}
	if plan.AuditBytesPerSecond > 0 {
		admission.auditLimiter = rate.NewLimiter(rate.Limit(plan.AuditBytesPerSecond), maxRateBurst)
	}
	return admission
}

// Plan returns the immutable effective limits used by this admission object.
func (a *Admission) Plan() Plan { return a.plan }

// ReadChunkLimit divides most of the configured burst among HTTP readers and
// leaves one bounded push-message allowance, limiting aggregate read-ahead.
func (a *Admission) ReadChunkLimit() int {
	if a.limiter == nil {
		return maxRateBurst
	}
	requests := a.plan.Requests
	if requests < 1 {
		requests = 1
	}
	return int(max(int64(1), (int64(maxRateBurst)-controlBurstReserve)/requests))
}

// AuditReadChunkLimit bounds the amount of background payload that can be
// admitted ahead of newly arriving normal work.
func (a *Admission) AuditReadChunkLimit() int {
	if a.limiter == nil {
		return a.ReadChunkLimit()
	}
	return min(a.ReadChunkLimit(), maxAuditRateChunk)
}

// Acquire reserves n units until the returned release function is called.
func (a *Admission) Acquire(ctx context.Context, class Class, n int64) (func(), error) {
	pool, ok := a.pools[class]
	if !ok || n < 1 {
		return nil, errors.New("invalid resource reservation")
	}
	if n > poolSize(a.plan, class) {
		return nil, errors.New("resource reservation exceeds configured ceiling")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !pool.TryAcquire(n) {
		endWait := diagnostics.Waiting(ctx)
		err := pool.Acquire(ctx, n)
		endWait()
		if err != nil {
			return nil, err
		}
	}
	var releaseOnce sync.Once
	return func() {
		releaseOnce.Do(func() {
			pool.Release(n)
		})
	}, nil
}

func poolSize(plan Plan, class Class) int64 {
	switch class {
	case Worker:
		return plan.Workers
	case Queue:
		return plan.Queue
	case Descriptor:
		return plan.Descriptors
	case Memory:
		return plan.MemoryReservations
	case StagingByte:
		return plan.StagingBytes
	case StagingInode:
		return plan.StagingInodes
	case Request:
		return plan.DataRequests
	case ControlRequest:
		return min(int64(1), plan.Requests)
	case Socket:
		return plan.Sockets
	default:
		return 0
	}
}

// AcquireRequest holds the reserved control HTTP request/HTTP/2 stream slot.
func (a *Admission) AcquireRequest(ctx context.Context) (func(), error) {
	return a.Acquire(ctx, ControlRequest, 1)
}

// AcquireDataRequest holds one data HTTP request/HTTP/2 stream slot. When the
// effective request ceiling is one, control and data deliberately serialize.
func (a *Admission) AcquireDataRequest(ctx context.Context) (func(), error) {
	return a.Acquire(ctx, Request, 1)
}

// WaitNetwork accounts application payload bytes in the shared aggregate
// bucket. The bucket is unlimited when no rate was configured. Waits observe
// cancellation and their duration is exposed for status/diagnostics.
func (a *Admission) WaitNetwork(ctx context.Context, n int64) error {
	return a.waitAggregate(ctx, n, false)
}

// WaitAuditNetwork applies an optional audit sub-limit and always also applies
// the shared aggregate network limit. With no audit cap it is equivalent to
// WaitNetwork.
func (a *Admission) WaitAuditNetwork(ctx context.Context, n int64) error {
	if err := a.waitAuditLimit(ctx, n); err != nil {
		return err
	}
	return a.waitAggregate(ctx, n, true)
}

func (a *Admission) waitAggregate(ctx context.Context, n int64, audit bool) error {
	if n <= 0 || a.limiter == nil {
		return nil
	}
	started := time.Now()
	endWait := diagnostics.Waiting(ctx)
	err := a.limiter.wait(ctx, n, audit)
	endWait()
	if elapsed := time.Since(started); elapsed > 0 {
		a.throttle.Add(int64(elapsed))
	}
	return err
}

func (a *Admission) waitAuditLimit(ctx context.Context, n int64) error {
	if n <= 0 || a.auditLimiter == nil {
		return nil
	}
	for n > 0 {
		chunk := min(int64(maxRateBurst), n)
		started := time.Now()
		endWait := diagnostics.Waiting(ctx)
		err := a.auditLimiter.WaitN(ctx, int(chunk))
		endWait()
		if elapsed := time.Since(started); elapsed > 0 {
			a.throttle.Add(int64(elapsed))
		}
		if err != nil {
			return err
		}
		n -= chunk
	}
	return nil
}

// Throttled returns total time spent waiting for the aggregate network bucket.
func (a *Admission) Throttled() time.Duration { return time.Duration(a.throttle.Load()) }

// TrackDialContext admits one connection attempt and retains both socket and
// descriptor permits until its connection is closed. A failed or canceled dial
// releases both reservations.
func (a *Admission) TrackDialContext(dial func(context.Context, string, string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		releaseSocket, err := a.Acquire(ctx, Socket, 1)
		if err != nil {
			return nil, err
		}
		releaseDescriptor, err := a.Acquire(ctx, Descriptor, 1)
		if err != nil {
			releaseSocket()
			return nil, err
		}
		conn, err := dial(ctx, network, address)
		if err != nil {
			releaseDescriptor()
			releaseSocket()
			return nil, err
		}
		return &admittedConn{Conn: conn, release: func() {
			releaseDescriptor()
			releaseSocket()
		}}, nil
	}
}

// DialContext is a proxy-independent default dial function suitable for shared
// HTTP and WebSocket transports.
func (a *Admission) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	// Disable net.Dialer's speculative dual-stack race so every connecting
	// socket is represented by one shared permit. It still tries resolved
	// addresses in order, preserving IPv6-to-IPv4 fallback without oversubscription.
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second, FallbackDelay: -1}
	return a.TrackDialContext(dialer.DialContext)(ctx, network, address)
}

type admittedConn struct {
	net.Conn
	release func()
	once    sync.Once
}

func (c *admittedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}
