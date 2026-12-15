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
	"errors"
	"fmt"
	"strings"
	"time"

	credmodel "github.com/apache/airavata/api/credentials/model"
	gossh "golang.org/x/crypto/ssh"
)

// ParseUserCertificate reads an OpenSSH user certificate in the one-line form
// ssh-keygen -s writes to id_<type>-cert.pub ("ssh-ed25519-cert-v01@openssh.com AAAA…").
// A host certificate, or a plain public key, is refused: neither can log anyone in.
func ParseUserCertificate(text string) (*gossh.Certificate, error) {
	pub, _, _, _, err := gossh.ParseAuthorizedKey([]byte(strings.TrimSpace(text)))
	if err != nil {
		return nil, fmt.Errorf("certificate could not be parsed: %w", err)
	}
	cert, ok := pub.(*gossh.Certificate)
	if !ok {
		return nil, errors.New("certificate is a plain public key, not an OpenSSH certificate (expected the contents of the -cert.pub file)")
	}
	if cert.CertType != gossh.UserCert {
		return nil, errors.New("certificate is a host certificate; a user certificate is required to log in")
	}
	return cert, nil
}

// CertificateValidBefore is when cert stops being accepted, or nil if it never expires.
func CertificateValidBefore(cert *gossh.Certificate) *time.Time {
	if cert.ValidBefore == gossh.CertTimeInfinity {
		return nil
	}
	t := time.Unix(int64(cert.ValidBefore), 0).UTC()
	return &t
}

// CertificateExpired reports whether cert is no longer valid at now.
func CertificateExpired(cert *gossh.Certificate, now time.Time) bool {
	return cert.ValidBefore != gossh.CertTimeInfinity && uint64(now.Unix()) >= cert.ValidBefore
}

// CheckCertificateForCredential confirms that certificate was issued for the private key
// cred holds, so a mismatch is reported when the credential is registered rather than as
// an opaque authentication failure on the first login.
func CheckCertificateForCredential(cert *gossh.Certificate, cred credmodel.SSHCredential) error {
	signer, err := signerFor(cred)
	if err != nil {
		return err
	}
	if !bytes.Equal(cert.Key.Marshal(), signer.PublicKey().Marshal()) {
		return errors.New("certificate was not issued for this credential's private key")
	}
	return nil
}

// authSigners is what a credential with a private key offers, in order: the key
// wrapped in its certificate if it has a usable one, then the bare key. The bare key
// stays as a fallback because hosts that do not trust the certificate authority may
// still list the key in authorized_keys. expiredAt is set when a certificate was
// registered but has lapsed and so was not offered.
func authSigners(cred credmodel.SSHCredential, now time.Time) (signers []gossh.Signer, expiredAt *time.Time, err error) {
	signer, err := signerFor(cred)
	if err != nil {
		return nil, nil, err
	}
	if cred.Certificate == nil || strings.TrimSpace(*cred.Certificate) == "" {
		return []gossh.Signer{signer}, nil, nil
	}
	cert, err := ParseUserCertificate(*cred.Certificate)
	if err != nil {
		return nil, nil, fmt.Errorf("ssh credential %s: %w", cred.ID, err)
	}
	if CertificateExpired(cert, now) {
		return []gossh.Signer{signer}, CertificateValidBefore(cert), nil
	}
	certSigner, err := gossh.NewCertSigner(cert, signer)
	if err != nil {
		return nil, nil, fmt.Errorf("ssh credential %s: %w", cred.ID, err)
	}
	return []gossh.Signer{certSigner, signer}, nil, nil
}
