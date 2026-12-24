package lang

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"zhex/internal/zhexrt"
)

// The std/oauth spec tests (#339): a fake OAuth server on httptest, and a
// browser simulated through the process opener seam. No live network. Every
// wait is on a condition with a generous bound.

const oauthWait = 60 * time.Second

// oauthServer is the fake token endpoint: it records every request and
// answers with the reply function.
type oauthServer struct {
	*httptest.Server
	mu      sync.Mutex
	forms   []url.Values
	headers []http.Header
	reply   func(form url.Values) (int, string)
}

func newOAuthServer(t *testing.T, reply func(form url.Values) (int, string)) *oauthServer {
	t.Helper()
	s := &oauthServer{reply: reply}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		form, err := url.ParseQuery(string(body))
		if err != nil || r.Method != "POST" {
			t.Errorf("token request: %s %q %v", r.Method, body, err)
		}
		s.mu.Lock()
		s.forms = append(s.forms, form)
		s.headers = append(s.headers, r.Header.Clone())
		s.mu.Unlock()
		status, text := s.reply(form)
		if status >= 300 && status < 400 {
			w.Header().Set("Location", text)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, text)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *oauthServer) seen() []url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.forms)
}

func oauthTokenJSON(extra ...string) string {
	fields := append([]string{`"access_token":"SECRET-ACCESS"`, `"refresh_token":"SECRET-REFRESH"`, `"token_type":"Bearer"`, `"expires_in":3600`, `"scope":"a b"`}, extra...)
	return "{" + strings.Join(fields, ",") + "}"
}

func oauthOK(url.Values) (int, string) { return 200, oauthTokenJSON() }

// oauthBrowser is what a simulated browser knows from the opened URL.
type oauthBrowser struct {
	t        *testing.T
	opened   *url.URL
	redirect *url.URL
	state    string
}

func (b *oauthBrowser) get(method, pathAndQuery string) (int, string, http.Header) {
	client := &http.Client{Timeout: oauthWait, Transport: &http.Transport{DisableKeepAlives: true}}
	req, err := http.NewRequest(method, "http://"+b.redirect.Host+pathAndQuery, nil)
	if err != nil {
		b.t.Errorf("browser request: %v", err)
		return 0, "", nil
	}
	resp, err := client.Do(req)
	if err != nil {
		b.t.Errorf("browser %s %s: %v", method, pathAndQuery, err)
		return 0, "", nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), resp.Header
}

// callback sends the redirect with the query; "{state}" is the real state.
func (b *oauthBrowser) callback(query string) (int, string, http.Header) {
	query = strings.ReplaceAll(query, "{state}", url.QueryEscape(b.state))
	return b.get("GET", b.redirect.Path+"?"+query)
}

// oauthVisits tracks the simulated browsers still running, so a test reads
// what they saw only after they finish. The tests are not parallel.
var oauthVisits sync.WaitGroup

// fakeBrowser installs the opener seam: visit runs on its own goroutine for
// each opened URL, and the cleanup waits for it.
func fakeBrowser(t *testing.T, visit func(b *oauthBrowser)) *[]*oauthBrowser {
	t.Helper()
	var opened []*oauthBrowser
	old := procOpenURL
	procOpenURL = func(pos zhexrt.Pos, raw string) zhexrt.Result[zhexrt.Unit] {
		u, err := url.Parse(raw)
		if err != nil {
			t.Errorf("opened URL: %v", err)
			return zhexrt.Result[zhexrt.Unit]{}
		}
		redirect, err := url.Parse(u.Query().Get("redirect_uri"))
		if err != nil {
			t.Errorf("redirect_uri: %v", err)
		}
		b := &oauthBrowser{t: t, opened: u, redirect: redirect, state: u.Query().Get("state")}
		opened = append(opened, b)
		if visit != nil {
			oauthVisits.Add(1)
			go func() {
				defer oauthVisits.Done()
				visit(b)
			}()
		}
		return zhexrt.Result[zhexrt.Unit]{}
	}
	t.Cleanup(func() {
		oauthVisits.Wait()
		procOpenURL = old
	})
	return &opened
}

func oauthRefused(t *testing.T, hostport string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", hostport, 5*time.Second)
	if err == nil {
		conn.Close()
		t.Fatalf("%s still accepts connections", hostport)
	}
}

// oauthProvider is the Zhex source of the provider under test.
func oauthProvider(tokenURL string, extra ...string) string {
	args := append([]string{`authorize-url: "https://auth.example/authorize"`, "token-url: " + strconv.Quote(tokenURL), `client-id: "client one"`}, extra...)
	return "use std/oauth\nlet provider = oauth.Provider(" + strings.Join(args, ", ") + ")\n"
}

func runOAuth(t *testing.T, source string) string {
	t.Helper()
	var out bytes.Buffer
	if err := Run("test.zhex", source, strings.NewReader(""), &out); err != nil {
		t.Fatalf("run failed: %v\noutput so far: %q", err, out.String())
	}
	oauthVisits.Wait()
	return out.String()
}

// oauthLogin runs login and prints either the tokens or the failure.
const oauthLogin = `word show(problem: Error) -> Unit
    print(error.code(problem))
    print(error.message(problem))

word sign-in(provider: oauth.Provider) -> Unit
    var failed = false
    let tokens = oauth.login(provider) catch problem
        show(problem)
        failed = true
        oauth.OAuthTokens("")
    if not failed
        print("signed-in " + int.to-string(tokens.expires-in))

sign-in(provider)
`

func wantOutput(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("output:\n%s\nwant:\n%s", got, want)
	}
}

func TestOAuthPKCEAppendixB(t *testing.T) {
	// RFC 7636 appendix B.
	octets := []byte{116, 24, 223, 180, 151, 153, 224, 37, 79, 250, 96, 125, 216, 173, 187, 186, 22, 212, 37, 77, 105, 214, 191, 240, 91, 88, 5, 88, 83, 132, 141, 121}
	list := strings.ReplaceAll(fmt.Sprint(octets), " ", ", ")
	out := runOAuth(t, `use std/oauth
let verifier = encoding.base64url-encode(bytes.from-list(`+list+`) try)
print(verifier)
print(oauth.code-challenge(verifier))
`)
	wantOutput(t, out, base64.RawURLEncoding.EncodeToString(octets)+"\nE9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM\n")
}

func TestOAuthRandomTokens(t *testing.T) {
	out := runOAuth(t, `use std/oauth
print(oauth.random-token() try)
print(oauth.random-token() try)
`)
	lines := strings.Fields(out)
	if len(lines) != 2 || lines[0] == lines[1] {
		t.Fatalf("tokens: %q", out)
	}
	for _, token := range lines {
		data, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil || len(data) != 32 {
			t.Fatalf("token %q: %d bytes, %v", token, len(data), err)
		}
	}
}

