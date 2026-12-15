/**
*
* Licensed to the Apache Software Foundation (ASF) under one
* or more contributor license agreements. See the NOTICE file
* distributed with this work for additional information
* regarding copyright ownership. The ASF licenses this file
* to you under the Apache License, Version 2.0 (the
* "License"); you may not use this file except in compliance
* with the License. You may obtain a copy of the License at
*
* http://www.apache.org/licenses/LICENSE-2.0
*
* Unless required by applicable law or agreed to in writing,
* software distributed under the License is distributed on an
* "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
* KIND, either express or implied. See the License for the
* specific language governing permissions and limitations
* under the License.
 */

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
