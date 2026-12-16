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
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

	model "github.com/apache/airavata/api/credentials/model"
)

func newKey(t *testing.T) (string, gossh.Signer) {
	t.Helper()
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	block, err := gossh.MarshalPrivateKey(private, "")
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := gossh.NewSignerFromKey(private)
	return string(pem.EncodeToMemory(block)), signer
}

func newCert(t *testing.T, key gossh.PublicKey, certType uint32, validBefore time.Time) string {
	t.Helper()
	_, caKey, _ := ed25519.GenerateKey(rand.Reader)
	ca, _ := gossh.NewSignerFromKey(caKey)
	cert := &gossh.Certificate{Key: key, CertType: certType, ValidPrincipals: []string{"jdoe"}, ValidBefore: uint64(validBefore.Unix())}
	if err := cert.SignCert(rand.Reader, ca); err != nil {
		t.Fatal(err)
	}
	return string(gossh.MarshalAuthorizedKey(cert))
}

func TestApplyCertificate(t *testing.T) {
	privatePEM, signer := newKey(t)
	_, otherSigner := newKey(t)
	later := time.Now().Add(time.Hour)

	t.Run("matching certificate is stored and fills the public key", func(t *testing.T) {
		key := &model.SSHCredential{PrivateKey: privatePEM}
		cert := newCert(t, signer.PublicKey(), gossh.UserCert, later)
		if err := applyCertificate(key, &cert); err != nil {
			t.Fatal(err)
		}
		if !key.IsCertificate || key.Certificate == nil || *key.Certificate != strings.TrimSpace(cert) {
			t.Errorf("certificate not stored: %+v", key)
		}
		if want := strings.TrimSpace(string(gossh.MarshalAuthorizedKey(signer.PublicKey()))); key.PublicKey != want {
			t.Errorf("public key = %q, want it taken from the certificate (%q)", key.PublicKey, want)
		}
	})

	t.Run("blank clears", func(t *testing.T) {
		cert := "x"
		key := &model.SSHCredential{PrivateKey: privatePEM, Certificate: &cert, IsCertificate: true}
		blank := "  "
		if err := applyCertificate(key, &blank); err != nil {
			t.Fatal(err)
		}
		if key.IsCertificate || key.Certificate != nil {
			t.Errorf("certificate not cleared: %+v", key)
		}
	})

	refused := map[string]struct {
		key  *model.SSHCredential
		cert string
	}{
		"issued for another key": {&model.SSHCredential{PrivateKey: privatePEM}, newCert(t, otherSigner.PublicKey(), gossh.UserCert, later)},
		"expired":                {&model.SSHCredential{PrivateKey: privatePEM}, newCert(t, signer.PublicKey(), gossh.UserCert, time.Now().Add(-time.Minute))},
		"host certificate":       {&model.SSHCredential{PrivateKey: privatePEM}, newCert(t, signer.PublicKey(), gossh.HostCert, later)},
		"no private key":         {&model.SSHCredential{FullInteractive: true}, newCert(t, signer.PublicKey(), gossh.UserCert, later)},
		"plain public key":       {&model.SSHCredential{PrivateKey: privatePEM}, string(gossh.MarshalAuthorizedKey(signer.PublicKey()))},
	}
	for name, tc := range refused {
		t.Run(name, func(t *testing.T) {
			cert := tc.cert
			if err := applyCertificate(tc.key, &cert); err == nil {
				t.Errorf("accepted; want a 400")
			}
		})
	}
}
