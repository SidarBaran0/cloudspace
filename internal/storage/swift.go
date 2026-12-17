package storage

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/ncw/swift/v2"
)

// SwiftStore provides access to an OpenStack Swift container.
type SwiftStore struct {
	client    *swift.Connection
	container string
}

// NewSwiftStore creates and authenticates a Swift client using environment variables.
func NewSwiftStore(ctx context.Context) (*SwiftStore, error) {
	container := strings.TrimSpace(os.Getenv("SWIFT_CONTAINER"))
	if container == "" {
		container = "dat515-files"
	}

	client := &swift.Connection{
		AuthVersion:    3,
		EndpointType:   swift.EndpointType("public"),
		ConnectTimeout: 10 * time.Second,
		Timeout:        60 * time.Second,
	}

	if err := client.ApplyEnvironment(); err != nil {
		return nil, fmt.Errorf("load OpenStack configuration: %w", err)
	}

	if client.AuthUrl == "" || client.UserName == "" || client.ApiKey == "" {
		return nil, fmt.Errorf(
			"OpenStack configuration is incomplete; check OS_AUTH_URL, OS_USERNAME and OS_PASSWORD",
		)
	}

	if err := client.Authenticate(ctx); err != nil {
		return nil, fmt.Errorf("authenticate with OpenStack Swift: %w", err)
	}

	return &SwiftStore{
		client:    client,
		container: container,
	}, nil
}

// Put uploads an object to Swift.
func (s *SwiftStore) Put(
	ctx context.Context,
	key string,
	contentType string,
	reader interface{ Read([]byte) (int, error) },
) error {
	if key == "" {
		return fmt.Errorf("storage key must not be empty")
	}

	_, err := s.client.ObjectPut(
		ctx,
		s.container,
		key,
		reader,
		true,
		"",
		contentType,
		nil,
	)
	if err != nil {
		return fmt.Errorf("upload object to Swift: %w", err)
	}

	return nil
}

// Get downloads an object from Swift.
func (s *SwiftStore) Get(ctx context.Context, key string) ([]byte, error) {
	if key == "" {
		return nil, fmt.Errorf("storage key must not be empty")
	}

	data, err := s.client.ObjectGetBytes(ctx, s.container, key)
	if err != nil {
		return nil, fmt.Errorf("download object from Swift: %w", err)
	}

	return data, nil
}

// List returns the object names in the configured container.
func (s *SwiftStore) List(ctx context.Context) ([]string, error) {
	names, err := s.client.ObjectNamesAll(ctx, s.container, nil)
	if err != nil {
		return nil, fmt.Errorf("list Swift objects: %w", err)
	}

	return names, nil
}

// Delete removes an object from the configured Swift container.
func (s *SwiftStore) Delete(ctx context.Context, key string) error {
	if key == "" {
		return fmt.Errorf("storage key must not be empty")
	}

	if err := s.client.ObjectDelete(ctx, s.container, key); err != nil {
		return fmt.Errorf("delete object from Swift: %w", err)
	}

	return nil
}
