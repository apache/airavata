package transport

import (
	"context"
	"fmt"
	computemodel "github.com/apache/airavata/api/compute/model"
	"github.com/apache/airavata/internal/ssh"
)

type HPCTransport struct {
	sshContext *ssh.GlobalSSHContext
}

func NewHPCTransport(sshContext *ssh.GlobalSSHContext) *HPCTransport {
	return &HPCTransport{sshContext: sshContext}
}

func (t *HPCTransport) Download(ctx context.Context, clusterConfig computemodel.SlurmClusterConfig, remotePath, localPath string) error {
	dialConfig, err := t.getDialConfig(ctx, clusterConfig)
	if err != nil {
		return err
	}
	return ssh.DownloadFileFromSCP(ctx, *dialConfig, t.sshContext, remotePath, localPath)

}
func (t *HPCTransport) DownloadDirectory(ctx context.Context, clusterConfig computemodel.SlurmClusterConfig, remotePath, localPath string) error {
	dialConfig, err := t.getDialConfig(ctx, clusterConfig)
	if err != nil {
		return err
	}
	return ssh.DownloadDirectoryFromSCP(ctx, *dialConfig, t.sshContext, remotePath, localPath)
}

func (t *HPCTransport) Upload(ctx context.Context, clusterConfig computemodel.SlurmClusterConfig, localPath, remotePath string) error {
	dialConfig, err := t.getDialConfig(ctx, clusterConfig)
	if err != nil {
		return err
	}
	return ssh.UploadFileToSCP(ctx, *dialConfig, t.sshContext, localPath, remotePath)
}

func (t *HPCTransport) MakeDirectory(ctx context.Context, clusterConfig computemodel.SlurmClusterConfig, remoteDir string) error {
	dialConfig, err := t.getDialConfig(ctx, clusterConfig)
	if err != nil {
		return err
	}
	return ssh.CreateDirectorySSH(ctx, *dialConfig, t.sshContext, remoteDir)
}

func (t *HPCTransport) getDialConfig(ctx context.Context, clusterConfig computemodel.SlurmClusterConfig) (*ssh.SSHDialConfig, error) {
	if clusterConfig.SlurmCluster == nil || clusterConfig.SSHCredential == nil {
		return nil, fmt.Errorf(
			"Slurm cluster config %s is missing the cluster or key a transfer needs", clusterConfig.ID)
	}
	port := clusterConfig.SlurmCluster.HeadnodePort
	if port == 0 {
		port = 22
	}
	userID, err := userIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	sshCred := clusterConfig.SSHCredential
	dialConfig := ssh.NewSSHDialConfig(clusterConfig.SlurmCluster.HeadnodeHost, port, clusterConfig.LoginUser, *sshCred, userID)
	return &dialConfig, nil
}
