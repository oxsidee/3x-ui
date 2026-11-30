package cascade

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func (w *world) edit(req EditRequest) *Job {
	w.t.Helper()
	return w.run(w.engine.Edit(req))
}

func (w *world) editFails(req EditRequest) *Job {
	w.t.Helper()
	job, err := w.engine.Edit(req)
	if err != nil {
		w.t.Fatalf("start job: %v", err)
	}
	for i := 0; i < 600 && Jobs.Running(); i++ {
		sleepShort()
	}
	done := Jobs.Current()
	if done.ID != job.ID || done.Status != JobFailed {
		w.t.Fatalf("job status = %s, want failed; log %v", done.Status, done.Log)
	}
	return done
}

func (w *world) reload(ib *model.Inbound) *model.Inbound {
	w.t.Helper()
	fresh, err := w.engine.Inbounds.GetInbound(ib.Id)
	if err != nil {
		w.t.Fatalf("inbound %s: %v", ib.Remark, err)
	}
	return fresh
}

func (w *world) mainTarget(tag string) VlessTarget {
	w.t.Helper()
	for _, target := range mainTargets() {
		if target.Tag == tag {
			return target
		}
	}
	w.t.Fatalf("main outbound %s is missing", tag)
	return VlessTarget{}
}

func (w *world) email(email string) bool {
	_, err := w.engine.Clients.GetRecordByEmail(nil, email)
	return err == nil
}

func TestEditFormDescribesTheCascadeOfANode(t *testing.T) {
	w := newWorld(t)
	form, err := w.engine.EditForm(w.byName["SP-1"].Id)
	if err != nil {
		t.Fatal(err)
	}
	if form.Role != RoleExit || form.EntrySNI != "zoom.us" || len(form.Connections) != 1 {
		t.Fatalf("form = %+v", form)
	}
	got := form.Connections[0]
	if got.Name != "🇪🇸Испания" || got.Port != 10002 || got.SNI != "avito.ru" || fmt.Sprint(got.Bridges) != "[RU-1]" {
		t.Fatalf("connection = %+v", got)
	}
	if len(form.Peers) != 1 || form.Peers[0].Name != "RU-1" || !form.Peers[0].Linked {
		t.Fatalf("peers = %+v", form.Peers)
	}
}

func TestRenameExitNodeUpdatesTheWholeChain(t *testing.T) {
	w := newWorld(t)
	w.edit(EditRequest{NodeID: w.byName["SP-1"].Id, Name: "ES-2"})

	if node, _ := w.engine.findNode("ES-2"); node == nil {
		t.Fatal("node is not renamed")
	}
	if !w.email("relay-ru1-es2") || w.email("relay-ru1-sp1") {
		t.Fatal("relay client is not renamed")
	}
	if got := w.uuid("relay-ru1-es2"); got != relaySPID {
		t.Fatalf("relay client lost its id: %s", got)
	}
	template := w.nodes["RU-1"].parsed(t)
	if template.Outbound("to-es2") == nil || strings.Contains(w.nodes["RU-1"].template, "to-sp1") {
		t.Fatalf("outbound is not renamed:\n%s", w.nodes["RU-1"].template)
	}
	if got := w.route("RU-1", w.ruSP); got != "to-es2" {
		t.Fatalf("Spain is routed to %s", got)
	}
	if got, want := w.reload(w.spRelay).Remark, "🇪🇸ES-2 вход каскада (RU-1→ES-2)"; got != want {
		t.Fatalf("entry remark = %q, want %q", got, want)
	}
	if got := w.reload(w.ruSP).Remark; got != "🇪🇸Испания" {
		t.Fatalf("client connection name changed: %q", got)
	}
}

func TestRenameBridgeNodeRenamesItsRelayClients(t *testing.T) {
	w := newWorld(t)
	w.edit(EditRequest{NodeID: w.byName["RU-1"].Id, Name: "RU-9"})

	for _, email := range []string{"relay-ru9-sp1", "relay-ru9-nl1"} {
		if !w.email(email) {
			t.Fatalf("%s is missing", email)
		}
	}
	if got, want := w.reload(w.nlRelay).Remark, "🇳🇱NL-1 вход каскада (RU-9→NL-1)"; got != want {
		t.Fatalf("entry remark = %q, want %q", got, want)
	}
	w.nodes["RU-9"] = w.nodes["RU-1"]
	if got := w.target("RU-9", "to-nl1").ID; got != w.uuid("relay-ru9-nl1") {
		t.Fatalf("the outbound no longer matches its relay client: %s", got)
	}
}