func TestOAuthLogin(t *testing.T) {
	server := newOAuthServer(t, oauthOK)
	var pages []string
	opened := fakeBrowser(t, func(b *oauthBrowser) {
		for _, probe := range []struct {
			method, path string
			status       int
		}{
			{"GET", "/favicon.ico", 404},
			{"GET", "/", 404},
			{"GET", "/auth/callback/extra?state=x", 404},
			{"POST", "/auth/callback", 405},
			{"HEAD", "/auth/callback", 405},
		} {
			if status, _, _ := b.get(probe.method, probe.path); status != probe.status {
				t.Errorf("%s %s = %d, want %d", probe.method, probe.path, status, probe.status)
			}
		}
		// A preconnect that closes without sending must not end the flow.
		if conn, err := net.Dial("tcp", b.redirect.Host); err == nil {
			conn.Close()
		} else {
			t.Errorf("preconnect: %v", err)
		}
		status, body, header := b.callback("code=SECRET-CODE+1%2F2&state={state}&session=abc")
		if status != 200 {
			t.Errorf("callback status %d", status)
		}
		for name, want := range map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store", "Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff", "Content-Security-Policy": "default-src 'none'"} {
			if got := header.Get(name); got != want {
				t.Errorf("callback header %s = %q, want %q", name, got, want)
			}
		}
		pages = append(pages, body)
	})
	out := runOAuth(t, oauthProvider(server.URL+"/token",
		`scope: "openid profile"`, `resource: "https://api.example/v1"`,
		`extra-authorize-params: {"prompt": "consent", "login_hint": "a+b&c@example.com"}`,
		`extra-token-params: {"client_secret": "SECRET-CLIENT", "scope": "openid"}`)+oauthLogin)
	wantOutput(t, out, "signed-in 3600\n")

	b := (*opened)[0]
	query := b.opened.Query()
	if b.opened.Scheme != "https" || b.opened.Host != "auth.example" || b.opened.Path != "/authorize" {
		t.Errorf("authorize URL: %s", b.opened)
	}
	for name, want := range map[string]string{
		"response_type": "code", "client_id": "client one", "scope": "openid profile",
		"resource": "https://api.example/v1", "code_challenge_method": "S256",
		"prompt": "consent", "login_hint": "a+b&c@example.com",
	} {
		if got := query[name]; len(got) != 1 || got[0] != want {
			t.Errorf("authorize %s = %q, want %q", name, got, want)
		}
	}
	if b.redirect.Scheme != "http" || b.redirect.Hostname() != "127.0.0.1" || b.redirect.Port() == "0" || b.redirect.Path != "/auth/callback" {
		t.Errorf("redirect_uri: %s", b.redirect)
	}
	forms := server.seen()
	if len(forms) != 1 {
		t.Fatalf("token requests: %d", len(forms))
	}
	form := forms[0]
	for name, want := range map[string]string{
		"grant_type": "authorization_code", "code": "SECRET-CODE 1/2", "client_id": "client one",
		"redirect_uri": b.redirect.String(), "client_secret": "SECRET-CLIENT", "resource": "https://api.example/v1", "scope": "openid",
	} {
		if got := form.Get(name); got != want {
			t.Errorf("token %s = %q, want %q", name, got, want)
		}
	}
	verifier := form.Get("code_verifier")
	sum := sha256.Sum256([]byte(verifier))
	if got := base64.RawURLEncoding.EncodeToString(sum[:]); got != query.Get("code_challenge") {
		t.Errorf("code_challenge %q does not match the verifier", query.Get("code_challenge"))
	}
	distinct := map[string]bool{}
	for _, secret := range []string{verifier, query.Get("state"), query.Get("nonce")} {
		data, err := base64.RawURLEncoding.DecodeString(secret)
		if err != nil || len(data) != 32 {
			t.Errorf("random value %q: %d bytes, %v", secret, len(data), err)
		}
		distinct[secret] = true
	}
	if len(distinct) != 3 {
		t.Error("verifier, state, and nonce must differ")
	}
	server.mu.Lock()
	header := server.headers[0]
	server.mu.Unlock()
	if header.Get("Content-Type") != "application/x-www-form-urlencoded" || header.Get("Accept") != "application/json" || header.Get("Accept-Encoding") != "identity" {
		t.Errorf("token headers: %v", header)
	}
	for _, secret := range []string{"SECRET", verifier, query.Get("state")} {
		if strings.Contains(strings.Join(pages, ""), secret) {
			t.Errorf("callback page contains %q: %s", secret, pages)
		}
	}
	oauthRefused(t, b.redirect.Host)
}

// The stepwise words let a caller print the URL when the opener fails.
func TestOAuthOpenFailure(t *testing.T) {
	old := procOpenURL
	t.Cleanup(func() { procOpenURL = old })
	var urls []string
	procOpenURL = func(pos zhexrt.Pos, raw string) zhexrt.Result[zhexrt.Unit] {
		urls = append(urls, raw)
		return zhexrt.Result[zhexrt.Unit]{Err: &zhexrt.Error{Pos: pos, Code: "process-open-url", Operation: "proc.open-url", Message: "no opener"}}
	}
	out := runOAuth(t, oauthProvider("https://auth.example/token")+oauthLogin)
	wantOutput(t, out, "process-open-url\nno opener\n")
	u, err := url.Parse(urls[0])
	if err != nil {
		t.Fatal(err)
	}
	redirect, _ := url.Parse(u.Query().Get("redirect_uri"))
	oauthRefused(t, redirect.Host)

	out = runOAuth(t, oauthProvider("https://auth.example/token", "timeout-ms: 300")+`word go(provider: oauth.Provider) -> Unit
    let sign-in = oauth.begin(provider) try
    defer oauth.close(sign-in)
    let opened = oauth.open(sign-in) catch problem
        print("open " + sign-in.url)
    var failed = false
    let callback = oauth.wait-callback(sign-in) catch problem
        print(error.code(problem))
        failed = true
        oauth.Callback("", {})
    if not failed
        print(callback.code)

go(provider) try
`)
	if !strings.HasPrefix(out, "open https://auth.example/authorize?") || !strings.HasSuffix(out, "\noauth-timeout\n") {
		t.Fatalf("stepwise output: %q", out)
	}
}

// A request without the right state is anyone's: it gets 400, nothing in it
// is used, and the sign-in goes on.
func TestOAuthStateMismatchKeepsWaiting(t *testing.T) {
	for name, query := range map[string]string{
		"missing":    "code=SECRET-CODE",
		"wrong":      "code=SECRET-CODE&state=nope",
		"empty":      "code=SECRET-CODE&state=",
		"duplicated": "code=SECRET-CODE&state={state}&state={state}",
		"escaped":    "code=SECRET-CODE&state={state}&st%61te=x",
		"undecoded":  "code=SECRET-CODE&state=%zz",
		"half bad":   "code=SECRET-CODE&state={state}&state=%zz",
		"error":      "error=access_denied&error_description=SECRET-TEXT&state=nope",
	} {
		t.Run(name, func(t *testing.T) {
			server := newOAuthServer(t, oauthOK)
			fakeBrowser(t, func(b *oauthBrowser) {
				status, body, _ := b.callback(query)
				if status != 400 || strings.Contains(body, "SECRET") || strings.Contains(body, "access_denied") {
					t.Errorf("stray callback = %d %q", status, body)
				}
				if status, _, _ := b.callback("code=good&state={state}"); status != 200 {
					t.Errorf("real callback = %d", status)
				}
			})
			wantOutput(t, runOAuth(t, oauthProvider(server.URL)+oauthLogin), "signed-in 3600\n")
			forms := server.seen()
			if len(forms) != 1 || forms[0].Get("code") != "good" {
				t.Errorf("token requests: %v", forms)
			}
		})
	}
}

