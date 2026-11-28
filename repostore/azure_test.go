package repostore_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/repostore"
)

func TestAzureBlobStoreAgainstAzurite(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "mcr.microsoft.com/azure-storage/azurite:3.34.0",
			ExposedPorts: []string{"10000/tcp"},
			Cmd:          []string{"azurite-blob", "--blobHost", "0.0.0.0"},
			Env: map[string]string{
				"AZURITE_ACCOUNTS": "devstoreaccount1:MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=",
			},
			WaitingFor: wait.ForListeningPort("10000/tcp").WithStartupTimeout(time.Minute),
		},
		Started: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := container.Terminate(context.Background()); err != nil {
			t.Errorf("terminate Azurite: %v", err)
		}
	})

	host, err := container.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := container.MappedPort(ctx, "10000/tcp")
	if err != nil {
		t.Fatal(err)
	}
	connectionString := fmt.Sprintf(
		"DefaultEndpointsProtocol=http;AccountName=devstoreaccount1;"+
			"AccountKey=MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=;"+
			"BlobEndpoint=http://%s:%s/devstoreaccount1;",
		host, port.Port(),
	)
	t.Setenv("AZURE_STORAGE_CONTAINER", "repositories")
	t.Setenv("AZURE_STORAGE_CREATE_CONTAINER", "true")
	t.Setenv("AZURE_STORAGE_CONNECTION_STRING", connectionString)

	store, err := repostore.NewAzureFromEnv(ctx)
	if err != nil {
		t.Fatalf("create Azure Blob store: %v", err)
	}
	if err := store.Upload(ctx, "runs/test/workspace.tar", []byte("archive")); err != nil {
		t.Fatal(err)
	}
	archive, err := store.Download(ctx, "runs/test/workspace.tar")
	if err != nil {
		t.Fatal(err)
	}
	if string(archive) != "archive" {
		t.Fatalf("downloaded archive = %q, want %q", archive, "archive")
	}
	if err := store.Delete(ctx, "runs/test/workspace.tar"); err != nil {
		t.Fatal(err)
	}
}
