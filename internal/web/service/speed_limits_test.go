package service

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func readSpeedLimits(t *testing.T) map[string]int64 {
	t.Helper()
	data, err := os.ReadFile(xray.GetSpeedLimitsPath())
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]int64
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	return out
}

func TestSpeedLimits_ReachNodeProjectionOnlyForTheLimitedConnection(t *testing.T) {
	f := seedConnFixture(t)
	s := &ClientService{}
	r := ConnectionLimitResolver{}
	links, err := s.SetConnectionLimits(f.ivan.Id, []ConnectionLimitInput{{InboundId: f.cascade.Id, SpeedLimit: 50}})
	if err != nil {
		t.Fatal(err)
	}
	stored := map[int]int{}
	for _, l := range links {
		stored[l.InboundId] = l.SpeedLimit
	}
	if stored[f.cascade.Id] != 50 || stored[f.bs.Id] != 0 {
		t.Fatalf("stored speed limits = %v", stored)
	}

	limited := settingsClients(t, r.ProjectInboundSettings(f.node.Id, &f.cascade, runtime.NodeSideTag(f.node.Id, f.cascade.Tag)))
	if got := limited["Ivan~in-10001-tcp"]["speedLimit"]; got != float64(50) {
		t.Fatalf("cascade speedLimit = %v", got)
	}
	other := settingsClients(t, r.ProjectInboundSettings(f.node.Id, &f.bs, runtime.NodeSideTag(f.node.Id, f.bs.Tag)))
	if got, present := other["Ivan~in-8080-tcp"]["speedLimit"]; present {
		t.Fatalf("speed limit leaked to another connection: %v", got)
	}
	client := r.ProjectClient(f.node.Id, &f.cascade, "in-10001-tcp", model.Client{Email: "Ivan", Enable: true})
	if client.SpeedLimit != 50 {
		t.Fatalf("projected client speed = %d", client.SpeedLimit)
	}

	snap := &runtime.TrafficSnapshot{Inbounds: []*model.Inbound{{
		Tag: "in-10001-tcp", Protocol: model.VLESS,
		Settings: `{"clients":[{"email":"Ivan~in-10001-tcp","speedLimit":50,"enable":true}]}`,
	}}}
	r.TranslateSnapshot(f.node.Id, snap)
	back := settingsClients(t, snap.Inbounds[0].Settings)
	if got, present := back["Ivan"]["speedLimit"]; present {
		t.Fatalf("node speed limit adopted as a client-wide one: %v", got)
	}

	if _, err := s.SetConnectionLimits(f.ivan.Id, []ConnectionLimitInput{{InboundId: f.cascade.Id, SpeedLimit: -1}}); err == nil || err.Error() != "connection limits must not be negative" {
		t.Fatalf("negative speed limit: %v", err)
	}
	if _, err := s.SetConnectionLimits(f.ivan.Id, []ConnectionLimitInput{{InboundId: f.local.Id, SpeedLimit: 5}}); err == nil {
		t.Fatal("speed limit accepted on a local inbound")
	}
}

