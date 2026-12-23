package native

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"
)

// The std/oauth native gate (#339): one program, one build. A compiled
// program runs the real platform opener, so a stand-in first on PATH hands
// the URL to the test, which plays the browser.
func TestNativeOAuthFlow(t *testing.T) {
	requireGo(t)
	if goruntime.GOOS != "linux" && goruntime.GOOS != "darwin" {
		t.Skip("the stand-in opener is a shell script")
	}
	dir := t.TempDir()
	opened := filepath.Join(dir, "url")
	script := "#!/bin/sh\nprintf '%s' \"$1\" > \"$ZHEX_OAUTH_URL.part\" && mv \"$ZHEX_OAUTH_URL.part\" \"$ZHEX_OAUTH_URL\"\n"
	for _, name := range []string{"xdg-open", "open"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	nonce := make(chan string, 1)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls > 1 {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"invalid_grant"}`)
			return
		}
		claims := fmt.Sprintf(`{"nonce":%q,"aud":["native"],"exp":99999999999}`, <-nonce)
		enc := base64.RawURLEncoding.EncodeToString
		fmt.Fprintf(w, `{"access_token":"a","refresh_token":"r","expires_in":60,"id_token":"%s.%s.c2ln"}`, enc([]byte("{}")), enc([]byte(claims)))
	}))
	defer server.Close()

	binary := compileAndBuild(t, "std-oauth", fmt.Sprintf(`use std/oauth
word go(provider: oauth.Provider) -> Unit
    let tokens = oauth.login(provider) try
    print(tokens.expires-in)
    let claims = oauth.jwt-payload(tokens.id-token) try
    oauth.check-claims(claims, oauth.ClaimChecks(audience: "native")) try
    print("claims ok")
    let next = oauth.refresh(provider, tokens.refresh-token) catch problem
        print(error.code(problem))
        print(error.message(problem))
        print(oauth.needs-login(problem))
        tokens
    print(oauth.code-challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"))

go(oauth.Provider(authorize-url: "https://auth.example/authorize?audience=x", token-url: %q, client-id: "native", timeout-ms: 60_000)) try
`, server.URL+"/token"))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ZHEX_OAUTH_URL", opened)
	p := startNativeCancelProc(t, binary)

	var raw []byte
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var err error
		if raw, err = os.ReadFile(opened); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no URL was opened\n%s\n%s", p.out.String(), p.diag.String())
		}
	}
	authorize, err := url.Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	query := authorize.Query()
	nonce <- query.Get("nonce")
	client := &http.Client{Timeout: 60 * time.Second}
	redirect := query.Get("redirect_uri")
	// The callback closes the listener, so the probe goes first.
	probe, err := client.Get(strings.TrimSuffix(redirect, "/auth/callback") + "/favicon.ico")
	if err != nil || probe.StatusCode != 404 {
		t.Fatalf("probe: %v %v", probe, err)
	}
	probe.Body.Close()
	resp, err := client.Get(redirect + "?code=c&state=" + url.QueryEscape(query.Get("state")))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("callback: %v %v\n%s", resp, err, p.diag.String())
	}
	resp.Body.Close()
	if err := p.waitExit(60 * time.Second); err != nil {
		t.Fatalf("exit: %v\n%s", err, p.diag.String())
	}
	want := "60\nclaims ok\noauth-token\noauth: sign in again, the token request failed (status 400): invalid_grant\ntrue\nE9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM\n"
	if got := p.out.String(); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}
