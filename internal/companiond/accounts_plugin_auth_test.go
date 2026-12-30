package companiond

import (
	"context"
	"strings"
	"testing"

	"douyin/internal/plugin"
)

// A third-party plugin's account is judged by the cookies its manifest names.
func TestThirdPartyPluginAccountByDeclaredCookies(t *testing.T) {
	dir := t.TempDir()
	reg, err := plugin.NewRegistry(plugin.RegistryOptions{PluginsDir: t.TempDir(), DisableBuiltin: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()
	if _, err := reg.Install(plugin.Bundle{ID: "forum", ManifestJSON: []byte(`{
		"id": "forum", "version": "1.0.0", "name": "Forum", "label": "论坛", "entry": "plugin.js", "capabilities": ["cookie_auth"],
		"network": {"baseUrl": "https://www.example.com", "loginUrl": "https://www.example.com/login"},
		"auth": {"webSign": true, "sessionCookies": ["sid"], "requiredCookies": ["csrf"]}
	}`), Files: map[string][]byte{"plugin.js": []byte("export {};")}}); err != nil {
		t.Fatal(err)
	}
	m := newAccountManagerWithPlugins(dir, nil, accountEndpoints{}, reg)

	view, err := m.Account("forum")
	if err != nil || view.LoggedIn || !strings.Contains(view.CookieHint, "example.com") || !strings.Contains(view.CookieHint, "csrf") {
		t.Fatalf("before = %+v, %v", view, err)
	}
	if _, err := m.ImportCookie(context.Background(), "forum", "sid=a; theme=dark"); err == nil || !strings.Contains(err.Error(), "csrf") {
		t.Fatalf("a login without csrf was taken: %v", err)
	}
	if view, err = m.ImportCookie(context.Background(), "forum", "sid=a; csrf=b"); err != nil || !view.LoggedIn {
		t.Fatalf("import = %+v, %v", view, err)
	}
	const rel = "Douyin/forum-session.json"
	if !m.IsSessionExportable(rel) {
		t.Error("the login is not exported")
	}
	if err := writeAtomic0600(m.sessionAbsPath(platformSpec{relSessionPath: rel}), []byte(`{"is_authenticated":true,"cookies":[{"name":"theme","value":"dark"}]}`)); err != nil {
		t.Fatal(err)
	}
	if view, _ = m.Account("forum"); view.LoggedIn || m.IsSessionExportable(rel) {
		t.Errorf("a session without the declared cookies counts as signed in: %+v", view)
	}
}
