//go:build linux

package main

import (
	"context"
	"sync"
	"testing"
)

type auditCompositionFixture struct {
	*publisherRecoveryFixture
	engine *engine

	closeOnce sync.Once
	closeErr  error
}

func newAuditCompositionFixture(t *testing.T) *auditCompositionFixture {
	t.Helper()

	publisherFixture := newPublisherRecoveryFixture(t, 1)
	openCtx, cancel := context.WithTimeout(context.Background(), publisherFixtureWaitLimit)
	defer cancel()
	actual, err := openEngine(openCtx, publisherFixture.generation)
	if err != nil {
		t.Fatalf("open one-worker production engine for audit composition: %v", err)
	}
	fixture := &auditCompositionFixture{
		publisherRecoveryFixture: publisherFixture,
		engine:                   actual,
	}
	t.Cleanup(func() {
		if err := fixture.close(); err != nil {
			t.Errorf("checked close of audit composition engine: %v", err)
		}
	})
	return fixture
}

func (f *auditCompositionFixture) close() error {
	f.closeOnce.Do(func() {
		f.closeErr = f.engine.close()
	})
	return f.closeErr
}