// At the deadline a seen mismatch is reported as such. A provider whose
// error reply omits state ends here too.
func TestOAuthStateMismatchAtDeadline(t *testing.T) {
	server := newOAuthServer(t, oauthOK)
	opened := fakeBrowser(t, func(b *oauthBrowser) {
		if status, _, _ := b.callback("error=access_denied&error_description=SECRET-TEXT"); status != 400 {
			t.Errorf("stray callback = %d", status)
		}
	})
	out := runOAuth(t, oauthProvider(server.URL, "timeout-ms: 3000")+oauthLogin)
	if !strings.HasPrefix(out, "oauth-state\n") || strings.Contains(out, "SECRET") || strings.Contains(out, "access_denied") {
		t.Fatalf("output: %q", out)
	}
	if len(server.seen()) != 0 {
		t.Error("the token endpoint was called")
	}
	oauthRefused(t, (*opened)[0].redirect.Host)
}

// Only the loopback host and port in use may deliver the callback.
func TestOAuthCallbackHost(t *testing.T) {
	for _, redirectHost := range []string{"127.0.0.1", "localhost"} {
		t.Run(redirectHost, func(t *testing.T) {
			server := newOAuthServer(t, oauthOK)
			fakeBrowser(t, func(b *oauthBrowser) {
				port := b.redirect.Port()
				other := "localhost"
				if redirectHost == "localhost" {
					other = "127.0.0.1"
				}
				for _, host := range []string{"attacker.example:" + port, "attacker.example", redirectHost, redirectHost + ":1", other + ":" + port} {
					conn, err := net.Dial("tcp", "127.0.0.1:"+port)
					if err != nil {
						t.Errorf("dial: %v", err)
						return
					}
					fmt.Fprintf(conn, "GET /auth/callback?code=SECRET&state=%s HTTP/1.1\r\nHost: %s\r\n\r\n", url.QueryEscape(b.state), host)
					reply, _ := io.ReadAll(conn)
					conn.Close()
					if !strings.HasPrefix(string(reply), "HTTP/1.1 400 ") {
						t.Errorf("Host %s: %q", host, reply)
					}
				}
				b.callback("code=good&state={state}")
			})
			wantOutput(t, runOAuth(t, oauthProvider(server.URL, "redirect-host: "+strconv.Quote(redirectHost))+oauthLogin), "signed-in 3600\n")
			forms := server.seen()
			if len(forms) != 1 || forms[0].Get("code") != "good" {
				t.Errorf("token requests: %v", forms)
			}
		})
	}
}

func TestOAuthCallbackFailures(t *testing.T) {
	for name, query := range map[string]string{
		"no code":          "state={state}",
		"empty code":       "code=&state={state}",
		"duplicated code":  "code=SECRET-A&code=SECRET-B&state={state}",
		"duplicated error": "error=a&error=b&state={state}",
		"bad encoding":     "code=%zz&state={state}",
		"half bad code":    "code=SECRET-A&code=%zz&state={state}",
		"bad error":        "error=%zz&code=SECRET-A&state={state}",
		"bad description":  "code=SECRET-A&error_description=%zz&state={state}",
	} {
		t.Run(name, func(t *testing.T) {
			server := newOAuthServer(t, oauthOK)
			opened := fakeBrowser(t, func(b *oauthBrowser) {
				if status, body, _ := b.callback(query); status != 400 || strings.Contains(body, "SECRET") {
					t.Errorf("callback = %d %q", status, body)
				}
			})
			out := runOAuth(t, oauthProvider(server.URL)+oauthLogin)
			if !strings.HasPrefix(out, "oauth-callback\n") || strings.Contains(out, "SECRET") {
				t.Fatalf("output: %q", out)
			}
			if len(server.seen()) != 0 {
				t.Error("token endpoint was called")
			}
			oauthRefused(t, (*opened)[0].redirect.Host)
		})
	}
}

func TestOAuthProviderErrorIsUntrustedText(t *testing.T) {
	server := newOAuthServer(t, oauthOK)
	description := "<script>alert(\"x\")</script>&'\r\n\x1b[31m\u0085\u2028\u202e" + strings.Repeat("z", 2000)
	var page string
	fakeBrowser(t, func(b *oauthBrowser) {
		// The error wins over a code sent beside it.
		status, body, _ := b.callback("error=access_denied&code=SECRET-CODE&state={state}&error_description=" + url.QueryEscape(description))
		if status != 400 {
			t.Errorf("callback status %d", status)
		}
		page = body
	})
	out := runOAuth(t, oauthProvider(server.URL)+oauthLogin)
	code, message, _ := strings.Cut(strings.TrimSuffix(out, "\n"), "\n")
	if code != "oauth-callback" || !strings.Contains(message, "access_denied") {
		t.Fatalf("output: %q", out)
	}
	if len([]rune(message)) > 500 || strings.ContainsAny(message, "\r\n\x1b\u0085\u2028\u202e") {
		t.Errorf("message not bounded or not stripped: %q", message)
	}
	if strings.Contains(page, "<script>") || !strings.Contains(page, "&lt;script&gt;alert(&quot;x&quot;)&lt;/script&gt;&amp;&#39;") {
		t.Errorf("page not escaped: %q", page)
	}
	if len(page) > 2000 || strings.Contains(page, "SECRET") {
		t.Errorf("page not bounded: %q", page)
	}
	if len(server.seen()) != 0 {
		t.Error("token endpoint was called")
	}
}

func TestOAuthTimeoutWithIdleConnection(t *testing.T) {
	var idle net.Conn
	opened := fakeBrowser(t, func(b *oauthBrowser) {
		var err error
		if idle, err = net.Dial("tcp", b.redirect.Host); err != nil {
			t.Errorf("idle connection: %v", err)
		}
	})
	start := time.Now()
	out := runOAuth(t, oauthProvider("https://auth.example/token", "timeout-ms: 700")+oauthLogin)
	elapsed := time.Since(start)
	if !strings.HasPrefix(out, "oauth-timeout\n") {
		t.Fatalf("output: %q", out)
	}
	// The host drops an idle connection after ten seconds; the deadline
	// must not wait for that.
	if elapsed > 8*time.Second {
		t.Errorf("the idle connection extended the deadline: %v", elapsed)
	}
	if idle != nil {
		idle.Close()
	}
	oauthRefused(t, (*opened)[0].redirect.Host)
}

// Steady probes restart no clock: the deadline is for the whole wait.
func TestOAuthTimeoutUnderProbes(t *testing.T) {
	fakeBrowser(t, func(b *oauthBrowser) {
		client := &http.Client{Timeout: oauthWait, Transport: &http.Transport{DisableKeepAlives: true}}
		for stop := time.Now().Add(30 * time.Second); time.Now().Before(stop); {
			resp, err := client.Get("http://" + b.redirect.Host + "/favicon.ico")
			if err != nil {
				return // the listener closed
			}
			resp.Body.Close()
		}
		t.Error("probes kept the flow alive past its deadline")
	})
	out := runOAuth(t, oauthProvider("https://auth.example/token", "timeout-ms: 700")+oauthLogin)
	if !strings.HasPrefix(out, "oauth-timeout\n") {
		t.Fatalf("output: %q", out)
	}
}

