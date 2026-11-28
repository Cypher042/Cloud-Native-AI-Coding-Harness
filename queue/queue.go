package queue

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrLeaseLost = errors.New("run lease lost")
var ErrRunNotFound = errors.New("run not found")
var ErrRunNotCancelable = errors.New("run is not cancelable")

type Run struct {
	ID             string          `json:"id"`
	Status         string          `json:"status"`
	Payload        json.RawMessage `json:"payload"`
	Result         json.RawMessage `json:"result,omitempty"`
	Attempts       int             `json:"attempts"`
	LeaseOwner     string          `json:"lease_owner,omitempty"`
	LeaseExpiresAt *time.Time      `json:"lease_expires_at,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type Event struct {
	ID        int64           `json:"id"`
	RunID     string          `json:"run_id"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
}

type Queue struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Queue {
	return &Queue{db: db}
}

func (q *Queue) Enqueue(ctx context.Context, payload json.RawMessage) (string, error) {
	if !json.Valid(payload) {
		return "", errors.New("enqueue payload must be valid JSON")
	}
	id, err := newID()
	if err != nil {
		return "", fmt.Errorf("generate run ID: %w", err)
	}
	_, err = q.db.Exec(ctx, `INSERT INTO runs (id, payload) VALUES ($1, $2)`, id, payload)
	if err != nil {
		return "", fmt.Errorf("enqueue run: %w", err)
	}
	return id, nil
}

func (q *Queue) Claim(ctx context.Context, workerID string, lease time.Duration) (*Run, error) {
	if workerID == "" {
		return nil, errors.New("worker ID is required")
	}
	if lease <= 0 {
		return nil, errors.New("lease duration must be positive")
	}
	run := new(Run)
	err := q.db.QueryRow(ctx, `
		WITH candidate AS (
			SELECT id
			FROM runs
			WHERE status = 'queued'
			   OR (status = 'running' AND lease_expires_at <= now())
			ORDER BY created_at, id
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE runs AS r
		SET status = 'running',
		    lease_owner = $1,
		    lease_expires_at = now() + make_interval(secs => $2),
		    attempts = r.attempts + 1,
		    updated_at = now()
		FROM candidate
		WHERE r.id = candidate.id
		RETURNING r.id, r.status, r.payload, r.result, r.attempts,
		          r.lease_owner, r.lease_expires_at, r.created_at, r.updated_at
	`, workerID, lease.Seconds()).Scan(
		&run.ID, &run.Status, &run.Payload, &run.Result, &run.Attempts,
		&run.LeaseOwner, &run.LeaseExpiresAt, &run.CreatedAt, &run.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim run: %w", err)
	}
	return run, nil
}

func (q *Queue) Heartbeat(ctx context.Context, runID, workerID string, lease time.Duration) error {
	if lease <= 0 {
		return errors.New("lease duration must be positive")
	}
	tag, err := q.db.Exec(ctx, `
		UPDATE runs
		SET lease_expires_at = now() + make_interval(secs => $3), updated_at = now()
		WHERE id = $1 AND status = 'running' AND lease_owner = $2
		  AND lease_expires_at > now()
	`, runID, workerID, lease.Seconds())
	if err != nil {
		return fmt.Errorf("heartbeat run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	return nil
}

func (q *Queue) Complete(ctx context.Context, runID, workerID string, result json.RawMessage) error {
	if !json.Valid(result) {
		return errors.New("completion result must be valid JSON")
	}
	tag, err := q.db.Exec(ctx, `
		UPDATE runs
		SET status = 'completed', result = $3, lease_owner = NULL,
		    lease_expires_at = NULL, updated_at = now()
		WHERE id = $1 AND status = 'running' AND lease_owner = $2
		  AND lease_expires_at > now()
	`, runID, workerID, result)
	if err != nil {
		return fmt.Errorf("complete run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrLeaseLost
	}
	return nil
}

func (q *Queue) ReapDead(ctx context.Context, maxAttempts int) (int64, error) {
	if maxAttempts < 1 {
		return 0, errors.New("max attempts must be positive")
	}
	tag, err := q.db.Exec(ctx, `
		UPDATE runs
		SET status = CASE WHEN attempts >= $1 THEN 'failed' ELSE 'queued' END,
		    lease_owner = NULL, lease_expires_at = NULL, updated_at = now()
		WHERE status = 'running' AND lease_expires_at <= now()
	`, maxAttempts)
	if err != nil {
		return 0, fmt.Errorf("reap expired runs: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (q *Queue) AppendEvent(ctx context.Context, runID, kind string, payload json.RawMessage) error {
	if kind == "" {
		return errors.New("event kind is required")
	}
	if !json.Valid(payload) {
		return errors.New("event payload must be valid JSON")
	}
	_, err := q.db.Exec(ctx,
		`INSERT INTO run_events (run_id, kind, payload) VALUES ($1, $2, $3)`,
		runID, kind, payload,
	)
	if err != nil {
		return fmt.Errorf("append run event: %w", err)
	}
	return nil
}

func (q *Queue) Get(ctx context.Context, runID string) (*Run, error) {
	run := new(Run)
	err := q.db.QueryRow(ctx, `
		SELECT id, status, payload, result, attempts, COALESCE(lease_owner, ''),
		       lease_expires_at, created_at, updated_at
		FROM runs WHERE id = $1
	`, runID).Scan(
		&run.ID, &run.Status, &run.Payload, &run.Result, &run.Attempts,
		&run.LeaseOwner, &run.LeaseExpiresAt, &run.CreatedAt, &run.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get run: %w", err)
	}
	return run, nil
}

func (q *Queue) Events(ctx context.Context, runID string, afterID int64) ([]Event, error) {
	rows, err := q.db.Query(ctx, `
		SELECT id, run_id, kind, payload, created_at
		FROM run_events WHERE run_id = $1 AND id > $2 ORDER BY id
	`, runID, afterID)
	if err != nil {
		return nil, fmt.Errorf("query run events: %w", err)
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.ID, &event.RunID, &event.Kind, &event.Payload, &event.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan run event: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate run events: %w", err)
	}
	return events, nil
}

func (q *Queue) Cancel(ctx context.Context, runID string) error {
	tag, err := q.db.Exec(ctx, `
		UPDATE runs SET status = 'cancelled', lease_owner = NULL,
		                lease_expires_at = NULL, updated_at = now()
		WHERE id = $1 AND status IN ('queued', 'running')
	`, runID)
	if err != nil {
		return fmt.Errorf("cancel run: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	_, err = q.Get(ctx, runID)
	if errors.Is(err, ErrRunNotFound) {
		return ErrRunNotFound
	}
	if err != nil {
		return err
	}
	return ErrRunNotCancelable
}

func newID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(bytes[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", encoded[:8], encoded[8:12],
		encoded[12:16], encoded[16:20], encoded[20:]), nil
}
