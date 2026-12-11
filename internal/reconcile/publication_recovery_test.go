package reconcile

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"ncsync/internal/dav"
	"ncsync/internal/publisher"
	"ncsync/internal/state"
)

type recoveryTestRepository struct {
	Repository

	mu                 sync.Mutex
	work               []state.Work
	sent               map[string]bool
	retries            map[string]error
	retryErr           error
	retryErrByPath     map[string]error
	onRetry            func(string)
	queryAfterDispatch bool
	queryEntered       chan struct{}
	queryErr           error
	queryEnteredOnce   sync.Once
	hasWorkCalls       int
}

func (r *recoveryTestRepository) ConfigureAbsencePolicy(context.Context, bool, int64) error {
	return nil
}

func (r *recoveryTestRepository) GetWork(_ context.Context, path string) (state.Work, bool, error) {
	return state.Work{Path: path}, path == "", nil
}

func (r *recoveryTestRepository) DueWork(ctx context.Context, workState int, _ int64, _ state.WorkCursor, _ int) ([]state.Work, error) {
	r.mu.Lock()
	if r.queryAfterDispatch && len(r.sent) > 0 && workState != state.WorkContent {
		r.queryEnteredOnce.Do(func() { close(r.queryEntered) })
		err := r.queryErr
		r.mu.Unlock()
		<-ctx.Done()
		return nil, errors.Join(err, ctx.Err())
	}
	for _, work := range r.work {
		key := fmt.Sprintf("%d:%s", work.State, work.Path)
		if work.State == workState && !r.sent[key] {
			r.sent[key] = true
			r.mu.Unlock()
			return []state.Work{work}, nil
		}
	}
	r.mu.Unlock()
	return nil, nil
}

func (r *recoveryTestRepository) GetEntry(_ context.Context, path string) (state.Entry, bool, error) {
	return state.Entry{Path: path, Kind: state.EntryFile}, true, nil
}

func (r *recoveryTestRepository) ResolveWork(context.Context, string, int) error {
	return nil
}

func (r *recoveryTestRepository) RetryWork(ctx context.Context, path string, _ int, _ int64) error {
	r.mu.Lock()
	r.retries[path] = ctx.Err()
	retryErr := r.retryErr
	if pathErr := r.retryErrByPath[path]; pathErr != nil {
		retryErr = pathErr
	}
	r.mu.Unlock()
	if r.onRetry != nil {
		r.onRetry(path)
	}
	return retryErr
}

func (r *recoveryTestRepository) HasWork(context.Context) (bool, error) {
	r.mu.Lock()
	r.hasWorkCalls++
	r.mu.Unlock()
	return false, nil
}

type recoveryTestLister struct{}

func (recoveryTestLister) ListTo(context.Context, string, int, func(dav.Entry) error) error {
	return nil
}

func newRecoveryTestRepository(work ...state.Work) *recoveryTestRepository {
	return &recoveryTestRepository{
		work:           work,
		sent:           make(map[string]bool),
		retries:        make(map[string]error),
		retryErrByPath: make(map[string]error),
		queryEntered:   make(chan struct{}),
	}
}

