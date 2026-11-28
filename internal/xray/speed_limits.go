package xray

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
)

const speedLimitsEnv = "XRAY_SPEED_LIMITS"

func GetSpeedLimitsPath() string {
	return config.GetBinFolderPath() + "/speed_limits.json"
}

func HasSpeedLimitBuild() bool {
	_, err := os.Stat(config.GetBinFolderPath() + "/xray-speed-limit")
	return err == nil
}

func speedLimitsEnviron() []string {
	path, err := filepath.Abs(GetSpeedLimitsPath())
	if err != nil {
		path = GetSpeedLimitsPath()
	}
	return append(os.Environ(), speedLimitsEnv+"="+path)
}

func WriteSpeedLimits(bytesPerSecond map[string]int64) error {
	data, err := json.Marshal(bytesPerSecond)
	if err != nil {
		return err
	}
	path := GetSpeedLimitsPath()
	current, err := os.ReadFile(path)
	if err == nil && bytes.Equal(current, data) {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return writeFileAtomic(path, data, 0o600)
}
