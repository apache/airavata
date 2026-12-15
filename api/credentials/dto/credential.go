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

package dto

import (
	"bytes"
	"encoding/json"
	"maps"

	"github.com/apache/airavata/internal/httpx"

	model "github.com/apache/airavata/api/credentials/model"
)

// maxSecretBytes bounds the size of a secret.
const maxSecretBytes = 64 << 10

// CredentialRequest is the create/update payload; a null secret on update keeps the stored one.
type CredentialRequest struct {
	CredentialName string          `json:"credentialName"`
	Kind           model.Kind      `json:"kind"`
	Secret         json.RawMessage `json:"secret"`
}

// Validate implements httpx.Validator.
func (r *CredentialRequest) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("credentialName", "Credential name cannot be blank", r.CredentialName)
	c.NotBlank("kind", "Credential kind cannot be blank", string(r.Kind))
	if len(r.CredentialName) > 255 {
		c.Add("credentialName", "Credential name must be at most 255 characters")
	}
	if len(r.Secret) > maxSecretBytes {
		c.Add("secret", "Secret is too large")
	}
	return c.Fields()
}

// HasSecret reports whether the request carries a secret at all.
func (r *CredentialRequest) HasSecret() bool {
	var compact bytes.Buffer
	if err := json.Compact(&compact, r.Secret); err != nil {
		return len(bytes.TrimSpace(r.Secret)) > 0
	}
	s := compact.String()
	return s != "" && s != "null" && s != `""` && s != "{}"
}

// CredentialResponse is the read model for a credential. It has no secret field.
type CredentialResponse struct {
	CredentialID   string            `json:"credentialId"`
	CredentialName string            `json:"credentialName"`
	Kind           model.Kind        `json:"kind"`
	Public         map[string]string `json:"public"`
	ExpiresAt      *int64            `json:"expiresAt,omitempty"`
	OwnerID        string            `json:"ownerId"`
	CreatedAt      int64             `json:"createdAt"`
	UpdatedAt      int64             `json:"updatedAt"`
}

// ToCredentialResponse maps a credential to its read model.
func ToCredentialResponse(c *model.Credential) CredentialResponse {
	public := maps.Clone(map[string]string(c.Public))
	if public == nil {
		public = map[string]string{}
	}
	return CredentialResponse{
		CredentialID:   c.ID,
		CredentialName: c.Name,
		Kind:           c.Kind,
		Public:         public,
		ExpiresAt:      c.ExpiresAt,
		OwnerID:        c.OwnerID,
		CreatedAt:      c.CreatedAt,
		UpdatedAt:      c.UpdatedAt,
	}
}
