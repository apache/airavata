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
	"time"

	"github.com/apache/airavata/internal/httpx"
	"github.com/apache/airavata/internal/ssh"

	model "github.com/apache/airavata/api/credentials/model"
)

// SSHCredentialRequest is the create/update payload for a key.
//
// PrivateKey is optional on the type because the same payload serves both create and
// update: creation requires it, while an update that omits it keeps the stored secret.
// That split cannot be expressed as a field constraint, so the service enforces it.
//
// Java: org.apache.airavata.credentials.dto.SSHKeyRequestDto
type SSHCredentialRequest struct {
	SSHCredentialName string  `json:"sshCredentialName"`
	PublicKey         string  `json:"publicKey"`
	PrivateKey        *string `json:"privateKey"`
	Passphrase        *string `json:"passphrase"`
	Password          *string `json:"password"`
	// Certificate is an OpenSSH user certificate for PrivateKey, in the one-line form
	// of an id_<type>-cert.pub file. On update, absent (null) keeps the stored one, an
	// empty string removes it, and anything else replaces it — certificates are
	// short-lived, so replacing one is the routine edit.
	Certificate     *string `json:"certificate"`
	FullInteractive bool    `json:"fullInteractive"`
}

// Validate implements httpx.Validator.
func (r *SSHCredentialRequest) Validate() []httpx.FieldError {
	var c httpx.Constraints
	c.NotBlank("sshCredentialName", "SSH credential name cannot be blank", r.SSHCredentialName)
	return c.Fields()
}

// SSHCredentialResponse is the read model for a key.
//
// It has no private key or passphrase field at all. That is the containment: the
// secrets cannot leak through this endpoint because there is nowhere for them to go.
//
// There is no owner field on the request side: ownership comes from the access token
// and is immutable, so a key can neither be registered on someone else's behalf nor
// handed over by editing it.
//
// Java: org.apache.airavata.credentials.dto.SSHKeyResponseDto
type SSHCredentialResponse struct {
	SSHCredentialID   string `json:"sshCredentialId"`
	SSHCredentialName string `json:"sshCredentialName"`
	PublicKey         string `json:"publicKey"`
	FullInteractive   bool   `json:"fullInteractive"`
	OwnerID           string `json:"ownerId"`

	// The certificate is public material, so it is returned, together with what a
	// client needs to tell when it must be renewed and which logins it is good for.
	IsCertificate          bool       `json:"isCertificate"`
	Certificate            *string    `json:"certificate,omitempty"`
	CertificateValidAfter  *time.Time `json:"certificateValidAfter,omitempty"`
	CertificateValidBefore *time.Time `json:"certificateValidBefore,omitempty"`
	CertificatePrincipals  []string   `json:"certificatePrincipals,omitempty"`
}

func ToSSHCredentialResponse(k *model.SSHCredential) SSHCredentialResponse {
	out := SSHCredentialResponse{
		SSHCredentialID:   k.ID,
		SSHCredentialName: k.SSHCredentialName,
		PublicKey:         k.PublicKey,
		FullInteractive:   k.FullInteractive,
		OwnerID:           k.OwnerID,
		IsCertificate:     k.IsCertificate,
		Certificate:       k.Certificate,
	}
	if k.Certificate != nil {
		// Validated on the way in; a row that no longer parses still returns its text.
		if cert, err := ssh.ParseUserCertificate(*k.Certificate); err == nil {
			if cert.ValidAfter != 0 {
				t := time.Unix(int64(cert.ValidAfter), 0).UTC()
				out.CertificateValidAfter = &t
			}
			out.CertificateValidBefore = ssh.CertificateValidBefore(cert)
			out.CertificatePrincipals = cert.ValidPrincipals
		}
	}
	return out
}
