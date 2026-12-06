package app

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func oidcMod(p *fakeProvider, more ...func(*Config)) func(*Config) {
	return func(c *Config) {
		c.OIDCIssuer = p.issuer
		c.OIDCBackchannel = p.srv.URL
		c.OIDCClientID = "collection-keeper"
		c.OIDCClientSecret = p.secret
		for _, m := range more {
			m(c)
		}
	}
}

// startSignIn begins an OIDC sign-in and returns the authorize URL.
func startSignIn(t *testing.T, h *harness, b *browser) string {
	t.Helper()
	req, _ := http.NewRequest("GET", h.srv.URL+"/login/oidc", nil)
	req.Header.Set("X-Forwarded-Host", "keeper.example.test")
	req.Header.Set("X-Forwarded-Proto", "https")
	res, err := b.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.Header.Get("Location")
}

// completeSignIn plays the provider and returns the callback's status.
func completeSignIn(t *testing.T, h *harness, p *fakeProvider, b *browser) int {
	t.Helper()
	back, _ := url.Parse(p.authorize(startSignIn(t, h, b)))
	req, _ := http.NewRequest("GET", h.srv.URL+back.Path+"?"+back.RawQuery, nil)
	req.Header.Set("X-Forwarded-Host", "keeper.example.test")
	req.Header.Set("X-Forwarded-Proto", "https")
	res, err := b.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestLocalLogin_Matrix(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "postgres://x", "OIDC_ISSUER": "", "OIDC_CLIENT_ID": "", "OIDC_CLIENT_SECRET": "",
		"ADMIN_PASSWORD": "pw", "LOCAL_LOGIN_ENABLED": "", "OIDC_CALLBACK_PATH": "", "OIDC_SCOPES": "", "OIDC_ROLE_CLAIM": ""}
	oidcOn := map[string]string{"OIDC_ISSUER": "https://auth.example.test", "OIDC_CLIENT_ID": "x", "OIDC_CLIENT_SECRET": "y"}
	cases := []struct {
		name    string
		env     map[string]string
		want    bool
		wantErr bool
	}{
		{"no oidc", nil, true, false},
		{"no oidc, flag false", map[string]string{"LOCAL_LOGIN_ENABLED": "false"}, true, false},
		{"oidc, flag true", merge(oidcOn, map[string]string{"LOCAL_LOGIN_ENABLED": "true"}), true, false},
		{"oidc, flag unset", oidcOn, false, false},
		{"oidc, flag false", merge(oidcOn, map[string]string{"LOCAL_LOGIN_ENABLED": "false"}), false, false},
		{"invalid flag", map[string]string{"LOCAL_LOGIN_ENABLED": "maybe"}, false, true},
		{"flag true, no password", merge(oidcOn, map[string]string{"LOCAL_LOGIN_ENABLED": "true", "ADMIN_PASSWORD": ""}), false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range merge(base, tc.env) {
				t.Setenv(k, v)
			}
			c, err := ConfigFromEnv("test")
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %v", err, tc.wantErr)
			}
			if err == nil && c.LocalLogin() != tc.want {
				t.Fatalf("LocalLogin() = %v, want %v", c.LocalLogin(), tc.want)
			}
		})
	}
}

func merge(a, b map[string]string) map[string]string {
	m := map[string]string{}
	for k, v := range a {
		m[k] = v
	}
	for k, v := range b {
		m[k] = v
	}
	return m
}

func TestCallbackPathScopesClaim_Config(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("ADMIN_PASSWORD", "pw")
	c, err := ConfigFromEnv("t")
	if err != nil {
		t.Fatal(err)
	}
	if c.CallbackPath() != "/login/oauth2/code/oidc" || strings.Join(c.Scopes(), " ") != "openid profile email" || c.RoleClaim() != "roles" {
		t.Fatalf("defaults: %q %v %q", c.CallbackPath(), c.Scopes(), c.RoleClaim())
	}
	t.Setenv("OIDC_CALLBACK_PATH", "/cb")
	t.Setenv("OIDC_SCOPES", "groups,email")
	t.Setenv("OIDC_ROLE_CLAIM", "groups")
	c, err = ConfigFromEnv("t")
	if err != nil {
		t.Fatal(err)
	}
	if c.CallbackPath() != "/cb" || strings.Join(c.Scopes(), " ") != "openid groups email" || c.RoleClaim() != "groups" {
		t.Fatalf("overrides: %q %v %q", c.CallbackPath(), c.Scopes(), c.RoleClaim())
	}
	t.Setenv("OIDC_CALLBACK_PATH", "cb")
	if _, err := ConfigFromEnv("t"); err == nil {
		t.Fatal("a callback path without a leading slash was accepted")
	}
}

