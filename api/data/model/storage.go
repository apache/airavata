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

// Package data holds the SCP data-registration entities.
package model

import (
	"errors"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	cred "github.com/apache/airavata/api/credentials/model"
	iammodel "github.com/apache/airavata/api/iam/model"
)

type DataStorageType string

const (
	DataStorageTypeSCP      DataStorageType = "SCP"
	DataStorageTypeHPC      DataStorageType = "HPC"
	DataStorageTypeAiravata DataStorageType = "AIRAVATA"
)

func (t DataStorageType) Valid() bool {
	switch t {
	case DataStorageTypeSCP, DataStorageTypeHPC, DataStorageTypeAiravata:
		return true
	}
	return false
}

// AiravataDataStorage is the temporary storage assigned for each user to upload
// their data to be temporarily stored before submitting jobs when users do not
// want to use permanent storage.
//
// It is a directory on the host Airavata itself runs on, under the configured
// AiravataDataStoragePath. A user has at most one: the unique index on user_id
// enforces it even against two concurrent creates.
type AiravataDataStorage struct {
	ID                string         `gorm:"column:data_id;primaryKey;type:varchar(36)" json:"dataId"`
	Name              *string        `gorm:"column:data_name;type:varchar(255)" json:"dataName,omitempty"`
	DataExpiryTimeout *int           `gorm:"column:data_expiry_timeout;type:int" json:"dataExpiryTimeout,omitempty"`
	OwnerID           *string        `gorm:"column:user_id;type:varchar(255);uniqueIndex" json:"ownerId,omitempty"`
	Owner             *iammodel.User `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`
	RootDirectory     *string        `gorm:"column:root_directory;type:varchar(255)" json:"rootDirectory,omitempty"`
}

// TableName returns the table backing AiravataDataStorage.
func (AiravataDataStorage) TableName() string { return "airavata_data_storage" }

func (a *AiravataDataStorage) BeforeCreate(tx *gorm.DB) (err error) {
	if a.ID == "" {
		a.ID = uuid.New().String()
	}
	return
}

func (a *AiravataDataStorage) OwnedBy() *iammodel.User {
	return a.Owner
}

// IsOwnedBy reports whether userID owns this storage. A storage with no owner is owned
// by nobody, so it must not match the empty principal name.
func (a *AiravataDataStorage) IsOwnedBy(userID string) bool {
	return a.OwnerID != nil && *a.OwnerID == userID
}

// ErrPathOutsideStorage is returned by Resolve for a path that does not name a file
// inside the storage.
var ErrPathOutsideStorage = errors.New("path must be relative to the storage and stay inside it")

// CleanStoragePath normalises a data product path on an Airavata storage: slash
// separated, relative to the storage root, and never climbing out of it. Leading
// slashes are dropped, so "/inputs/a.txt" and "inputs/a.txt" name the same file.
func CleanStoragePath(p string) (string, error) {
	cleaned := path.Clean("/" + strings.ReplaceAll(p, "\\", "/"))
	rel := strings.TrimPrefix(cleaned, "/")
	if rel == "" || rel == "." {
		return "", ErrPathOutsideStorage
	}
	return rel, nil
}

// Resolve turns a product path on this storage into the absolute path on the
// Airavata host. Product paths are always relative to RootDirectory, so the host's own
// layout is never part of what a caller registers or sees.
func (a *AiravataDataStorage) Resolve(p string) (string, error) {
	if a.RootDirectory == nil || *a.RootDirectory == "" {
		return "", errors.New("airavata data storage has no root directory")
	}
	rel, err := CleanStoragePath(p)
	if err != nil {
		return "", err
	}
	root := filepath.Clean(*a.RootDirectory)
	full := filepath.Join(root, filepath.FromSlash(rel))
	if r, err := filepath.Rel(root, full); err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", ErrPathOutsideStorage
	}
	return full, nil
}

// SCPDataStorage is a host and account data products can be staged through.
//
// It names the host itself — the name and port to reach over SSH — and the account it
// is reached as: a login user and the key presented for it. The host and the account
// are spelled out here rather than pointed at catalogue entries, for the same reason a
// SlurmClusterConfig spells them out: a storage is self-service, and a catalogue only
// an admin can add to would mean asking an admin before registering one. Only the key
// stays a reference, because the private material has to live somewhere it is never
// read back.
//
// It belongs to whoever registered it, and everyone else reaches it through the
// sharing rows below. Ownership is not transferable through the API: products are
// registered against a storage by id, so handing one over would silently hand over
// the place every dataset on it lives.
type SCPDataStorage struct {
	ID   string  `gorm:"column:data_id;primaryKey;type:varchar(36)" json:"dataId"`
	Name *string `gorm:"column:data_name;type:varchar(255)" json:"dataName,omitempty"`

	HostName *string `gorm:"column:host_name;type:varchar(255)" json:"hostName,omitempty"`
	Port     *int    `gorm:"column:port;type:int" json:"port,omitempty"`

	LoginUser *string `gorm:"column:login_user;type:varchar(255)" json:"loginUser,omitempty"`

	SSHCredentialID *string             `gorm:"column:ssh_credential_id;type:varchar(36);index" json:"sshCredentialId,omitempty"`
	SSHCredential   *cred.SSHCredential `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"sshCredential,omitempty"`

	// OwnerID is named for its role because ownership, not mere reference, is what the
	// authorisation checks read. RESTRICT: a user who still owns storages cannot be
	// deleted out from under them.
	OwnerID *string        `gorm:"column:user_id;type:varchar(255);index" json:"ownerId,omitempty"`
	Owner   *iammodel.User `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`
}

// TableName returns the table backing SCPDataStorage.
func (SCPDataStorage) TableName() string { return "scp_data_storages" }

// OwnedBy reports whether userID owns this storage. A storage with no owner is owned
// by nobody, so it must not match the empty principal name.
func (s *SCPDataStorage) OwnedBy(userID string) bool {
	return s.OwnerID != nil && *s.OwnerID == userID
}

// BeforeCreate assigns a UUID when none was supplied.
func (s *SCPDataStorage) BeforeCreate(*gorm.DB) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	return nil
}