func TestOAuthRedirectPortAndHost(t *testing.T) {
	free := func() (int, net.Listener) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return ln.Addr().(*net.TCPAddr).Port, ln
	}
	begin := `word go(provider: oauth.Provider) -> Unit
    let sign-in = oauth.begin(provider) try
    print(sign-in.redirect-uri)
    oauth.close(sign-in)
    oauth.close(sign-in)

go(provider) try
`
	port, busy := free()
	defer busy.Close()
	out := runOAuth(t, oauthProvider("https://auth.example/token", fmt.Sprintf("redirect-port: %d", port))+begin)
	u, err := url.Parse(strings.TrimSpace(out))
	if err != nil || u.Port() == strconv.Itoa(port) || u.Port() == "0" {
		t.Fatalf("busy port fallback: %q %v", out, err)
	}
	port, ln := free()
	ln.Close()
	out = runOAuth(t, oauthProvider("https://auth.example/token", fmt.Sprintf("redirect-port: %d", port), `redirect-host: "localhost"`, `redirect-path: "/cb"`)+begin)
	wantOutput(t, out, fmt.Sprintf("http://localhost:%d/cb\n", port))
}

func TestOAuthBindsLoopbackOnly(t *testing.T) {
	if goruntime.GOOS != "linux" {
		t.Skip("only Linux routes all of 127.0.0.0/8")
	}
	fakeBrowser(t, func(b *oauthBrowser) {
		// A wildcard bind would accept on 127.0.0.2 too.
		oauthRefused(t, "127.0.0.2:"+b.redirect.Port())
		b.callback("code=c&state={state}")
	})
	server := newOAuthServer(t, oauthOK)
	wantOutput(t, runOAuth(t, oauthProvider(server.URL)+oauthLogin), "signed-in 3600\n")
}

func TestOAuthRejectsUnsafeProviders(t *testing.T) {
	old := procOpenURL
	t.Cleanup(func() { procOpenURL = old })
	procOpenURL = func(pos zhexrt.Pos, raw string) zhexrt.Result[zhexrt.Unit] {
		t.Errorf("opened %s", raw)
		return zhexrt.Result[zhexrt.Unit]{}
	}
	good := map[string]string{"authorize-url": `"https://a.example/authorize"`, "token-url": `"https://a.example/token"`, "client-id": `"c"`, "timeout-ms": "300"}
	check := func(t *testing.T, field, value, code string) {
		t.Helper()
		args := []string{}
		for name, v := range good {
			if name != field {
				args = append(args, name+": "+v)
			}
		}
		args = append(args, field+": "+value)
		out := runOAuth(t, "use std/oauth\nlet provider = oauth.Provider("+strings.Join(args, ", ")+")\n"+oauthLogin)
		if !strings.HasPrefix(out, code+"\n") || strings.Contains(out, "SECRET") {
			t.Errorf("%s: %s: output %q, want %s", field, value, out, code)
		}
	}
	bad := []string{
		"http://a.example/x", "ftp://a.example/x", "a.example/x", "https:///x", "http://127.0.0.1.a.example/x",
		"http://localhost.a.example/x", "http://127.0.0.1@a.example/x", "http://a.example\\@127.0.0.1/x",
		"https://user:SECRET@a.example/x", "http://[::1].a.example/x", "http://127.0.0.1:x/x",
		"https://a.example/x#frag", "https://a.example/ x",
	}
	for _, raw := range bad {
		check(t, "authorize-url", strconv.Quote(raw), "oauth-callback")
		check(t, "token-url", strconv.Quote(raw), "oauth-token")
	}
	check(t, "authorize-url", `"https://a.example/x?prompt=1&state=fixed"`, "oauth-callback")
	check(t, "authorize-url", `"https://a.example/x?redirect%5Furi=https://evil.example"`, "oauth-callback")
	check(t, "redirect-host", `"0.0.0.0"`, "oauth-callback")
	check(t, "redirect-host", `"a.example"`, "oauth-callback")
	check(t, "redirect-path", `"cb"`, "oauth-callback")
	check(t, "redirect-path", `"/cb?x=1"`, "oauth-callback")
	check(t, "timeout-ms", "0", "oauth-callback")
	check(t, "client-id", `""`, "oauth-callback")
	for _, name := range []string{"response_type", "client_id", "redirect_uri", "scope", "resource", "state", "nonce", "code_challenge", "code_challenge_method", "code_verifier", "grant_type", "client_secret"} {
		check(t, "extra-authorize-params", `{"`+name+`": "SECRET"}`, "oauth-callback")
	}
	for _, name := range []string{"grant_type", "code", "refresh_token", "redirect_uri", "client_id", "code_verifier", "response_type", "state", "code_challenge", "resource"} {
		check(t, "extra-token-params", `{"`+name+`": "SECRET"}`, "oauth-token")
	}
}

func TestOAuthLoopbackAuthorizeURLs(t *testing.T) {
	old := procOpenURL
	t.Cleanup(func() { procOpenURL = old })
	var urls []string
	procOpenURL = func(pos zhexrt.Pos, raw string) zhexrt.Result[zhexrt.Unit] {
		urls = append(urls, raw)
		return zhexrt.Result[zhexrt.Unit]{Err: &zhexrt.Error{Pos: pos, Code: "process-open-url", Message: "stop"}}
	}
	raws := []string{"http://127.0.0.1:9/a", "HTTP://LocalHost/a", "http://[::1]:9/a?keep=1"}
	for _, raw := range raws {
		out := runOAuth(t, "use std/oauth\nlet provider = oauth.Provider("+strconv.Quote(raw)+", "+strconv.Quote(raw)+", \"c\")\n"+oauthLogin)
		wantOutput(t, out, "process-open-url\nstop\n")
	}
	for i, got := range urls {
		separator := "?"
		if strings.Contains(raws[i], "?") {
			separator = "&"
		}
		if !strings.HasPrefix(got, raws[i]+separator+"response_type=code&") {
			t.Errorf("authorize URL %q does not extend %q", got, raws[i])
		}
		// Unset scope and resource are not sent.
		if strings.Contains(got, "scope=") || strings.Contains(got, "resource=") {
			t.Errorf("unset params sent: %q", got)
		}
	}
}

// oauthExchange prints how a token failure classifies.
const oauthExchange = `word report(problem: Error) -> Unit
    print(error.code(problem))
    print(error.message(problem))
    print(oauth.needs-login(problem))
    print(oauth.is-retryable(problem))

word go(provider: oauth.Provider) -> Unit
    var failed = false
    let tokens = oauth.refresh(provider, "SECRET-OLD") catch problem
        report(problem)
        failed = true
        oauth.OAuthTokens("")
    if not failed
        show(tokens) try

word show(tokens: oauth.OAuthTokens) -> Unit
    print(tokens.access-token)
    print(tokens.refresh-token)
    print(tokens.id-token)
    print(tokens.expires-in)
    print(tokens.token-type)
    print(tokens.scope)
    print(json.encode(tokens.raw) try != "")

go(provider) try
`

