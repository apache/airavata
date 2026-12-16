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

package repository

import (
	"context"

	"gorm.io/gorm"

	model "github.com/apache/airavata/api/credentials/model"
)

// CredentialRepository reads and writes generic (non-SSH) credentials.
type CredentialRepository struct{ db *gorm.DB }

// NewCredentialRepository returns a repository backed by db.
func NewCredentialRepository(db *gorm.DB) *CredentialRepository {
	return &CredentialRepository{db: db}
}

// WithTx returns a repository bound to tx.
func (r *CredentialRepository) WithTx(tx *gorm.DB) *CredentialRepository {
	return &CredentialRepository{db: tx}
}

// FindByOwnerID returns every credential one user registered.
func (r *CredentialRepository) FindByOwnerID(ctx context.Context, userID string) ([]model.Credential, error) {
	var out []model.Credential
	err := r.db.WithContext(ctx).Where("owner_id = ?", userID).Order("credential_name").Find(&out).Error
	return out, err
}

// FindByID returns one credential, or gorm.ErrRecordNotFound.
func (r *CredentialRepository) FindByID(ctx context.Context, id string) (*model.Credential, error) {
	var out model.Credential
	if err := r.db.WithContext(ctx).First(&out, "credential_id = ?", id).Error; err != nil {
		return nil, err
	}
	return &out, nil
}

// Save inserts or updates a credential.
func (r *CredentialRepository) Save(ctx context.Context, c *model.Credential) error {
	return r.db.WithContext(ctx).Save(c).Error
}

// Delete removes a credential.
func (r *CredentialRepository) Delete(ctx context.Context, c *model.Credential) error {
	return r.db.WithContext(ctx).Delete(c).Error
}
