package tgbot

import (
	"slices"
	"strings"
	"testing"
)

func TestBridgeBlockNoticeSendsOnlyToAdminsWithoutDelivery(t *testing.T) {
	srv, calls := noticeServer(t)
	defer srv.Close()
	swapTestBot(t, srv.URL)
	setTestAdmins(t, 11, 22)
	tb := initReportDB(t)

	notified := tb.SendBridgeBlockNotice(t.Context(), "Bridge <1>", "bridge.example", []int64{11})
	notified = tb.SendBridgeBlockNotice(t.Context(), "Bridge <1>", "bridge.example", notified)
	if !slices.Equal(notified, []int64{11, 22}) {
		t.Fatalf("notified chats = %v, want [11 22]", notified)
	}
	got := calls()
	if len(got) != 1 || got[0].Method != "sendMessage" || got[0].Payload["chat_id"] != float64(22) {
		t.Fatalf("Telegram calls = %v, want one message to chat 22", got)
	}
	msg, _ := got[0].Payload["text"].(string)
	if !strings.HasSuffix(msg, "\nBridge <1> (bridge.example)") {
		t.Fatalf("Telegram message = %q, want bridge name and address", msg)
	}
}
