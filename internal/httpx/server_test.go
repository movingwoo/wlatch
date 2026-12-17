package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wlatch/internal/config"
	"wlatch/internal/invite"
	"wlatch/internal/passkey"
	"wlatch/internal/ratelimit"
	"wlatch/internal/store"
)

const origin = "https://example.test"
const other = "https://app.example.test"

func testServer(t *testing.T) *Server {
	t.Helper()
	c := config.Defaults()
	c.RPID = "example.test"
	c.RPName = "test"
	c.Origins = []string{origin, other}
	c.RegistrationOrigin = origin
	c.DBPath = filepath.Join(t.TempDir(), "gate.db")
	c.PathPrefix = "/gate"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), c.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := New(c, db)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func perform(s *Server, method, url, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:52133"
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.Handler.ServeHTTP(w, r)
	return w
}

func TestBoundSingleUseOptions(t *testing.T) {
	s := testServer(t)
	begin := func(kind, body string) (string, map[string]any) {
		t.Helper()
		w := perform(s, "POST", origin+"/gate/"+kind+"/begin", body, map[string]string{"Origin": origin})
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		c := w.Result().Cookies()[0]
		ref := w.Header().Get(ceremonyHeader)
		if ref != ceremonyRef(c.Value) || c.Name != ceremonyPrefix+ref || c.MaxAge != 120 || !c.Secure || !c.HttpOnly || c.Domain != "" || c.Path != "/" || c.SameSite != http.SameSiteLaxMode {
			t.Fatal("invalid ceremony cookie")
		}
		var data struct{ PublicKey map[string]any }
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return c.Value, data.PublicKey
	}
	raw, err := invite.Create(t.Context(), s.db, "first", 0, time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	id, reg := begin("register", `{"token":"`+raw+`"}`)
	sel := reg["authenticatorSelection"].(map[string]any)
	algs := reg["pubKeyCredParams"].([]any)
	if sel["residentKey"] != "required" || sel["userVerification"] != "required" || reg["attestation"] != "none" || reg["timeout"] != 120000.0 || len(algs) != 2 ||
		algs[0].(map[string]any)["alg"] != -7.0 || algs[1].(map[string]any)["alg"] != -257.0 {
		t.Fatal("wrong registration options")
	}
	if _, err := s.keys.Take(id, other, true); !errors.Is(err, passkey.ErrCeremony) {
		t.Fatal("origin binding")
	}
	if _, err := s.keys.Take(id, origin, true); !errors.Is(err, passkey.ErrCeremony) {
		t.Fatal("reused cookie")
	}
	id, login := begin("login", `{"rd":"//other.test"}`)
	if login["userVerification"] != "required" || login["timeout"] != 120000.0 || login["allowCredentials"] != nil || login["rpId"] != "example.test" {
		t.Fatal("wrong discoverable login options")
	}
	c, err := s.keys.Take(id, origin, false)
	if err != nil || c.ReturnPath != "/" {
		t.Fatal("invalid return path", err)
	}
	id, _ = begin("login", `{}`)
	ref := ceremonyRef(id)
	w := perform(s, "POST", origin+"/gate/login/finish", "{}", map[string]string{"Origin": origin, ceremonyHeader: ref, "Cookie": ceremonyPrefix + ref + "=" + id})
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	if _, err := s.keys.Take(id, origin, false); !errors.Is(err, passkey.ErrCeremony) {
		t.Fatal("invalid finish must burn ceremony")
	}
}

func TestHTTPBoundaries(t *testing.T) {
	s := testServer(t)
	for _, route := range []string{"register/begin", "register/finish", "login/begin", "login/finish", "logout"} {
		for _, o := range []string{"", other, "https://elsewhere.test", "null"} {
			if w := perform(s, "POST", origin+"/gate/"+route, "{}", map[string]string{"Origin": o, "X-Forwarded-Host": "app.example.test"}); w.Code != 403 {
				t.Fatalf("%s, origin %q: %d", route, o, w.Code)
			}
		}
	}
	if w := perform(s, "POST", origin+"/gate/login/begin", strings.Repeat("x", 65537), map[string]string{"Origin": origin}); w.Code != 413 {
		t.Fatal(w.Code)
	}
	for _, resource := range []string{"login", "register", "static/gate.js", "static/gate.css", "healthz"} {
		w := perform(s, "GET", origin+"/gate/"+resource, "", nil)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Security-Policy") != csp || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal(resource, w.Code, w.Header())
		}
	}
	for _, resource := range []string{"healthz", "verify"} {
		r := httptest.NewRequest("GET", origin+"/gate/"+resource, nil)
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		w := httptest.NewRecorder()
		s.Handler.ServeHTTP(w, r)
		if w.Code != 404 || s.clientIP(r) != "192.0.2.1" {
			t.Fatal("trusted client-supplied forwarding headers")
		}
		r.RemoteAddr = "127.0.0.1:54321"
		r.Header.Set("X-Forwarded-For", "192.0.2.3, 192.0.2.2, 127.0.0.1")
		if ip := s.clientIP(r); ip != "192.0.2.2" {
			t.Fatal(ip)
		}
	}
	if err := os.Chmod(s.cfg.DBPath, 0); err != nil {
		t.Fatal(err)
	}
	for _, resource := range []string{"healthz", "verify"} {
		if w := perform(s, "GET", origin+"/gate/"+resource, "", nil); w.Code != 503 {
			t.Fatal(resource, w.Code)
		}
	}
	if err := os.Chmod(s.cfg.DBPath, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	if w := perform(s, "GET", origin+"/gate/verify", "", nil); w.Code != 503 {
		t.Fatal("DB query failure", w.Code)
	}
}

func TestRecoveryDiscardsSuccess(t *testing.T) {
	s := testServer(t)
	h := s.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Auth-User", "1")
		cookie(w, sessionCookie, "example", 600)
		w.WriteHeader(200)
		w.Write([]byte("success"))
		panic("handler failed")
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", origin+"/gate/verify", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "success") || w.Header().Get("Auth-User") != "" || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Result())
	}
}

