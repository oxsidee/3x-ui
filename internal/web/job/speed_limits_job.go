package job

import (
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

type SpeedLimitsJob struct{}

func NewSpeedLimitsJob() *SpeedLimitsJob {
	return &SpeedLimitsJob{}
}

func (j *SpeedLimitsJob) Run() {
	if err := service.SyncSpeedLimits(); err != nil {
		logger.Warning("speed limits: sync:", err)
	}
}
