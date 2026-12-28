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

// Package config loads runtime settings, carrying over the properties the Java
// service read from application.properties.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config is the resolved server configuration.
type Config struct {
	// HTTPAddr is the listen address, from server.port.
	HTTPAddr string

	// Database
	DSN string

	// AutoMigrate mirrors spring.jpa.hibernate.ddl-auto: on, the schema is created or
	// updated from the entity model at startup.
	AutoMigrate bool

	// CORSAllowedOrigins is airavata.cors.allowed-origins.
	CORSAllowedOrigins []string

	// CILogon. Issuer is where the dashboard's sign-in discovers the authorization
	// and token endpoints; the client id and secret serve both sign-in and
	// introspection.
	Issuer           string
	IntrospectionURI string
	UserInfoURI      string
	ClientID         string
	ClientSecret     string

	// Root account
	RootAccountEnabled bool
	RootAccountToken   string

	EmailMonitorAddress     string
	EmailMonitorAppPassword string

	WorkflowBackendType       string
	WorkflowBackendSqlitePath string

	// DashboardDir is the dashboard's static export (dashboard/out after "npm run
	// build"), served under /dashboard/ alongside the API. Empty disables it.
	DashboardDir string

	// LandingDir is a directory holding the landing page signed-out visitors see
	// (index.html and whatever it links to), served under /dashboard/landing/ in place
	// of the one built into the dashboard. Empty keeps the built-in page.
	LandingDir string

	// PublicURL is where compute nodes reach this server, http(s)://host[:port]. A
	// job's Linkspan dials its ws(s) form to link back; see internal/link.
	PublicURL string

	// AiravataDataStoragePath is the directory on this host under which each user's
	// AiravataDataStorage directory is created.
	AiravataDataStoragePath string

	// TrainingTemplateID is the bash runner template model training runs are
	// deployments of. Empty means the one the migrations seed.
	TrainingTemplateID string

	// NotebookTemplateID is the Jupyter Notebook template notebook sessions are
	// deployments of. Empty means the one the migrations seed.
	NotebookTemplateID string

	// SSHIdleTimeout is how long a pooled SSH connection nobody is using stays open
	// for the next caller, from AIRAVATA_SSH_IDLE_TIMEOUT (a Go duration, such as 30m
	// or 2h). Zero means the pool's default.
	SSHIdleTimeout time.Duration
}

// Load reads configuration from the environment, applying the same defaults the Java
// application.properties declared.
func load() (Config, error) {
	cfg := Config{
		HTTPAddr:    ":" + env("SERVER_PORT", "9095"),
		DSN:         env("AIRAVATA_DB_DSN", defaultDSN()),
		AutoMigrate: envBool("AIRAVATA_DB_AUTO_MIGRATE", true),

		CORSAllowedOrigins: strings.Split(env("AIRAVATA_CORS_ALLOWED_ORIGINS", "*"), ","),

		Issuer:           env("CILOGON_ISSUER", "https://cilogon.org"),
		IntrospectionURI: env("CILOGON_INTROSPECTION_URI", "https://cilogon.org/oauth2/introspect"),
		UserInfoURI:      env("CILOGON_USERINFO_URI", "https://cilogon.org/oauth2/userinfo"),
		ClientID:         env("CILOGON_CLIENT_ID", ""),
		ClientSecret:     env("CILOGON_CLIENT_SECRET", ""),

		RootAccountEnabled:        envBool("AIRAVATA_ROOT_ACCOUNT_ENABLED", true),
		RootAccountToken:          env("AIRAVATA_ROOT_ACCOUNT_TOKEN", ""),
		EmailMonitorAddress:       env("AIRAVATA_EMAIL_MONITOR_ADDRESS", ""),
		EmailMonitorAppPassword:   env("AIRAVATA_EMAIL_MONITOR_APP_PASSWORD", ""),
		WorkflowBackendType:       env("AIRAVATA_WORKFLOW_BACKEND_TYPE", "sqlite"),
		WorkflowBackendSqlitePath: env("AIRAVATA_WORKFLOW_BACKEND_SQLITE_PATH", "/tmp/airavataorchestrator.sqlite"),
		DashboardDir:              dashboardDir(),
		LandingDir:                env("AIRAVATA_LANDING_DIR", ""),
		PublicURL:                 env("AIRAVATA_PUBLIC_URL", "http://localhost:"+env("SERVER_PORT", "9095")),
		AiravataDataStoragePath:   env("AIRAVATA_DATA_STORAGE_PATH", "/tmp/airavata/data-storage"),
		TrainingTemplateID:        env("AIRAVATA_TRAINING_TEMPLATE_ID", ""),
		NotebookTemplateID:        env("AIRAVATA_NOTEBOOK_TEMPLATE_ID", ""),
	}

	if raw := env("AIRAVATA_SSH_IDLE_TIMEOUT", ""); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("AIRAVATA_SSH_IDLE_TIMEOUT %q is not a positive duration such as 30m or 2h", raw)
		}
		cfg.SSHIdleTimeout = d
	}

	// Without a root account and without CILogon credentials there is no way to
	// authenticate at all, which would leave every guarded endpoint permanently
	// unreachable. Fail at startup rather than at the first request.
	if !cfg.RootAccountEnabled && cfg.ClientID == "" {
		return Config{}, fmt.Errorf(
			"no authentication configured: enable the root account or set CILOGON_CLIENT_ID")
	}

	return cfg, nil
}

// FetchSystemConfigs loads the configuration once and returns the cached result.
var (
	loadOnce sync.Once
	loaded   Config
	loadErr  error
)

func FetchSystemConfigs() (Config, error) {
	loadOnce.Do(func() {
		loaded, loadErr = load()
	})

	return loaded, loadErr
}

// defaultDSN builds the PostgreSQL connection URL from the same host, port, database,
// user and password defaults the Java service used.
//
// sslmode is disabled because the default host is localhost — a development database
// reached over a loopback socket. A deployment talking to a real server should set
// AIRAVATA_DB_SSLMODE to require (or stricter), or supply AIRAVATA_DB_DSN outright.
func defaultDSN() string {
	return fmt.Sprintf("postgres://%s@%s:%s/%s?sslmode=%s",
		url.UserPassword(env("AIRAVATA_DB_USER", "airavata"), env("AIRAVATA_DB_PASSWORD", "123456")).String(),
		env("AIRAVATA_DB_HOST", "localhost"),
		env("AIRAVATA_DB_PORT", "15432"),
		env("AIRAVATA_DB_NAME", "airavata"),
		env("AIRAVATA_DB_SSLMODE", "disable"),
	)
}

// dashboardDir is AIRAVATA_DASHBOARD_DIR, defaulting to dashboard/out relative to the
// working directory — where the build leaves it when the server is run from the
// repository root. AIRAVATA_DASHBOARD_ENABLED=false turns it off.
func dashboardDir() string {
	if !envBool("AIRAVATA_DASHBOARD_ENABLED", true) {
		return ""
	}
	return env("AIRAVATA_DASHBOARD_DIR", "dashboard/out")
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return parsed
}