func TestOAuthRefreshRotation(t *testing.T) {
	replies := []string{
		oauthTokenJSON(`"id_token":"SECRET-ID"`),
		`{"access_token":"A2","expires_in":"60"}`,
		`{"access_token":"A3","expires_in":1.5e99,"refresh_token":null}`,
	}
	n := 0
	server := newOAuthServer(t, func(url.Values) (int, string) {
		n++
		return 200, replies[n-1]
	})
	source := oauthProvider(server.URL, `scope: "a"`, `resource: "https://api.example"`, `extra-token-params: {"client_secret": "SECRET-CLIENT"}`) + oauthExchange
	wantOutput(t, runOAuth(t, source), "SECRET-ACCESS\nSECRET-REFRESH\nSECRET-ID\n3600\nBearer\na b\ntrue\n")
	wantOutput(t, runOAuth(t, source), "A2\nSECRET-OLD\n\n60\n\n\ntrue\n")
	wantOutput(t, runOAuth(t, source), "A3\nSECRET-OLD\n\n0\n\n\ntrue\n")
	form := server.seen()[0]
	for name, want := range map[string]string{"grant_type": "refresh_token", "refresh_token": "SECRET-OLD", "client_id": "client one", "client_secret": "SECRET-CLIENT", "resource": "https://api.example"} {
		if got := form.Get(name); got != want {
			t.Errorf("refresh %s = %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"scope", "code", "redirect_uri", "code_verifier"} {
		if form.Has(name) {
			t.Errorf("refresh sends %s", name)
		}
	}
}

func TestOAuthTokenFailures(t *testing.T) {
	var trapped int
	trap := newOAuthServer(t, func(url.Values) (int, string) { trapped++; return 200, oauthTokenJSON() })
	const leak = `"error_description":"SECRET-BODY","hint":"SECRET-BODY"`
	for _, tc := range []struct {
		name, body            string
		status                int
		needsLogin, retryable bool
	}{
		{"invalid grant", `{"error":"invalid_grant",` + leak + `}`, 400, true, false},
		{"invalid grant on 200", `{"error":"invalid_grant",` + leak + `}`, 200, true, false},
		{"invalid client", `{"error":"invalid_client",` + leak + `}`, 401, false, false},
		{"unknown error code", `{"error":"SECRET-CODE",` + leak + `}`, 400, false, false},
		{"server error", `SECRET-BODY`, 500, false, true},
		{"bad gateway", `<html>SECRET-BODY</html>`, 502, false, true},
		{"rate limited", `{}`, 429, false, true},
		{"temporarily unavailable", `{"error":"temporarily_unavailable"}`, 400, false, true},
		{"not json", `SECRET-BODY`, 200, false, false},
		{"duplicate key", `{"SECRET-BODY":1,"SECRET-BODY":2}`, 200, false, false},
		{"not an object", `["SECRET-BODY"]`, 200, false, false},
		{"no access token", `{"refresh_token":"SECRET-BODY"}`, 200, false, false},
		{"empty access token", `{"access_token":""}`, 200, false, false},
		{"access token type", `{"access_token":["SECRET-BODY"]}`, 200, false, false},
		{"refresh token type", `{"access_token":"a","refresh_token":["SECRET-BODY"]}`, 200, false, false},
		{"redirect", trap.URL, 307, false, false},
		{"refused with a token", oauthTokenJSON(), 400, false, false},
		{"oversized", `{"access_token":"` + strings.Repeat("S", 2<<20) + `"}`, 200, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newOAuthServer(t, func(url.Values) (int, string) { return tc.status, tc.body })
			source := strings.Replace(oauthExchange, "print(oauth.is-retryable(problem))", "print(oauth.is-retryable(problem))\n    print(error.detail(problem, \"reason\"))", 1)
			out := runOAuth(t, oauthProvider(server.URL)+source)
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			if len(lines) != 5 {
				t.Fatalf("output: %.300q", out)
			}
			want := []string{"oauth-token", lines[1], strconv.FormatBool(tc.needsLogin), strconv.FormatBool(tc.retryable), ""}
			if tc.needsLogin {
				want[4] = "invalid-grant"
			} else if tc.retryable {
				want[4] = "retryable"
			}
			if !slices.Equal(lines, want) || strings.Contains(out, "SECRET") {
				t.Fatalf("output: %.300q, want %q", out, want)
			}
		})
	}
	if trapped != 0 {
		t.Error("the token request followed a redirect")
	}
}

// Transport failures pass through as net-request and classify as retryable.
func TestOAuthTransportFailure(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	server.Close()
	out := runOAuth(t, oauthProvider(server.URL)+oauthExchange)
	lines := strings.Split(out, "\n")
	if lines[0] != "net-request" || lines[2] != "false" || lines[3] != "true" {
		t.Fatalf("output: %q", out)
	}
}

func oauthJWT(claims string) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"RS256"}`)) + "." + enc([]byte(claims)) + ".c2ln"
}

func TestOAuthJWTPayload(t *testing.T) {
	enc := base64.RawURLEncoding.EncodeToString
	out := runOAuth(t, `use std/oauth
print(json.encode(oauth.jwt-payload(`+strconv.Quote(oauthJWT(`{"sub":"u1","n":7}`))+`) try) try)
`)
	wantOutput(t, out, "{\"sub\":\"u1\",\"n\":7}\n")
	for _, token := range []string{
		"", "SECRET", "a.b", "h." + enc([]byte(`{"a":1}`)) + ".s.extra.more", "h.!SECRET!.s", "h..s",
		"h." + enc([]byte("SECRET")) + ".s", "h." + enc([]byte(`["SECRET"]`)) + ".s", "h." + enc([]byte{0xff, 0xfe}) + ".s",
		"h." + enc([]byte(`{"SECRET":1,"SECRET":2}`)) + ".s",
	} {
		out := runOAuth(t, `use std/oauth
let claims = oauth.jwt-payload(`+strconv.Quote(token)+`) catch problem
    print(error.code(problem))
    print(error.message(problem))
    Json.Null