func TestSpeedLimits_NodeWritesXrayFileFromPushedClients(t *testing.T) {
	f := seedConnFixture(t)
	t.Setenv("XUI_BIN_FOLDER", t.TempDir())
	s := &ClientService{}
	pushed := []model.Client{
		{Email: "Ivan~in-443-tcp", ID: f.ivan.UUID, Enable: true, SpeedLimit: 8},
		{Email: "Hope~in-443-tcp", ID: f.hope.UUID, Enable: true},
	}
	if err := s.SyncInbound(nil, f.local.Id, pushed); err != nil {
		t.Fatal(err)
	}
	if err := SyncSpeedLimits(); err != nil {
		t.Fatal(err)
	}
	if got := readSpeedLimits(t); len(got) != 1 || got["Ivan~in-443-tcp"] != 1_000_000 {
		t.Fatalf("limits file = %v", got)
	}

	var rec model.ClientRecord
	if err := database.GetDB().Where("email = ?", "Ivan~in-443-tcp").First(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if rec.ToClient().SpeedLimit != 8 {
		t.Fatalf("record lost the speed limit: %+v", rec)
	}

	pushed[0].SpeedLimit = 0
	if err := s.SyncInbound(nil, f.local.Id, pushed); err != nil {
		t.Fatal(err)
	}
	if err := SyncSpeedLimits(); err != nil {
		t.Fatal(err)
	}
	if got := readSpeedLimits(t); len(got) != 0 {
		t.Fatalf("removed limit stayed in the file: %v", got)
	}
}

func TestSpeedLimits_NodeClientAPIAddsChangesAndRemovesTheLimit(t *testing.T) {
	f := seedConnFixture(t)
	t.Setenv("XUI_BIN_FOLDER", t.TempDir())
	s := &ClientService{}
	inbounds := &InboundService{}
	const email = "Lena~in-443-tcp"
	client := model.Client{Email: email, ID: "33333333-3333-4333-8333-333333333333", SubID: "s-lena", Enable: true, SpeedLimit: 8}
	if _, err := s.Create(inbounds, &ClientCreatePayload{Client: client, InboundIds: []int{f.local.Id}}); err != nil {
		t.Fatal(err)
	}
	check := func(step string, want map[string]int64) {
		t.Helper()
		if err := SyncSpeedLimits(); err != nil {
			t.Fatal(err)
		}
		got := readSpeedLimits(t)
		if len(got) != len(want) || got[email] != want[email] {
			t.Fatalf("%s: limits file = %v, want %v", step, got, want)
		}
		var ib model.Inbound
		if err := database.GetDB().First(&ib, f.local.Id).Error; err != nil {
			t.Fatal(err)
		}
		stored, _ := settingsClients(t, ib.Settings)[email]["speedLimit"].(float64)
		if int64(stored)*bytesPerMegabit != want[email] {
			t.Fatalf("%s: inbound settings speedLimit = %v", step, stored)
		}
	}
	check("add", map[string]int64{email: 1_000_000})

	client.SpeedLimit = 16
	if _, err := s.UpdateByEmail(inbounds, email, client, 0, f.local.Id); err != nil {
		t.Fatal(err)
	}
	check("change", map[string]int64{email: 2_000_000})

	client.SpeedLimit = 0
	if _, err := s.UpdateByEmail(inbounds, email, client, 0, f.local.Id); err != nil {
		t.Fatal(err)
	}
	check("remove", map[string]int64{})
}

func TestSpeedLimits_NodeInboundPushFromMasterUpdatesTheLimit(t *testing.T) {
	f := seedConnFixture(t)
	t.Setenv("XUI_BIN_FOLDER", t.TempDir())
	inbounds := &InboundService{FromNodeSync: true}
	const email = "Lena~in-443-tcp"
	for _, speed := range []int{8, 16, 0} {
		var ib model.Inbound
		if err := database.GetDB().First(&ib, f.local.Id).Error; err != nil {
			t.Fatal(err)
		}
		entry := map[string]any{"id": "33333333-3333-4333-8333-333333333333", "email": email, "subId": "s-lena", "enable": true}
		if speed > 0 {
			entry["speedLimit"] = speed
		}
		raw, err := json.Marshal(map[string]any{"clients": []any{entry}, "decryption": "none"})
		if err != nil {
			t.Fatal(err)
		}
		ib.Settings = string(raw)
		if _, _, err := inbounds.UpdateInbound(&ib); err != nil {
			t.Fatal(err)
		}
		if err := SyncSpeedLimits(); err != nil {
			t.Fatal(err)
		}
		if got := readSpeedLimits(t)[email]; got != int64(speed)*bytesPerMegabit {
			t.Fatalf("pushed %d Mbit/s, limits file has %d B/s", speed, got)
		}
	}
}
