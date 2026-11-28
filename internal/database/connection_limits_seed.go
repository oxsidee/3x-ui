package database

import (
	"encoding/json"
	"slices"
	"strings"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const clientLimitsToConnectionsSeeder = "ClientLimitsMovedToConnections"

func seedClearClientLevelLimits() error {
	var count int64
	if err := db.Model(&model.HistoryOfSeeders{}).Where("seeder_name = ?", clientLimitsToConnectionsSeeder).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var inbounds []model.Inbound
		if err := tx.Select("id", "tag", "settings").Find(&inbounds).Error; err != nil {
			return err
		}
		pushedByMaster := connectionEmailMatcher(inbounds)
		if err := clearRowsByEmail(tx, &model.ClientRecord{}, pushedByMaster, map[string]any{
			"total_gb": 0, "limit_ip": 0, "limit_hwid": 0, "expiry_time": 0,
		}); err != nil {
			return err
		}
		if err := clearRowsByEmail(tx, &xray.ClientTraffic{}, pushedByMaster, map[string]any{
			"total": 0, "expiry_time": 0,
		}); err != nil {
			return err
		}
		for _, ib := range inbounds {
			cleared, changed := clearSettingsClientLimits(ib.Settings, pushedByMaster)
			if !changed {
				continue
			}
			if err := tx.Model(&model.Inbound{}).Where("id = ?", ib.Id).Update("settings", cleared).Error; err != nil {
				return err
			}
		}
		return tx.Create(&model.HistoryOfSeeders{SeederName: clientLimitsToConnectionsSeeder}).Error
	})
}

func connectionEmailMatcher(inbounds []model.Inbound) func(string) bool {
	tags := make(map[string]struct{}, len(inbounds))
	for _, ib := range inbounds {
		tags[ib.Tag] = struct{}{}
	}
	return func(email string) bool {
		idx := strings.LastIndex(email, "~")
		if idx <= 0 {
			return false
		}
		_, ok := tags[email[idx+1:]]
		return ok
	}
}

func clearRowsByEmail(tx *gorm.DB, table any, keep func(string) bool, values map[string]any) error {
	var rows []struct {
		Id    int
		Email string
	}
	if err := tx.Model(table).Select("id", "email").Find(&rows).Error; err != nil {
		return err
	}
	ids := make([]int, 0, len(rows))
	for _, row := range rows {
		if !keep(row.Email) {
			ids = append(ids, row.Id)
		}
	}
	for batch := range slices.Chunk(ids, 400) {
		if err := tx.Model(table).Where("id IN ?", batch).Updates(values).Error; err != nil {
			return err
		}
	}
	return nil
}

func clearSettingsClientLimits(raw string, keep func(string) bool) (string, bool) {
	var settings map[string]any
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return raw, false
	}
	clients, ok := settings["clients"].([]any)
	if !ok {
		return raw, false
	}
	changed := false
	for _, item := range clients {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if email, _ := entry["email"].(string); keep(email) {
			continue
		}
		for _, key := range []string{"totalGB", "limitIp", "limitHwid", "expiryTime"} {
			if v, present := entry[key]; present && v != float64(0) {
				entry[key] = 0
				changed = true
			}
		}
	}
	if !changed {
		return raw, false
	}
	out, err := json.Marshal(settings)
	if err != nil {
		return raw, false
	}
	return string(out), true
}