`)
		if !strings.HasPrefix(out, "oauth-claims\n") || strings.Contains(out, "SECRET") {
			t.Errorf("%q: output %q", token, out)
		}
	}
}

func TestOAuthCheckClaims(t *testing.T) {
	now := time.Now().Unix()
	future := now + 3600
	full := func(extra map[string]any) string {
		claims := map[string]any{"iss": "https://i.example", "aud": "me", "exp": future, "nonce": "n1", "sub": "u1"}
		for name, value := range extra {
			if value == nil {
				delete(claims, name)
			} else {
				claims[name] = value
			}
		}
		data, _ := json.Marshal(claims)
		return string(data)
	}
	const all = `oauth.ClaimChecks(issuer: "https://i.example", audience: "me", nonce: "n1", subject: "u1")`
	for _, tc := range []struct {
		name, claims, checks, failed string
	}{
		{"all match", full(nil), all, ""},
		{"audience array of one", full(map[string]any{"aud": []string{"me"}}), all, ""},
		{"audience array", full(map[string]any{"aud": []string{"x", "me"}, "azp": "me"}), all, ""},
		{"audience array without azp", full(map[string]any{"aud": []string{"x", "me"}}), all, "azp"},
		{"audience array for another party", full(map[string]any{"aud": []string{"x", "me"}, "azp": "x"}), all, "azp"},
		{"another authorized party", full(map[string]any{"azp": "x"}), all, "azp"},
		{"authorized party not text", full(map[string]any{"azp": 1}), all, "azp"},
		{"authorized party unchecked", full(map[string]any{"azp": "x"}), "oauth.ClaimChecks()", ""},
		{"unchecked claims", full(map[string]any{"iss": nil, "aud": nil, "nonce": nil, "sub": nil}), "oauth.ClaimChecks()", ""},
		{"expired within skew", full(map[string]any{"exp": now - 30}), "oauth.ClaimChecks(skew-seconds: 3600)", ""},
		{"expired", full(map[string]any{"exp": now - 120}), all, "exp"},
		{"expired without skew", full(map[string]any{"exp": now}), "oauth.ClaimChecks(skew-seconds: 0)", "exp"},
		{"no exp", full(map[string]any{"exp": nil}), "oauth.ClaimChecks()", "exp"},
		{"exp string", full(map[string]any{"exp": strconv.FormatInt(future, 10)}), all, "exp"},
		{"exp fraction", `{"exp":99999999999.5}`, "oauth.ClaimChecks()", "exp"},
		{"exp exponent", `{"exp":1e400}`, "oauth.ClaimChecks()", "exp"},
		{"exp negative", `{"exp":-1}`, "oauth.ClaimChecks()", "exp"},
		{"exp too wide", `{"exp":1000000000000}`, "oauth.ClaimChecks()", "exp"},
		{"exp past Int", `{"exp":999999999999999999999999999999999999999999}`, "oauth.ClaimChecks()", "exp"},
		{"negative skew", full(nil), "oauth.ClaimChecks(skew-seconds: -1)", "skew"},
		{"issuer", full(map[string]any{"iss": "https://evil.example"}), all, "iss"},
		{"issuer missing", full(map[string]any{"iss": nil}), all, "iss"},
		{"audience", full(map[string]any{"aud": "other"}), all, "aud"},
		{"audience array miss", full(map[string]any{"aud": []string{"x"}}), all, "aud"},
		{"audience array of non-strings", full(map[string]any{"aud": []any{"me", 1}}), all, "aud"},
		{"audience number", full(map[string]any{"aud": 1}), all, "aud"},
		{"nonce", full(map[string]any{"nonce": "n2"}), all, "nonce"},
		{"nonce missing", full(map[string]any{"nonce": nil}), all, "nonce"},
		{"subject", full(map[string]any{"sub": "u2"}), all, "sub"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := runOAuth(t, `use std/oauth
word go() -> Unit
    let claims = oauth.jwt-payload(`+strconv.Quote(oauthJWT(tc.claims))+`) try
    var failed = false
    let checked = oauth.check-claims(claims, `+tc.checks+`) catch problem
        print(error.code(problem) + " " + error.message(problem))
        failed = true
    if not failed
        print("ok")
go() try
`)
			want := "ok\n"
			if tc.failed != "" {
				want = "oauth-claims oauth: claim check failed: " + tc.failed + "\n"
			}
			wantOutput(t, out, want)
		})
	}
}

func TestOAuthLoginChecksNonce(t *testing.T) {
	for _, matching := range []bool{true, false} {
		nonce := make(chan string, 1)
		server := newOAuthServer(t, func(url.Values) (int, string) {
			value := <-nonce
			return 200, oauthTokenJSON(`"id_token":"` + oauthJWT(`{"nonce":"`+value+`"}`) + `"`)
		})
		t.Run(strconv.FormatBool(matching), func(t *testing.T) {
			fakeBrowser(t, func(b *oauthBrowser) {
				if matching {
					nonce <- b.opened.Query().Get("nonce")
				} else {
					nonce <- "replayed"
				}
				b.callback("code=c&state={state}")
			})
			out := runOAuth(t, oauthProvider(server.URL)+oauthLogin)
			if matching {
				wantOutput(t, out, "signed-in 3600\n")
			} else {
				wantOutput(t, out, "oauth-claims\noauth: claim check failed: nonce\n")
			}
		})
	}
}

// oauthCancelled runs source until ready fires, cancels, and returns stdout.
func oauthCancelled(t *testing.T, source string, ready <-chan struct{}) string {
	t.Helper()
	cancel := zhexrt.NewCancel()
	out, done := startCancellableRun(t, source, strings.NewReader(""), cancel, RunOptions{})
	select {
	case <-ready:
	case <-time.After(oauthWait):
		t.Fatal("the program never reached the blocking call")
	}
	cancel.Signal()
	if err := waitRun(t, done); err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if cancel.Pending() {
		t.Error("the cancellation was not consumed")
	}
	return out.String()
}

const oauthCancelReport = `word go(provider: oauth.Provider) -> Unit
    var failed = false
    let tokens = oauth.login(provider) catch problem
        print(error.code(problem))
        print(error.operation(problem))
        failed = true
        oauth.OAuthTokens("")
    if not failed
        print("signed-in")

go(provider)
`

func TestOAuthCancelledWhileWaiting(t *testing.T) {
	ready := make(chan struct{})
	opened := fakeBrowser(t, func(b *oauthBrowser) {
		// A served 404 proves the accept loop is running.
		b.get("GET", "/favicon.ico")
		close(ready)
	})
	out := oauthCancelled(t, oauthProvider("https://auth.example/token")+oauthCancelReport, ready)
	wantOutput(t, out, "cancelled\nnet.accept\n")
	oauthRefused(t, (*opened)[0].redirect.Host)
}

func TestOAuthCancelledDuringExchange(t *testing.T) {
	ready := make(chan struct{})
	release := make(chan struct{})
	server := newOAuthServer(t, func(url.Values) (int, string) {
		close(ready)
		<-release
		return 200, oauthTokenJSON()
	})
	t.Cleanup(func() { close(release) })
	opened := fakeBrowser(t, func(b *oauthBrowser) { b.callback("code=c&state={state}") })
	out := oauthCancelled(t, oauthProvider(server.URL)+oauthCancelReport, ready)
	wantOutput(t, out, "cancelled\nnet.fetch\n")
	oauthRefused(t, (*opened)[0].redirect.Host)
}

func TestStdOAuthModuleInventory(t *testing.T) {
	ms, ok := StdModule("oauth")
	if !ok {
		t.Fatal("std/oauth missing")
	}
	parsed, err := parse(ms.Path, ms.Source)
	if err != nil {
		t.Fatal(err)
	}
	var public []string
	for _, w := range parsed.words {
		if !strings.HasPrefix(w.name, "_") {
			public = append(public, w.name)
		}
	}
	slices.Sort(public)
	want := []string{"begin", "check-claims", "close", "code-challenge", "exchange-code", "is-retryable", "jwt-payload", "login", "needs-login", "open", "random-token", "refresh", "wait-callback"}
	if !slices.Equal(public, want) {
		t.Fatalf("public words = %q, want %q", public, want)
	}
	formatted, err := Format(ms.Path, ms.Source)
	if err != nil || formatted != ms.Source {
		t.Fatalf("std/oauth is not formatted: %v", err)
	}
}

func TestStdOAuthDocs(t *testing.T) {
	if failures := RunDoctests("main.zhex", "use std/oauth\n", strings.NewReader(""), &strings.Builder{}, nil); len(failures) != 0 {
		t.Fatalf("std/oauth doctests failed: %q", doctestTexts(failures))
	}
	ms, _ := StdModule("oauth")
	doc, gaps, err := DocMarkdown("std/oauth.zhex", ms.Source, nil)
	if err != nil || len(gaps) != 0 {
		t.Fatalf("doc: %v, gaps %q", err, gaps)
	}
	if !strings.Contains(doc, "does not verify") {
		t.Error("jwt-payload docs must say signatures are not verified")
	}
}

// Another parameter the provider encodes badly does not fail the callback,
// and is left out of params.
func TestOAuthOtherParamsMayBeBadlyEncoded(t *testing.T) {
	fakeBrowser(t, func(b *oauthBrowser) {
		b.callback("code=good&state={state}&session=%zz&%zz=1&iss=https%3A%2F%2Fi.example")
	})
	out := runOAuth(t, oauthProvider("https://auth.example/token")+`word go(provider: oauth.Provider) -> Unit
    let sign-in = oauth.begin(provider) try
    defer oauth.close(sign-in)
    oauth.open(sign-in) try
    let callback = oauth.wait-callback(sign-in) try
    print(callback.code)
    print(text.join(map.keys(callback.params), " "))
    match callback.params["iss"]
        case Option.Some(value)
            print(value)
        case Option.None
            print("none")

