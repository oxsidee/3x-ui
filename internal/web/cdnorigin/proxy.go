package cdnorigin

import (
	"context"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/util/netsafe"
)

type originInbound struct {
	path   string
	target *url.URL
}

func authorityHost(authority string) string {
	if host, _, err := net.SplitHostPort(authority); err == nil {
		authority = host
	}
	return strings.ToLower(strings.TrimSuffix(authority, "."))
}

func matchesPath(path, base string) bool {
	return base != "" && (path == base || strings.HasPrefix(path, base+"/"))
}

func proxyTransport() *http.Transport {
	return &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

func websiteTransport() *http.Transport {
	transport := proxyTransport()
	direct := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if net.ParseIP(host) != nil {
			return direct(ctx, network, address)
		}
		return netsafe.SSRFGuardedDialContext(ctx, network, address)
	}
	return transport
}

func websiteHost(target *url.URL, cdnHost string) string {
	if net.ParseIP(target.Hostname()) != nil {
		return cdnHost
	}
	return target.Host
}

func effectivePort(u *url.URL, fallbackScheme string) string {
	if port := u.Port(); port != "" {
		return port
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = fallbackScheme
	}
	if scheme == "https" {
		return "443"
	}
	return "80"
}

func rewriteTarget(request *httputil.ProxyRequest, target *url.URL) {
	request.Out.URL.Scheme = target.Scheme
	request.Out.URL.Host = target.Host
	request.Out.Host = request.In.Host
	request.Out.URL.RawQuery = request.In.URL.RawQuery
	request.SetXForwarded()
	request.Out.Header.Del("X-Real-IP")
}

func proxyError(w http.ResponseWriter, _ *http.Request, _ error) {
	http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
}

func newOriginHandler(rules []CdnOriginRule, lookup func(context.Context, string) (originInbound, error), siteTransport http.RoundTripper) http.Handler {
	transport := proxyTransport()
	type hostRoute struct {
		config CdnOriginRule
		site   *httputil.ReverseProxy
	}
	hosts := make(map[string]hostRoute, len(rules))
	for _, rule := range rules {
		target, _ := url.Parse(rule.WebsiteURL)
		hosts[rule.Host] = hostRoute{config: rule, site: &httputil.ReverseProxy{
			Transport:    siteTransport,
			ErrorHandler: proxyError,
			Rewrite: func(request *httputil.ProxyRequest) {
				rewriteTarget(request, target)
				request.Out.Host = websiteHost(target, request.In.Host)
			},
			ModifyResponse: func(response *http.Response) error {
				location, err := url.Parse(response.Header.Get("Location"))
				if err == nil && strings.EqualFold(location.Hostname(), target.Hostname()) &&
					effectivePort(location, target.Scheme) == effectivePort(target, target.Scheme) {
					location.Scheme, location.Host = "", ""
					if location.Path == "" {
						location.Path = "/"
					}
					response.Header.Set("Location", location.String())
				}
				return nil
			},
		}}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, exists := hosts[authorityHost(r.Host)]
		if !exists {
			http.Error(w, http.StatusText(http.StatusMisdirectedRequest), http.StatusMisdirectedRequest)
			return
		}

		inbound, err := lookup(r.Context(), route.config.InboundTag)
		if err == nil && matchesPath(r.URL.Path, inbound.path) {
			proxy := &httputil.ReverseProxy{
				Transport:     transport,
				FlushInterval: -1,
				ErrorHandler:  proxyError,
				Rewrite:       func(request *httputil.ProxyRequest) { rewriteTarget(request, inbound.target) },
			}
			proxy.ServeHTTP(w, r)
			return
		}
		if matchesPath(r.URL.Path, route.config.XhttpPath) {
			proxyError(w, r, err)
			return
		}
		route.site.ServeHTTP(w, r)
	})
}
