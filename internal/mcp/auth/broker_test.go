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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	srvauth "github.com/apache/airavata/internal/auth"
)

// brokerSetup runs the real sign-in routes against the fake identity provider, and
// returns a config that has no client id.
func brokerSetup(t *testing.T) (*fakeIdP, Config, *bytes.Buffer) {
	keyring.MockInit()
	t.Setenv(EnvToken, "")
	f := newFakeIdP(t)
	mux := http.NewServeMux()
	srvauth.NewSignIn(f.srv.URL, "test-client", "server-secret").Register(mux)
	mux.HandleFunc("GET /api/v1/users/me", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		ok := f.valid[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"userId": "cilogon:12345", "status": "ACTIVE", "user": map[string]any{"firstName": "Alice"}})
	})
	api := httptest.NewServer(mux)
	t.Cleanup(api.Close)
	out := &bytes.Buffer{}
	return f, Config{APIURL: api.URL, Out: out, LoginTimeout: 20 * time.Second}, out
}

func TestBrokeredLoginAndRefresh(t *testing.T) {
	f, cfg, out := brokerSetup(t)
	f.expiresIn = 5 // inside the 10 s margin oauth2 treats as expired, so the next use must refresh
	p, err := Login(context.Background(), cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if p.Subject != "cilogon:12345" || p.Name != "Alice" {
		t.Fatalf("principal = %+v", p)
	}
	if !strings.Contains(out.String(), "ABCD-EFGH") || strings.Contains(out.String(), "at-") || strings.Contains(out.String(), "dev-code") {
		t.Fatalf("output = %q", out.String())
	}
	if f.devicePoll != 2 {
		t.Fatalf("device polls = %d, want 2", f.devicePoll)
	}
	full, _ := cfg.withDefaults()
	before, err := loadEntry(full)
	if err != nil {
		t.Fatal(err)
	}

	f.expiresIn = 3600
	src, who, err := NewTokenSource(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	at, err := src.Token(context.Background())
	if err != nil || at == before.AccessToken || who.Subject != "cilogon:12345" {
		t.Fatalf("token = %q, who = %+v, err = %v", at, who, err)
	}
	after, err := loadEntry(full)
	if err != nil || after.AccessToken != at || after.RefreshToken == before.RefreshToken {
		t.Fatalf("keyring not updated: %+v, %v", after, err)
	}
}

func TestBrokeredRefreshFailureAsksForLogin(t *testing.T) {
	_, cfg, _ := brokerSetup(t)
	full, _ := cfg.withDefaults()
	if err := saveEntry(full, &entry{AccessToken: "at-old", RefreshToken: "rt-revoked", Expiry: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	_, _, err := NewTokenSource(context.Background(), cfg)
	if err == nil || !strings.Contains(err.Error(), "airavata-mcp login") || strings.Contains(err.Error(), "rt-revoked") {
		t.Fatalf("err = %v", err)
	}
}

func TestBrokeredLoginRefusesPlainHTTPToAnotherHost(t *testing.T) {
	_, cfg, _ := brokerSetup(t)
	cfg.APIURL = "http://airavata.example.edu"
	if _, err := Login(context.Background(), cfg, true); err == nil || !strings.Contains(err.Error(), "use https") {
		t.Fatalf("err = %v", err)
	}
}

func TestBrokeredLoginExplainsAServerWithoutDeviceSignIn(t *testing.T) {
	_, cfg, _ := brokerSetup(t)
	api := httptest.NewServer(http.NotFoundHandler())
	defer api.Close()
	cfg.APIURL = api.URL
	if _, err := Login(context.Background(), cfg, true); err == nil || !strings.Contains(err.Error(), "does not offer device sign-in") {
		t.Fatalf("err = %v", err)
	}
}
