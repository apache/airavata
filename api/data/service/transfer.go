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

package service

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"gorm.io/gorm"

	"github.com/apache/airavata/internal/httpx"

	computerepo "github.com/apache/airavata/api/compute/repository"
	dto "github.com/apache/airavata/api/data/dto"
	model "github.com/apache/airavata/api/data/model"
	"github.com/apache/airavata/api/data/repository"
	iamrepo "github.com/apache/airavata/api/iam/repository"
	sharingmodel "github.com/apache/airavata/api/sharing/model"
	sharingrepo "github.com/apache/airavata/api/sharing/repository"
	sharingsvc "github.com/apache/airavata/api/sharing/service"
	transport "github.com/apache/airavata/internal/transport"
)

// Download is the handle a caller streams a product's bytes from.
type Download struct {
	FileName    string
	ContentType string
	Size        int64

	io.ReadCloser
}

type stagedFile struct {
	*os.File
	dir string
}

func (f *stagedFile) Close() error {
	err := f.File.Close()
	if rmErr := os.RemoveAll(f.dir); err == nil {
		err = rmErr
	}
	return err
}

type DataTransferService struct {
	productAccess
	db           *gorm.DB
	clusters     *computerepo.SlurmClusterConfigRepository // TODO: Consider making this a map like storageRepos and transports for consistency
	storageRepos map[model.DataStorageType]repository.StorageLookup
	transports   map[model.DataStorageType]transport.Transport[any]
}

// NewDataTransferService returns a transfer service moving bytes through transport.
func NewDataTransferService(
	db *gorm.DB,
	products *repository.DataProductRepository,
	sharing *sharingrepo.Repository,
	storageRepos map[model.DataStorageType]repository.StorageLookup,
	clusters *computerepo.SlurmClusterConfigRepository,
	members *iamrepo.GroupMemberRepository,
	transports map[model.DataStorageType]transport.Transport[any],
) *DataTransferService {
	return &DataTransferService{
		productAccess: productAccess{
			access:   sharingsvc.NewAccess(members),
			products: products,
			sharing:  sharing,
		},
		db:           db,
		storageRepos: storageRepos,
		clusters:     clusters,
		transports:   transports,
	}
}

// Download stages the product's remote content locally and returns a handle to it. A
// file product is served as it is; a directory product is copied down whole and served
// as a zip archive of it.
func (s *DataTransferService) Download(ctx context.Context, id string) (*Download, error) {
	product, err := s.requireProduct(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, _, err := s.require(ctx, product, sharingmodel.AccessPermissionRead); err != nil {
		return nil, err
	}
	transport, storage, err := s.locateTransferConfig(ctx, product)
	if err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", "airavata-download-")
	if err != nil {
		return nil, fmt.Errorf("creating staging directory for data product %s: %w", product.ID, err)
	}
	// Everything from here to the handed-back handle has to clean the directory up
	// itself: nothing else knows about it yet.
	remotePath := *product.Path
	name := path.Base(strings.TrimRight(remotePath, "/"))
	if name == "" || name == "." || name == "/" {
		name = product.ID
	}

	staged := filepath.Join(dir, "content")
	contentType := "application/octet-stream"
	if product.IsFile {
		if err := transport.Download(ctx, storage, remotePath, staged); err != nil {
			os.RemoveAll(dir)
			return nil, upstream(err, "Could not read data product %s from storage %s", product.ID, *product.DataStorageID)
		}
	} else {
		tree := filepath.Join(dir, "tree")
		if err := os.Mkdir(tree, 0o700); err != nil {
			os.RemoveAll(dir)
			return nil, fmt.Errorf("creating staging directory for data product %s: %w", product.ID, err)
		}
		if err := transport.DownloadDirectory(ctx, storage, remotePath, tree); err != nil {
			os.RemoveAll(dir)
			return nil, upstream(err, "Could not read data product %s from storage %s", product.ID, *product.DataStorageID)
		}
		if err := zipDirectory(tree, name, staged); err != nil {
			os.RemoveAll(dir)
			return nil, fmt.Errorf("archiving data product %s: %w", product.ID, err)
		}
		// The tree is not needed once archived; dropping it now halves the disk a large
		// directory holds while the archive streams out.
		os.RemoveAll(tree)
		name += ".zip"
		contentType = "application/zip"
	}

	file, err := os.Open(staged)
	if err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("opening staged copy of data product %s: %w", product.ID, err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		os.RemoveAll(dir)
		return nil, fmt.Errorf("sizing staged copy of data product %s: %w", product.ID, err)
	}

	return &Download{
		FileName:    name,
		ContentType: contentType,
		Size:        info.Size(),
		ReadCloser:  &stagedFile{File: file, dir: dir},
	}, nil
}

// zipDirectory writes a zip archive of the directory src to dst. Entries sit under a
// top folder named root, so unpacking the archive gives back one directory rather than
// scattering its contents beside the archive.
func zipDirectory(src, root, dst string) error {
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	walkErr := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		entry := path.Join(root, filepath.ToSlash(rel))
		switch {
		case d.IsDir():
			_, err := zw.Create(entry + "/")
			return err
		case !d.Type().IsRegular():
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = entry
		header.Method = zip.Deflate
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(w, in)
		return err
	})
	closeErr := zw.Close()
	if err := out.Close(); closeErr == nil {
		closeErr = err
	}
	if walkErr != nil {
		return walkErr
	}
	return closeErr
}

