package panel

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type updateEnv struct {
	main   string
	repo   string
	status string
	cli    string
	bin    string
	arch   string
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func shellScript(output string) string {
	return "#!/bin/sh\necho " + output + "\n"
}

func newUpdateEnv(t *testing.T, systemctl string) updateEnv {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("bash updater is Linux only")
	}
	if _, err := exec.LookPath("sha256sum"); err != nil {
		t.Skip("sha256sum is not available")
	}
	root := t.TempDir()
	e := updateEnv{
		main:   filepath.Join(root, "x-ui"),
		repo:   filepath.Join(root, "repo"),
		status: filepath.Join(root, "status.json"),
		cli:    filepath.Join(root, "usr-bin-x-ui"),
		bin:    filepath.Join(root, "path"),
		arch:   runtime.GOARCH,
	}
	put(t, filepath.Join(e.main, "x-ui"), shellScript("old-panel"))
	put(t, filepath.Join(e.main, "x-ui.sh"), shellScript("old-menu"))
	put(t, filepath.Join(e.main, "bin", "xray-linux-"+e.arch), shellScript("old-xray"))
	put(t, filepath.Join(e.main, "bin", "geoip.dat"), "my-geo")
	put(t, filepath.Join(e.bin, "systemctl"), "#!/bin/sh\n"+systemctl)
	put(t, filepath.Join(e.bin, "pkill"), "#!/bin/sh\nexit 0\n")

	src := filepath.Join(root, "src", "x-ui")
	put(t, filepath.Join(src, "x-ui"), shellScript("new-panel"))
	put(t, filepath.Join(src, "x-ui.sh"), shellScript("new-menu"))
	put(t, filepath.Join(src, "bin", "xray-linux-"+e.arch), shellScript("new-xray"))
	put(t, filepath.Join(src, "bin", "xray-speed-limit"), "1")
	put(t, filepath.Join(src, "bin", "geoip.dat"), "release-geo")
	put(t, filepath.Join(src, "bin", "geosite.dat"), "release-geosite")

	asset := "x-ui-linux-" + e.arch + ".tar.gz"
	download := filepath.Join(e.repo, "releases", "download", "isc-3.11.0-1")
	if err := os.MkdirAll(download, 0o755); err != nil {
		t.Fatal(err)
	}
	writeArchive(t, filepath.Join(download, asset), filepath.Join(root, "src"))
	data, err := os.ReadFile(filepath.Join(download, asset))
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(download, asset+".sha256"), fmt.Sprintf("%x  %s\n", sha256.Sum256(data), asset))
	return e
}

func writeArchive(t *testing.T, target, root string) {
	t.Helper()
	file, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	zw := gzip.NewWriter(file)
	tw := tar.NewWriter(zw)
	if err := tw.AddFS(os.DirFS(root)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func (e updateEnv) run(t *testing.T) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", "fork_update.sh")
	cmd.Env = append(os.Environ(),
		"PATH="+e.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"XUI_UPDATE_BASE_URL=file://"+e.repo,
		"XUI_UPDATE_TAG=isc-3.11.0-1",
		"XUI_MAIN_FOLDER="+e.main,
		"XUI_CLI_PATH="+e.cli,
		"XUI_ENV_FILE=/dev/null",
		"XUI_UPDATE_STATUS_FILE="+e.status,
		"XUI_UPDATE_RUN_ID=42",
		"XUI_UPDATE_HEALTH_SECONDS=2",
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (e updateEnv) expect(t *testing.T, name, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.main, name))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), want) {
		t.Fatalf("%s = %q, want %q", name, data, want)
	}
}

func (e updateEnv) state(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(e.status)
	if err != nil {
		t.Fatal(err)
	}
	var status PanelUpdateStatus
	if err := json.Unmarshal(data, &status); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	if status.RunID != "42" {
		t.Fatalf("run id = %q", status.RunID)
	}
	return status.State
}

const healthySystemctl = `case "$1" in show) echo 100 ;; esac
exit 0
`

