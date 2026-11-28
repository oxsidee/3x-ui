package panel

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func installDockerAutoUpdate(t *testing.T, composeConfig string) (string, string, string, error) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the installer is a Linux shell script")
	}
	root := t.TempDir()
	units := filepath.Join(root, "units")
	project := filepath.Join(root, "my panel")
	bin := filepath.Join(root, "path")
	calls := filepath.Join(root, "calls")
	for _, dir := range []string{units, project} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(root, "config.yml")
	put(t, config, composeConfig)
	put(t, filepath.Join(bin, "docker"), "#!/bin/sh\n[ \"$*\" = 'compose config' ] && cat '"+config+"' && exit 0\nexit 1\n")
	put(t, filepath.Join(bin, "systemctl"), "#!/bin/sh\necho \"$*\" >> '"+calls+"'\n")

	cmd := exec.Command("bash", "../../../../deploy/docker/install-auto-update.sh", project)
	cmd.Env = append(os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"XUI_UNIT_DIR="+units,
	)
	out, err := cmd.CombinedOutput()
	called, _ := os.ReadFile(calls)
	unit, _ := os.ReadFile(filepath.Join(units, "x-ui-image-update.service"))
	return string(out), string(unit), string(called), err
}

func TestDockerAutoUpdateFollowsTheServiceThatRunsTheForkImage(t *testing.T) {
	out, unit, calls, err := installDockerAutoUpdate(t, `name: panel
services:
  postgres:
    image: postgres:16-alpine
  3xui:
    container_name: 3xui_app
    depends_on:
      postgres:
        condition: service_started
    image: ghcr.io/oxsidee/3x-ui:latest
volumes:
  data:
    name: panel_data
`)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, line := range []string{"/my panel\n", " compose pull 3xui\n", " compose up -d 3xui\n"} {
		if !strings.Contains(unit, line) {
			t.Fatalf("unit lacks %q:\n%s", line, unit)
		}
	}
	if strings.Contains(unit, "postgres") {
		t.Fatalf("the database image must not be updated:\n%s", unit)
	}
	want := "daemon-reload\nenable --now x-ui-image-update.timer\nstart x-ui-image-update.service\n"
	if calls != want {
		t.Fatalf("systemctl calls = %q", calls)
	}
}

func TestDockerAutoUpdateRefusesAPanelBuiltFromSource(t *testing.T) {
	out, unit, calls, err := installDockerAutoUpdate(t, `services:
  3x-ui:
    build:
      context: https://github.com/oxsidee/3x-ui.git#iscreation
`)
	if err == nil || !strings.Contains(out, "image: ghcr.io/oxsidee/3x-ui:latest") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if unit != "" || calls != "" {
		t.Fatalf("a timer that can never update was installed: %q %q", unit, calls)
	}
}