// Upload writes content to the product's remote path, replacing whatever was there.
func (s *DataTransferService) Upload(ctx context.Context, id string, content io.Reader) (*dto.DataProductResponse, error) {
	product, err := s.requireProduct(ctx, id)
	if err != nil {
		return nil, err
	}
	held, _, err := s.require(ctx, product, sharingmodel.AccessPermissionWrite)
	if err != nil {
		return nil, err
	}
	if !product.IsFile {
		return nil, httpx.BadRequest(
			"Data product %s is a directory: only a file data product can be uploaded", product.ID)
	}

	transport, storage, err := s.locateTransferConfig(ctx, product)
	if err != nil {
		return nil, err
	}

	staged, cleanup, err := stage(content, product.ID)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	// The parent directory is created first for the same reason a staging task creates
	// it: a product may name a path under a directory that no run has made yet, and
	// scp will not make it.
	remotePath := *product.Path
	if remoteDir := path.Dir(remotePath); remoteDir != "." && remoteDir != "/" {
		if err := transport.MakeDirectory(ctx, storage, remoteDir); err != nil {
			return nil, upstream(err, "Could not create %s on storage %s for data product %s", remoteDir, *product.DataStorageID, product.ID)
		}
	}
	if err := transport.Upload(ctx, storage, staged, remotePath); err != nil {
		return nil, upstream(err, "Could not write data product %s to storage %s", product.ID, *product.DataStorageID)
	}

	return s.markProvisioned(ctx, product, held)
}

// markProvisioned records that a product's content is in place.
func (s *DataTransferService) markProvisioned(ctx context.Context, product *model.DataProduct, held sharingmodel.AccessPermission) (*dto.DataProductResponse, error) {
	provisioned := model.ProvisionStatusProvisioned
	product.ProvisionStatus = &provisioned
	if err := s.products.Save(ctx, product); err != nil {
		return nil, err
	}

	out := dto.ToDataProductResponseWith(product, string(held))
	return &out, nil
}

// stage writes content to a temporary file and returns its path with the function that
// removes it.
func stage(content io.Reader, productID string) (string, func(), error) {
	file, err := os.CreateTemp("", "airavata-upload-")
	if err != nil {
		return "", nil, fmt.Errorf("creating staging file for data product %s: %w", productID, err)
	}
	name := file.Name()
	cleanup := func() {
		file.Close()
		os.Remove(name)
	}

	if _, err := io.Copy(file, content); err != nil {
		cleanup()
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return "", nil, &httpx.Error{
				Status:  http.StatusRequestEntityTooLarge,
				Message: fmt.Sprintf("Uploaded content exceeds the %d byte limit", tooLarge.Limit),
				Err:     err,
			}
		}
		return "", nil, httpx.BadRequest("Could not read the uploaded content: %v", err)
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("closing staging file for data product %s: %w", productID, err)
	}
	return name, cleanup, nil
}

// This returns transport and configuration for the given data product. It handles special cases for HPC storage and other storage types.
func (s *DataTransferService) locateTransferConfig(ctx context.Context, product *model.DataProduct) (transport.Transport[any], any, error) {
	if product.Path == nil || *product.Path == "" {
		return nil, nil, httpx.Conflict("Data product %s names no path to transfer", product.ID)
	}
	if product.DataStorageID == nil {
		return nil, nil, httpx.Conflict("Data product %s names no storage to transfer through", product.ID)
	}

	transport, ok := s.transports[product.DataStorageType]
	if !ok || transport == nil {
		return nil, nil, httpx.Conflict("No transport registered for data storage type %s", product.DataStorageType)
	}

	// Handle special case for HPC storage
	if product.DataStorageType == model.DataStorageTypeHPC {
		config, err := s.clusters.FindByID(ctx, *product.DataStorageID)
		if err != nil {
			return nil, nil, notFoundAs(err, "Slurm cluster config not found: %s", *product.DataStorageID)
		}
		return transport, config, nil
	}

	// For other storage types, locate the repository and storage configuration
	repository, ok := s.storageRepos[product.DataStorageType]
	if !ok || repository == nil {
		return nil, nil, httpx.Conflict("No repository found for data storage type %s", product.DataStorageType)
	}
	storage, err := repository.FindByID(ctx, *product.DataStorageID)
	if err != nil {
		return nil, nil, notFoundAs(err, "Data storage not found: %s with type %s", *product.DataStorageID, product.DataStorageType)
	}
	if storage == nil {
		return nil, nil, httpx.Conflict("Data storage %s with type %s is not properly configured", *product.DataStorageID, product.DataStorageType)
	}

	return transport, storage, nil
}

// upstream reports a failure of the host a transfer ran against rather than of the
// request. The cause is wrapped rather than written into the message: an SSH failure
// names internal state, and the handler logs anything at 500 or above.
func upstream(err error, format string, args ...any) *httpx.Error {
	return &httpx.Error{
		Status:  http.StatusBadGateway,
		Message: fmt.Sprintf(format, args...),
		Err:     err,
	}
}
