package job

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/cascade"
)

type bridgeCheckTransport func(*http.Request) (*http.Response, error)

func (f bridgeCheckTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestBridgeBlockCheckRemembersOfflineBridgeAndNotifiesOncePerBlock(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	const address = "bridge.example"
	const name = "Bridge"
	exitID := 2
	template, err := cascade.ParseTemplate(`{"outbounds":[{"protocol":"vless","tag":"exit","settings":{"address":"exit.example","port":443}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := &cascade.Snapshot{
		Nodes: []*model.Node{
			{Id: 1, Name: name, Address: address, Enable: true},
			{Id: exitID, Name: "Exit", Address: "exit.example", Enable: true},
		},
		Inbounds:   []*model.Inbound{{NodeID: &exitID, Port: 443, Protocol: model.VLESS}},
		Templates:  map[int]*cascade.Template{1: template},
		NodeErrors: map[int]string{},
	}
	response := `{"blocked":true}`
	var checked []string
	var notices []string
	check := func(req *http.Request) (*http.Response, error) {
		checked = append(checked, req.URL.Query().Get("target"))
		rec := httptest.NewRecorder()
		if req.Method != http.MethodGet || req.URL.Path != "/api/v1/check" {
			t.Errorf("unexpected request %s %s", req.Method, req.URL)
		}
		fmt.Fprint(rec, response)
		return rec.Result(), nil
	}
	newJob := func() *BridgeBlockCheckJob {
		j := NewBridgeBlockCheckJob(t.Context(), func(_ context.Context, nodeName, target string, notified []int64) []int64 {
			if slices.Contains(notified, int64(42)) {
				return notified
			}
			notices = append(notices, nodeName+" "+target)
			return append(notified, 42)
		})
		j.loadSnapshot = func(context.Context) (*cascade.Snapshot, error) { return snapshot, nil }
		j.client.Transport = bridgeCheckTransport(check)
		return j
	}
	set := func(checks, telegram bool) {
		t.Helper()
		settings := &service.SettingService{}
		values, err := settings.GetAllSetting()
		if err != nil {
			t.Fatal(err)
		}
		values.BridgeBlockCheckEnabled = checks
		values.BridgeBlockTelegramEnabled = telegram
		if err := settings.UpdateAllSetting(values, service.SecretClears{}); err != nil {
			t.Fatal(err)
		}
	}

	j := newJob()
	j.Run()
	if len(checked) != 0 || len(notices) != 0 {
		t.Fatalf("disabled: checks %v, notices %v", checked, notices)
	}
	set(true, false)
	j.Run()
	if !slices.Equal(checked, []string{address}) || len(notices) != 0 {
		t.Fatalf("monitoring only: checks %v, notices %v", checked, notices)
	}

	set(true, true)
	snapshot.NodeErrors[1] = "offline"
	delete(snapshot.Templates, 1)
	j = newJob()
	j.Run()
	j = newJob()
	j.Run()
	response = `{}`
	j.Run()
	response = `{"blocked":true}`
	j.Run()
	if len(checked) != 5 || !slices.Equal(notices, []string{name + " " + address}) {
		t.Fatalf("offline, restart, and unknown result: checks %v, notices %v", checked, notices)
	}

	response = `{"blocked":false}`
	j.Run()
	response = `{"blocked":true}`
	j.Run()
	want := []string{name + " " + address, name + " " + address}
	if !slices.Equal(notices, want) {
		t.Fatalf("blocked again: notices %v, want %v", notices, want)
	}

	set(false, true)
	j.Run()
	if len(checked) != 7 || !slices.Equal(notices, want) {
		t.Fatalf("disabled checks with Telegram enabled: checks %v, notices %v", checked, notices)
	}
}
