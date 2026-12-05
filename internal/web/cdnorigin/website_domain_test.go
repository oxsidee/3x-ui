package cdnorigin

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWebsiteBackendAcceptsHTTPSDomainWithoutExplicitPort(t *testing.T) {
	backend, err := normalizeWebsite("https://IsCreation.Space/")
	if err != nil {
		t.Fatalf("domain backend rejected: %v", err)
	}
	if got, want := backend.String(), "https://iscreation.space"; got != want {
		t.Fatalf("website backend = %q, want %q", got, want)
	}
}

func TestWebsiteProxyUsesBackendDomainWithoutChangingCDNAddress(t *testing.T) {
	website := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "website.example.com" || r.Header.Get("X-Forwarded-Host") != "cdn.example.com" {
			t.Errorf("backend Host = %q, forwarded Host = %q", r.Host, r.Header.Get("X-Forwarded-Host"))
		}
		if r.URL.Path == "/start" {
			w.Header().Set("Location", "http://website.example.com:80/content?lang=ru")
			w.WriteHeader(http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, r.URL.RequestURI())
	}))
	defer website.Close()
	transport := proxyTransport()
	defer transport.CloseIdleConnections()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "website.example.com:80" {
			t.Errorf("backend address = %q", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, website.Listener.Addr().String())
	}
	config := []CdnOriginRule{{
		Host: "cdn.example.com", InboundTag: "in-8080-tcp", XhttpPath: "/xhttp", WebsiteURL: "http://website.example.com",
	}}
	handler := newOriginHandler(config, func(_ context.Context, _ string) (originInbound, error) {
		return originInbound{path: "/xhttp"}, nil
	}, transport)

	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "http://cdn.example.com/start", nil))
	location := res.Header().Get("Location")
	if res.Code != http.StatusFound || location != "/content?lang=ru" {
		t.Fatalf("redirect = %d %q", res.Code, res.Header().Get("Location"))
	}
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "http://cdn.example.com"+location, nil))
	if res.Code != http.StatusOK || res.Body.String() != "/content?lang=ru" {
		t.Fatalf("content = %d %q", res.Code, res.Body.String())
	}
}