func TestEditConnectionRenamesPortAndDomainEverywhere(t *testing.T) {
	w := newWorld(t)
	w.edit(EditRequest{NodeID: w.byName["SP-1"].Id, Connections: []ConnectionEdit{
		{Key: connectionKey("🇪🇸Испания", false), Name: "🇪🇸Мадрид", Port: 10005, SNI: "www.yandex.ru"},
	}})

	inbound := w.reload(w.ruSP)
	if inbound.Remark != "🇪🇸Мадрид" || inbound.Port != 10005 || sniOf(inbound) != "www.yandex.ru" {
		t.Fatalf("bridge inbound = %q :%d %s", inbound.Remark, inbound.Port, sniOf(inbound))
	}
	if !strings.Contains(inbound.StreamSettings, `"www.yandex.ru:443"`) {
		t.Fatalf("reality target is not changed: %s", inbound.StreamSettings)
	}
	if got := w.route("RU-1", inbound); got != "to-sp1" {
		t.Fatalf("Мадрид is routed to %s", got)
	}
	if template := w.nodes["RU-1"].parsed(t); template.DefaultRoute([]string{"in-10002-tcp"}, 10002) != "blocked" {
		t.Fatalf("rules of the old port are left:\n%s", w.nodes["RU-1"].template)
	}
	balancers := w.balancers()
	if got := balancers["🇪🇸Мадрид hide=false"]; fmt.Sprint(got) != fmt.Sprint([]int{w.ruSP.Id}) {
		t.Fatalf("balancers = %v", balancers)
	}
	entry := w.inbound("SP-1", 10005)
	if entry == nil || w.inbound("SP-1", 10002) != nil {
		t.Fatal("the cascade entry is not moved to the new port")
	}
	if got := w.emails(entry.Id); fmt.Sprint(got) != "[relay-ru1-sp1:xtls-rprx-vision]" {
		t.Fatalf("entry clients = %v", got)
	}
	if got := w.target("RU-1", "to-sp1"); got.Port != 10005 || got.ID != relaySPID {
		t.Fatalf("bridge outbound = %+v", got)
	}
	if got := w.mainTarget("inner-nl"); got.Port != 10001 {
		t.Fatalf("main outbound of another connection changed: %+v", got)
	}
	var link model.ClientInbound
	database.GetDB().Where("inbound_id = ? AND total_gb > 0", inbound.Id).First(&link)
	if link.TotalGB != 10<<30 {
		t.Fatalf("connection limit is lost: %+v", link)
	}
}

func TestEditConnectionMovesTheMainOutboundWithIt(t *testing.T) {
	w := newWorld(t)
	w.edit(EditRequest{NodeID: w.byName["NL-1"].Id, Connections: []ConnectionEdit{
		{Key: connectionKey("🇳🇱Нидерланды", false), Port: 10007, SNI: "www.ozon.ru"},
	}})
	if got := w.mainTarget("inner-nl"); got.Port != 10007 || got.SNI != "www.ozon.ru" || got.Address != ru1Address {
		t.Fatalf("the panel would lose the way to its nodes: %+v", got)
	}
}

func TestEditEntryDomainSwitchesBridges(t *testing.T) {
	w := newWorld(t)
	w.edit(EditRequest{NodeID: w.byName["SP-1"].Id, EntrySNI: "www.cloudflare.com"})
	if got := serverNames(w.reload(w.spRelay).StreamSettings); fmt.Sprint(got) != "[www.cloudflare.com]" {
		t.Fatalf("entry server names = %v", got)
	}
	if got := w.target("RU-1", "to-sp1").SNI; got != "www.cloudflare.com" {
		t.Fatalf("bridge outbound domain = %s", got)
	}
	if got := sniOf(w.reload(w.ruSP)); got != "avito.ru" {
		t.Fatalf("client domain changed: %s", got)
	}
}

func TestMoveExitToANewServerSwitchesOnlyAfterTheCheck(t *testing.T) {
	w := newWorld(t)
	w.servers["203.0.113.50"] = &fakeNode{template: defaultTemplate}
	w.nodes["RU-1"].broken = "203.0.113.50"
	request := EditRequest{NodeID: w.byName["SP-1"].Id, Address: "203.0.113.50", SshAccessID: w.access}

	w.editFails(request)
	if w.target("RU-1", "to-sp1").Address != sp1Address || w.node("SP-1").Address != sp1Address {
		t.Fatal("a server that does not pass the check must not take over")
	}

	w.nodes["RU-1"].broken = ""
	w.edit(request)
	if got := w.target("RU-1", "to-sp1"); got.Address != "203.0.113.50" || got.ID != relaySPID {
		t.Fatalf("bridge outbound = %+v", got)
	}
	if got := w.node("SP-1").Address; got != "203.0.113.50" {
		t.Fatalf("node address = %s", got)
	}
	if !slices.Contains(w.deployed, "203.0.113.50") {
		t.Fatalf("inbounds are not copied: %v", w.deployed)
	}
}

