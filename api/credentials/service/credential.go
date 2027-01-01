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
	"context"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/db"
	"github.com/apache/airavata/internal/httpx"

	dto "github.com/apache/airavata/api/credentials/dto"
	model "github.com/apache/airavata/api/credentials/model"
	"github.com/apache/airavata/api/credentials/repository"
	iamrepo "github.com/apache/airavata/api/iam/repository"
	iamsvc "github.com/apache/airavata/api/iam/service"
)

// SecretSource is the one seam through which a credential's secret is stored and read.
type SecretSource interface {
	Get(ctx context.Context, cred *model.Credential) ([]byte, error)
	// Put records secret for cred; the caller saves cred afterwards.
	Put(ctx context.Context, cred *model.Credential, secret []byte) error
}

// DBSecretSource keeps the secret in the credential's own column, as SSH secrets are kept.
type DBSecretSource struct{}

// Get returns the stored secret.
func (DBSecretSource) Get(_ context.Context, cred *model.Credential) ([]byte, error) {
	return []byte(cred.Secret), nil
}

// Put sets the secret column.
func (DBSecretSource) Put(_ context.Context, cred *model.Credential, secret []byte) error {
	cred.Secret = string(secret)
	return nil
}

// CredentialReferrer counts the records outside this package that present a credential.
type CredentialReferrer interface {
	CountByCredentialID(ctx context.Context, credentialID string) (int64, error)
}

// Access checks who may present a credential and opens secrets for internal callers.
type Access struct {
	creds   *repository.CredentialRepository
	secrets SecretSource
}

// NewAccess returns a checker over the credential table.
func NewAccess(creds *repository.CredentialRepository, secrets SecretSource) *Access {
	return &Access{creds: creds, secrets: secrets}
}

// WithTx returns a checker bound to tx.
func (a *Access) WithTx(tx *gorm.DB) *Access {
	return &Access{creds: a.creds.WithTx(tx), secrets: a.secrets}
}

// Find loads a credential without an owner check, for a record re-presenting its own.
func (a *Access) Find(ctx context.Context, id string) (*model.Credential, error) {
	c, err := a.creds.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundAs(err, "Credential not found: %s", id)
	}
	return c, nil
}

// RequireOwned loads a credential the caller owns, of one of the accepted kinds if given.
func (a *Access) RequireOwned(ctx context.Context, id string, accepted ...model.Kind) (*model.Credential, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	c, err := a.Find(ctx, id)
	if err != nil {
		return nil, err
	}
	if !c.OwnedBy(principal.Name) {
		return nil, httpx.Forbidden("Access denied: credential %s belongs to another user", id)
	}
	if len(accepted) > 0 && !slices.Contains(accepted, c.Kind) {
		return nil, httpx.BadRequest("Credential %s is a %s credential; this needs one of %v", id, c.Kind, accepted)
	}
	return c, nil
}

// Open returns the decoded secret without authz; never put its result in a response.
func (a *Access) Open(ctx context.Context, id string) (any, error) {
	c, err := a.Find(ctx, id)
	if err != nil {
		return nil, err
	}
	if c.ExpiresAt != nil && *c.ExpiresAt <= time.Now().UnixMilli() {
		return nil, httpx.Conflict("Credential %s has expired; update it with a new secret", id)
	}
	raw, err := a.secrets.Get(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("reading secret of credential %s: %w", id, err)
	}
	parsed, err := parseSecret(c.Kind, raw)
	if err != nil {
		return nil, fmt.Errorf("stored secret of credential %s no longer validates: %w", id, err)
	}
	return parsed.value, nil
}

// CredentialService manages generic credentials under the SSH credential's owner-only rules.
type CredentialService struct {
	creds   *repository.CredentialRepository
	secrets SecretSource
	users   *iamrepo.UserRepository
	usedBy  []CredentialReferrer
}

// NewCredentialService returns a credential service.
func NewCredentialService(creds *repository.CredentialRepository, secrets SecretSource, users *iamrepo.UserRepository, usedBy ...CredentialReferrer) *CredentialService {
	return &CredentialService{creds: creds, secrets: secrets, users: users, usedBy: usedBy}
}

