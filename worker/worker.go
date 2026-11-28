package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/queue"
)

type Queue interface {
	Claim(context.Context, string, time.Duration) (*queue.Run, error)
	Heartbeat(context.Context, string, string, time.Duration) error
	Complete(context.Context, string, string, json.RawMessage) error
	ReapDead(context.Context, int) (int64, error)
	AppendEvent(context.Context, string, string, json.RawMessage) error
}

type Processor interface {
	Process(context.Context, *queue.Run) (json.RawMessage, error)
}

type Worker struct {
	Queue        Queue
	Processor    Processor
	ID           string
	Lease        time.Duration
	PollInterval time.Duration
	MaxAttempts  int
}

func (w Worker) Run(ctx context.Context) error {
	if err := w.validate(); err != nil {
		return err
	}
	pollInterval := w.PollInterval
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	maxAttempts := w.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		processed, err := w.RunOnce(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("worker run failed: %v", err)
		}
		if _, err := w.Queue.ReapDead(ctx, maxAttempts); err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("reap expired runs: %v", err)
		}
		if processed {
			continue
		}
		timer := time.NewTimer(pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (w Worker) RunOnce(ctx context.Context) (bool, error) {
	if err := w.validate(); err != nil {
		return false, err
	}
	lease := w.Lease
	if lease <= 0 {
		lease = 30 * time.Second
	}
	run, err := w.Queue.Claim(ctx, w.ID, lease)
	if err != nil || run == nil {
		return false, err
	}

	started, err := json.Marshal(map[string]string{"worker_id": w.ID})
	if err != nil {
		return true, fmt.Errorf("encode worker start event: %w", err)
	}
	if err := w.Queue.AppendEvent(ctx, run.ID, "worker.started", started); err != nil {
		return true, fmt.Errorf("append worker start event: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)
	heartbeatDone := make(chan error, 1)
	go w.heartbeat(runCtx, cancel, run.ID, lease, heartbeatDone)
	result, processErr := w.Processor.Process(runCtx, run)
	cancel()
	heartbeatErr := <-heartbeatDone
	if processErr != nil {
		event, encodeErr := json.Marshal(map[string]string{"error": processErr.Error()})
		if encodeErr != nil {
			return true, errors.Join(processErr, encodeErr)
		}
		if err := w.Queue.AppendEvent(ctx, run.ID, "worker.failed", event); err != nil {
			return true, errors.Join(processErr, fmt.Errorf("append worker failure event: %w", err))
		}
		return true, processErr
	}
	if heartbeatErr != nil {
		return true, heartbeatErr
	}
	if err := w.Queue.Complete(ctx, run.ID, w.ID, result); err != nil {
		return true, err
	}
	completed, err := json.Marshal(map[string]string{"worker_id": w.ID})
	if err != nil {
		return true, fmt.Errorf("encode worker completion event: %w", err)
	}
	if err := w.Queue.AppendEvent(ctx, run.ID, "worker.completed", completed); err != nil {
		return true, fmt.Errorf("append worker completion event: %w", err)
	}
	return true, nil
}

func (w Worker) validate() error {
	if w.Queue == nil || w.Processor == nil || w.ID == "" {
		return errors.New("queue, processor, and worker ID are required")
	}
	return nil
}

func (w Worker) heartbeat(ctx context.Context, cancel context.CancelFunc, runID string, lease time.Duration, done chan<- error) {
	interval := lease / 3
	if interval < time.Millisecond {
		interval = time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			done <- nil
			return
		case <-ticker.C:
			if err := w.Queue.Heartbeat(ctx, runID, w.ID, lease); err != nil {
				if ctx.Err() != nil {
					done <- nil
					return
				}
				cancel()
				done <- fmt.Errorf("heartbeat run %s: %w", runID, err)
				return
			}
		}
	}
}
