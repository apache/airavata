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