func TestProxyLoginDecision(t *testing.T) {
	s := testServer(t)
	headers := map[string]string{
		"X-Forwarded-Host": "example.test", "X-Forwarded-Method": "GET",
		"X-Forwarded-Uri": "/app?x=1&y=2", "Accept": "text/html",
	}
	for proxy, status := range map[string]int{"": 302, "caddy": 302, "nginx": 401} {
		w := perform(s, "GET", origin+"/gate/verify?proxy="+proxy, "", headers)
		if w.Code != status || w.Header().Get("Location") != "/gate/login?rd=%2Fapp%3Fx%3D1%26y%3D2" {
			t.Errorf("proxy %q: status %d, location %q", proxy, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestSessionOriginAndCookieUpgrade(t *testing.T) {
	s := testServer(t)
	s.cfg.Origins = []string{origin, other + ":8443", "http://localhost"}
	_, err := s.db.Exec("INSERT INTO users(id,handle,name,created_at) VALUES(1,?,'test',0)", store.RandomBytes())
	if err != nil {
		t.Fatal(err)
	}
	issue := func(token, host string) {
		t.Helper()
		now := time.Now()
		_, err := s.db.Exec("INSERT INTO sessions(id_hash,user_id,host,created_at,last_seen_at,expires_at) VALUES(?,1,?,?,?,?)",
			store.Hash(token), host, now.UnixMilli(), now.UnixMilli(), now.Add(time.Hour).UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, example := range []struct {
		issuer, scheme, host string
		want                 int
	}{
		{"example.test", "https", "EXAMPLE.TEST:443", 200},
		{"example.test", "http", "example.test:80", 401},
		{"example.test", "", "example.test", 401},
		{"app.example.test:8443", "https", "app.example.test:8443", 200},
		{"app.example.test:8443", "https", "app.example.test:8444", 401},
		{"localhost", "http", "localhost:80", 200},
	} {
		token := "wl2." + store.Token()
		issue(token, example.issuer)
		w := perform(s, "GET", origin+"/gate/verify", "", map[string]string{
			"X-Forwarded-Proto": example.scheme, "X-Forwarded-Host": example.host, "Cookie": sessionCookie + "=" + token,
		})
		if w.Code != example.want {
			t.Errorf("%s %s: %d", example.scheme, example.host, w.Code)
		}
	}
	legacy, current, app := store.Token(), "wl2."+store.Token(), store.Token()
	issue(legacy, "example.test")
	issue(current, "example.test")
	headers := map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "example.test"}
	for _, name := range []string{"__Host-session", sessionCookie} {
		headers["Cookie"] = name + "=" + legacy
		if w := perform(s, "GET", origin+"/gate/verify", "", headers); w.Code != 401 {
			t.Fatalf("old session accepted under %s", name)
		}
	}
	appPair := `prefs="a\054b\"c"; repeated=one; repeated=two`
	for _, proxy := range []string{"caddy", "nginx"} {
		headers["Cookie"] = "__Host-session=" + legacy + "; " + sessionCookie + "=" + current + "; " + appPair + "; __Host-session=" + app
		w := perform(s, "GET", origin+"/gate/verify?proxy="+proxy, "", headers)
		if w.Code != 200 || w.Header().Get("X-WLatch-Backend-Cookie") != appPair+"; __Host-session="+app {
			t.Errorf("%s cookie migration failed", proxy)
		}
	}
	r := httptest.NewRequest("GET", origin+"/resource", nil)
	r.Header.Add("Cookie", sessionCookie+"="+current+"; "+appPair)
	r.Header.Add("Cookie", "__Host-session="+legacy+"; __Host-session="+app)
	got, err := s.backendCookie(r)
	if err != nil || got != appPair+"; __Host-session="+app {
		t.Fatalf("split Cookie headers: %q, %v", got, err)
	}
}

func TestTabbedCeremonyCookies(t *testing.T) {
	s := testServer(t)
	token, err := invite.Create(t.Context(), s.db, "owner", 0, time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	begin := func(kind, body string) *http.Cookie {
		t.Helper()
		w := perform(s, "POST", origin+"/gate/"+kind+"/begin", body, map[string]string{"Origin": origin})
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		return w.Result().Cookies()[0]
	}
	reg := begin("register", `{"token":"`+token+`"}`)
	login := begin("login", "{}")
	if reg.Name == login.Name {
		t.Fatal("tabs share a cookie")
	}
	jar := reg.Name + "=" + reg.Value + "; " + login.Name + "=" + login.Value
	finish := func(kind, jar string, c *http.Cookie) *httptest.ResponseRecorder {
		return perform(s, "POST", origin+"/gate/"+kind+"/finish", "{}", map[string]string{
			"Origin": origin, ceremonyHeader: ceremonyRef(c.Value), "Cookie": jar,
		})
	}
	if w := finish("login", "", login); w.Code != 401 || len(w.Result().Cookies()) != 0 {
		t.Fatal("reference alone consumed ceremony")
	}
	for _, tab := range []struct {
		kind  string
		proof *http.Cookie
	}{{"login", login}, {"register", reg}} {
		w := finish(tab.kind, jar, tab.proof)
		cleared := w.Result().Cookies()
		if len(cleared) != 1 || cleared[0].Name != tab.proof.Name || cleared[0].MaxAge >= 0 {
			t.Fatal("wrong proof cleared")
		}
		if _, err := s.keys.Take(tab.proof.Value, origin, tab.kind == "register"); !errors.Is(err, passkey.ErrCeremony) {
			t.Fatal("proof reusable")
		}
	}
}

func TestPostOriginAndLimitsAtHTTPBoundary(t *testing.T) {
	s := testServer(t)
	for _, suffix := range []string{"login/begin", "login/finish", "register/begin", "register/finish", "logout"} {
		for _, originHeader := range []string{"", "https://app.example.com", "https://outside.test"} {
			w := perform(s, "POST", origin+"/gate/"+suffix, "{}", map[string]string{"Origin": originHeader})
			if w.Code != 403 {
				t.Fatalf("%s allowed origin %q, status %d", suffix, originHeader, w.Code)
			}
		}
	}
	// Small limits keep this test independent of wall-clock sleeps.
	s.cfg.Limits.Begins = 3
	s.cfg.Limits.Failures = 2
	s.cfg.Limits.InvalidInvites = 2
	s.limits = ratelimit.New(s.cfg.Limits)
	headers := map[string]string{"Origin": origin, "X-Forwarded-For": "192.0.2.8"}
	post := func(path string) int { return perform(s, "POST", origin+"/gate/"+path, "{}", headers).Code }
	if post("login/begin") != 200 || post("register/begin") != 403 || post("login/begin") != 200 || post("login/begin") != 429 {
		t.Fatal("begin quota not shared")
	}
	headers["X-Forwarded-For"] = "192.0.2.9"
	if post("login/finish") != 401 || post("login/finish") != 429 || post("login/begin") != 429 {
		t.Fatal("login failure block")
	}
	headers["X-Forwarded-For"] = "192.0.2.10"
	if post("register/begin") != 403 || post("register/begin") != 403 {
		t.Fatal("invalid token attempts")
	}
	if post("register/begin") != 429 {
		t.Fatal("invalid invite quota")
	}
	headers["X-Forwarded-For"] = "192.0.2.11"
	if post("login/begin") != 200 {
		t.Fatal("unrelated IP blocked")
	}
}