func TestLocalAdminLogin_OIDCOn_NoFlag(t *testing.T) {
	p := newFakeProvider(t)
	h := newHarness(t, oidcMod(p))
	b := h.browser()
	code, body, hdr := b.post("/login", url.Values{"username": {"admin"}, "password": {"admin-password-1"}, "next": {"/"}})
	if code == http.StatusSeeOther && hdr.Get("Location") == "/" || hdr.Get("Set-Cookie") != "" {
		t.Fatalf("local admin signed in with OIDC on and no flag: %d %s", code, body)
	}
	if u, _ := h.app.store.UserByUsername(t.Context(), "admin"); u != nil {
		t.Fatal("the local admin account was created although local login is off")
	}
	if c, page, _ := b.get("/admin"); c == 200 {
		t.Fatalf("admin page reachable: %.200s", page)
	}
	logs := h.logs.String()
	if !strings.Contains(logs, "sign-in refused") || !strings.Contains(logs, "reason=local_login_disabled") || strings.Contains(logs, "admin-password-1") {
		t.Fatalf("logs: %s", logs)
	}
	if !strings.Contains(logs, "ADMIN_PASSWORD ignored") {
		t.Fatalf("no startup warning: %s", logs)
	}
}

func TestLocalAdminLogin_NoOIDC(t *testing.T) {
	h := newHarness(t, nil)
	b := h.browser()
	if code, _, _ := b.post("/login", url.Values{"username": {"admin"}, "password": {"wrong"}}); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	code, _, hdr := b.post("/login", url.Values{"username": {"admin"}, "password": {"admin-password-1"}, "next": {"/"}})
	if code != http.StatusSeeOther || hdr.Get("Set-Cookie") == "" {
		t.Fatalf("admin sign-in: %d", code)
	}
	logs := h.logs.String()
	if !strings.Contains(logs, "msg=sign-in ") || !strings.Contains(logs, "method=local") || strings.Contains(logs, "admin-password-1") {
		t.Fatalf("logs: %s", logs)
	}
}

func TestLocalAdminLogin_OIDCOn_FlagTrue(t *testing.T) {
	p := newFakeProvider(t)
	h := newHarness(t, oidcMod(p, func(c *Config) { c.LocalLoginEnabled = true }))
	code, _, hdr := h.browser().post("/login", url.Values{"username": {"admin"}, "password": {"admin-password-1"}, "next": {"/"}})
	if code != http.StatusSeeOther || hdr.Get("Set-Cookie") == "" {
		t.Fatalf("admin sign-in with the flag: %d", code)
	}
}

func TestLoginPage_HidesPasswordFormWhenLocalOff(t *testing.T) {
	p := newFakeProvider(t)
	off := newHarness(t, oidcMod(p))
	_, page, _ := off.browser().get("/login")
	if strings.Contains(page, `type="password"`) || !strings.Contains(page, "/login/oidc") {
		t.Fatalf("local off: %.600s", page)
	}
	on := newHarness(t, oidcMod(p, func(c *Config) { c.LocalLoginEnabled = true }))
	if _, page, _ = on.browser().get("/login"); !strings.Contains(page, `type="password"`) {
		t.Fatalf("local on: %.600s", page)
	}
}

func TestCallbackPath_Routes(t *testing.T) {
	p := newFakeProvider(t)
	h := newHarness(t, oidcMod(p, func(c *Config) { c.OIDCCallbackPath = "/auth/cb" }))
	loc := startSignIn(t, h, h.browser())
	if !strings.Contains(loc, url.QueryEscape("https://keeper.example.test/auth/cb")) {
		t.Fatalf("redirect_uri: %s", loc)
	}
	if c, _, _ := h.browser().get("/auth/cb?code=x&state=nope"); c != http.StatusBadRequest {
		t.Fatalf("configured path: %d", c)
	}
	if c, _, _ := h.browser().get("/login/oauth2/code/cloudstack?code=x&state=nope"); c != http.StatusNotFound {
		t.Fatalf("old path: %d", c)
	}
}

