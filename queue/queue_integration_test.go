package queue_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/db"
	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/queue"
)

func TestClaimIsAtomicAndExpiredLeaseCanBeClaimed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	container, err := postgres.Run(ctx, "postgres:17-alpine",
		postgres.WithDatabase("harness"),
		postgres.WithUsername("harness"),
		postgres.WithPassword("harness-test-password"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := container.Terminate(context.Background()); err != nil {
			t.Errorf("terminate postgres: %v", err)
		}
	})

	connectionString, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, connectionString)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	q := queue.New(pool)
	runID, err := q.Enqueue(ctx, json.RawMessage(`{"task":"claim"}`))
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	claims := make(chan *queue.Run, 2)
	errs := make(chan error, 2)
	for _, workerID := range []string{"worker-a", "worker-b"} {
		wg.Add(1)
		go func(workerID string) {
			defer wg.Done()
			run, err := q.Claim(ctx, workerID, 100*time.Millisecond)
			if err != nil {
				errs <- err
				return
			}
			claims <- run
		}(workerID)
	}
	wg.Wait()
	close(claims)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var first *queue.Run
	claimCount := 0
	for run := range claims {
		if run != nil {
			first = run
			claimCount++
		}
	}
	if claimCount != 1 {
		t.Fatalf("expected exactly one claimant, got %d", claimCount)
	}
	if first.ID != runID {
		t.Fatalf("claimed run %q, want %q", first.ID, runID)
	}

	time.Sleep(150 * time.Millisecond)
	reclaimed, err := q.Claim(ctx, "worker-c", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if reclaimed == nil || reclaimed.ID != runID || reclaimed.Attempts != 2 {
		t.Fatalf("expected expired run to be reclaimed on attempt 2, got %#v", reclaimed)
	}
	if err := q.Heartbeat(ctx, runID, first.LeaseOwner, time.Second); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("stale worker heartbeat error = %v, want ErrLeaseLost", err)
	}
	if err := q.AppendEvent(ctx, runID, "test", json.RawMessage(`{"ok":true}`)); err != nil {
		t.Fatal(err)
	}
	if err := q.Complete(ctx, runID, "worker-c", json.RawMessage(`{"verified":true}`)); err != nil {
		t.Fatal(err)
	}

	expiredID, err := q.Enqueue(ctx, json.RawMessage(`{"task":"reap"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Claim(ctx, "worker-d", 20*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	reaped, err := q.ReapDead(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if reaped != 1 {
		t.Fatalf("ReapDead reaped %d runs, want 1", reaped)
	}
	expired, err := q.Get(ctx, expiredID)
	if err != nil {
		t.Fatal(err)
	}
	if expired.Status != "failed" {
		t.Fatalf("expired run status = %q, want failed", expired.Status)
	}
}
