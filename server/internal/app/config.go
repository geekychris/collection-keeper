// Package app is the Collection Keeper sync server: the sync API the app
// talks to (docs/sync-protocol.md), and web pages for people to look at
// their library and for admins to look after the server.
package app

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Config comes from the environment (see the server README).
type Config struct {
	Addr        string // LISTEN_ADDR, default :8080
	DatabaseURL string // DATABASE_URL, a Postgres URL
	BlobDir     string // BLOB_DIR, where media files are kept
	PublicURL   string // PUBLIC_URL, optional: the base for links when no proxy says
	Name        string // SERVER_NAME, shown on pages and to the app

	// OpenID Connect (optional). Issuer is what browsers and tokens use;
	// BackchannelURL is where the server itself reaches the provider (the same
	// host on another port, at home), default the issuer.
	OIDCIssuer       string
	OIDCBackchannel  string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCAdminRole    string // OIDC_ADMIN_ROLE, default admin
	OIDCUserRoles    []string
	OIDCCallbackPath string   // OIDC_CALLBACK_PATH, default /login/oauth2/code/oidc
	OIDCScopes       []string // OIDC_SCOPES, default openid profile email
	OIDCRoleClaim    string   // OIDC_ROLE_CLAIM, default roles

	// LocalLoginEnabled (LOCAL_LOGIN_ENABLED) keeps the password sign-in
	// beside OpenID Connect. Without OIDC the password sign-in is always on.
	LocalLoginEnabled bool

	// AdminPassword, when set, keeps a local account "admin" with this
	// password: the only way in on a server without a login service, and,
	// with one, only when LOCAL_LOGIN_ENABLED is true.
	AdminPassword string

	SessionTTL time.Duration
	Version    string
}

func ConfigFromEnv(version string) (Config, error) {
	local := false
	if v := strings.TrimSpace(os.Getenv("LOCAL_LOGIN_ENABLED")); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("LOCAL_LOGIN_ENABLED must be true or false, not %q", v)
		}
		local = b
	}
	c := Config{
		LocalLoginEnabled: local,
		OIDCCallbackPath:  env("OIDC_CALLBACK_PATH", DefaultCallbackPath),
		OIDCScopes:        strings.FieldsFunc(env("OIDC_SCOPES", DefaultScopes), func(r rune) bool { return r == ',' || r == ' ' }),
		OIDCRoleClaim:     env("OIDC_ROLE_CLAIM", DefaultRoleClaim),
		Addr:              env("LISTEN_ADDR", ":8080"),
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		BlobDir:           env("BLOB_DIR", "/data/blobs"),
		PublicURL:         strings.TrimRight(os.Getenv("PUBLIC_URL"), "/"),
		Name:              env("SERVER_NAME", "Collection Keeper"),
		OIDCIssuer:        strings.TrimRight(os.Getenv("OIDC_ISSUER"), "/"),
		OIDCBackchannel:   strings.TrimRight(os.Getenv("OIDC_BACKCHANNEL_URL"), "/"),
		OIDCClientID:      os.Getenv("OIDC_CLIENT_ID"),
		OIDCClientSecret:  os.Getenv("OIDC_CLIENT_SECRET"),
		OIDCAdminRole:     env("OIDC_ADMIN_ROLE", "admin"),
		OIDCUserRoles:     strings.Fields(strings.ReplaceAll(env("OIDC_USER_ROLES", "user"), ",", " ")),
		AdminPassword:     os.Getenv("ADMIN_PASSWORD"),
		SessionTTL:        30 * 24 * time.Hour,
		Version:           version,
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is not set")
	}
	if c.OIDCBackchannel == "" {
		c.OIDCBackchannel = c.OIDCIssuer
	}
	if c.OIDCIssuer != "" && (c.OIDCClientID == "" || c.OIDCClientSecret == "") {
		return c, fmt.Errorf("OIDC_ISSUER is set but OIDC_CLIENT_ID or OIDC_CLIENT_SECRET isn't")
	}
	if !strings.HasPrefix(c.OIDCCallbackPath, "/") {
		return c, fmt.Errorf("OIDC_CALLBACK_PATH must start with /, not %q", c.OIDCCallbackPath)
	}
	if c.OIDCEnabled() && c.LocalLoginEnabled && c.AdminPassword == "" {
		return c, fmt.Errorf("LOCAL_LOGIN_ENABLED is true but ADMIN_PASSWORD isn't set: there would be no password sign-in")
	}
	if c.OIDCIssuer == "" && c.AdminPassword == "" {
		return c, fmt.Errorf("no way to sign in: set OIDC_ISSUER (with its client) or ADMIN_PASSWORD")
	}
	return c, nil
}

// Defaults for the OpenID Connect settings.
const (
	DefaultCallbackPath = "/login/oauth2/code/oidc"
	DefaultScopes       = "openid profile email"
	DefaultRoleClaim    = "roles"
)

// LocalLogin says whether the password sign-in is offered: always on a
// server without a login service, and only when asked for beside one.
func (c Config) LocalLogin() bool { return !c.OIDCEnabled() || c.LocalLoginEnabled }

// CallbackPath is the path the provider sends the browser back to.
func (c Config) CallbackPath() string {
	if c.OIDCCallbackPath == "" {
		return DefaultCallbackPath
	}
	return c.OIDCCallbackPath
}

// Scopes are the scopes asked for; openid is always among them.
func (c Config) Scopes() []string {
	s := c.OIDCScopes
	if len(s) == 0 {
		s = strings.Fields(DefaultScopes)
	}
	if !slices.Contains(s, "openid") {
		s = append([]string{"openid"}, s...)
	}
	return s
}

// RoleClaim is the ID token claim that carries the person's roles.
func (c Config) RoleClaim() string {
	if c.OIDCRoleClaim == "" {
		return DefaultRoleClaim
	}
	return c.OIDCRoleClaim
}

// OIDCEnabled says whether people sign in through a login service.
func (c Config) OIDCEnabled() bool { return c.OIDCIssuer != "" }

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