func TestMoveBridgeToANewServerCopiesRoutingAndRepointsThePanel(t *testing.T) {
	w := newWorld(t)
	server := &fakeNode{template: defaultTemplate}
	w.servers["203.0.113.60"] = server
	w.engine.Provision = func(_ context.Context, req ProvisionRequest, _ func(string)) (*ProvisionResult, error) {
		return &ProvisionResult{Address: req.Address, Port: req.PanelPort, BasePath: "/new/", Token: "new", Pin: strings.Repeat("cd", 32), Fresh: true}, nil
	}
	w.edit(EditRequest{NodeID: w.byName["RU-1"].Id, Address: "203.0.113.60", SshAccessID: w.access})

	copied := server.parsed(t)
	if copied.Outbound("to-sp1") == nil || copied.Outbound("to-nl1") == nil {
		t.Fatalf("routing is not copied:\n%s", server.template)
	}
	if got := w.mainTarget("inner-nl").Address; got != "203.0.113.60" {
		t.Fatalf("main outbound points to %s", got)
	}
	node := w.node("RU-1")
	if node.Address != "203.0.113.60" || node.BasePath != "/new/" {
		t.Fatalf("node = %s %s", node.Address, node.BasePath)
	}
}

func TestEditBridgesOfAnExit(t *testing.T) {
	w := newWorld(t)
	w.run(w.engine.Add(w.bridgeRequest()))
	sp := w.inbound("RU-2", 10002)
	spain := w.byName["SP-1"].Id

	w.edit(EditRequest{NodeID: spain, PeerIDs: []int{w.byName["RU-1"].Id}})
	if w.inbound("RU-2", 10002) != nil || w.inbound("RU-2", 10001) == nil {
		t.Fatal("only the Spain connection must leave RU-2")
	}
	if w.nodes["RU-2"].parsed(t).Outbound("to-sp1") != nil || w.email("relay-ru2-sp1") {
		t.Fatal("route or relay client of the pair is left")
	}
	if got := w.balancers()["🇪🇸Испанияzzzz hide=true"]; slices.Contains(got, sp.Id) || !slices.Contains(got, w.ruSP.Id) {
		t.Fatalf("balancer = %v", got)
	}

	w.edit(EditRequest{NodeID: spain, PeerIDs: []int{w.byName["RU-1"].Id, w.node("RU-2").Id}})
	restored := w.inbound("RU-2", 10002)
	if restored == nil || restored.ExcludeFromSub {
		t.Fatalf("connection is not restored: %+v", restored)
	}
	if got := w.route("RU-2", restored); got != "to-sp1" {
		t.Fatalf("restored route = %s", got)
	}
	if got := w.target("RU-2", "to-sp1").ID; got != w.uuid("relay-ru2-sp1") {
		t.Fatalf("restored outbound uses %s", got)
	}
	if !slices.Contains(w.balancers()["🇪🇸Испанияzzzz hide=true"], restored.Id) {
		t.Fatalf("restored connection is not balanced: %v", w.balancers())
	}
}

func TestEditPlanBlocksBreakingChanges(t *testing.T) {
	w := newWorld(t)
	spain := w.byName["SP-1"].Id
	cases := []struct {
		name string
		req  EditRequest
		code string
	}{
		{"nothing to do", EditRequest{NodeID: spain, Name: "SP-1"}, "nothingToChange"},
		{"last bridge of an exit", EditRequest{NodeID: w.byName["RU-1"].Id, PeerIDs: []int{w.byName["NL-1"].Id}}, "lastBridgeKept"},
		{"name of another exit", EditRequest{NodeID: spain, Connections: []ConnectionEdit{{Key: connectionKey("🇪🇸Испания", false), Name: "🇳🇱Нидерланды"}}}, "connectionNameTaken"},
		{"port of another connection", EditRequest{NodeID: spain, Connections: []ConnectionEdit{{Key: connectionKey("🇪🇸Испания", false), Port: 10001}}}, "portBusy"},
		{"server move without access", EditRequest{NodeID: spain, Address: "203.0.113.70"}, "sshRequired"},
		{"address of another node", EditRequest{NodeID: spain, Address: nl1Address, SshAccessID: w.access}, "addressTaken"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan, err := w.engine.PlanEdit(c.req)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(plan.Blockers, func(n Note) bool { return n.Code == c.code }) {
				t.Fatalf("blockers = %+v, want %s", plan.Blockers, c.code)
			}
		})
	}
}
