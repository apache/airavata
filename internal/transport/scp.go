package transport

import (
	"context"
	"fmt"

	storagemodel "github.com/apache/airavata/api/data/model"
	ssh "github.com/apache/airavata/internal/ssh"
)

type SCPTransport struct {
	sshContext *ssh.GlobalSSHContext
}

func NewSCPTransport(sshContext *ssh.GlobalSSHContext) *SCPTransport {
	return &SCPTransport{sshContext: sshContext}
}

func (t *SCPTransport) Download(ctx context.Context, storage storagemodel.SCPDataStorage, remotePath, localPath string) error {

	dialConfig, err := t.getDialConfig(ctx, storage)
	if err != nil {
		return err
	}
	return ssh.DownloadFileFromSCP(ctx, *dialConfig, t.sshContext, remotePath, localPath)
}

func (t *SCPTransport) DownloadDirectory(ctx context.Context, storage storagemodel.SCPDataStorage, remotePath, localPath string) error {
	dialConfig, err := t.getDialConfig(ctx, storage)
	if err != nil {
		return err
	}
	return ssh.DownloadDirectoryFromSCP(ctx, *dialConfig, t.sshContext, remotePath, localPath)
}

func (t *SCPTransport) Upload(ctx context.Context, storage storagemodel.SCPDataStorage, localPath, remotePath string) error {
	dialConfig, err := t.getDialConfig(ctx, storage)
	if err != nil {
		return err
	}
	return ssh.UploadFileToSCP(ctx, *dialConfig, t.sshContext, localPath, remotePath)
}

func (t *SCPTransport) MakeDirectory(ctx context.Context, storage storagemodel.SCPDataStorage, remoteDir string) error {
	dialConfig, err := t.getDialConfig(ctx, storage)
	if err != nil {
		return err
	}
	return ssh.CreateDirectorySSH(ctx, *dialConfig, t.sshContext, remoteDir)
}

func (t *SCPTransport) getDialConfig(ctx context.Context, storage storagemodel.SCPDataStorage) (*ssh.SSHDialConfig, error) {
	if storage.HostName == nil || storage.LoginUser == nil || storage.SSHCredential == nil {
		return nil, fmt.Errorf("SCP data storage %s is missing the host, login user or key a transfer needs", storage.ID)
	}

	port := 22
	if storage.Port != nil && *storage.Port != 0 {
		port = *storage.Port
	}

	userID, err := userIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	dialConfig := ssh.NewSSHDialConfig(*storage.HostName, port, *storage.LoginUser, *storage.SSHCredential, userID)
	return &dialConfig, nil
}
