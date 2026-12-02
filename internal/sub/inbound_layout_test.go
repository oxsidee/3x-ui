package sub

import (
	"errors"
	"net/url"
	"slices"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestSubscriptionLayoutOrdersGroupsAndConnections(t *testing.T) {
	seedSubDB(t)
	first := seedSubInbound(t, "layout", "first", 34421, 1, tcpTLSStream)
	second := seedSubInbound(t, "layout", "second", 34422, 2, tcpTLSStream)
	third := seedSubInbound(t, "layout", "third", 34423, 3, tcpTLSStream)
	seedSubBalancer(t, &model.SubBalancer{
		Remark: "balanced", Strategy: "random", InboundIds: []int{second.Id},
		SortOrder: -1, Enabled: true, HideMembers: true,
	})
	seedHost(t, &model.Host{InboundId: first.Id, SortOrder: 1, Address: "first.example.com", Port: 443, Security: "tls"})
	seedHost(t, &model.Host{InboundId: third.Id, SortOrder: 2, Address: "third.example.com", Port: 443, Security: "tls"})
	setHostSortMode(t, "hosts-first")

	groups := []model.InboundLayoutGroup{
		{ID: "saved", Name: "Saved", InboundIDs: []int{third.Id, second.Id}},
		{ID: model.InboundGroupUngrouped},
		{ID: model.InboundGroupService},
	}
	if _, err := database.SaveInboundLayout(first.UserId, 0, groups); err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveInboundLayout(first.UserId, 0, groups); !errors.Is(err, database.ErrInboundLayoutConflict) {
		t.Fatalf("editing a stale layout: %v", err)
	}
	s := NewSubService("")
	links, _, _, _, err := s.GetSubs("layout", "req.example.com")
	if err != nil {
		t.Fatal(err)
	}
	var addresses []string
	for _, link := range links {
		parsed, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		addresses = append(addresses, parsed.Host)
	}
	if want := []string{"third.example.com:443", "203.0.113.5:34422", "first.example.com:443"}; !slices.Equal(addresses, want) {
		t.Fatalf("raw subscription order = %v, want %v", addresses, want)
	}
	rawJSON, _, err := NewSubJsonService("", "", "", "", s).GetJson("layout", "req.example.com", true)
	if err != nil {
		t.Fatal(err)
	}
	var remarks []string
	for _, doc := range parseSubJsonDocs(t, rawJSON) {
		remarks = append(remarks, doc["remarks"].(string))
	}
	if want := []string{"third-third@e", "balanced", "first-first@e"}; !slices.Equal(remarks, want) {
		t.Fatalf("JSON subscription order = %v, want %v", remarks, want)
	}
	rawClash, _, err := NewSubClashService(false, "", false, s).GetClash("layout", "req.example.com")
	if err != nil {
		t.Fatal(err)
	}
	var clash clashDoc
	if err := yaml.Unmarshal([]byte(rawClash), &clash); err != nil {
		t.Fatal(err)
	}
	if len(clash.Groups) == 0 {
		t.Fatal("Clash subscription omitted the selector")
	}
	if got, want := clash.Groups[0].Proxies, []string{"third-third@e", "balanced", "first-first@e", "DIRECT"}; !slices.Equal(got, want) {
		t.Fatalf("Clash selector order = %v, want %v", got, want)
	}
}
