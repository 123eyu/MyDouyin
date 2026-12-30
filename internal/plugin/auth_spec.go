package plugin

import (
	"net"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// AuthSpec declares plugin-owned authentication behavior in manifest.json so
// plugins can enable built-in web sign-in, prefer embedded WebView QR login,
// configure warmup URLs, choose which cookies to clear or ignore as volatile,
// and allowlist OAuth popup hosts without editing Go host code. CookieDomains
// are the other sites its web sign-in may end on: 小红书 sends an account of
// the international edition to rednote.com (#1563).
type AuthSpec struct {
	WebSign         bool     `json:"webSign,omitempty"`
	PreferWebQR     bool     `json:"preferWebQR,omitempty"`
	LoginURL        string   `json:"loginUrl,omitempty"`
	WarmupURL       string   `json:"warmupUrl,omitempty"`
	CookieDomains   []string `json:"cookieDomains,omitempty"`
	ClearCookies    []string `json:"clearCookies,omitempty"`
	VolatileCookies []string `json:"volatileCookies,omitempty"`
	PopupHosts      []string `json:"popupHosts,omitempty"`
	// SessionCookies are the cookies any one of which means signed in, and
	// RequiredCookies those that all have to be there.
	SessionCookies  []string `json:"sessionCookies,omitempty"`
	RequiredCookies []string `json:"requiredCookies,omitempty"`
	// VisitorsHaveSession tells that the site gives visitors a session cookie
	// too, so that the cookie alone does not mean signed in.
	VisitorsHaveSession bool `json:"visitorsHaveSession,omitempty"`
	// OAuthHosts are more sites the web sign-in may go to, beside PopupHosts.
	OAuthHosts []string `json:"oauthHosts,omitempty"`
}

// WebLoginSpec is what an app needs to show a plugin's own login page and to
// tell when it signed in. It goes to the phone apps as ModeInfo.auth.
type WebLoginSpec struct {
	LoginURL            string   `json:"loginUrl"`
	Domain              string   `json:"domain"`
	ExtraDomains        []string `json:"extraDomains,omitempty"`
	OAuthDomains        []string `json:"oauthDomains,omitempty"`
	SessionCookies      []string `json:"sessionCookies,omitempty"`
	RequiredCookies     []string `json:"requiredCookies,omitempty"`
	VisitorsHaveSession bool     `json:"visitorsHaveSession,omitempty"`
	UserAgent           string   `json:"userAgent,omitempty"`
	// ClearCookies are the cookies signing out removes from the app's web
	// views; empty means all of the site's.
	ClearCookies []string `json:"clearCookies,omitempty"`
}

// builtinAuth fills in what the manifests of the plugins older than
// AuthSpec.SessionCookies leave out.
var builtinAuth = map[string]AuthSpec{
	"twitter": {
		CookieDomains:   []string{"twitter.com"},
		SessionCookies:  []string{"auth_token"},
		RequiredCookies: []string{"auth_token", "ct0"},
	},
	"ins":    {SessionCookies: []string{"sessionid"}},
	"xhs":    {SessionCookies: []string{"web_session"}, VisitorsHaveSession: true},
	"zhihu":  {SessionCookies: []string{"z_c0"}},
	"reddit": {SessionCookies: []string{"reddit_session", "token_v2"}},
}

// EffectiveWebLoginSpec is the web sign-in the plugin declares, and whether an
// app may offer it: the plugin takes cookies, and its login page is a plain
// https page of the site its baseUrl is on.
func (m Manifest) EffectiveWebLoginSpec() (WebLoginSpec, bool) {
	fallback, builtin := builtinAuth[strings.ToLower(strings.TrimSpace(m.ID))]
	if !m.HasCapability(CapCookieAuth) || m.Auth == nil && !builtin {
		return WebLoginSpec{}, false
	}
	loginURL := m.EffectiveLoginURL()
	domain, ok := webLoginDomain(m.Network.BaseURL, loginURL)
	if !ok {
		return WebLoginSpec{}, false
	}
	auth := fallback
	if m.Auth != nil {
		auth = *m.Auth
		if !auth.declaresSession() {
			auth.SessionCookies = fallback.SessionCookies
			auth.RequiredCookies = fallback.RequiredCookies
			auth.VisitorsHaveSession = auth.VisitorsHaveSession || fallback.VisitorsHaveSession
		}
		if len(auth.CookieDomains) == 0 {
			auth.CookieDomains = fallback.CookieDomains
		}
	}
	return WebLoginSpec{
		LoginURL:            loginURL,
		Domain:              domain,
		ExtraDomains:        publicHosts(auth.CookieDomains),
		OAuthDomains:        publicHosts(m.ExtraPopupHosts()),
		SessionCookies:      trimmedNames(auth.SessionCookies),
		RequiredCookies:     trimmedNames(auth.RequiredCookies),
		VisitorsHaveSession: auth.VisitorsHaveSession,
		UserAgent:           strings.TrimSpace(m.Network.UserAgent),
		ClearCookies:        trimmedNames(auth.ClearCookies),
	}, true
}

func (a AuthSpec) declaresSession() bool {
	return len(trimmedNames(a.SessionCookies)) > 0 || len(trimmedNames(a.RequiredCookies)) > 0
}

// SessionPresent reports whether the cookies has knows are those of a login.
// declared is false when the manifest names no such cookies, which leaves the
// question open.
func (a *AuthSpec) SessionPresent(has func(name string) bool) (present, declared bool) {
	if a == nil || !a.declaresSession() {
		return false, false
	}
	session, required := trimmedNames(a.SessionCookies), trimmedNames(a.RequiredCookies)
	return (len(session) == 0 || slices.ContainsFunc(session, has)) &&
		!slices.ContainsFunc(required, func(name string) bool { return !has(name) }), true
}

func trimmedNames(names []string) []string {
	var out []string
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// publicHosts keeps the hosts that belong to a public site, normalized.
func publicHosts(hosts []string) []string {
	var out []string
	for _, h := range hosts {
		h = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(h)), ".")
		if _, ok := registrableDomain(h); ok && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// webLoginDomain is the site baseURL and loginURL are both on. It refuses
// what is not a plain https page of a public site, as the desktop does.
func webLoginDomain(baseURL, loginURL string) (string, bool) {
	var domains [2]string
	for i, raw := range []string{baseURL, loginURL} {
		raw = strings.TrimSpace(raw)
		u, err := url.Parse(raw)
		if err != nil || strings.Contains(raw, `\`) || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Host != u.Hostname() {
			return "", false
		}
		if path := strings.ToLower(u.Path); i == 1 && (path == "/api" || strings.HasPrefix(path, "/api/")) {
			return "", false
		}
		d, ok := registrableDomain(u.Hostname())
		if !ok {
			return "", false
		}
		domains[i] = d
	}
	return domains[0], domains[0] == domains[1]
}

// registrableDomain is host's eTLD+1, false for an IP address, a local name or
// a public suffix.
func registrableDomain(host string) (string, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" || net.ParseIP(host) != nil {
		return "", false
	}
	if ascii, err := idna.Lookup.ToASCII(host); err != nil || ascii != host {
		return "", false
	}
	d, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil || d == "" {
		return "", false
	}
	switch last := host[strings.LastIndexByte(host, '.')+1:]; {
	case last == "", last == "local", last == "localhost", last == "internal", last[0] >= '0' && last[0] <= '9':
		return "", false
	}
	return d, true
}

// EffectiveLoginURL returns Auth.LoginURL when set, falling back to Network.LoginURL.
func (m Manifest) EffectiveLoginURL() string {
	if m.Auth != nil {
		if u := strings.TrimSpace(m.Auth.LoginURL); u != "" {
			return u
		}
	}
	return strings.TrimSpace(m.Network.LoginURL)
}

// WebSignEnabled reports whether the plugin opts into built-in WebView sign-in
// cookie harvesting. When Auth is nil, preserves legacy fallback for synthetic
// "ins" manifests constructed without manifest.json.
func (m Manifest) WebSignEnabled() bool {
	if m.Auth != nil {
		return m.Auth.WebSign
	}
	return strings.EqualFold(strings.TrimSpace(m.ID), "ins")
}

// PreferWebQROnly reports whether a QR-capable plugin should default to and
// show only embedded WebView sign-in plus cookie import when WebView is
// available. When Auth is nil, preserves legacy fallback for LayoutFeed.
func (m Manifest) PreferWebQROnly() bool {
	if m.Auth != nil {
		return m.Auth.PreferWebQR
	}
	return strings.EqualFold(strings.TrimSpace(m.Layout), LayoutFeed)
}

// WebQRWarmupURL returns an optional warmup URL to load before navigating to
// the login URL in embedded WebView sign-in. When Auth is nil, preserves legacy
// fallback for zhihu.com / "zhihu" manifests.
func (m Manifest) WebQRWarmupURL(domain string) string {
	if m.Auth != nil {
		raw := strings.TrimSpace(m.Auth.WarmupURL)
		if raw == "" {
			return ""
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			return ""
		}
		return raw
	}
	d := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if d == "zhihu.com" || strings.EqualFold(strings.TrimSpace(m.ID), "zhihu") {
		login := strings.ToLower(m.EffectiveLoginURL())
		if login == "" || strings.Contains(login, "/signin") {
			return "https://www.zhihu.com/explore"
		}
	}
	return ""
}

// ShouldClearWebQRCookie reports whether a browser cookie should be deleted
// when clearing auth state on logout/relogin. When Auth is present and
// ClearCookies is non-empty, only listed cookies on the target domain are
// cleared; when ClearCookies is empty, all cookies on the target domain are
// cleared. When Auth is nil, preserves legacy zhihu device-trust preservation.
func (m Manifest) ShouldClearWebQRCookie(domain, cookieName, cookieDomain string) bool {
	domain = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), ".")
	host := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(cookieDomain)), ".")
	if domain != "" && host != "" && host != domain && !strings.HasSuffix(host, "."+domain) {
		return false
	}
	name := strings.ToLower(strings.TrimSpace(cookieName))
	if m.Auth != nil {
		if len(m.Auth.ClearCookies) == 0 {
			return true
		}
		if name == "" {
			return false
		}
		return slices.ContainsFunc(m.Auth.ClearCookies, func(c string) bool {
			return strings.ToLower(strings.TrimSpace(c)) == name
		})
	}
	if domain == "zhihu.com" || strings.EqualFold(strings.TrimSpace(m.ID), "zhihu") {
		switch name {
		case "z_c0", "q_c1", "unlock_ticket", "gt_captcha_session":
			return true
		default:
			return false
		}
	}
	return true
}

// IsVolatileAuthCookie reports whether cookie name changes frequently without
// indicating a sign-in state change and should be excluded from WebSign cookie
// fingerprints. When Auth is nil, defaults to wd, dpr, rur.
func (m Manifest) IsVolatileAuthCookie(name string) bool {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return false
	}
	if m.Auth != nil {
		return slices.ContainsFunc(m.Auth.VolatileCookies, func(c string) bool {
			return strings.ToLower(strings.TrimSpace(c)) == want
		})
	}
	switch want {
	case "wd", "dpr", "rur":
		return true
	default:
		return false
	}
}

// ExtraPopupHosts returns normalized third-party OAuth popup host suffixes
// permitted during built-in WebSign. When Auth is nil, preserves the default
// OAuth provider hosts.
func (m Manifest) ExtraPopupHosts() []string {
	if m.Auth != nil {
		var out []string
		for _, h := range slices.Concat(m.Auth.PopupHosts, m.Auth.OAuthHosts) {
			h = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(h)), ".")
			if h != "" && !slices.Contains(out, h) {
				out = append(out, h)
			}
		}
		return out
	}
	return []string{
		"facebook.com",
		"google.com",
		"googleusercontent.com",
		"apple.com",
	}
}