go(provider) try
`)
	wantOutput(t, out, "good\ncode state iss\nhttps://i.example\n")
}

func TestOAuthRetryableTransport(t *testing.T) {
	untrusted := httptest.NewTLSServer(http.NotFoundHandler())
	defer untrusted.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	for _, tc := range []struct {
		name, url, timeout, reason string
		retryable                  bool
	}{
		{"refused", closed.URL, "30_000", "refused", true},
		{"tls", untrusted.URL, "30_000", "tls", false},
		{"invalid url", "https://a.example:99999/t", "30_000", "invalid-url", false},
		{"invalid argument", "https://a.example/t", "0", "invalid-argument", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := runOAuth(t, oauthProvider(tc.url)+`let t = oauth.refresh(provider, "r", `+tc.timeout+`) catch problem
    print(error.code(problem) + " " + error.detail(problem, "reason"))
    print(oauth.is-retryable(problem))
    oauth.OAuthTokens("")
`)
			wantOutput(t, out, "net-request "+tc.reason+"\n"+strconv.FormatBool(tc.retryable)+"\n")
		})
	}
	var buffer bytes.Buffer
	// console.exit ends the program before the failed fetch needs a value.
	err := Run("test.zhex", `use std/oauth
let empty: Map<String, List<String>> = {"bad name": ["v"]}
let r = net.fetch("GET", "https://a.example/", empty, bytes.empty()) catch problem
    print(error.detail(problem, "reason"))
    print(oauth.is-retryable(problem))
    console.exit(0)
`, strings.NewReader(""), &buffer)
	if err == nil || !strings.Contains(err.Error(), "exit status 0") {
		t.Fatalf("run: %v", err)
	}
	wantOutput(t, buffer.String(), "invalid-header\nfalse\n")
}

// Go's proxy bypass knows only lowercase "localhost", so a loopback token
// URL must reach the seam in that form. The proxy settings are read once
// per process, hence the child.
func TestOAuthLoopbackSkipsProxy(t *testing.T) {
	if target := os.Getenv("ZHEX_OAUTH_PROXY_CHILD"); target != "" {
		wantOutput(t, runOAuth(t, oauthProvider(target)+oauthExchange), os.Getenv("ZHEX_OAUTH_PROXY_WANT"))
		return
	}
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Add(1)
		w.WriteHeader(502)
	}))
	defer proxy.Close()
	for _, tc := range []struct{ name, listen, host string }{
		{"mixed case", "127.0.0.1:0", "LocalHost"},
		{"upper case", "127.0.0.1:0", "LOCALHOST"},
		{"ipv4", "127.0.0.1:0", "127.0.0.1"},
		{"ipv6", "[::1]:0", "[::1]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ln, err := net.Listen("tcp", tc.listen)
			if err != nil {
				t.Skipf("no %s: %v", tc.listen, err)
			}
			server := &httptest.Server{Listener: ln, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, `{"access_token":"A"}`)
			})}}
			server.Start()
			defer server.Close()
			target := fmt.Sprintf("HTTP://%s:%d/Token?Case=Kept", tc.host, ln.Addr().(*net.TCPAddr).Port)
			cmd := exec.Command(os.Args[0], "-test.run=^TestOAuthLoopbackSkipsProxy$", "-test.v")
			cmd.Env = append(os.Environ(), "ZHEX_OAUTH_PROXY_CHILD="+target, "ZHEX_OAUTH_PROXY_WANT=A\nSECRET-OLD\n\n0\n\n\ntrue\n",
				"HTTP_PROXY="+proxy.URL, "http_proxy="+proxy.URL, "NO_PROXY=", "no_proxy=", "REQUEST_METHOD=")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("child: %v\n%s", err, out)
			}
		})
	}
	if n := proxied.Load(); n != 0 {
		t.Errorf("%d token requests went through the proxy", n)
	}
}

// A response that succeeded must not lose its tokens over a field nobody
// needs; a token that is not a bearer token is refused at sign-in only.
func TestOAuthTokenFieldTypes(t *testing.T) {
	const exchange = `word go(provider: oauth.Provider) -> Unit
    var failed = false
    let tokens = oauth.exchange-code(provider, "c", "http://127.0.0.1:1/cb", "v") catch problem
        print(error.code(problem) + " " + error.message(problem))
        failed = true
        oauth.OAuthTokens("")
    if not failed
        print(tokens.refresh-token + "|" + tokens.token-type + "|" + tokens.scope)

go(provider)
`
	const refused = "oauth-token oauth: token request failed: the token type is not Bearer\n"
	for _, tc := range []struct{ name, fields, exchanged, refreshed string }{
		{"scope array", `,"scope":["a"]`, "R||\n", "R||\n"},
		{"scope number", `,"scope":7`, "R||\n", "R||\n"},
		{"type number", `,"token_type":7`, "R||\n", "R||\n"},
		{"type null", `,"token_type":null`, "R||\n", "R||\n"},
		{"bearer any case", `,"token_type":"bEARER"`, "R|bEARER|\n", "R|bEARER|\n"},
		{"other type", `,"token_type":"SECRET-TYPE"`, refused, "R|SECRET-TYPE|\n"},
		{"empty type", `,"token_type":""`, refused, "R||\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := newOAuthServer(t, func(url.Values) (int, string) {
				return 200, `{"access_token":"A","refresh_token":"R"` + tc.fields + `}`
			})
			wantOutput(t, runOAuth(t, oauthProvider(server.URL)+exchange), tc.exchanged)
			refresh := strings.Replace(exchange, `oauth.exchange-code(provider, "c", "http://127.0.0.1:1/cb", "v")`, `oauth.refresh(provider, "old")`, 1)
			wantOutput(t, runOAuth(t, oauthProvider(server.URL)+refresh), tc.refreshed)
		})
	}
}

// refresh and exchange-code check the URL themselves; begin is not the gate.
func TestOAuthDirectCallsCheckTheTokenURL(t *testing.T) {
	for _, call := range []string{`oauth.refresh(provider, "SECRET")`, `oauth.exchange-code(provider, "SECRET", "http://127.0.0.1:1/cb", "SECRET")`} {
		out := runOAuth(t, oauthProvider("http://a.example.invalid/token")+`let t = `+call+` catch problem
    print(error.code(problem) + " " + error.message(problem))
    oauth.OAuthTokens("")
