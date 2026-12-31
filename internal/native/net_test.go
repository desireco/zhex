// The #331 net host seam on the native target: parity with the interpreter
// against local httptest servers (no internet), the TLS test-cert seam, the
// proxy environment, cancellation through SIGINT, and the emitted module's
// stdlib-only shape.
package native

import (
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"zhex/internal/lang"
	"zhex/internal/zhexrt"
)

// netHeadersSource builds the annotated empty header map binding the programs
// share: an empty map literal needs its expected type from an annotation.
const netEmptyHeaders = "let empty: Map<String, List<String>> = {}\n"

// TestNativeNetFetchStatusHeadersAndBodyParity pins the interpreter/native
// parity for the success surface: status, status-text, url, the lowercased
// sorted multi-value header map, redirects as data, the binary Bytes request
// body, Host override, idempotent close, and metadata readable after close —
// byte-for-byte identical output from both engines.
func TestNativeNetFetchStatusHeadersAndBodyParity(t *testing.T) {
	t.Parallel()
	type request struct {
		method string
		body   []byte
		multi  []string
		host   string
	}
	// The buffer holds every request both engines send (four fetches each);
	// the handler must never block on the channel or the servers deadlock.
	requests := make(chan request, 16)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body := make([]byte, 4)
		n, _ := r.Body.Read(body)
		requests <- request{method: r.Method, body: body[:n], multi: r.Header.Values("X-Multi"), host: r.Host}
		switch r.URL.Path {
		case "/created":
			w.Header().Add("X-Beta", "b1")
			w.Header().Add("X-Beta", "b2")
			w.Header().Set("X-Alpha", "a")
			w.WriteHeader(201)
		case "/moved":
			http.Redirect(w, r, "/created", http.StatusMovedPermanently)
		case "/missing":
			w.WriteHeader(404)
		case "/broken":
			w.WriteHeader(500)
		default:
			w.WriteHeader(204)
		}
	}))
	defer server.Close()
	source := netEmptyHeaders + fmt.Sprintf(`let headers: Map<String, List<String>> = {}
map.put(headers, "X-Multi", ["one", "two"])
map.put(headers, "Host", ["virtual.example"])
let put = net.fetch("PUT", %q, headers, bytes.from-list([0, 255, 65, 66]) try) try
print(net.status(put))
print(net.status-text(put))
net.close-response(put)
let moved = net.fetch("GET", %q, empty, bytes.empty()) try
print(net.status(moved))
print(net.status-text(moved))
print(net.url(moved))
let h = net.headers(moved)
let beta: List<String> = match h["x-beta"]
    case Option.Some(values)
        values
    case Option.None
        []
print(text.join(beta, ","))
print(map.length(h))
net.close-response(moved)
net.close-response(moved)
print(net.status(moved))
let missing = net.fetch("GET", %q, empty, bytes.empty()) try
print(net.status(missing))
print(net.status-text(missing))
net.close-response(missing)
let broken = net.fetch("GET", %q, empty, bytes.empty()) try
print(net.status(broken))
print(net.status-text(broken))
net.close-response(broken)
`, server.URL+"/put", server.URL+"/moved", server.URL+"/missing", server.URL+"/broken")
	diffCase(t, "net-parity", source, "")
	if got := hits.Load(); got != 8 {
		t.Fatalf("server hits = %d, want 8 (four fetches per engine)", got)
	}
	// Both engines sent the same binary body, multi-value header, and Host.
	deadline := time.Now().Add(20 * time.Second)
	for seen := 0; seen < 2; {
		select {
		case r := <-requests:
			if r.method != "PUT" {
				continue // the redirect and status rows' GETs
			}
			seen++
			if string(r.body) != string([]byte{0, 255, 65, 66}) {
				t.Fatalf("PUT body = % x", r.body)
			}
			if strings.Join(r.multi, ",") != "one,two" || r.host != "virtual.example" {
				t.Fatalf("headers = %v host = %q", r.multi, r.host)
			}
		case <-time.After(time.Until(deadline)):
			t.Fatalf("only %d of 2 PUT requests arrived", seen)
		}
	}
}

