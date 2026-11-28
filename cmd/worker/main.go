package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/db"
	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/queue"
	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/repostore"
	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/worker"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		databaseURL = "postgres://forge:forge-local-password@localhost:5432/forge?sslmode=disable"
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		log.Fatal(err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		log.Fatal(err)
	}
	repositoryStore, err := repostore.NewAzureFromEnv(ctx)
	if err != nil {
		log.Fatal(err)
	}
	host, err := os.Hostname()
	if err != nil {
		log.Fatal(err)
	}
	maxAttempts := 3
	if value := os.Getenv("WORKER_MAX_ATTEMPTS"); value != "" {
		maxAttempts, err = strconv.Atoi(value)
		if err != nil || maxAttempts < 1 {
			log.Fatalf("invalid WORKER_MAX_ATTEMPTS %q", value)
		}
	}

	instance := worker.Worker{
		Queue:        queue.New(pool),
		Processor:    worker.HarnessProcessor{RepositoryStore: repositoryStore},
		ID:           host + "-" + strconv.Itoa(os.Getpid()),
		Lease:        60 * time.Second,
		PollInterval: time.Second,
		MaxAttempts:  maxAttempts,
	}
	if err := instance.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatal(err)
	}
}
