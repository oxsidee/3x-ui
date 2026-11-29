package panel

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type container struct {
	app   string
	data  string
	trace string
}

func panelBinary(version, behaviour, trace string) string {
	return "#!/bin/sh\n[ \"$1\" = -v ] && echo " + version + " && exit 0\necho \"start " + version + "\" >> '" + trace + "'\n" + behaviour + "\n"
}

const staysUp = `trap 'exit 0' TERM
while :; do sleep 0.1; done`

func newContainer(t *testing.T, imageVersion string) container {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the container supervisor is a shell script")
	}
	root := t.TempDir()
	c := container{app: filepath.Join(root, "app"), data: filepath.Join(root, "data"), trace: filepath.Join(root, "trace")}
	put(t, filepath.Join(c.app, "x-ui"), panelBinary(imageVersion, staysUp, c.trace))
	put(t, filepath.Join(c.app, "bin", "xray-linux-test"), "image-xray")
	return c
}

func (c container) stage(t *testing.T, slot, version, behaviour string) {
	t.Helper()
	dir := filepath.Join(c.data, "release", slot)
	put(t, filepath.Join(dir, "x-ui"), panelBinary(version, behaviour, c.trace))
	put(t, filepath.Join(dir, "bin", "xray-linux-test"), version+"-xray")
	put(t, filepath.Join(dir, "VERSION"), version+"\n")
	put(t, filepath.Join(dir, "RUN_ID"), "42\n")
}

func (c container) start(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command("sh", "../../../../docker-run.sh")
	cmd.Env = append(os.Environ(),
		"XUI_MAIN_FOLDER="+c.app,
		"XUI_DB_FOLDER="+c.data,
		"XUI_CLI_PATH="+filepath.Join(c.app, "menu"),
		"XUI_UPDATE_HEALTH_SECONDS=2",
	)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_, _ = cmd.Process.Wait()
		if t.Failed() {
			t.Log(out.String())
		}
	})
	return cmd
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func read(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

func (c container) state() string {
	var status PanelUpdateStatus
	_ = json.Unmarshal([]byte(read(filepath.Join(c.data, "update-status.json"))), &status)
	return status.RunID + " " + status.State
}

func stop(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("stop: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the container did not stop on SIGTERM")
	}
}

func TestDockerRunAppliesAStagedReleaseAndKeepsItForTheNextContainer(t *testing.T) {
	c := newContainer(t, "3.11.0-isc.2")
	c.stage(t, "pending", "3.11.0-isc.10", staysUp)
	cmd := c.start(t)
	eventually(t, "a successful update", func() bool { return c.state() == "42 success" })
	if got := read(c.trace); got != "start 3.11.0-isc.10\n" {
		t.Fatalf("trace = %q", got)
	}
	if got := read(filepath.Join(c.data, "release", "current", "VERSION")); got != "3.11.0-isc.10\n" {
		t.Fatalf("kept version = %q", got)
	}
	stop(t, cmd)

	recreated := c
	recreated.app = filepath.Join(t.TempDir(), "app")
	put(t, filepath.Join(recreated.app, "x-ui"), panelBinary("3.11.0-isc.2", staysUp, c.trace))
	put(t, filepath.Join(recreated.app, "bin", "xray-linux-test"), "image-xray")
	cmd = recreated.start(t)
	eventually(t, "the kept release to start again", func() bool {
		return strings.Count(read(c.trace), "start 3.11.0-isc.10\n") == 2
	})
	if got := read(filepath.Join(recreated.app, "bin", "xray-linux-test")); got != "3.11.0-isc.10-xray" {
		t.Fatalf("xray = %q", got)
	}
	stop(t, cmd)
}

func TestDockerRunRollsBackAReleaseThatDoesNotStayUp(t *testing.T) {
	c := newContainer(t, "3.11.0-isc.2")
	c.stage(t, "pending", "3.11.0-isc.3", "exit 1")
	cmd := c.start(t)
	eventually(t, "the old version to come back", func() bool {
		return strings.HasSuffix(read(c.trace), "start 3.11.0-isc.2\n")
	})
	if got := c.state(); got != "42 failed" {
		t.Fatalf("state = %q", got)
	}
	if got := read(filepath.Join(c.app, "bin", "xray-linux-test")); got != "image-xray" {
		t.Fatalf("xray = %q", got)
	}
	for _, slot := range []string{"pending", "current"} {
		if _, err := os.Stat(filepath.Join(c.data, "release", slot)); !os.IsNotExist(err) {
			t.Fatalf("%s survived the rollback: %v", slot, err)
		}
	}
	stop(t, cmd)
}