// TestNativeNetFetchValidationAndReasons pins the parity of every
// validation and transport failure: the same codes, operations, reasons,
// and safe messages from both engines, with no raw URL, query, userinfo, or
// header text in any message.
func TestNativeNetFetchValidationAndReasons(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	defer close(block)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer tlsServer.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := listener.Addr().String()
	listener.Close()
	slowHost := strings.TrimPrefix(slow.URL, "http://")
	tlsHost := strings.TrimPrefix(tlsServer.URL, "https://")

	validation := netEmptyHeaders + fmt.Sprintf(`word probe(method: String, url: String, timeout: Int) -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch(method, url, empty, bytes.empty(), timeout) try
    net.close-response(r)
    net.status(r)
word show(problem: Error)
    print(error.code(problem))
    print(error.operation(problem))
    print(error.detail(problem, "reason"))
    print(error.message(problem))
let bad-method = probe("BAD METHOD", "http://%s/x?secret=1", 1000) catch problem
    show(problem)
    -1
let relative = probe("GET", "/relative?secret=1", 1000) catch problem
    show(problem)
    -1
let ftp = probe("GET", "ftp://example.com/x", 1000) catch problem
    show(problem)
    -1
let userinfo = probe("GET", "http://user:pw@example.com/x", 1000) catch problem
    show(problem)
    -1
let bad-timeout = probe("GET", "http://%s/x", 0) catch problem
    show(problem)
    -1
let timed-out = probe("GET", %q, 100) catch problem
    show(problem)
    -1
let refused-fail = probe("GET", "http://%s/secret?token=1", 2000) catch problem
    show(problem)
    -1
let tls-fail = probe("GET", %q, 2000) catch problem
    show(problem)
    -1
print(bad-method)
print(relative)
print(ftp)
print(userinfo)
print(bad-timeout)
print(timed-out)
print(refused-fail)
print(tls-fail)
`, slowHost, slowHost, slow.URL, refused, tlsServer.URL)
	wantValidation := strings.Join([]string{
		"net-request", "net.fetch", "invalid-argument", "net.fetch: invalid HTTP method",
		"net-request", "net.fetch", "invalid-url", "net.fetch GET: invalid URL",
		"net-request", "net.fetch", "invalid-url", "net.fetch GET example.com: invalid URL",
		"net-request", "net.fetch", "invalid-url", "net.fetch GET example.com: invalid URL",
		"net-request", "net.fetch", "invalid-argument", "net.fetch GET " + slowHost + ": invalid timeout-ms 0",
		"net-request", "net.fetch", "timeout", "net.fetch GET " + slowHost + ": timed out after 100 ms",
		"net-request", "net.fetch", "refused", "net.fetch GET " + refused + ": connection refused",
		"net-request", "net.fetch", "tls", "net.fetch GET " + tlsHost + ": TLS handshake failed",
		"-1", "-1", "-1", "-1", "-1", "-1", "-1", "-1",
	}, "\n") + "\n"
	wantOut, wantDiag, wantCode := interpret(t, "net-validation", validation, "")
	if wantOut != wantValidation || wantCode != 0 || wantDiag != "" {
		t.Fatalf("interpreter validation output %q code %d diag %q, want %q", wantOut, wantCode, wantDiag, wantValidation)
	}
	diffCase(t, "net-validation", validation, "")

	headers := netEmptyHeaders + fmt.Sprintf(`word probe(headers: Map<String, List<String>>) -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("POST", "http://%s/x", headers, bytes.empty(), 1000) try
    net.close-response(r)
    net.status(r)
word show(problem: Error)
    print(error.detail(problem, "reason"))
    print(error.message(problem))
let bad-name: Map<String, List<String>> = {"X Bad": ["v"]}
let bad-value: Map<String, List<String>> = {"X-Test": ["bad\nvalue"]}
let managed: Map<String, List<String>> = {"Content-Length": ["5"]}
let name-fail = probe(bad-name) catch problem
    show(problem)
    -1
let value-fail = probe(bad-value) catch problem
    show(problem)
    -1
let managed-fail = probe(managed) catch problem
    show(problem)
    -1
print(name-fail)
print(value-fail)
print(managed-fail)
`, refused)
	diffCase(t, "net-headers", headers, "")
	headersOut, _, _ := interpret(t, "net-headers", headers, "")
	for _, leaked := range []string{"secret", "token", "pw", "X-Test", "X Bad", "bad\\nvalue"} {
		if strings.Contains(headersOut, leaked) || strings.Contains(wantOut, leaked) {
			t.Fatalf("a message leaked %q", leaked)
		}
	}
}

