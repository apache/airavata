package transport

import (
	"context"
	"fmt"
	storagemodel "github.com/apache/airavata/api/data/model"
	"io"
	"os"
	"path/filepath"
)

type AiravataTransport struct {
}

func (t *AiravataTransport) Download(ctx context.Context, storage storagemodel.AiravataDataStorage, remotePath, localPath string) error {
	fullPath := filepath.Join(*storage.RootDirectory, remotePath)
	src, err := os.Open(fullPath)
	if err != nil {
		return fmt.Errorf("opening source file %s: %w", fullPath, err)
	}
	defer src.Close()

	dst, err := os.Create(localPath)
	if err != nil {
		return fmt.Errorf("creating local file %s: %w", localPath, err)
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return fmt.Errorf("copying from %s to %s: %w", fullPath, localPath, err)
	}
	return nil
}

func (t *AiravataTransport) Upload(ctx context.Context, storage storagemodel.AiravataDataStorage, localPath, remotePath string) error {
	fullPath := filepath.Join(*storage.RootDirectory, remotePath)
	src, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("opening local file %s: %w", localPath, err)
	}
	defer src.Close()

	dst, err := os.Create(fullPath)
	if err != nil {
		return fmt.Errorf("creating destination file %s: %w", fullPath, err)
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return fmt.Errorf("copying from %s to %s: %w", localPath, fullPath, err)
	}
	return nil
}

func (t *AiravataTransport) MakeDirectory(ctx context.Context, storage storagemodel.AiravataDataStorage, remoteDir string) error {
	fullPath := filepath.Join(*storage.RootDirectory, remoteDir)
	if err := os.MkdirAll(fullPath, 0755); err != nil {
		return fmt.Errorf("creating directory %s: %w", fullPath, err)
	}
	return nil
}
