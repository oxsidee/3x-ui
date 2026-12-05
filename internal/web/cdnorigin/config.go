package cdnorigin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/netsafe"
)

const settingsKey = "cdnOriginConfig"

type CdnOriginRule struct {
	Host       string `json:"host" example:"cdn.example.com"`
	InboundTag string `json:"inboundTag" example:"in-8080-tcp"`
	WebsiteURL string `json:"websiteUrl" example:"https://website.example.com"`
	XhttpPath  string `json:"xhttpPath,omitempty" example:"/media/hls/live"`
}

type CdnOriginConfig struct {
	Port  int             `json:"port" example:"8088"`
	Rules []CdnOriginRule `json:"rules"`
}

type CdnOriginInbound struct {
	Tag    string `json:"tag" example:"in-8080-tcp"`
	Remark string `json:"remark" example:"Spain"`
	Path   string `json:"path" example:"/media/hls/live"`
}

type CdnOriginView struct {
	Config   CdnOriginConfig    `json:"config"`
	Inbounds []CdnOriginInbound `json:"inbounds"`
	Running  bool               `json:"running" example:"true"`
}

func inboundEndpoint(inbound *model.Inbound) (originInbound, error) {
	ip, err := netip.ParseAddr(inbound.Listen)
	if err != nil || !ip.IsLoopback() || inbound.Port < 1 || inbound.Port > 65535 {
		return originInbound{}, errors.New("the XHTTP inbound must listen on a loopback TCP port")
	}
	var settings struct {
		Network       string                `json:"network"`
		Security      string                `json:"security"`
		XhttpSettings struct{ Path string } `json:"xhttpSettings"`
		SplitSettings struct{ Path string } `json:"splithttpSettings"`
	}
	if err := json.Unmarshal([]byte(inbound.StreamSettings), &settings); err != nil {
		return originInbound{}, err
	}
	if settings.Network != "xhttp" && settings.Network != "splithttp" || settings.Security != "" && settings.Security != "none" {
		return originInbound{}, errors.New("the inbound must use HTTP XHTTP")
	}
	rawPath := settings.XhttpSettings.Path
	if rawPath == "" {
		rawPath = settings.SplitSettings.Path
	}
	base, err := normalizeXhttpPath(rawPath)
	if err != nil {
		return originInbound{}, err
	}
	return originInbound{
		path:   base,
		target: &url.URL{Scheme: "http", Host: net.JoinHostPort(ip.String(), strconv.Itoa(inbound.Port))},
	}, nil
}

func normalizeXhttpPath(raw string) (string, error) {
	base := strings.TrimRight(raw, "/")
	if base == "" || !strings.HasPrefix(base, "/") || path.Clean(base) != base || strings.ContainsAny(base, "%?#") {
		return "", errors.New("the XHTTP inbound needs a dedicated path other than /")
	}
	return base, nil
}

func readInbound(ctx context.Context, tag string) (originInbound, error) {
	var inbound model.Inbound
	err := database.GetDB().WithContext(ctx).Select("port", "listen", "stream_settings").
		Where("tag = ? AND node_id IS NULL AND enable = ? AND protocol = ?", tag, true, model.VLESS).
		First(&inbound).Error
	if err != nil {
		return originInbound{}, err
	}
	return inboundEndpoint(&inbound)
}

func listInbounds(ctx context.Context) ([]CdnOriginInbound, error) {
	var inbounds []model.Inbound
	err := database.GetDB().WithContext(ctx).Select("tag", "remark", "port", "listen", "stream_settings").
		Where("node_id IS NULL AND enable = ? AND protocol = ?", true, model.VLESS).
		Order("remark, id").Find(&inbounds).Error
	if err != nil {
		return nil, err
	}
	result := make([]CdnOriginInbound, 0, len(inbounds))
	for i := range inbounds {
		inbound := &inbounds[i]
		if endpoint, err := inboundEndpoint(inbound); err == nil {
			result = append(result, CdnOriginInbound{Tag: inbound.Tag, Remark: inbound.Remark, Path: endpoint.path})
		}
	}
	return result, nil
}