`)
		wantOutput(t, out, "oauth-token oauth: token-url must be https, or http on a loopback host\n")
	}
}

func TestOAuthWaitCallbackClosesTheListener(t *testing.T) {
	var redirect atomic.Value
	refused := make(chan bool, 1)
	server := newOAuthServer(t, func(url.Values) (int, string) {
		conn, err := net.DialTimeout("tcp", redirect.Load().(string), 5*time.Second)
		if err == nil {
			conn.Close()
		}
		refused <- err != nil
		return 200, oauthTokenJSON()
	})
	fakeBrowser(t, func(b *oauthBrowser) {
		redirect.Store(b.redirect.Host)
		b.callback("code=c&state={state}")
	})
	out := runOAuth(t, oauthProvider(server.URL)+`word go(provider: oauth.Provider) -> Unit
    let sign-in = oauth.begin(provider) try
    oauth.open(sign-in) try
    let callback = oauth.wait-callback(sign-in) try
    let tokens = oauth.exchange-code(provider, callback.code, sign-in.redirect-uri, sign-in.verifier) try
    print("done")

go(provider) try
`)
	wantOutput(t, out, "done\n")
	if !<-refused {
		t.Error("wait-callback left the listener open")
	}
}

// oauthInside is a copy of std/oauth with test words appended, which reach
// its private words.
func oauthInside(t *testing.T, words, program string) (string, func(string) (ModuleSource, bool)) {
	t.Helper()
	ms, ok := StdModule("oauth")
	if !ok {
		t.Fatal("std/oauth missing")
	}
	module := ModuleSource{Path: "inside.zhex", Source: ms.Source + "\n" + words}
	return "use inside\n" + program, func(name string) (ModuleSource, bool) { return module, name == "inside" }
}

// A clock stepped backwards must not stretch the wait.
func TestOAuthClockClamp(t *testing.T) {
	source, resolve := oauthInside(t, `word left-for(limit: Int, elapsed: Int) -> Int
    _remaining(limit, elapsed)
`, `print(inside.left-for(1000, -600_000))
print(inside.left-for(1000, 400))
`)
	var out bytes.Buffer
	if err := RunWithModules("test.zhex", source, strings.NewReader(""), &out, nil, nil, resolve); err != nil {
		t.Fatal(err)
	}
	wantOutput(t, out.String(), "1000\n600\n")
}

// The page write consumes a pending cancellation, so it has to pass it on.
func TestOAuthReplyPassesCancellation(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	source, resolve := oauthInside(t, `word answer(exchange: http.ServerExchange) -> Result<Unit, Error>
    ok(_reply(exchange, 404, "Not found.") try)
`, `use std/http

word go(gate: String) -> Unit
    let listener = http.listen("127.0.0.1", 0) try
    defer http.close(listener)
    print("PORT " + int.to-string(http.port(listener)))
    let picked = http.accept(listener, 60_000) try
    match picked
        case Option.Some(exchange)
            print("accepted")
            while not file.exists(gate)
                print("")
                duration.sleep(duration.from-milliseconds(0))
            var failed = false
            let sent = inside.answer(exchange) catch problem
                print(error.code(problem))
                failed = true
            if not failed
                print("sent")
        case Option.None
            print("none")

go(console.arg(0) try) try
`)
	source = strings.Replace(source, `                print("")
                duration.sleep(duration.from-milliseconds(0))
`, `                console.write("")
`, 1)
	cancel := zhexrt.NewCancel()
	out := &safeBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- RunWithModulesOptions("test.zhex", source, strings.NewReader(""), out, RunOptions{Cancel: cancel, Args: []string{gate}}, resolve)
	}()
	waitFor := func(want string) {
		for deadline := time.Now().Add(oauthWait); !strings.Contains(out.String(), want); time.Sleep(5 * time.Millisecond) {
			select {
			case err := <-done:
				t.Fatalf("ended early: %v %q", err, out.String())
			default:
			}
			if time.Now().After(deadline) {
				t.Fatalf("no %q in %q", want, out.String())
			}
		}
	}
	waitFor("PORT ")
	port := strings.TrimSpace(strings.TrimPrefix(out.String(), "PORT "))
	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	io.WriteString(conn, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	waitFor("accepted")
	// The program waits on the gate file, which nothing interrupts, so the
	// signal is pending when the reply is written.
	cancel.Signal()
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := waitRun(t, done); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "accepted\ncancelled\n") {
		t.Fatalf("output: %q", out.String())
	}
}

// RFC 9207 (#354): with an issuer set, a callback from another one fails
// before its code or its error is used, and shows none of its text.
func TestOAuthCallbackIssuer(t *testing.T) {
	const issuer = `issuer: "https://i.example"`
	const required = "require-issuer: true"
	const right = "&iss=https%3A%2F%2Fi.example"
	for _, c := range []struct {
		name, query string
		fields      []string
		refused     bool
	}{
		{"matching", "code=good&state={state}" + right, []string{issuer, required}, false},
		{"absent, not required", "code=good&state={state}", []string{issuer}, false},
		{"no issuer set", "code=good&state={state}&iss=https%3A%2F%2Fother.example", nil, false},
		{"absent, required", "code=good&state={state}", []string{issuer, required}, true},
		{"another", "code=good&state={state}&iss=https%3A%2F%2Fevil.example", []string{issuer}, true},
		{"trailing slash", "code=good&state={state}" + right + "%2F", []string{issuer}, true},
		{"empty", "code=good&state={state}&iss=", []string{issuer}, true},
		{"repeated", "code=good&state={state}" + right + right, []string{issuer}, true},
		{"undecodable", "code=good&state={state}&iss=%zz", []string{issuer}, true},
		{"error from another", "error=SECRET-E&error_description=SECRET-D&state={state}&iss=https%3A%2F%2Fevil.example", []string{issuer}, true},
		{"error, absent, required", "error=SECRET-E&error_description=SECRET-D&state={state}", []string{issuer, required}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			server := newOAuthServer(t, oauthOK)
			var status atomic.Int32
			var page atomic.Value
			fakeBrowser(t, func(b *oauthBrowser) {
				code, body, _ := b.callback(c.query)
				status.Store(int32(code))
				page.Store(body)
			})
			out := runOAuth(t, oauthProvider(server.URL, c.fields...)+oauthLogin)
			if !c.refused {
				wantOutput(t, out, "signed-in 3600\n")
				return
			}
			wantOutput(t, out, "oauth-callback\noauth: the callback is not from the expected issuer\n")
			shown, _ := page.Load().(string)
			if status.Load() != 400 || strings.Contains(shown, "SECRET") || strings.Contains(shown, "evil") {
				t.Errorf("page = %d %q", status.Load(), shown)
			}
			if len(server.seen()) != 0 {
				t.Error("the code was exchanged")
			}
		})
	}
}

func TestOAuthRequireIssuerNeedsAnIssuer(t *testing.T) {
	server := newOAuthServer(t, oauthOK)
	fakeBrowser(t, nil)
	out := runOAuth(t, oauthProvider(server.URL, "require-issuer: true")+oauthLogin)
	wantOutput(t, out, "oauth-callback\noauth: require-issuer needs issuer\n")
}
