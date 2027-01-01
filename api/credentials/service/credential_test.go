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

package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/apache/airavata/internal/auth"
	"github.com/apache/airavata/internal/db"
	"github.com/apache/airavata/internal/httpx"

	credmodel "github.com/apache/airavata/api/credentials/model"
	credrepo "github.com/apache/airavata/api/credentials/repository"
	credsvc "github.com/apache/airavata/api/credentials/service"
	iammodel "github.com/apache/airavata/api/iam/model"
)

type fixedReferrer int64

func (n fixedReferrer) CountByCredentialID(context.Context, string) (int64, error) {
	return int64(n), nil
}

func seedCredential(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(sqlite.Open("file::memory:?_pragma=foreign_keys(1)"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(gdb); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	for _, row := range []any{&iammodel.User{ID: "alice", CreatedAt: 1},
		&credmodel.Credential{ID: "c1", Name: "k", Kind: "AWS_ACCESS_KEY", Secret: "x", OwnerID: "alice"}} {
		if err := gdb.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}
	return gdb
}

// A referrer that still counts a record presenting the credential stops the delete.
func TestCredentialDeleteRefusedWhileReferenced(t *testing.T) {
	gdb := seedCredential(t)
	svc := credsvc.NewCredentialService(credrepo.NewCredentialRepository(gdb), nil, nil, fixedReferrer(0), fixedReferrer(2))
	ctx := auth.WithPrincipal(context.Background(), &auth.Principal{Name: "alice"})
	if err := svc.Delete(ctx, "c1"); httpx.StatusOf(err) != 409 {
		t.Fatalf("delete of a referenced credential = %v, want 409", err)
	}
	if err := gdb.First(&credmodel.Credential{}, "credential_id = ?", "c1").Error; err != nil {
		t.Fatalf("credential gone after a refused delete: %v", err)
	}
}

// A reference added after the in-use count still stops the delete, as a 409 rather than a 500.
func TestCredentialDeleteRaceIsAConflict(t *testing.T) {
	gdb := seedCredential(t)
	if err := gdb.Exec(`CREATE TABLE credential_refs (credential_id varchar(36) REFERENCES credentials(credential_id) ON DELETE RESTRICT)`).Error; err != nil {
		t.Fatalf("create referencing table: %v", err)
	}
	if err := gdb.Exec(`INSERT INTO credential_refs VALUES ('c1')`).Error; err != nil {
		t.Fatalf("seed reference: %v", err)
	}
	// No referrers: the count sees nothing, as when a reference arrives between count and delete.
	svc := credsvc.NewCredentialService(credrepo.NewCredentialRepository(gdb), nil, nil)
	ctx := auth.WithPrincipal(context.Background(), &auth.Principal{Name: "alice"})
	if err := svc.Delete(ctx, "c1"); httpx.StatusOf(err) != 409 {
		t.Fatalf("delete of a credential in use = %v, want 409", err)
	}
}

// An expired credential is refused before its secret is read.
func TestOpenRefusesAnExpiredCredential(t *testing.T) {
	gdb := seedCredential(t)
	access := credsvc.NewAccess(credrepo.NewCredentialRepository(gdb), credsvc.DBSecretSource{})
	for _, tc := range []struct {
		name       string
		expiresAt  int64
		wantStatus int
	}{
		{"expired", time.Now().Add(-time.Minute).UnixMilli(), 409},
		{"valid", time.Now().Add(time.Hour).UnixMilli(), 0},
	} {
		if err := gdb.Model(&credmodel.Credential{}).Where("credential_id = ?", "c1").
			Updates(map[string]any{"expires_at": tc.expiresAt, "secret": `{"accessKeyId":"a","secretAccessKey":"b"}`}).Error; err != nil {
			t.Fatalf("%s: set expiry: %v", tc.name, err)
		}
		_, err := access.Open(context.Background(), "c1")
		if tc.wantStatus == 0 && err != nil {
			t.Errorf("%s: open = %v, want the secret", tc.name, err)
		}
		if tc.wantStatus != 0 && httpx.StatusOf(err) != tc.wantStatus {
			t.Errorf("%s: open = %v, want %d", tc.name, err, tc.wantStatus)
		}
	}
}
