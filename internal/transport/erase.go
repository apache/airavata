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
)

// Erase adapts a transport typed to one storage to Transport[any], so transports for
// different storage types can share a map keyed by the type. The storage handed to
// the adapter may be an S or a *S; anything else is an error rather than a panic.
func Erase[S any](t Transport[S]) Transport[any] {
	return erased[S]{inner: t}
}

type erased[S any] struct {
	inner Transport[S]
}

func (e erased[S]) Download(ctx context.Context, storage any, remotePath, localPath string) error {
	s, err := unwrap[S](storage)
	if err != nil {
		return err
	}
	return e.inner.Download(ctx, s, remotePath, localPath)
}

func (e erased[S]) DownloadDirectory(ctx context.Context, storage any, remotePath, localPath string) error {
	s, err := unwrap[S](storage)
	if err != nil {
		return err
	}
	return e.inner.DownloadDirectory(ctx, s, remotePath, localPath)
}

func (e erased[S]) Upload(ctx context.Context, storage any, localPath, remotePath string) error {
	s, err := unwrap[S](storage)
	if err != nil {
		return err
	}
	return e.inner.Upload(ctx, s, localPath, remotePath)
}

func (e erased[S]) MakeDirectory(ctx context.Context, storage any, remoteDir string) error {
	s, err := unwrap[S](storage)
	if err != nil {
		return err
	}
	return e.inner.MakeDirectory(ctx, s, remoteDir)
}

func unwrap[S any](storage any) (S, error) {
	switch v := storage.(type) {
	case S:
		return v, nil
	case *S:
		if v != nil {
			return *v, nil
		}
	}
	var zero S
	return zero, fmt.Errorf("transport for %T was handed a storage of type %T", zero, storage)
}
