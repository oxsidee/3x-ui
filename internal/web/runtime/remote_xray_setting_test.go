package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

type staticProxy string

func (p staticProxy) NodeEgressProxyURL(int) string { return string(p) }

func TestOutboundCheckOutlastsTheDefaultNodeTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(remoteHTTPTimeout + 500*time.Millisecond)
		_, _ = w.Write([]byte(`{"success":true,"obj":{"success":true,"delay":10400}}`))
	}))
	t.Cleanup(server.Close)
	remote := NewRemote(&model.Node{
		Id: 1, Name: "slow", Scheme: "http", Address: "203.0.113.9", Port: 2053, BasePath: "/",
		ApiToken: "token", Enable: true, OutboundTag: "inner-nl",
	}, staticProxy(server.URL))

	result, err := remote.TestOutbound(context.Background(), `{"tag":"to-fr1"}`, `[]`)
	if err != nil {
		t.Fatalf("a slow but successful check is reported as a failure: %v", err)
	}
	if !result.Success || result.Delay != 10400 {
		t.Fatalf("result = %+v", result)
	}
}
