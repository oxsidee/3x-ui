package tgbot

import (
	"context"
	"fmt"
	"slices"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"
)

func (t *Tgbot) SendBridgeBlockNotice(ctx context.Context, name, address string, notified []int64) []int64 {
	bot := liveBot()
	if bot == nil || !t.IsRunning() {
		return notified
	}
	msg := fmt.Sprintf("%s\n%s (%s)", t.I18nBot("tgbot.messages.bridgeBlocked"), name, address)
	for _, chatID := range adminSnapshot() {
		if ctx.Err() != nil {
			break
		}
		if slices.Contains(notified, chatID) {
			continue
		}
		_, err := bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:          tu.ID(chatID),
			MessageThreadID: adminTopic(chatID),
			Text:            msg,
		})
		if err != nil {
			logger.Warning("bridge block check: send Telegram notification:", err)
			continue
		}
		notified = append(notified, chatID)
	}
	return notified
}
