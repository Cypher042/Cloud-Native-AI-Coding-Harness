package repostore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
)

type Store interface {
	Upload(context.Context, string, []byte) error
	Download(context.Context, string) ([]byte, error)
	Delete(context.Context, string) error
}

type Azure struct {
	client    *azblob.Client
	container string
}

func NewAzureFromEnv(ctx context.Context) (*Azure, error) {
	container := strings.TrimSpace(os.Getenv("AZURE_STORAGE_CONTAINER"))
	if container == "" {
		return nil, errors.New("AZURE_STORAGE_CONTAINER is required")
	}

	connectionString := os.Getenv("AZURE_STORAGE_CONNECTION_STRING")
	var (
		client *azblob.Client
		err    error
	)
	if connectionString != "" {
		client, err = azblob.NewClientFromConnectionString(connectionString, nil)
	} else {
		accountURL := strings.TrimSpace(os.Getenv("AZURE_STORAGE_ACCOUNT_URL"))
		if accountURL == "" {
			return nil, errors.New("AZURE_STORAGE_ACCOUNT_URL or AZURE_STORAGE_CONNECTION_STRING is required")
		}
		credential, credentialErr := azidentity.NewDefaultAzureCredential(nil)
		if credentialErr != nil {
			return nil, fmt.Errorf("create Azure credential: %w", credentialErr)
		}
		client, err = azblob.NewClient(accountURL, credential, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("create Azure Blob client: %w", err)
	}
	createContainer, err := strconv.ParseBool(os.Getenv("AZURE_STORAGE_CREATE_CONTAINER"))
	if err != nil && os.Getenv("AZURE_STORAGE_CREATE_CONTAINER") != "" {
		return nil, fmt.Errorf("parse AZURE_STORAGE_CREATE_CONTAINER: %w", err)
	}
	if createContainer {
		if _, err := client.CreateContainer(ctx, container, nil); err != nil {
			var responseErr *azcore.ResponseError
			if !errors.As(err, &responseErr) || responseErr.StatusCode != 409 {
				return nil, fmt.Errorf("create Azure Blob container %q: %w", container, err)
			}
		}
	}
	return &Azure{client: client, container: container}, nil
}

func (s *Azure) Upload(ctx context.Context, key string, data []byte) error {
	if _, err := s.client.UploadBuffer(ctx, s.container, key, data, nil); err != nil {
		return fmt.Errorf("upload repository object %q: %w", key, err)
	}
	return nil
}

func (s *Azure) Download(ctx context.Context, key string) ([]byte, error) {
	response, err := s.client.DownloadStream(ctx, s.container, key, nil)
	if err != nil {
		return nil, fmt.Errorf("download repository object %q: %w", key, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("read repository object %q: %w", key, err)
	}
	return data, nil
}

func (s *Azure) Delete(ctx context.Context, key string) error {
	if _, err := s.client.DeleteBlob(ctx, s.container, key, nil); err != nil {
		return fmt.Errorf("delete repository object %q: %w", key, err)
	}
	return nil
}

var _ Store = (*Azure)(nil)