// TestNativeNetFetchTLSSuccessViaTestCertSeam pins HTTPS on the native
// target: production verification rejects the self-signed server, and the
// test-only zhexrt TLS hook (an injected runtime file, never a production
// path) makes the fetch verify against the server's certificate.
func TestNativeNetFetchTLSSuccessViaTestCertSeam(t *testing.T) {
	t.Parallel()
	requireGo(t)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer server.Close()
	reject := netEmptyHeaders + fmt.Sprintf(`let r = net.fetch("GET", %q, empty, bytes.empty()) try
print(net.status(r))
`, server.URL)
	diffCase(t, "net-tls-reject", reject, "")

	// PEM-encode the httptest server certificate for the injected seam file.
	certBlock := &pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}
	certPEM := string(pem.EncodeToMemory(certBlock))
	source := netEmptyHeaders + fmt.Sprintf(`let r = net.fetch("GET", %q, empty, bytes.empty()) try
print(net.status(r))
net.close-response(r)
print("done")
`, server.URL)
	extra := fmt.Sprintf(`package zhexrt

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
)

// zz_nettest.go is injected by the native test build only: it wires the
// test-cert seam for the httptest TLS server. Production binaries never
// include this file and there is no Zhex-visible or environment insecure
// mode.
func init() {
	SetNetTLSConfigForTest(func(cfg *tls.Config) {
		block, _ := pem.Decode([]byte(%q))
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			panic(err)
		}
		pool := x509.NewCertPool()
		pool.AddCert(cert)
		cfg.RootCAs = pool
	})
}
`, string(certPEM))
	binary := compileAndBuildNetTLS(t, "nettls", source, extra)
	out, stderr, code := runBinary(t, binary, "")
	if out != "200\ndone\n" || code != 0 || stderr != "" {
		t.Fatalf("TLS seam run: out=%q stderr=%q code=%d", out, stderr, code)
	}
}

// TestNativeNetFetchCancellation pins cancellation on the native target: a
// SIGINT during an in-flight fetch ends it promptly with the cancelled
// shape, and a pending signal before the first fetch is consumed without
// hitting the server while a later fetch succeeds.
func TestNativeNetFetchCancellation(t *testing.T) {
	t.Parallel()
	started := make(chan struct{})
	block := make(chan struct{})
	defer close(block)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/block" {
			close(started)
			select {
			case <-block:
			case <-r.Context().Done():
			}
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()

	source := netEmptyHeaders + fmt.Sprintf(`word probe(url: String, timeout: Int) -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("GET", url, empty, bytes.empty(), timeout) try
    net.close-response(r)
    net.status(r)
let cancelled = probe(%q, 30000) catch problem
    print(error.code(problem))
    print(error.operation(problem))
    print(error.message(problem))
    -1
print(cancelled)
let ok = probe(%q, 5000) try
print(ok)
`, server.URL+"/block", server.URL+"/ok")
	binary := compileAndBuild(t, "netcancel", source)
	p := startNativeCancelProc(t, binary)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatalf("server never saw the request\nstdout:\n%s", p.out.String())
	}
	p.signal(os.Interrupt)
	if err := p.waitExit(5 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	want := "cancelled\nnet.fetch\nnet.fetch was cancelled\n-1\n200\n"
	if got := p.out.String(); got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if p.diag.String() != "" {
		t.Fatalf("stderr = %q", p.diag.String())
	}
}