func TestScopesAndRoleClaim(t *testing.T) {
	p := newFakeProvider(t)
	h := newHarness(t, oidcMod(p, func(c *Config) { c.OIDCScopes = []string{"groups"}; c.OIDCRoleClaim = "groups" }))
	u, _ := url.Parse(startSignIn(t, h, h.browser()))
	q := u.Query()
	if q.Get("scope") != "openid groups" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("authorize params: %s", u.RawQuery)
	}
	for _, asStr := range []bool{false, true} {
		p.roleClaim, p.rolesAsStr, p.roles, p.sub = "groups", asStr, []string{"user"}, "pau_g"
		if c := completeSignIn(t, h, p, h.browser()); c != http.StatusSeeOther {
			t.Fatalf("groups claim (string=%v): %d", asStr, c)
		}
	}
	// The default claim is not read when another is configured.
	p.roleClaim, p.sub = "roles", "pau_h"
	if c := completeSignIn(t, h, p, h.browser()); c != http.StatusForbidden {
		t.Fatalf("roles claim ignored expected, got %d", c)
	}
}

func TestOIDCCallback_ProfileAndLogging(t *testing.T) {
	p := newFakeProvider(t)
	h := newHarness(t, oidcMod(p))
	p.roles, p.sub = []string{"user"}, "pau_new"
	if c := completeSignIn(t, h, p, h.browser()); c != http.StatusSeeOther {
		t.Fatalf("first sign-in: %d", c)
	}
	u, _ := h.app.store.UserByUsername(t.Context(), "chris")
	if u == nil || u.OIDCSub == nil || *u.OIDCSub != "pau_new" || u.Email != "chris@example.test" {
		t.Fatalf("profile: %+v", u)
	}
	completeSignIn(t, h, p, h.browser())
	var n int
	_ = h.app.store.DB.QueryRow(t.Context(), `SELECT count(*) FROM users WHERE oidc_sub='pau_new'`).Scan(&n)
	if n != 1 {
		t.Fatalf("%d profiles", n)
	}
	// No preferred_username: the profile is named after the subject.
	p.sub, p.noUsername = "pau_anon", true
	if c := completeSignIn(t, h, p, h.browser()); c != http.StatusSeeOther {
		t.Fatalf("no preferred_username: %d", c)
	}
	p.noUsername = false
	if u, _ := h.app.store.UserByUsername(t.Context(), "pau_anon"); u == nil {
		t.Fatal("no profile named after the subject")
	}
	p.sub = "pau_new"

	// A refusal: no mapped role, no profile.
	p.roles, p.sub = []string{"labeler"}, "pau_nope"
	if c := completeSignIn(t, h, p, h.browser()); c != http.StatusForbidden {
		t.Fatalf("no role: %d", c)
	}
	_ = h.app.store.DB.QueryRow(t.Context(), `SELECT count(*) FROM users WHERE oidc_sub='pau_nope'`).Scan(&n)
	if n != 0 {
		t.Fatal("a profile was made for a refused sign-in")
	}

	logs := h.logs.String()
	var signIns, refused int
	for _, l := range strings.Split(logs, "\n") {
		switch {
		case strings.Contains(l, "msg=sign-in ") && strings.Contains(l, "method=oidc"):
			signIns++
			if !strings.Contains(l, "sub=pau_") || !strings.Contains(l, "username=") || !strings.Contains(l, "new_profile=") {
				t.Fatalf("sign-in line: %s", l)
			}
		case strings.Contains(l, `msg="sign-in refused"`):
			refused++
			if !strings.Contains(l, "reason=no_granted_role") || !strings.Contains(l, "sub=pau_nope") {
				t.Fatalf("refusal line: %s", l)
			}
		}
	}
	if signIns != 3 || refused != 1 {
		t.Fatalf("%d sign-in and %d refusal lines:\n%s", signIns, refused, logs)
	}
	if !strings.Contains(logs, "new_profile=true") || !strings.Contains(logs, "new_profile=false") {
		t.Fatalf("new_profile not tracked:\n%s", logs)
	}
	for _, secret := range []string{p.secret, "code_verifier", "id_token", "opaque", "code="} {
		if strings.Contains(logs, secret) {
			t.Fatalf("logs contain %q:\n%s", secret, logs)
		}
	}
}

func TestRolesFromClaim(t *testing.T) {
	if r := rolesFromClaim([]byte(`"a, b"`)); len(r) != 2 || r[1] != "b" {
		t.Fatalf("string claim: %v", r)
	}
	if r := rolesFromClaim([]byte(`["a","b"]`)); len(r) != 2 {
		t.Fatalf("array claim: %v", r)
	}
	if len(rolesFromClaim(nil)) != 0 {
		t.Fatal("missing claim")
	}
}