func TestForkUpdateReplacesBinariesAndKeepsGeoFiles(t *testing.T) {
	e := newUpdateEnv(t, healthySystemctl)
	if out, err := e.run(t); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	e.expect(t, "x-ui", "new-panel")
	e.expect(t, "bin/xray-linux-"+e.arch, "new-xray")
	e.expect(t, "bin/xray-speed-limit", "1")
	e.expect(t, "bin/geoip.dat", "my-geo")
	e.expect(t, "bin/geosite.dat", "release-geosite")
	if data, err := os.ReadFile(e.cli); err != nil || !strings.Contains(string(data), "new-menu") {
		t.Fatalf("cli = %q, %v", data, err)
	}
	if got := e.state(t); got != updateStateSuccess {
		t.Fatalf("state = %s", got)
	}
}

func TestForkUpdateRejectsAChecksumMismatch(t *testing.T) {
	e := newUpdateEnv(t, healthySystemctl)
	asset := "x-ui-linux-" + e.arch + ".tar.gz"
	put(t, filepath.Join(e.repo, "releases", "download", "isc-3.11.0-1", asset+".sha256"), strings.Repeat("0", 64)+"  "+asset+"\n")
	out, err := e.run(t)
	if err == nil || !strings.Contains(out, "checksum mismatch") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	e.expect(t, "x-ui", "old-panel")
	if got := e.state(t); got != updateStateFailed {
		t.Fatalf("state = %s", got)
	}
}

func TestForkUpdateRollsBackWhenTheNewVersionDoesNotStayUp(t *testing.T) {
	e := newUpdateEnv(t, `case "$1" in is-active) exit 3 ;; show) echo 100 ;; esac
exit 0
`)
	out, err := e.run(t)
	if err == nil || !strings.Contains(out, "did not stay running") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	e.expect(t, "x-ui", "old-panel")
	e.expect(t, "x-ui.sh", "old-menu")
	e.expect(t, "bin/xray-linux-"+e.arch, "old-xray")
	if _, err := os.Stat(filepath.Join(e.main, "bin", "xray-speed-limit")); !os.IsNotExist(err) {
		t.Fatalf("speed limit marker survived the rollback: %v", err)
	}
	if got := e.state(t); got != updateStateFailed {
		t.Fatalf("state = %s", got)
	}
}

func TestForkUpdateWorksOutsideTmpByDefault(t *testing.T) {
	e := newUpdateEnv(t, healthySystemctl)
	real, err := exec.LookPath("mktemp")
	if err != nil {
		t.Skip("mktemp is not available")
	}
	asked := filepath.Join(e.bin, "asked")
	put(t, filepath.Join(e.bin, "mktemp"), "#!/bin/sh\necho \"$*\" >> '"+asked+"'\nexec '"+real+"' \"$@\"\n")
	t.Setenv("TMPDIR", "")
	if out, err := e.run(t); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	data, err := os.ReadFile(asked)
	if err != nil || !strings.HasPrefix(string(data), "-d /var/tmp/x-ui-update.") {
		t.Fatalf("work folder = %q, %v", data, err)
	}
}

func TestForkUpdateStopsBeforeTouchingAnythingWhenDiskIsFull(t *testing.T) {
	e := newUpdateEnv(t, healthySystemctl)
	put(t, filepath.Join(e.bin, "df"), "#!/bin/sh\necho 'Filesystem 1024-blocks Used Available Capacity Mounted'\necho 'disk 100 99 1 99% /'\n")
	out, err := e.run(t)
	if err == nil || !strings.Contains(out, "not enough free space") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if strings.Contains(out, "installing") {
		t.Fatalf("the update went on to replace files:\n%s", out)
	}
	e.expect(t, "x-ui", "old-panel")
	e.expect(t, "bin/xray-linux-"+e.arch, "old-xray")
	if got := e.state(t); got != updateStateFailed {
		t.Fatalf("state = %s", got)
	}
}

func TestForkUpdateRefusesAContainerStartedByAnOldImage(t *testing.T) {
	e := newUpdateEnv(t, healthySystemctl)
	t.Setenv("XUI_IN_DOCKER", "true")
	t.Setenv("XUI_DOCKER_UPDATER", "")
	out, err := e.run(t)
	if err == nil || !strings.Contains(out, "pull the new image once") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	e.expect(t, "x-ui", "old-panel")
}