// TestNativeNetFetchPendingBeforeCallConsumesWithoutSending pins the
// pending-before-send contract on the native target: a signal that arrives
// while the program is in a plain loop stays pending, the next fetch
// consumes it without the server seeing a request, and the fetch after that
// succeeds.
func TestNativeNetFetchPendingBeforeCallConsumesWithoutSending(t *testing.T) {
	t.Parallel()
	requireGo(t)
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(200)
	}))
	defer server.Close()
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	source := netEmptyHeaders + fmt.Sprintf(`word probe(url: String) -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("GET", url, empty, bytes.empty()) try
    net.close-response(r)
    net.status(r)
print("ready")
while file.exists(%q) == false
    print(".")
let cancelled = probe(%q) catch problem
    print(error.code(problem))
    print(error.message(problem))
    -1
print(cancelled)
let ok = probe(%q) try
print(ok)
`, marker, server.URL+"/pending", server.URL+"/after")
	binary := compileAndBuild(t, "netpending", source)
	p := startNativeCancelProc(t, binary)
	waitForNativeOutput(t, p.out, "ready")
	p.signal(os.Interrupt)
	time.Sleep(100 * time.Millisecond) // the plain loop keeps the signal pending
	if err := os.WriteFile(marker, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.waitExit(10 * time.Second); err != nil {
		t.Fatalf("exit: %v\nstdout:\n%s\nstderr:\n%s", err, p.out.String(), p.diag.String())
	}
	out := p.out.String()
	if !strings.Contains(out, "cancelled\nnet.fetch was cancelled") || !strings.HasSuffix(out, "-1\n200\n") {
		t.Fatalf("stdout = %q", out)
	}
	if hits.Load() != 1 {
		t.Fatalf("server hits = %d, want 1 (the pending fetch never sent)", hits.Load())
	}
}

// TestNativeNetFetchProxyFromEnvironment pins proxy support: a fresh process
// with HTTP_PROXY pointing at a local proxy routes the request through it
// (Go caches proxy configuration per process, so the binary is a new one).
func TestNativeNetFetchProxyFromEnvironment(t *testing.T) {
	t.Parallel()
	requireGo(t)
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.RequestURI, "http://zhex-proxy-test.invalid/") {
			proxied.Add(1)
			w.WriteHeader(200)
			_, _ = w.Write([]byte("via-proxy"))
			return
		}
		w.WriteHeader(404)
	}))
	defer proxy.Close()
	source := netEmptyHeaders + `let r = net.fetch("GET", "http://zhex-proxy-test.invalid/path", empty, bytes.empty()) try
print(net.status(r))
net.close-response(r)
print("done")
`
	binary := compileAndBuild(t, "netproxy", source)
	cmd := exec.Command(binary)
	env := []string{
		"HTTP_PROXY=" + proxy.URL,
		"http_proxy=" + proxy.URL,
		"NO_PROXY=",
		"no_proxy=",
		"HTTPS_PROXY=",
		"https_proxy=",
		"ALL_PROXY=",
		"all_proxy=",
	}
	for _, pair := range os.Environ() {
		name, _, _ := strings.Cut(pair, "=")
		switch name {
		case "HTTP_PROXY", "http_proxy", "NO_PROXY", "no_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy":
		default:
			env = append(env, pair)
		}
	}
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("proxied run: %v\n%s", err, out)
	}
	if string(out) != "200\ndone\n" {
		t.Fatalf("proxied stdout = %q", out)
	}
	if proxied.Load() != 1 {
		t.Fatalf("proxy hits = %d, want 1", proxied.Load())
	}
}

// TestNativeNetFetchDeferClose pins the #348 idiom on the native target:
// defer net.close-response(r) runs at word exit on the normal path, and the
// interpreter agrees byte-for-byte.
func TestNativeNetFetchDeferClose(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer server.Close()
	source := fmt.Sprintf(`word fetch-and-close(url: String) -> Int
    let empty: Map<String, List<String>> = {}
    let r = net.fetch("GET", url, empty, bytes.empty()) try
    defer net.close-response(r)
    net.status(r)

print(fetch-and-close(%q) try)
`, server.URL)
	diffCase(t, "net-defer", source, "")
}

