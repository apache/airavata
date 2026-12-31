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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	srvauth "github.com/apache/airavata/internal/auth"
	"golang.org/x/oauth2"
)

const (
	defaultAPIURL    = "http://localhost:9095"
	brokerDevicePath = "/api/v1/auth/cilogon/device"
	brokerPollPath   = "/api/v1/auth/cilogon/device/token"
	brokerRefresh    = "/api/v1/auth/cilogon/refresh"
)

// brokered reports whether airavata-server signs the user in on our behalf. It does
// when no client id is given: the server's own CILogon client is confidential, and its
// secret stays on the server.
func (c Config) brokered() bool { return c.ClientID == "" }

func (c Config) apiBase() string {
	if base := strings.TrimRight(c.APIURL, "/"); base != "" {
		return base
	}
	return defaultAPIURL
}

// brokerError is airavata-server's refusal of a sign-in request.
type brokerError struct {
	status  int
	message string
}

func (e *brokerError) Error() string {
	if e.message == "" {
		return fmt.Sprintf("airavata-server returned HTTP %d", e.status)
	}
	return e.message
}

// brokerPost sends a sign-in request to airavata-server and returns the status of a
// success. The body holds device codes and tokens, so it must not cross a network in
// the clear.
func brokerPost(ctx context.Context, cfg Config, path string, in, out any) (int, error) {
	base, err := url.Parse(cfg.apiBase())
	if err != nil {
		return 0, fmt.Errorf("invalid airavata-server URL: %w", err)
	}
	if base.Scheme != "https" && !isLoopback(base.Hostname()) {
		return 0, fmt.Errorf("refusing to sign in through %s: use https for a server that is not on this machine", cfg.apiBase())
	}
	body, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.apiBase()+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := *cfg.HTTPClient
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return errors.New("refusing to redirect a sign-in request")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("calling airavata-server: %w", err)
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var failure struct {
			Message string `json:"message"`
		}
		_ = dec.Decode(&failure)
		return 0, &brokerError{status: resp.StatusCode, message: failure.Message}
	}
	if err := dec.Decode(out); err != nil {
		return 0, fmt.Errorf("decoding airavata-server's response: %w", err)
	}
	return resp.StatusCode, nil
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func brokerToken(t srvauth.SignInTokens) (*oauth2.Token, error) {
	if t.AccessToken == "" {
		return nil, errors.New("airavata-server returned no access token")
	}
	tok := &oauth2.Token{AccessToken: t.AccessToken, RefreshToken: t.RefreshToken, TokenType: "Bearer"}
	if t.ExpiresIn > 0 {
		tok.Expiry = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
	}
	return tok, nil
}

// brokerLogin runs the device flow through airavata-server.
func brokerLogin(ctx context.Context, cfg Config) (*oauth2.Token, error) {
	var da srvauth.DeviceAuthorization
	if _, err := brokerPost(ctx, cfg, brokerDevicePath, struct{}{}, &da); err != nil {
		var be *brokerError
		if errors.As(err, &be) && be.status == http.StatusNotFound {
			return nil, fmt.Errorf("auth: %s does not offer device sign-in (%w); it may be an older version or have no CILogon client configured", cfg.apiBase(), err)
		}
		return nil, fmt.Errorf("auth: starting device sign-in: %w", err)
	}
	printDevicePrompt(cfg.Out, da.VerificationURI, da.VerificationURIComplete, da.UserCode)

	if da.ExpiresIn > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(da.ExpiresIn)*time.Second)
		defer cancel()
	}
	interval := time.Duration(max(da.Interval, 1)) * time.Second
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("auth: waiting for device sign-in: %w", ctx.Err())
		case <-time.After(interval):
		}
		var answer struct {
			srvauth.SignInTokens
			srvauth.DeviceStatus
		}
		status, err := brokerPost(ctx, cfg, brokerPollPath, map[string]string{"deviceCode": da.DeviceCode}, &answer)
		var be *brokerError
		switch {
		case errors.As(err, &be) && be.status == http.StatusTooManyRequests:
			interval += 5 * time.Second
		case err != nil:
			return nil, fmt.Errorf("auth: device sign-in: %w", err)
		case status == http.StatusAccepted:
			if answer.Status == srvauth.DeviceSlowDown {
				interval += 5 * time.Second // RFC 8628, section 3.5
			}
		default:
			tok, err := brokerToken(answer.SignInTokens)
			if err != nil {
				return nil, fmt.Errorf("auth: device sign-in: %w", err)
			}
			return tok, nil
		}
	}
}

// brokerRefresher renews the access token through airavata-server.
type brokerRefresher struct {
	ctx     context.Context
	cfg     Config
	refresh string
}

func (b *brokerRefresher) Token() (*oauth2.Token, error) {
	if b.refresh == "" {
		return nil, errors.New("the access token expired and there is no refresh token")
	}
	var out srvauth.SignInTokens
	if _, err := brokerPost(b.ctx, b.cfg, brokerRefresh, map[string]string{"refreshToken": b.refresh}, &out); err != nil {
		return nil, err
	}
	tok, err := brokerToken(out)
	if err != nil {
		return nil, err
	}
	if tok.RefreshToken == "" {
		tok.RefreshToken = b.refresh
	}
	b.refresh = tok.RefreshToken
	return tok, nil
}
