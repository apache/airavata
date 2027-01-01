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

package model

import (
	"github.com/google/uuid"
	"gorm.io/gorm"

	iam "github.com/apache/airavata/api/iam/model"
)

// Kind names what a Credential's secret is and how it is used.
type Kind string

const (
	KindAWSAccessKey Kind = "AWS_ACCESS_KEY"
)

// PublicAttrs are the non-secret attributes of a credential a response may show.
type PublicAttrs map[string]string

// Credential is an owner-only, unshared non-SSH secret, such as a cloud access key.
type Credential struct {
	ID   string `gorm:"column:credential_id;primaryKey;type:varchar(36)" json:"credentialId"`
	Name string `gorm:"column:credential_name;type:varchar(255);not null" json:"credentialName"`
	Kind Kind   `gorm:"column:kind;type:varchar(48);not null" json:"kind"`

	// Secret is read and written only through service.SecretSource.
	Secret string `gorm:"column:secret;type:text;not null" json:"-"`

	Public    PublicAttrs `gorm:"column:public_attrs;type:text;serializer:json" json:"public"`
	ExpiresAt *int64      `gorm:"column:expires_at" json:"expiresAt,omitempty"`

	OwnerID string    `gorm:"column:owner_id;type:varchar(255);not null;index" json:"ownerId"`
	Owner   *iam.User `gorm:"references:ID;constraint:OnDelete:RESTRICT,OnUpdate:CASCADE" json:"-"`

	CreatedAt int64 `gorm:"column:created_at;not null;autoCreateTime:milli" json:"createdAt"`
	UpdatedAt int64 `gorm:"column:updated_at;not null;autoUpdateTime:milli" json:"updatedAt"`
}

// TableName returns the table backing Credential.
func (Credential) TableName() string { return "credentials" }

// BeforeCreate assigns a UUID when none was supplied.
func (c *Credential) BeforeCreate(*gorm.DB) error {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	return nil
}

// OwnedBy reports whether userID registered this credential.
func (c *Credential) OwnedBy(userID string) bool {
	return c.OwnerID != "" && c.OwnerID == userID
}

// AWSAccessKey is the secret of an AWS_ACCESS_KEY credential.
type AWSAccessKey struct {
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
	SessionToken    string `json:"sessionToken,omitempty"`
}
