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

package ssh

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"
)

// testKey returns a fresh ed25519 key as OpenSSH PEM, and its signer.
func testKey(t *testing.T) (string, gossh.Signer) {
	t.Helper()
	_, private, _ := ed25519.GenerateKey(rand.Reader)
	block, err := gossh.MarshalPrivateKey(private, "")
	if err != nil {
		t.Fatal(err)
	}
	signer, err := gossh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(block)), signer
}

// testCert has ca sign a user certificate for key, valid for principals until validBefore.
func testCert(t *testing.T, ca gossh.Signer, key gossh.PublicKey, certType uint32, validBefore time.Time, principals ...string) string {
	t.Helper()
	cert := &gossh.Certificate{
		Key:             key,
		CertType:        certType,
		KeyId:           "test",
		ValidPrincipals: principals,
		ValidAfter:      uint64(time.Now().Add(-time.Hour).Unix()),
		ValidBefore:     uint64(validBefore.Unix()),
	}
	if err := cert.SignCert(rand.Reader, ca); err != nil {
		t.Fatal(err)
	}
	return string(gossh.MarshalAuthorizedKey(cert))
}

// caOnlyServer accepts a public key only when it is a user certificate from ca, so a
// login succeeding proves the certificate, not the bare key, was presented.
func caOnlyServer(t *testing.T, ca gossh.PublicKey) SSHDialConfig {
	checker := &gossh.CertChecker{
		IsUserAuthority: func(auth gossh.PublicKey) bool { return bytes.Equal(auth.Marshal(), ca.Marshal()) },
	}
	dial := sshServer(t, &gossh.ServerConfig{PublicKeyCallback: checker.Authenticate}, time.Minute)
	dial.cred.FullInteractive = false
	return dial
}

func TestCertificateLogsInWhereOnlyTheCAIsTrusted(t *testing.T) {
	_, caKey, _ := ed25519.GenerateKey(rand.Reader)
	ca, _ := gossh.NewSignerFromKey(caKey)
	privatePEM, signer := testKey(t)

	dial := caOnlyServer(t, ca.PublicKey())
	cert := testCert(t, ca, signer.PublicKey(), gossh.UserCert, time.Now().Add(time.Hour), "alice")
	dial.cred.PrivateKey, dial.cred.Certificate = privatePEM, &cert

	sshContext := NewGlobalSSHContext()
	t.Cleanup(sshContext.ConnectionPool.Close)
	client, err := dialSSH(context.Background(), dial, sshContext)
	if err != nil {
		t.Fatalf("login with a CA-signed certificate: %v", err)
	}
	client.Close()
}

func TestBareKeyIsRefusedWhereOnlyTheCAIsTrusted(t *testing.T) {
	_, caKey, _ := ed25519.GenerateKey(rand.Reader)
	ca, _ := gossh.NewSignerFromKey(caKey)
	privatePEM, _ := testKey(t)

	dial := caOnlyServer(t, ca.PublicKey())
	dial.cred.PrivateKey = privatePEM

	sshContext := NewGlobalSSHContext()
	t.Cleanup(sshContext.ConnectionPool.Close)
	if client, err := dialSSH(context.Background(), dial, sshContext); err == nil {
		client.Close()
		t.Fatal("a bare key logged in to a host that trusts only the CA")
	}
}

func TestExpiredCertificateIsNotOfferedAndTheErrorSaysSo(t *testing.T) {
	_, caKey, _ := ed25519.GenerateKey(rand.Reader)
	ca, _ := gossh.NewSignerFromKey(caKey)
	privatePEM, signer := testKey(t)

	dial := caOnlyServer(t, ca.PublicKey())
	cert := testCert(t, ca, signer.PublicKey(), gossh.UserCert, time.Now().Add(-time.Minute), "alice")
	dial.cred.PrivateKey, dial.cred.Certificate = privatePEM, &cert

	sshContext := NewGlobalSSHContext()
	t.Cleanup(sshContext.ConnectionPool.Close)
	_, err := dialSSH(context.Background(), dial, sshContext)
	if err == nil || !strings.Contains(err.Error(), "certificate expired") {
		t.Fatalf("login with an expired certificate: got %v, want an error naming the expiry", err)
	}
}

func TestParseUserCertificate(t *testing.T) {
	_, caKey, _ := ed25519.GenerateKey(rand.Reader)
	ca, _ := gossh.NewSignerFromKey(caKey)
	_, signer := testKey(t)

	if _, err := ParseUserCertificate(testCert(t, ca, signer.PublicKey(), gossh.UserCert, time.Now().Add(time.Hour))); err != nil {
		t.Errorf("user certificate: %v", err)
	}
	if _, err := ParseUserCertificate(testCert(t, ca, signer.PublicKey(), gossh.HostCert, time.Now().Add(time.Hour))); err == nil {
		t.Error("a host certificate was accepted")
	}
	if _, err := ParseUserCertificate(string(gossh.MarshalAuthorizedKey(signer.PublicKey()))); err == nil {
		t.Error("a plain public key was accepted as a certificate")
	}
	if _, err := ParseUserCertificate("not a certificate"); err == nil {
		t.Error("garbage was accepted as a certificate")
	}
}
