package transport

import (
	"context"
	"github.com/apache/airavata/internal/auth"
)

// Transport moves files between this server and the host an Endpoint names.
type Transport[S any] interface {
	Download(ctx context.Context, storage S, remotePath, localPath string) error
	// DownloadDirectory copies the remote directory remotePath, with everything under
	// it, into the local directory localPath.
	DownloadDirectory(ctx context.Context, storage S, remotePath, localPath string) error
	Upload(ctx context.Context, storage S, localPath, remotePath string) error
	MakeDirectory(ctx context.Context, storage S, remoteDir string) error
}

func userIDFrom(ctx context.Context) (string, error) {
	p, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return "", err
	}
	return p.Name, nil
}
