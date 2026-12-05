package cdnorigin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestOriginKeepsXHTTPAndWebsiteOnTheSameHost(t *testing.T) {
	backend := func(name string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, "%s %s %s %s", name, r.Method, r.URL.RequestURI(), r.Host)
		}))
	}
	site := backend("site")
	xhttp := backend("xhttp")
	defer site.Close()
	defer xhttp.Close()
	xhttpURL, err := url.Parse(xhttp.URL)
	if err != nil {
		t.Fatal(err)
	}
	routes := []CdnOriginRule{{
		Host: "cdn.example.com", InboundTag: "in-8080-tcp", XhttpPath: "/media/hls/live", WebsiteURL: site.URL,
	}, {
		Host: "offline.example.com", InboundTag: "removed", XhttpPath: "/media/hls/live", WebsiteURL: site.URL,
	}}
	origin := httptest.NewServer(newOriginHandler(routes, func(_ context.Context, tag string) (originInbound, error) {
		if tag == "removed" {
			return originInbound{}, errors.New("inbound unavailable")
		}
		if tag != routes[0].InboundTag {
			t.Errorf("unexpected XHTTP tag %q", tag)
		}
		return originInbound{path: routes[0].XhttpPath, target: xhttpURL}, nil
	}, proxyTransport()))
	defer origin.Close()

	for _, tc := range []struct {
		name, host, method, path, want string
		status                         int
	}{
		{"website", "cdn.example.com", "GET", "/?lang=ru", "site GET /?lang=ru cdn.example.com", 200},
		{"xhttp upload", "cdn.example.com:8088", "POST", "/media/hls/live/session/1?pad=abc", "xhttp POST /media/hls/live/session/1?pad=abc cdn.example.com:8088", 200},
		{"path boundary", "cdn.example.com", "GET", "/media/hls/livestream", "site GET /media/hls/livestream cdn.example.com", 200},
		{"unknown domain", "other.example.com", "GET", "/", "Misdirected Request\n", 421},
		{"missing inbound keeps XHTTP away from the site", "offline.example.com", "GET", "/media/hls/live/session", "Bad Gateway\n", 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, origin.URL+tc.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = tc.host
			res, err := origin.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != tc.status || string(body) != tc.want {
				t.Fatalf("response = %d %q, want %d %q: %v", res.StatusCode, body, tc.status, tc.want, err)
			}
		})
	}
}
