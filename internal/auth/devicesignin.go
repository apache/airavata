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

package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/time/rate"

	"github.com/apache/airavata/internal/httpx"
)

// deviceGrantType is the RFC 8628 grant a device code is redeemed with.
const deviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"

// Statuses a poll answers with while there are no tokens yet, as RFC 8628 names them.
const (
	DevicePending  = "authorization_pending"
	DeviceSlowDown = "slow_down"
)

// DeviceAuthorization is a started device sign-in. ExpiresIn and Interval are in seconds.
type DeviceAuthorization struct {
	DeviceCode              string `json:"deviceCode"`
	UserCode                string `json:"userCode"`
	VerificationURI         string `json:"verificationUri"`
	VerificationURIComplete string `json:"verificationUriComplete,omitempty"`
	ExpiresIn               int64  `json:"expiresIn"`
	Interval                int64  `json:"interval"`
}

// DeviceStatus answers a poll, with 202, while the user has yet to approve.
type DeviceStatus struct {
	Status string `json:"status"`
}

type deviceTokenRequest struct {
	DeviceCode string `json:"deviceCode"`
}

// startDevice starts a device sign-in for a client without a browser of its own, such
// as airavata-mcp. Like the code exchange, it runs here because it needs the client
// secret.
func (s *SignIn) startDevice(w http.ResponseWriter, r *http.Request) {
	if !s.deviceStarts.allow(w, r) {
		return
	}
	if !s.Enabled() {
		httpx.WriteError(w, r, httpx.NotFound("CILogon sign-in is not configured"))
		return
	}
	cfg, err := s.oauth(r.Context(), "")
	if err != nil {
		httpx.WriteError(w, r, upstream(err))
		return
	}
	if cfg.Endpoint.DeviceAuthURL == "" {
		httpx.WriteError(w, r, httpx.NotFound("The identity provider does not support device sign-in"))
		return
	}
	// The oauth2 package leaves the secret out of this request; a confidential client
	// must send it.
	da, err := cfg.DeviceAuth(s.ctx(r.Context()), oauth2.SetAuthURLParam("client_secret", s.ClientSecret))
	if err == nil && (da.DeviceCode == "" || da.UserCode == "" || da.VerificationURI == "") {
		err = errors.New("incomplete device authorization response")
	}
	if err != nil {
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusBadGateway,
			Message: "CILogon did not start a device sign-in", Err: err})
		return
	}
	out := DeviceAuthorization{
		DeviceCode: da.DeviceCode, UserCode: da.UserCode,
		VerificationURI: da.VerificationURI, VerificationURIComplete: da.VerificationURIComplete,
		Interval: da.Interval,
	}
	if out.Interval <= 0 {
		out.Interval = 5 // RFC 8628's default
	}
	if !da.Expiry.IsZero() {
		out.ExpiresIn = max(int64(time.Until(da.Expiry).Seconds()), 0)
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, out)
}

// pollDevice makes one attempt to redeem a device code. The caller does the waiting, so
// no request is held open while the user signs in.
func (s *SignIn) pollDevice(w http.ResponseWriter, r *http.Request) {
	if !s.devicePolls.allow(w, r) {
		return
	}
	var req deviceTokenRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !s.Enabled() {
		httpx.WriteError(w, r, httpx.NotFound("CILogon sign-in is not configured"))
		return
	}
	if req.DeviceCode == "" {
		httpx.WriteError(w, r, httpx.BadRequest("deviceCode is required"))
		return
	}
	token, oauthError, err := s.redeemDevice(r.Context(), req.DeviceCode)
	switch {
	case err != nil:
		httpx.WriteError(w, r, upstream(err))
	case oauthError == DevicePending, oauthError == DeviceSlowDown:
		w.Header().Set("Cache-Control", "no-store")
		httpx.WriteJSON(w, http.StatusAccepted, DeviceStatus{Status: oauthError})
	case oauthError == "access_denied":
		httpx.WriteError(w, r, httpx.BadRequest("The sign-in was denied"))
	case oauthError == "expired_token":
		httpx.WriteError(w, r, httpx.BadRequest("The device code expired before the sign-in was approved"))
	case oauthError != "":
		httpx.WriteError(w, r, httpx.BadRequest("CILogon rejected the device code"))
	default:
		s.writeTokens(w, r, token, nil)
	}
}

// redeemDevice asks the token endpoint once. oauthError is the error code of a refusal;
// err is a failure to get an answer. The oauth2 package cannot be used here: its
// DeviceAccessToken polls until the code expires.
func (s *SignIn) redeemDevice(ctx context.Context, deviceCode string) (token *oauth2.Token, oauthError string, err error) {
	endpoints, err := s.discover(ctx)
	if err != nil {
		return nil, "", err
	}
	form := url.Values{
		"grant_type": {deviceGrantType}, "device_code": {deviceCode},
		"client_id": {s.ClientID}, "client_secret": {s.ClientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoints.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.HTTPClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	var body struct {
		AccessToken  string      `json:"access_token"`
		RefreshToken string      `json:"refresh_token"`
		ExpiresIn    json.Number `json:"expires_in"`
		Error        string      `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return nil, "", fmt.Errorf("device token response: HTTP %d: %w", resp.StatusCode, err)
	}
	if body.Error != "" {
		return nil, body.Error, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("device token response: HTTP %d", resp.StatusCode)
	}
	token = &oauth2.Token{AccessToken: body.AccessToken, RefreshToken: body.RefreshToken}
	if secs, err := body.ExpiresIn.Int64(); err == nil && secs > 0 {
		token.Expiry = time.Now().Add(time.Duration(secs) * time.Second)
	}
	return token, "", nil
}

// maxTrackedAddrs bounds an addrLimiter's memory.
const maxTrackedAddrs = 10000

// addrLimiter bounds how often one address may call a route that takes no token. It
// goes by the connection's address, since a forwarded-for header can be forged, so
// clients behind one proxy share an allowance.
type addrLimiter struct {
	limit rate.Limit
	burst int

	mu    sync.Mutex
	addrs map[string]*rate.Limiter
}

func newAddrLimiter(limit rate.Limit, burst int) *addrLimiter {
	return &addrLimiter{limit: limit, burst: burst, addrs: map[string]*rate.Limiter{}}
}

// allow reports whether the request may go on, answering 429 when it may not.
func (l *addrLimiter) allow(w http.ResponseWriter, r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	l.mu.Lock()
	limiter := l.addrs[host]
	if limiter == nil {
		if len(l.addrs) >= maxTrackedAddrs {
			clear(l.addrs)
		}
		limiter = rate.NewLimiter(l.limit, l.burst)
		l.addrs[host] = limiter
	}
	l.mu.Unlock()
	if limiter.Allow() {
		return true
	}
	w.Header().Set("Retry-After", "5")
	httpx.WriteError(w, r, &httpx.Error{Status: http.StatusTooManyRequests,
		Message: "Too many sign-in requests; try again shortly"})
	return false
}
