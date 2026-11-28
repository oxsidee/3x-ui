package job

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
)

type fakeUpdater struct {
	latest   string
	startErr error
	started  int
}

func (f *fakeUpdater) GetUpdateInfo() (*panel.PanelUpdateInfo, error) {
	return &panel.PanelUpdateInfo{LatestVersion: f.latest, UpdateAvailable: f.latest != "3.11.0-isc.1"}, nil
}

func (f *fakeUpdater) StartUpdate() (int64, error) {
	f.started++
	return 1, f.startErr
}

func TestPanelAutoUpdate(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	settings := &service.SettingService{}
	now := time.Unix(1_800_000_000, 0)
	updater := &fakeUpdater{latest: "3.11.0-isc.1"}
	eligible := true
	j := &PanelAutoUpdateJob{updater: updater, eligible: func() bool { return eligible }, now: func() time.Time { return now }}
	run := func(want int, step string) {
		t.Helper()
		j.Run()
		if updater.started != want {
			t.Fatalf("%s: started %d updates, want %d", step, updater.started, want)
		}
	}

	run(0, "already current")
	updater.latest = "3.11.0-isc.2"
	eligible = false
	run(0, "install that cannot update itself")
	eligible = true
	if err := settings.SetPanelAutoUpdate(false); err != nil {
		t.Fatal(err)
	}
	run(0, "switched off")
	if err := settings.SetPanelAutoUpdate(true); err != nil {
		t.Fatal(err)
	}
	run(1, "new release")
	j = &PanelAutoUpdateJob{updater: updater, eligible: j.eligible, now: j.now}
	run(1, "same release again after a restart, as after a rollback")
	now = now.Add(25 * time.Hour)
	run(2, "retry a day later")
	updater.latest = "3.11.0-isc.3"
	updater.startErr = errors.New("busy")
	run(3, "launch failure")
	updater.startErr = nil
	run(4, "launch failure is retried at once")
}