func TestDockerRunDropsAKeptReleaseOlderThanTheImage(t *testing.T) {
	c := newContainer(t, "3.12.0-isc.1")
	c.stage(t, "current", "3.11.0-isc.9", staysUp)
	cmd := c.start(t)
	eventually(t, "the image version to start", func() bool { return read(c.trace) == "start 3.12.0-isc.1\n" })
	if _, err := os.Stat(filepath.Join(c.data, "release", "current")); !os.IsNotExist(err) {
		t.Fatalf("the older release was kept: %v", err)
	}
	stop(t, cmd)
}

func TestDockerRunSwitchesWhenTheRunningPanelStagesARelease(t *testing.T) {
	c := newContainer(t, "3.11.0-isc.2")
	staged := filepath.Join(t.TempDir(), "next")
	put(t, filepath.Join(c.app, "x-ui"), panelBinary("3.11.0-isc.2", `trap 'exit 0' TERM
while [ ! -d '`+staged+`' ]; do sleep 0.1; done
mv '`+staged+`' '`+filepath.Join(c.data, "release", "pending")+`'`, c.trace))
	c.stage(t, "next", "3.11.0-isc.3", staysUp)
	cmd := c.start(t)
	eventually(t, "the first start", func() bool { return read(c.trace) != "" })
	if err := os.Rename(filepath.Join(c.data, "release", "next"), staged); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the new version", func() bool { return c.state() == "42 success" })
	if got := read(c.trace); got != "start 3.11.0-isc.2\nstart 3.11.0-isc.3\n" {
		t.Fatalf("trace = %q", got)
	}
	stop(t, cmd)
}

func TestForkUpdateInDockerStagesTheReleaseAndStopsThePanel(t *testing.T) {
	e := newUpdateEnv(t, healthySystemctl)
	data := t.TempDir()
	panel := exec.Command("sleep", "30")
	if err := panel.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() {
		_ = panel.Wait()
		close(exited)
	}()
	t.Cleanup(func() { _ = panel.Process.Kill() })
	t.Setenv("XUI_DOCKER_UPDATER", "1")
	t.Setenv("XUI_DB_FOLDER", data)
	t.Setenv("XUI_PANEL_PID", strconv.Itoa(panel.Process.Pid))

	if out, err := e.run(t); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the panel was not told to stop")
	}
	pending := filepath.Join(data, "release", "pending")
	if got := read(filepath.Join(pending, "VERSION")); got != "new-panel\n" {
		t.Fatalf("staged version = %q", got)
	}
	if got := read(filepath.Join(pending, "RUN_ID")); got != "42\n" {
		t.Fatalf("staged run id = %q", got)
	}
	for _, name := range []string{"x-ui", "x-ui.sh", "bin/xray-linux-" + e.arch, "bin/xray-speed-limit"} {
		if _, err := os.Stat(filepath.Join(pending, name)); err != nil {
			t.Fatalf("staged %s: %v", name, err)
		}
	}
	e.expect(t, "x-ui", "old-panel")
	if _, err := os.Stat(e.status); !os.IsNotExist(err) {
		t.Fatalf("the outcome belongs to the supervisor, got %s", read(e.status))
	}
	left, err := filepath.Glob(filepath.Join(data, "release", "download.*"))
	if err != nil || len(left) != 0 {
		t.Fatalf("download folder left behind: %v %v", left, err)
	}
}

func TestDockerRunKeepsTheImageFilesWhenTheBackupCannotBeMade(t *testing.T) {
	c := newContainer(t, "3.11.0-isc.2")
	c.stage(t, "pending", "3.11.0-isc.3", staysUp)
	bin := filepath.Join(t.TempDir(), "path")
	put(t, filepath.Join(bin, "mktemp"), "#!/bin/sh\nexit 1\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd := c.start(t)
	eventually(t, "the image version to start", func() bool { return read(c.trace) == "start 3.11.0-isc.2\n" })
	if got := read(filepath.Join(c.app, "bin", "xray-linux-test")); got != "image-xray" {
		t.Fatalf("xray = %q", got)
	}
	if got := c.state(); got != "42 failed" {
		t.Fatalf("state = %q", got)
	}
	stop(t, cmd)
}
