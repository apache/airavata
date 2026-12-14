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
	"io"
	"io/fs"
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

// DownloadDirectory copies a directory on the storage into localPath. Regular files
// and subdirectories are copied; links and other special files are skipped, so a link
// cannot reach outside the storage root.
func (t *AiravataTransport) DownloadDirectory(ctx context.Context, storage storagemodel.AiravataDataStorage, remotePath, localPath string) error {
	src, err := storage.Resolve(remotePath)
	if err != nil {
		return fmt.Errorf("resolving %s: %w", remotePath, err)
	}
	if info, err := os.Stat(src); err != nil {
		return fmt.Errorf("reading directory %s: %w", src, err)
	} else if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", src)
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(localPath, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(dst, 0o700)
		case d.Type().IsRegular():
			return copyFile(p, dst)
		}
		return nil
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("opening source file %s: %w", src, err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("creating local file %s: %w", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return fmt.Errorf("copying from %s to %s: %w", src, dst, err)
	}
	return out.Close()
}

func (t *AiravataTransport) Upload(ctx context.Context, storage storagemodel.AiravataDataStorage, localPath, remotePath string) error {
	fullPath := filepath.Join(*storage.RootDirectory, remotePath)
	src, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("opening local file %s: %w", localPath, err)
	}
	defer src.Close()

	// Readable only by the server's own account, as the storage directory is: an
	// uploaded file may carry secrets, such as a notebook session's link config.
	dst, err := os.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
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