func TestReconcilePublisherRecovery(t *testing.T) {
	t.Run("cancels and drains active workers while retaining earlier errors", func(t *testing.T) {
		ordinaryErr := errors.New("ordinary item failed")
		recoveryCause := errors.New("journal replay failed")
		repository := newRecoveryTestRepository(
			state.Work{Path: "ordinary", State: state.WorkContent},
			state.Work{Path: "recover", State: state.WorkContent},
			state.Work{Path: "blocked", State: state.WorkContent},
			state.Work{Path: "later", State: state.WorkContent},
		)
		ordinaryRetried := make(chan struct{})
		repository.onRetry = func(path string) {
			if path == "ordinary" {
				close(ordinaryRetried)
			}
		}
		blockedStarted := make(chan struct{})
		blockedDrained := make(chan struct{})
		laterStartedAfterRecovery := make(chan struct{}, 1)
		process := func(ctx context.Context, entry state.Entry) error {
			switch entry.Path {
			case "ordinary":
				return ordinaryErr
			case "recover":
				<-ordinaryRetried
				<-blockedStarted
				return errors.Join(publisher.ErrBlocked, recoveryCause)
			case "blocked":
				close(blockedStarted)
				<-ctx.Done()
				close(blockedDrained)
				return ctx.Err()
			case "later":
				if ctx.Err() != nil {
					laterStartedAfterRecovery <- struct{}{}
					return ctx.Err()
				}
				<-ctx.Done()
				return ctx.Err()
			default:
				return fmt.Errorf("unexpected work %q", entry.Path)
			}
		}
		reconciler, err := New(repository, recoveryTestLister{}, process, Options{Workers: 3})
		if err != nil {
			t.Fatal(err)
		}

		runDone := make(chan error, 1)
		go func() { runDone <- reconciler.Run(context.Background()) }()
		select {
		case <-blockedDrained:
		case <-time.After(2 * time.Second):
			t.Fatal("active worker was not canceled")
		}
		select {
		case err := <-runDone:
			if !errors.Is(err, publisher.ErrBlocked) || !errors.Is(err, recoveryCause) {
				t.Fatalf("Run error = %v, want publisher recovery and its cause", err)
			}
			if !errors.Is(err, ordinaryErr) {
				t.Fatalf("Run error = %v, want earlier ordinary item failure", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Run did not join all workers")
		}

		repository.mu.Lock()
		recoveryRetryErr, recoveryRetryFound := repository.retries["recover"]
		_, ordinaryRetryFound := repository.retries["ordinary"]
		_, canceledRetryFound := repository.retries["blocked"]
		repository.mu.Unlock()
		if !recoveryRetryFound || recoveryRetryErr != nil {
			t.Fatalf("recovery RetryWork context error = %v (found %v), want uncanceled cleanup context", recoveryRetryErr, recoveryRetryFound)
		}
		if !ordinaryRetryFound {
			t.Fatal("ordinary failure did not retain its retry")
		}
		if canceledRetryFound {
			t.Fatal("worker canceled by recovery performed retry bookkeeping")
		}
		select {
		case <-laterStartedAfterRecovery:
			t.Fatal("work started after publisher recovery canceled the pass")
		default:
		}
	})

	t.Run("recovery cause survives a concurrent query exit", func(t *testing.T) {
		queryErr := errors.New("due-work query failed")
		recoveryCause := errors.New("replay unavailable")
		repository := newRecoveryTestRepository(state.Work{Path: "recover", State: state.WorkContent})
		repository.queryAfterDispatch = true
		repository.queryErr = queryErr
		process := func(context.Context, state.Entry) error {
			<-repository.queryEntered
			return errors.Join(publisher.ErrNeedsReplay, recoveryCause)
		}
		reconciler, err := New(repository, recoveryTestLister{}, process, Options{Workers: 2})
		if err != nil {
			t.Fatal(err)
		}
		err = reconciler.Run(context.Background())
		for _, want := range []error{publisher.ErrNeedsReplay, recoveryCause, queryErr} {
			if !errors.Is(err, want) {
				t.Errorf("Run error = %v, want errors.Is(_, %v)", err, want)
			}
		}
	})

	t.Run("retry-write error does not replace recovery cause", func(t *testing.T) {
		recoveryCause := errors.New("publisher blocked")
		retryErr := errors.New("retry persistence failed")
		repository := newRecoveryTestRepository(state.Work{Path: "recover", State: state.WorkContent})
		repository.retryErr = retryErr
		reconciler, err := New(repository, recoveryTestLister{}, func(context.Context, state.Entry) error {
			return errors.Join(publisher.ErrBlocked, recoveryCause)
		}, Options{Workers: 1})
		if err != nil {
			t.Fatal(err)
		}
		err = reconciler.Run(context.Background())
		for _, want := range []error{publisher.ErrBlocked, recoveryCause, retryErr} {
			if !errors.Is(err, want) {
				t.Errorf("Run error = %v, want errors.Is(_, %v)", err, want)
			}
		}
	})

	t.Run("retry-write error survives an earlier ordinary failure", func(t *testing.T) {
		ordinaryErr := errors.New("ordinary item failed")
		recoveryCause := errors.New("publisher recovery required")
		retryErr := errors.New("recovery retry persistence failed")
		repository := newRecoveryTestRepository(
			state.Work{Path: "ordinary", State: state.WorkContent},
			state.Work{Path: "recover", State: state.WorkContent},
			state.Work{Path: "later", State: state.WorkContent},
		)
		repository.retryErrByPath["recover"] = retryErr
		started := make([]string, 0, 3)
		process := func(_ context.Context, entry state.Entry) error {
			started = append(started, entry.Path)
			switch entry.Path {
			case "ordinary":
				return ordinaryErr
			case "recover":
				return errors.Join(publisher.ErrBlocked, recoveryCause)
			case "later":
				return nil
			default:
				return fmt.Errorf("unexpected work %q", entry.Path)
			}
		}
		reconciler, err := New(repository, recoveryTestLister{}, process, Options{Workers: 1})
		if err != nil {
			t.Fatal(err)
		}

		err = reconciler.Run(context.Background())
		for _, want := range []error{publisher.ErrBlocked, recoveryCause, ordinaryErr, retryErr} {
			if !errors.Is(err, want) {
				t.Errorf("Run error = %v, want errors.Is(_, %v)", err, want)
			}
		}
		if len(started) != 2 || started[0] != "ordinary" || started[1] != "recover" {
			t.Errorf("started work = %v, want only ordinary then recover", started)
		}

		repository.mu.Lock()
		recoveryRetryErr, recoveryRetryFound := repository.retries["recover"]
		_, ordinaryRetryFound := repository.retries["ordinary"]
		_, laterRetryFound := repository.retries["later"]
		hasWorkCalls := repository.hasWorkCalls
		repository.mu.Unlock()
		if !recoveryRetryFound || recoveryRetryErr != nil {
			t.Errorf("recovery RetryWork context error = %v (found %v), want uncanceled cleanup context", recoveryRetryErr, recoveryRetryFound)
		}
		if !ordinaryRetryFound {
			t.Error("ordinary failure did not retain its retry")
		}
		if laterRetryFound {
			t.Error("work started after publisher recovery canceled the pass")
		}
		if hasWorkCalls != 0 {
			t.Errorf("HasWork calls = %d, want no post-pass completion check", hasWorkCalls)
		}
	})

	t.Run("parent cancellation remains an intentional stop", func(t *testing.T) {
		repository := newRecoveryTestRepository(state.Work{Path: "ordinary", State: state.WorkContent})
		started := make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		process := func(ctx context.Context, _ state.Entry) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		reconciler, err := New(repository, recoveryTestLister{}, process, Options{Workers: 1})
		if err != nil {
			t.Fatal(err)
		}
		runDone := make(chan error, 1)
		go func() { runDone <- reconciler.Run(ctx) }()
		<-started
		cancel()
		err = <-runDone
		if !errors.Is(err, context.Canceled) || errors.Is(err, publisher.ErrBlocked) || errors.Is(err, publisher.ErrNeedsReplay) {
			t.Fatalf("Run error = %v, want parent cancellation without recovery cause", err)
		}
	})

	t.Run("ordinary failure keeps the normal retry context", func(t *testing.T) {
		ordinaryErr := errors.New("ordinary processing failure")
		repository := newRecoveryTestRepository(state.Work{Path: "ordinary", State: state.WorkContent})
		reconciler, err := New(repository, recoveryTestLister{}, func(context.Context, state.Entry) error {
			return ordinaryErr
		}, Options{Workers: 1})
		if err != nil {
			t.Fatal(err)
		}
		if err := reconciler.Run(context.Background()); !errors.Is(err, ordinaryErr) {
			t.Fatalf("Run error = %v, want ordinary failure", err)
		}
		repository.mu.Lock()
		retryErr, found := repository.retries["ordinary"]
		repository.mu.Unlock()
		if !found || retryErr != nil {
			t.Fatalf("ordinary RetryWork context error = %v (found %v), want uncanceled pass context", retryErr, found)
		}
	})
}