// List returns the caller's own credentials.
func (s *CredentialService) List(ctx context.Context) ([]dto.CredentialResponse, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	creds, err := s.creds.FindByOwnerID(ctx, principal.Name)
	if err != nil {
		return nil, err
	}
	out := make([]dto.CredentialResponse, 0, len(creds))
	for i := range creds {
		out = append(out, dto.ToCredentialResponse(&creds[i]))
	}
	return out, nil
}

// Get returns one credential.
func (s *CredentialService) Get(ctx context.Context, id string) (*dto.CredentialResponse, error) {
	c, err := s.requireOwned(ctx, id)
	if err != nil {
		return nil, err
	}
	out := dto.ToCredentialResponse(c)
	return &out, nil
}

// Create registers a credential owned by the caller.
func (s *CredentialService) Create(ctx context.Context, req *dto.CredentialRequest) (*dto.CredentialResponse, error) {
	owner, err := iamsvc.RequireCurrentUser(ctx, s.users)
	if err != nil {
		return nil, err
	}
	if _, ok := kinds[req.Kind]; !ok {
		return nil, httpx.BadRequest("Unknown credential kind %q; accepted kinds are %v", req.Kind, Kinds())
	}
	if !req.HasSecret() {
		return nil, httpx.BadRequest("A secret is required when creating a credential")
	}
	c := &model.Credential{Name: req.CredentialName, Kind: req.Kind, OwnerID: owner.ID}
	if err := s.setSecret(ctx, c, req.Secret); err != nil {
		return nil, err
	}
	if err := s.creds.Save(ctx, c); err != nil {
		return nil, err
	}
	out := dto.ToCredentialResponse(c)
	return &out, nil
}

// Update renames a credential and, when a secret is given, replaces it. The kind is fixed.
func (s *CredentialService) Update(ctx context.Context, id string, req *dto.CredentialRequest) (*dto.CredentialResponse, error) {
	c, err := s.requireOwned(ctx, id)
	if err != nil {
		return nil, err
	}
	if req.Kind != c.Kind {
		return nil, httpx.BadRequest("A credential's kind cannot change (it is %s)", c.Kind)
	}
	c.Name = req.CredentialName
	if req.HasSecret() {
		if err := s.setSecret(ctx, c, req.Secret); err != nil {
			return nil, err
		}
	}
	if err := s.creds.Save(ctx, c); err != nil {
		return nil, err
	}
	out := dto.ToCredentialResponse(c)
	return &out, nil
}

// Delete removes a credential, refusing while any record presents it.
func (s *CredentialService) Delete(ctx context.Context, id string) error {
	c, err := s.requireOwned(ctx, id)
	if err != nil {
		return err
	}
	held := int64(0)
	for _, referrer := range s.usedBy {
		n, err := referrer.CountByCredentialID(ctx, id)
		if err != nil {
			return err
		}
		held += n
	}
	if held > 0 {
		return httpx.Conflict("Credential %s is still presented by %d record(s) and cannot be deleted", id, held)
	}
	if err := s.creds.Delete(ctx, c); db.IsForeignKeyViolation(nil, err) {
		return httpx.Conflict("Credential %s is still presented by a record and cannot be deleted", id)
	} else if err != nil {
		return err
	}
	return nil
}

func (s *CredentialService) setSecret(ctx context.Context, c *model.Credential, raw []byte) error {
	parsed, err := parseSecret(c.Kind, raw)
	if err != nil {
		return httpx.BadRequest("Invalid %s secret: %v", c.Kind, err)
	}
	if err := s.secrets.Put(ctx, c, raw); err != nil {
		return err
	}
	c.Public = parsed.public
	c.ExpiresAt = parsed.expiresAt
	return nil
}

func (s *CredentialService) requireOwned(ctx context.Context, id string) (*model.Credential, error) {
	principal, err := auth.RequireAuthenticated(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.creds.FindByID(ctx, id)
	if err != nil {
		return nil, notFoundAs(err, "Credential not found: %s", id)
	}
	if !c.OwnedBy(principal.Name) {
		return nil, httpx.Forbidden("Access denied: credential %s belongs to another user", id)
	}
	return c, nil
}
