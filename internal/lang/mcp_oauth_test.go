package lang

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// std/mcp with std/oauth (#354): a 401 challenge, discovery, a sign-in
// through the process opener seam against a fake authorization server, and
// an authorized call. Everything is on loopback.

// mcpDocExample is the sign-in program of the MCP page, so the page cannot
// drift from what runs here.
func mcpDocExample(t *testing.T) string {
	t.Helper()
	page, err := os.ReadFile("../../site/src/content/docs/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range regexp.MustCompile("(?s)```zhex\n(.*?)```").FindAllStringSubmatch(string(page), -1) {
		if strings.Contains(block[1], "mcp.oauth-provider") {
			return block[1]
		}
	}
	t.Fatal("the MCP page has no sign-in example")
	return ""
}

func TestMCPSignInAndCall(t *testing.T) {
	for _, c := range []struct {
		name, issuer string
		exchanges    int32
		want         string
	}{
		{"signed in", "", 1, "signed in\nzhex-test-server\n"},
		{"another issuer", "https://evil.example.com", 0, "mcp-auth the sign-in came from another issuer\n"},
		{"issuer left out", "-", 0, "mcp-auth the sign-in did not name its issuer\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var exchanges atomic.Int32
			var resource atomic.Value
			var as *httptest.Server
			as = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/.well-known/oauth-authorization-server":
					mcpJSON(w, 200, `{"issuer":"`+as.URL+`","authorization_endpoint":"`+as.URL+`/authorize","token_endpoint":"`+as.URL+`/token","code_challenge_methods_supported":["S256"],"authorization_response_iss_parameter_supported":true}`)
				case "/token":
					body, _ := io.ReadAll(r.Body)
					form, _ := url.ParseQuery(string(body))
					if form.Get("code") != "the-code" || form.Get("client_id") != "my-client" || form.Get("code_verifier") == "" {
						t.Errorf("token request: %q", body)
					}
					exchanges.Add(1)
					resource.Store(form.Get("resource"))
					mcpJSON(w, 200, oauthTokenJSON())
				default:
					w.WriteHeader(404)
				}
			}))
			t.Cleanup(as.Close)
			fakeBrowser(t, func(b *oauthBrowser) {
				query := "code=the-code&state={state}"
				switch c.issuer {
				case "":
					query += "&iss=" + url.QueryEscape(as.URL)
				case "-":
				default:
					query += "&iss=" + url.QueryEscape(c.issuer)
				}
				b.callback(query)
			})
			// The server accepts exactly the token the exchange returns.
			s := startMCPHTTP(t, "MCP_TOKEN", "SECRET-ACCESS", "MCP_AUTH_SERVER", as.URL)
			source := strings.Replace(mcpDocExample(t), `"https://mcp.example.com/mcp"`, strconv.Quote(s.url), 1)
			run := acpStart(source)
			if err := run.wait(t); err != nil {
				t.Fatalf("run: %v\n%s", err, run.out.String())
			}
			oauthVisits.Wait()
			wantOutput(t, run.out.String(), c.want)
			if exchanges.Load() != c.exchanges {
				t.Fatalf("token requests = %d", exchanges.Load())
			}
			if c.exchanges == 1 && resource.Load() != s.url {
				t.Fatalf("resource = %v, want %s", resource.Load(), s.url)
			}
		})
	}
}

// The public words are those the MCP page presents.
func TestStdMCPModuleInventory(t *testing.T) {
	ms, ok := StdModule("mcp")
	if !ok {
		t.Fatal("std/mcp missing")
	}
	parsed, err := parse(ms.Path, ms.Source)
	if err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile("../../site/src/content/docs/mcp.md")
	if err != nil {
		t.Fatal(err)
	}
	var public []string
	for _, w := range parsed.words {
		if !strings.HasPrefix(w.name, "_") {
			public = append(public, w.name)
			if !regexp.MustCompile("(mcp\\.|`)" + regexp.QuoteMeta(w.name) + `\b`).Match(page) {
				t.Errorf("mcp.md does not present %s", w.name)
			}
		}
	}
	slices.Sort(public)
	want := strings.Fields(`accept add-prompt add-resource add-tool answer call-tool cancelled capabilities check-issuer close connect-http connect-stdio decline discover discover-auth dismiss elicit-form elicit-url elicitation get-prompt listen listen-http list-prompts list-resources list-resource-templates list-tools next-event notify-prompts-changed notify-resources-changed notify-resource-updated notify-task notify-tools-changed oauth-provider progress prompt-argument prompt-message read-resource rpc-code serve-http serve-stdio server task-cancel task-get task-update text-content text-resource tool-error tool-text unlisten with-notifications with-tasks`)
	slices.Sort(want)
	if !slices.Equal(public, want) {
		t.Fatalf("public words = %q, want %q", public, want)
	}
}
