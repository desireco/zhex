package lang

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// std/mcp authorization discovery (#354): RFC 9728 protected resource
// metadata, then authorization server metadata, with no token sent anywhere.

func TestMCPParseChallengeAndMetadataURLs(t *testing.T) {
	mcpDecoders(t)
	got := runMCP(t, `word _show(header: String)
    let params = mcp.parse-challenge(header)
    var shown: List<String> = []
    for key in map.keys(params)
        match params[key]
            case Option.Some(value)
                list.append(shown, key + "=" + value)
            case Option.None
                list.append(shown, key)
    print("[" + text.join(shown, "; ") + "]")

_show("Bearer resource_metadata=\"https://a.example/m\", scope=\"x y\"")
_show("Basic realm=\"r\", BEARER Scope = a,error=\"say \\\"no\\\"\"")
_show("Basic dG9rZW4==")
_show("Bearer")
_show("Bearer x=\"unterminated")
for url in mcp.resource-metadata-urls("https://A.example:443/team/mcp")
    print(url)
for url in mcp.resource-metadata-urls("https://a.example")
    print(url)
for url in mcp.authorization-metadata-urls("https://a.example/tenant1/")
    print(url)
`)
	wantOutput(t, got, `[resource_metadata=https://a.example/m; scope=x y]
[scope=a; error=say "no"]
[]
[]
[x=unterminated]
https://a.example/.well-known/oauth-protected-resource/team/mcp
https://a.example/.well-known/oauth-protected-resource
https://a.example/.well-known/oauth-protected-resource
https://a.example/.well-known/oauth-authorization-server/tenant1
https://a.example/.well-known/openid-configuration/tenant1
https://a.example/tenant1/.well-known/openid-configuration
`)
}

// authWorld is a protected MCP server and its authorization server on two
// origins; documents maps a path to the JSON it serves, with {mcp} and {as}
// standing for the two origins.
type authWorld struct {
	mu            sync.Mutex
	challenge     string
	mcpDocuments  map[string]string
	asDocuments   map[string]string
	requests      []string
	authorization int
	mcp, as       *httptest.Server
}

func newAuthWorld(t *testing.T) *authWorld {
	t.Helper()
	w := &authWorld{}
	serve := func(name string, documents func() map[string]string) *httptest.Server {
		server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.requests = append(w.requests, name+" "+r.Method+" "+r.URL.Path)
			if r.Header.Get("Authorization") != "" {
				w.authorization++
			}
			if r.Method == "POST" {
				if w.challenge != "" {
					out.Header().Set("WWW-Authenticate", w.fill(w.challenge))
				}
				out.WriteHeader(http.StatusUnauthorized)
				return
			}
			document, ok := documents()[r.URL.Path]
			if !ok {
				out.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(out, w.fill(document))
		}))
		t.Cleanup(server.Close)
		return server
	}
	w.mcp = serve("mcp", func() map[string]string { return w.mcpDocuments })
	w.as = serve("as", func() map[string]string { return w.asDocuments })
	return w
}

func (w *authWorld) fill(text string) string {
	return strings.NewReplacer("{mcp}", w.mcp.URL, "{as}", w.as.URL).Replace(text)
}

func (w *authWorld) discover(t *testing.T) string {
	t.Helper()
	got := runMCP(t, `word _discover(url: String)
    var failed = false
    let info = mcp.discover-auth(url) catch problem
        print(error.code(problem) + " " + error.message(problem))
        failed = true
        mcp.AuthInfo("", "", "", "")
    if not failed
        print(info.resource)
        print(info.issuer)
        print(info.authorization-endpoint + " " + info.token-endpoint + " " + info.registration-endpoint)
        print(text.join(info.scopes, ","))
        print(info.client-id-metadata)
        print(info.iss-parameter)

_discover(`+strconv.Quote(w.mcp.URL+"/mcp")+`)
`)
	return strings.NewReplacer(w.mcp.URL, "{mcp}", w.as.URL, "{as}").Replace(got)
}

const (
	authResource = `{"resource":"{mcp}/mcp","authorization_servers":["{as}/t"],"scopes_supported":["read"]}`
	authMetadata = `{"issuer":"{as}/t","authorization_endpoint":"{as}/authorize","token_endpoint":"{as}/token","code_challenge_methods_supported":["S256"],"client_id_metadata_document_supported":true,"authorization_response_iss_parameter_supported":true}`
)

