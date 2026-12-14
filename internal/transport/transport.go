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
