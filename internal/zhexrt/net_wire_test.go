package zhexrt

import (
	"compress/gzip"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNetFetchReturnsAStatusWithABadLocationAsData(t *testing.T) {
	for _, status := range []int{301, 302, 303, 307, 308} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "http://[bad")
			w.WriteHeader(status)
		}))
		res := NetFetch(Pos{}, "GET", server.URL, nil, BytesEmpty(), I64(5000), nil)
		server.Close()
		if res.Err != nil {
			t.Fatalf("%d: %v", status, res.Err)
		}
		if got := res.Value.status; got != status {
			t.Fatalf("status = %d, want %d", got, status)
		}
		if got := res.Value.headers.Get("Location"); got != "http://[bad" {
			t.Fatalf("location = %q", got)
		}
		NetCloseResponse(res.Value)
	}
}

func TestNetFetchLeavesEncodingToTheCaller(t *testing.T) {
	var asked string
	var packed strings.Builder
	z := gzip.NewWriter(&packed)
	_, _ = z.Write([]byte("hello"))
	_ = z.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.Header.Get("Accept-Encoding")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write([]byte(packed.String()))
	}))
	defer server.Close()
	res := NetFetch(Pos{}, "GET", server.URL, nil, BytesEmpty(), I64(5000), nil)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	defer NetCloseResponse(res.Value)
	chunk := NetReadChunk(Pos{}, NetResponseStream(res.Value), I64(5000), I64(1024), nil)
	if asked != "" {
		t.Fatalf("sent Accept-Encoding %q unasked", asked)
	}
	if got := res.Value.headers.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("content-encoding = %q, want gzip", got)
	}
	if chunk.Err != nil || string(BytesData(chunk.Value.Value)) != packed.String() {
		t.Fatalf("body = %q / %v, want the bytes as sent", BytesData(chunk.Value.Value), chunk.Err)
	}
}

// HTTP/2 has no reason phrase, so none is made up.
func TestNetStatusTextIsEmptyOverHTTP2(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	saved := netTLSConfigForTest
	SetNetTLSConfigForTest(func(c *tls.Config) { c.RootCAs = roots })
	defer SetNetTLSConfigForTest(saved)
	res := NetFetch(Pos{}, "GET", server.URL, nil, BytesEmpty(), I64(5000), nil)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	defer NetCloseResponse(res.Value)
	if got := NetStatusText(res.Value); got != "" || NetStatus(res.Value) != I64(200) {
		t.Fatalf("status %s text %q, want 200 and no text", NetStatus(res.Value), got)
	}
}