func TestMCPDiscoverAuthFollowsTheChallenge(t *testing.T) {
	w := newAuthWorld(t)
	w.challenge = `Bearer resource_metadata="{mcp}/custom", scope="files:read files:write"`
	w.mcpDocuments = map[string]string{"/custom": authResource}
	// Only the last of the three metadata locations answers.
	w.asDocuments = map[string]string{"/t/.well-known/openid-configuration": authMetadata}
	want := "{mcp}/mcp\n{as}/t\n{as}/authorize {as}/token \nfiles:read,files:write\ntrue\ntrue\n"
	wantOutput(t, w.discover(t), want)
	wantOutput(t, strings.Join(w.requests, "\n"), strings.Join([]string{
		"mcp POST /mcp",
		"mcp GET /custom",
		"as GET /.well-known/oauth-authorization-server/t",
		"as GET /.well-known/openid-configuration/t",
		"as GET /t/.well-known/openid-configuration",
	}, "\n"))
	if w.authorization != 0 {
		t.Fatal("discovery sent credentials")
	}
}

func TestMCPDiscoverAuthFallsBackToWellKnown(t *testing.T) {
	for name, documents := range map[string]map[string]string{
		"path": {"/.well-known/oauth-protected-resource/mcp": authResource},
		"root": {"/.well-known/oauth-protected-resource": `{"resource":"{mcp}","authorization_servers":["{as}/t"],"scopes_supported":["read"]}`},
	} {
		t.Run(name, func(t *testing.T) {
			w := newAuthWorld(t)
			w.mcpDocuments = documents
			w.asDocuments = map[string]string{"/.well-known/oauth-authorization-server/t": authMetadata}
			wantOutput(t, w.discover(t), "{mcp}/mcp\n{as}/t\n{as}/authorize {as}/token \nread\ntrue\ntrue\n")
		})
	}
}

func TestMCPDiscoverAuthRefuses(t *testing.T) {
	for _, c := range []struct{ name, challenge, resource, metadata, want string }{
		{"other origin", `Bearer resource_metadata="{as}/steal"`, authResource, authMetadata, "the resource metadata URL is on another origin"},
		{"no metadata", "", "", authMetadata, "the server publishes no protected resource metadata"},
		{"other resource", "", `{"resource":"{as}/mcp","authorization_servers":["{as}/t"]}`, authMetadata, "the resource metadata is for another resource"},
		{"no server", "", `{"resource":"{mcp}/mcp"}`, authMetadata, "the resource metadata names no authorization server"},
		{"plain http server", "", `{"resource":"{mcp}/mcp","authorization_servers":["http://auth.example.com"]}`, authMetadata, "the authorization server must use https"},
		{"not JSON", "", "nope", authMetadata, "an authorization metadata document is not JSON"},
		{"issuer", "", authResource, strings.Replace(authMetadata, `"{as}/t"`, `"{as}/other"`, 1), "the metadata issuer does not match the authorization server"},
		{"endpoint", "", authResource, strings.Replace(authMetadata, `{as}/token`, `http://auth.example.com/token`, 1), "the authorization server needs https endpoints"},
		{"registration", "", authResource, strings.Replace(authMetadata, `"code_challenge`, `"registration_endpoint":"http://auth.example.com/register","code_challenge`, 1), "the authorization server needs https endpoints"},
		{"no PKCE", "", authResource, strings.Replace(authMetadata, `"S256"`, `"plain"`, 1), "the authorization server does not support PKCE with S256"},
		{"no server metadata", "", authResource, "", "the authorization server publishes no metadata"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newAuthWorld(t)
			w.challenge = c.challenge
			w.mcpDocuments, w.asDocuments = map[string]string{}, map[string]string{}
			if c.resource != "" {
				w.mcpDocuments["/.well-known/oauth-protected-resource/mcp"] = c.resource
			}
			if c.metadata != "" {
				w.asDocuments["/.well-known/oauth-authorization-server/t"] = c.metadata
			}
			wantOutput(t, w.discover(t), "mcp-auth "+c.want+"\n")
			if c.name == "other origin" {
				for _, request := range w.requests {
					if strings.HasPrefix(request, "as ") {
						t.Errorf("the other origin was asked: %s", request)
					}
				}
			}
		})
	}
}

func TestMCPDiscoverAuthNeedsTLSOrLoopback(t *testing.T) {
	got := runMCP(t, `let info = mcp.discover-auth("http://mcp.example.com/mcp") catch problem
    print(error.code(problem) + " " + error.message(problem))
    mcp.AuthInfo("", "", "", "")
`)
	wantOutput(t, got, "mcp-auth authorization needs an https or loopback server URL\n")
}

// Discovery against the Zhex server's own challenge and RFC 9728 metadata.
func TestMCPDiscoverAuthAgainstZhexServer(t *testing.T) {
	w := newAuthWorld(t)
	w.asDocuments = map[string]string{"/.well-known/oauth-authorization-server/t": authMetadata}
	s := startMCPHTTP(t, "MCP_TOKEN", "s3cret-token", "MCP_AUTH_SERVER", w.as.URL+"/t")
	got := runMCP(t, `let info = mcp.discover-auth(`+strconv.Quote(s.url)+`) try
print(info.resource)
print(info.issuer)
print(info.token-endpoint)
`)
	wantOutput(t, got, s.url+"\n"+w.as.URL+"/t\n"+w.as.URL+"/token\n")
}
