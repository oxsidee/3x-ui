package service

import (
	"strconv"
	"strings"
	"time"
)

func (s *SettingService) GetPanelAutoUpdate() (bool, error) {
	return s.getBool("panelAutoUpdate")
}

func (s *SettingService) SetPanelAutoUpdate(value bool) error {
	return s.setBool("panelAutoUpdate", value)
}

func (s *SettingService) GetPanelAutoUpdateAttempt() (string, time.Time, error) {
	raw, err := s.getString("panelAutoUpdateAttempt")
	if err != nil {
		return "", time.Time{}, err
	}
	version, stamp, ok := strings.Cut(raw, "|")
	if !ok {
		return "", time.Time{}, nil
	}
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return "", time.Time{}, nil
	}
	return version, time.Unix(seconds, 0), nil
}

func (s *SettingService) SetPanelAutoUpdateAttempt(version string, at time.Time) error {
	return s.setString("panelAutoUpdateAttempt", version+"|"+strconv.FormatInt(at.Unix(), 10))
}