// TestNativeNetResourceRulesAndPartials pins the resource rules and the
// partials on the native target: wrong-direction calls fail at check time
// with the same diagnostics as the interpreter, and net partials compile and
// run with the trailing default deferred.
func TestNativeNetResourceRulesAndPartials(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, source, want string }{
		{"status on stream", "word f(s: NetStream) -> Int\n    net.status(s)\n", "argument 1 of net.status requires type NetResponse, found NetStream"},
		{"equality", "word f(a: NetResponse, b: NetResponse) -> Bool\n    a == b\n", "cannot compare type NetResponse"},
		{"print", "word f(r: NetResponse)\n    print(r)\n", "print does not support type NetResponse"},
		{"reserved type name", "type NetResponse = record\n    status: Int\n", "is invalid or already defined"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := lang.CompileNativeSource("net.zhex", tc.source, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("compile = %v, want %q", err, tc.want)
			}
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
	}))
	defer server.Close()
	source := netEmptyHeaders + fmt.Sprintf(`let get = net.fetch("GET", %q, empty, bytes.empty(), _)
let r1 = get(5000) try
print(net.status(r1))
net.close-response(r1)
let status = net.status _
print(status(r1))
let closer = net.close-response _
closer(r1)
let r2 = net.fetch("GET", %q, empty, bytes.empty()) try
print(net.status(r2))
let stream = net.response-stream(r2)
print(net.status-text(net.fetch("GET", %q, empty, bytes.empty()) try))
net.close-response(r2)
print("done")
`, server.URL, server.URL, server.URL)
	diffCase(t, "net-partials", source, "")
}

// TestNativeNetEmittedGoModHasNoExternalRequires pins the generated module
// shape for a net-using program: module zhexprog, the repository's Go floor,
// and no require lines — the transport is stdlib net/http and crypto/tls
// only.
func TestNativeNetEmittedGoModHasNoExternalRequires(t *testing.T) {
	t.Parallel()
	requireGo(t)
	dir := t.TempDir()
	outDir := filepath.Join(dir, "netmod")
	source := netEmptyHeaders + `let r = net.fetch("GET", "http://127.0.0.1:1/x", empty, bytes.empty()) try
net.close-response(r)
`
	if err := Compile("netmod.zhex", source, outDir, nil); err != nil && !strings.Contains(fmt.Sprint(err), "not available") {
		t.Fatalf("compile: %v", err)
	}
	goMod, err := os.ReadFile(filepath.Join(outDir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(goMod)
	if !strings.HasPrefix(text, "module zhexprog\n") || strings.Contains(text, "require") {
		t.Fatalf("emitted go.mod = %q", text)
	}
	for _, want := range []string{"net.go", "net_errno_unix.go", "net_errno_windows.go", "net_errno_other.go"} {
		if _, err := os.Stat(filepath.Join(outDir, "zhexrt", want)); err != nil {
			t.Fatalf("zhexrt/%s missing: %v", want, err)
		}
	}
}

// compileAndBuildNetTLS mirrors Compile with one extra runtime source
// injected into the generated zhexrt package before the build — the
// test-only TLS seam file. Production Compile is untouched.
func compileAndBuildNetTLS(t *testing.T, name, source, extraRuntime string) string {
	t.Helper()
	requireGo(t)
	dir := t.TempDir()
	outDir := filepath.Join(dir, name)
	mainGo, err := lang.CompileNativeSource(name+".zhex", source, nil)
	if err != nil {
		t.Fatalf("compile %s: %v", name, err)
	}
	if err := os.RemoveAll(filepath.Join(outDir, "zhexrt")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outDir, "zhexrt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "go.mod"), []byte("module zhexprog\n\ngo 1.26.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for fileName, text := range zhexrt.Files() {
		if err := os.WriteFile(filepath.Join(outDir, "zhexrt", fileName), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outDir, "zhexrt", "zz_nettest.go"), []byte(extraRuntime), 0o644); err != nil {
		t.Fatal(err)
	}
	tool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not installed; skipping")
	}
	binary := filepath.Join(outDir, name)
	build := exec.Command(tool, "build", "-buildvcs=false", "-trimpath", "-o", binary, ".")
	build.Dir = outDir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %s", strings.TrimSpace(string(out)))
	}
	return binary
}
