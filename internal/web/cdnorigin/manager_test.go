package cdnorigin

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestCdnOriginKeepsWorkingListenerWhenNewPortIsUnavailable(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	ctx := context.Background()
	xhttp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "XHTTP")
	}))
	defer xhttp.Close()
	xhttpURL, err := url.Parse(xhttp.URL)
	if err != nil {
		t.Fatal(err)
	}
	xhttpPort, err := strconv.Atoi(xhttpURL.Port())
	if err != nil {
		t.Fatal(err)
	}
	inbound := model.Inbound{
		Tag: "in-cdn-test", Enable: true, Listen: "127.0.0.1", Port: xhttpPort, Protocol: model.VLESS,
		StreamSettings: `{"network":"xhttp","security":"none","xhttpSettings":{"path":"/stream"}}`,
	}
	if err := database.GetDB().Create(&inbound).Error; err != nil {
		t.Fatal(err)
	}
	unavailable, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer unavailable.Close()
	free, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	config := CdnOriginConfig{Port: port, Rules: []CdnOriginRule{{
		Host: "cdn.example.com", InboundTag: inbound.Tag, XhttpPath: "/stream", WebsiteURL: "http://203.0.113.10:8081",
	}}}
	if err := persistConfig(ctx, config); err != nil {
		t.Fatal(err)
	}
	var manager Manager
	if err := manager.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	config.Port = unavailable.Addr().(*net.TCPAddr).Port
	if err := manager.Save(ctx, config); err == nil {
		t.Fatal("saving CDN origin succeeded with an occupied port")
	}
	view, err := manager.View(ctx)
	if err != nil || !view.Running || view.Config.Port != port || len(view.Inbounds) != 1 || view.Inbounds[0].Path != "/stream" {
		t.Fatalf("origin configuration changed after failed save: %+v, %v", view, err)
	}
	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+"/stream/session?pad=abc", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "cdn.example.com"
	client := &http.Client{Timeout: 2 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if readErr != nil || res.StatusCode != http.StatusOK || string(body) != "XHTTP" {
		t.Fatalf("old listener returned %d %q, want XHTTP: %v", res.StatusCode, body, readErr)
	}

	if err := manager.Save(ctx, CdnOriginConfig{}); err != nil {
		t.Fatal(err)
	}
	var reloaded Manager
	defer reloaded.Close()
	if err := reloaded.Start(ctx); err != nil {
		t.Fatal(err)
	}
	view, err = reloaded.View(ctx)
	if err != nil || view.Running || len(view.Config.Rules) != 0 {
		t.Fatalf("removed route was retained after restart: %+v, %v", view, err)
	}
}
