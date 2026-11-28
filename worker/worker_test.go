package worker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/queue"
)

type fakeQueue struct {
	mu         sync.Mutex
	run        *queue.Run
	heartbeats int
	completed  json.RawMessage
	events     []string
}

func (q *fakeQueue) Claim(context.Context, string, time.Duration) (*queue.Run, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	run := q.run
	q.run = nil
	return run, nil
}

func (q *fakeQueue) Heartbeat(context.Context, string, string, time.Duration) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.heartbeats++
	return nil
}

func (q *fakeQueue) Complete(_ context.Context, _, _ string, result json.RawMessage) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.completed = append(json.RawMessage(nil), result...)
	return nil
}

func (*fakeQueue) ReapDead(context.Context, int) (int64, error) {
	return 0, nil
}

func (q *fakeQueue) AppendEvent(_ context.Context, _, kind string, _ json.RawMessage) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.events = append(q.events, kind)
	return nil
}

type processorFunc func(context.Context, *queue.Run) (json.RawMessage, error)

func (f processorFunc) Process(ctx context.Context, run *queue.Run) (json.RawMessage, error) {
	return f(ctx, run)
}

func TestRunOnceRenewsLeaseAndCompletes(t *testing.T) {
	queueStore := &fakeQueue{run: &queue.Run{ID: "run-id", Payload: json.RawMessage(`{}`)}}
	processor := processorFunc(func(ctx context.Context, _ *queue.Run) (json.RawMessage, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
			return json.RawMessage(`{"ok":true}`), nil
		}
	})
	instance := Worker{Queue: queueStore, Processor: processor, ID: "worker-a", Lease: 30 * time.Millisecond}

	processed, err := instance.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !processed {
		t.Fatal("RunOnce returned processed=false for a claimed run")
	}
	queueStore.mu.Lock()
	defer queueStore.mu.Unlock()
	if queueStore.heartbeats == 0 {
		t.Fatal("worker did not renew the run lease")
	}
	if string(queueStore.completed) != `{"ok":true}` {
		t.Fatalf("completed result = %s, want {\"ok\":true}", queueStore.completed)
	}
	if len(queueStore.events) != 2 || queueStore.events[0] != "worker.started" || queueStore.events[1] != "worker.completed" {
		t.Fatalf("worker events = %v", queueStore.events)
	}
}

func TestRunOnceRecordsProcessorFailureWithoutCompleting(t *testing.T) {
	queueStore := &fakeQueue{run: &queue.Run{ID: "run-id", Payload: json.RawMessage(`{}`)}}
	instance := Worker{
		Queue:     queueStore,
		Processor: processorFunc(func(context.Context, *queue.Run) (json.RawMessage, error) { return nil, errors.New("process failed") }),
		ID:        "worker-a",
	}

	processed, err := instance.RunOnce(context.Background())
	if err == nil || err.Error() != "process failed" {
		t.Fatalf("RunOnce error = %v, want process failed", err)
	}
	if !processed {
		t.Fatal("RunOnce returned processed=false for a claimed run")
	}
	queueStore.mu.Lock()
	defer queueStore.mu.Unlock()
	if queueStore.completed != nil {
		t.Fatalf("failed run was completed with %s", queueStore.completed)
	}
	if len(queueStore.events) != 2 || queueStore.events[1] != "worker.failed" {
		t.Fatalf("worker events = %v, want started and failed", queueStore.events)
	}
}

func TestWorkspaceArchiveRoundTripAndTraversalRejection(t *testing.T) {
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "src", "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	archive, err := archiveWorkspace(source)
	if err != nil {
		t.Fatalf("archive workspace: %v", err)
	}
	destination := t.TempDir()
	if err := extractWorkspace(archive, destination); err != nil {
		t.Fatalf("extract workspace: %v", err)
	}
	contents, err := os.ReadFile(filepath.Join(destination, "src", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "package main" {
		t.Fatalf("workspace file = %q", contents)
	}

	var malicious bytes.Buffer
	writer := tar.NewWriter(&malicious)
	if err := writer.WriteHeader(&tar.Header{Name: ".", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteHeader(&tar.Header{Name: "../outside", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := extractWorkspace(malicious.Bytes(), destination); err == nil {
		t.Fatal("extractWorkspace accepted a path traversal")
	}
}
