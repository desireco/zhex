package lang

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

// #339 acceptance 2: a custom provider and its private token store built on
// std/oauth alone, in testdata/oauth_provider.zhex.
func TestOAuthCustomProviderExample(t *testing.T) {
	source, err := os.ReadFile("testdata/oauth_provider.zhex")
	if err != nil {
		t.Fatal(err)
	}
	if formatted, err := Format("oauth_provider.zhex", string(source)); err != nil || formatted != string(source) {
		t.Fatalf("the example is not formatted: %v\n%s", err, formatted)
	}
	n := 0
	server := newOAuthServer(t, func(url.Values) (int, string) {
		n++
		return 200, `{"access_token":"SECRET-ACCESS","refresh_token":"SECRET-R` + string(rune('0'+n)) + `"}`
	})
	opened := fakeBrowser(t, func(b *oauthBrowser) {
		b.callback("code=c&state={state}&client_id=issued-42")
	})
	store := filepath.Join(t.TempDir(), "store")
	run := func(command, want string) map[string]string {
		var out bytes.Buffer
		args := []string{server.URL, store, command}
		if err := RunWithArgs("oauth_provider.zhex", string(source), strings.NewReader(""), &out, nil, args); err != nil {
			t.Fatalf("%s: %v\n%s", command, err, out.String())
		}
		oauthVisits.Wait()
		wantOutput(t, out.String(), want)
		data, err := os.ReadFile(filepath.Join(store, "auth.json"))
		if err != nil {
			t.Fatal(err)
		}
		var saved map[string]string
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		if goruntime.GOOS != "windows" {
			for path, mode := range map[string]os.FileMode{store: 0o700, filepath.Join(store, "auth.json"): 0o600, filepath.Join(store, "auth.lock"): 0o600} {
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != mode {
					t.Errorf("%s: %v %v, want %o", path, info.Mode(), err, mode)
				}
			}
		}
		return saved
	}
	saved := run("login", "signed in\n")
	if saved["client_id"] != "issued-42" || saved["refresh_token"] != "SECRET-R1" {
		t.Fatalf("saved after login: %v", saved)
	}
	query := (*opened)[0].opened.Query()
	if query.Get("client_id") != "dynamic_agent_client" || !strings.HasPrefix(query.Get("ext_agent_host_id"), "urn:uuid:") {
		t.Errorf("authorize query: %v", query)
	}
	if saved = run("refresh", "refreshed\n"); saved["refresh_token"] != "SECRET-R2" {
		t.Fatalf("saved after refresh: %v", saved)
	}
	forms := server.seen()
	if forms[0].Get("client_id") != "issued-42" || forms[1].Get("client_id") != "issued-42" || forms[1].Get("refresh_token") != "SECRET-R1" {
		t.Errorf("token forms: %v", forms)
	}
}