func normalizeWebsite(raw string) (*url.URL, error) {
	target, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") ||
		target.User != nil || target.RawQuery != "" || target.ForceQuery || target.Fragment != "" ||
		(target.Path != "" && target.Path != "/") {
		return nil, errors.New("the website address must be an HTTP(S) origin")
	}
	port := target.Port()
	if port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return nil, errors.New("the website port must be 1-65535")
		}
		port = strconv.Itoa(number)
	}
	host, err := netsafe.NormalizeHost(strings.TrimSuffix(target.Hostname(), "."))
	if err != nil {
		return nil, err
	}
	ip, ipErr := netip.ParseAddr(host)
	if ipErr != nil {
		if !strings.Contains(host, ".") {
			return nil, errors.New("the website needs a domain name or an IP address")
		}
		target.Host = strings.ToLower(host)
		if port != "" {
			target.Host = net.JoinHostPort(target.Host, port)
		}
		target.Path, target.RawPath = "", ""
		return target, nil
	}
	if ip.Zone() != "" || !ip.Unmap().IsGlobalUnicast() {
		return nil, errors.New("the website needs a separate unicast IP address and a valid port")
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	for _, address := range addresses {
		prefix, err := netip.ParsePrefix(address.String())
		if err == nil && prefix.Addr().Unmap() == ip.Unmap() {
			return nil, errors.New("the website IP must differ from the CDN node IP")
		}
	}
	if port == "" {
		return nil, errors.New("an IP website address needs an explicit port")
	}
	target.Host = net.JoinHostPort(ip.Unmap().String(), port)
	target.Path, target.RawPath = "", ""
	return target, nil
}

func checkWebsite(ctx context.Context, host string, target *url.URL) error {
	transport := websiteTransport()
	defer transport.CloseIdleConnections()
	client := http.Client{
		Transport:     transport,
		Timeout:       4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return err
	}
	req.Host = websiteHost(target, host)
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = response.Body.Close()
	if response.StatusCode >= 500 {
		return fmt.Errorf("website returned %s", response.Status)
	}
	return nil
}

func prepareConfig(ctx context.Context, config, previous CdnOriginConfig, probe bool) (CdnOriginConfig, error) {
	normalized := CdnOriginConfig{Port: config.Port, Rules: make([]CdnOriginRule, 0, len(config.Rules))}
	if len(config.Rules) > 32 || config.Port < 0 || config.Port > 65535 || config.Port == 0 && len(config.Rules) != 0 {
		return CdnOriginConfig{}, errors.New("choose a valid CDN origin port and up to 32 domains")
	}
	seen := map[string]bool{}
	previousTargets := make(map[string]string, len(previous.Rules))
	for _, rule := range previous.Rules {
		previousTargets[rule.Host] = rule.WebsiteURL
	}
	for _, rule := range config.Rules {
		host, err := netsafe.NormalizeHost(strings.TrimSuffix(strings.TrimSpace(rule.Host), "."))
		if err != nil || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
			return CdnOriginConfig{}, errors.New("enter a CDN domain")
		}
		rule.Host = strings.ToLower(host)
		if seen[rule.Host] {
			return CdnOriginConfig{}, fmt.Errorf("duplicate CDN domain %s", rule.Host)
		}
		seen[rule.Host] = true
		target, err := normalizeWebsite(rule.WebsiteURL)
		if err != nil {
			return CdnOriginConfig{}, fmt.Errorf("%s: %w", rule.Host, err)
		}
		rule.WebsiteURL = target.String()
		rule.InboundTag = strings.TrimSpace(rule.InboundTag)
		if probe {
			inbound, err := readInbound(ctx, rule.InboundTag)
			if err != nil {
				return CdnOriginConfig{}, fmt.Errorf("%s: select an enabled local XHTTP inbound: %w", rule.Host, err)
			}
			rule.XhttpPath = inbound.path
		} else if rule.XhttpPath, err = normalizeXhttpPath(rule.XhttpPath); err != nil {
			return CdnOriginConfig{}, err
		}
		if probe && previousTargets[rule.Host] != rule.WebsiteURL {
			if err := checkWebsite(ctx, rule.Host, target); err != nil {
				return CdnOriginConfig{}, fmt.Errorf("%s: website is unreachable from the node: %w", rule.Host, err)
			}
		}
		normalized.Rules = append(normalized.Rules, rule)
	}
	return normalized, nil
}
