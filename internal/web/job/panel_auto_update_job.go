package job

import (
	"runtime"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/cascade"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
)

const panelAutoUpdateRetry = 24 * time.Hour

type panelUpdater interface {
	GetUpdateInfo() (*panel.PanelUpdateInfo, error)
	StartUpdate() (int64, error)
}

type PanelAutoUpdateJob struct {
	settingService service.SettingService
	updater        panelUpdater
	eligible       func() bool
	now            func() time.Time
}

func NewPanelAutoUpdateJob() *PanelAutoUpdateJob {
	return &PanelAutoUpdateJob{
		updater: &panel.PanelService{},
		eligible: func() bool {
			return runtime.GOOS == "linux" && config.IsForkRelease() && panel.CanSelfUpdate()
		},
		now: time.Now,
	}
}

func (j *PanelAutoUpdateJob) Run() {
	if !j.eligible() || cascade.Jobs.Running() {
		return
	}
	enabled, err := j.settingService.GetPanelAutoUpdate()
	if err != nil || !enabled {
		return
	}
	info, err := j.updater.GetUpdateInfo()
	if err != nil {
		logger.Warning("auto update: check releases:", err)
		return
	}
	if !info.UpdateAvailable {
		return
	}
	version, at, err := j.settingService.GetPanelAutoUpdateAttempt()
	if err != nil {
		logger.Warning("auto update: read last attempt:", err)
		return
	}
	if version == info.LatestVersion && j.now().Sub(at) < panelAutoUpdateRetry {
		return
	}
	if err := j.settingService.SetPanelAutoUpdateAttempt(info.LatestVersion, j.now()); err != nil {
		logger.Warning("auto update: save attempt:", err)
		return
	}
	logger.Info("auto update: installing", info.LatestVersion)
	if _, err := j.updater.StartUpdate(); err != nil {
		logger.Warning("auto update: start:", err)
		if err := j.settingService.SetPanelAutoUpdateAttempt("", time.Time{}); err != nil {
			logger.Warning("auto update: clear attempt:", err)
		}
	}
}
