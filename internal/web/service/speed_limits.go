package service

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const bytesPerMegabit = 125_000

func SyncSpeedLimits() error {
	var rows []model.ClientRecord
	if err := database.GetDB().Select("email", "speed_limit").Where("speed_limit > 0").Find(&rows).Error; err != nil {
		return err
	}
	limits := make(map[string]int64, len(rows))
	for _, row := range rows {
		limits[row.Email] = int64(row.SpeedLimit) * bytesPerMegabit
	}
	return xray.WriteSpeedLimits(limits)
}
