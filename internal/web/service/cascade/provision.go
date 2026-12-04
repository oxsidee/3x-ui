package cascade

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
)

//go:embed node_install.sh
var nodeInstallScript []byte

//go:embed node_uninstall.sh
var nodeUninstallScript []byte

const provisionTimeout = 15 * time.Minute

type ProvisionRequest struct {
	SshAccessID     int
	SshJumpAccessID int
	Address         string
	PanelPort       int
	OpenPorts       []int
	ConnectVia      string
	ChangePort      bool
}

type ProvisionResult struct {
	Address  string
	Port     int
	BasePath string
	Token    string
	Trusted  bool
	Pin      string
	Version  string
	Fresh    bool
	Via      string
}

func releaseTag() string {
	if !config.IsForkRelease() {
		return ""
	}
	version := config.GetPanelVersion()
	return "isc-" + strings.Replace(version, "-isc.", "-", 1)
}

func parseScriptResults(output string) map[string]string {
	results := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "CASCADE_RESULT ")
		if !ok {
			continue
		}
		key, value, found := strings.Cut(rest, "=")
		if found {
			results[key] = value
		}
	}
	return results
}

func lastScriptError(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" {
			return line
		}
	}
	return ""
}

func publicLine(line string) (string, bool) {
	if strings.HasPrefix(line, "CASCADE_RESULT ") || strings.TrimSpace(line) == "" {
		return "", false
	}
	if len(line) > 400 {
		line = line[:400]
	}
	return line, true
}

func connectSsh(ctx context.Context, accessID int, address, via string, log func(string)) (*SshSession, string, func(), error) {
	target, err := (&SshAccessService{}).Target(accessID, address)
	if err != nil {
		return nil, "", nil, err
	}
	return connectTargetSsh(ctx, target, via, log)
}

func connectTargetSsh(ctx context.Context, target *SshTarget, via string, log func(string)) (*SshSession, string, func(), error) {
	session, err := DialSsh(ctx, target, "")
	if err == nil {
		log("ssh: connected to " + target.Address())
		return session, "", func() { session.Close() }, nil
	}
	if via == "" || errors.Is(err, errHostKeyChanged) {
		return nil, "", nil, err
	}
	log("ssh: direct connection failed, trying outbound " + via + ": " + err.Error())
	proxyURL, closeBridge, ok := service.OpenNodeBridge(0, via)
	if !ok {
		return nil, "", nil, fmt.Errorf("%w; the outbound %q is not available", err, via)
	}
	session, viaErr := DialSsh(ctx, target, proxyURL)
	if viaErr != nil {
		closeBridge()
		return nil, "", nil, fmt.Errorf("%w; via %s: %s", err, via, viaErr.Error())
	}
	log("ssh: connected to " + target.Address() + " via " + via)
	return session, via, func() {
		session.Close()
		closeBridge()
	}, nil
}

func connectProvisionSsh(ctx context.Context, target *SshTarget, req ProvisionRequest, log func(string)) (*SshSession, string, func(), error) {
	if req.SshJumpAccessID == 0 {
		return connectTargetSsh(ctx, target, req.ConnectVia, log)
	}
	jump, err := (&SshAccessService{}).Target(req.SshJumpAccessID, "")
	if err != nil {
		return nil, "", nil, fmt.Errorf("load SSH jump host: %w", err)
	}
	if jump.AccessID == target.AccessID || sameSshEndpoint(jump.Host, jump.Port, target.Host, target.Port) {
		return nil, "", nil, errors.New("the SSH jump host must differ from the target server")
	}
	session, err := dialSshViaJump(ctx, target, jump)
	if err != nil {
		return nil, "", nil, err
	}
	log("ssh: connected to " + target.Address() + " via SSH jump host " + jump.Address())
	return session, "", session.Close, nil
}

func ProvisionNode(ctx context.Context, req ProvisionRequest, log func(string)) (*ProvisionResult, error) {
	ctx, cancel := context.WithTimeout(ctx, provisionTimeout)
	defer cancel()
	target, err := (&SshAccessService{}).Target(req.SshAccessID, req.Address)
	if err != nil {
		return nil, err
	}
	session, via, closeAll, err := connectProvisionSsh(ctx, target, req, log)
	if err != nil {
		return nil, err
	}
	defer closeAll()

	ports := make([]string, 0, len(req.OpenPorts))
	for _, port := range req.OpenPorts {
		ports = append(ports, strconv.Itoa(port))
	}
	tag := releaseTag()
	env := map[string]string{
		"XUI_RELEASE_TAG":    tag,
		"XUI_PANEL_PORT":     strconv.Itoa(req.PanelPort),
		"XUI_OPEN_PORTS":     strings.Join(ports, " "),
		"XUI_SERVER_ADDRESS": target.Host,
	}
	onLine := func(line string) {
		if text, ok := publicLine(line); ok {
			log(text)
		}
	}
	if req.ChangePort {
		env["XUI_CHANGE_PORT"] = "1"
	}
	run := func() (map[string]string, error) {
		output, runErr := session.RunScript(ctx, nodeInstallScript, env, onLine)
		if runErr != nil {
			return nil, fmt.Errorf("installation failed: %s (%w)", lastScriptError(output), runErr)
		}
		return parseScriptResults(output), nil
	}
	results, err := run()
	if err != nil {
		return nil, err
	}
	if results["needsFork"] == "1" {
		log("replacing the upstream panel with the fork build")
		output, upErr := session.RunScript(ctx, panel.ForkUpdateScript(), map[string]string{"XUI_UPDATE_TAG": tag}, onLine)
		if upErr != nil {
			return nil, fmt.Errorf("switching to the fork failed: %s (%w)", lastScriptError(output), upErr)
		}
		if results, err = run(); err != nil {
			return nil, err
		}
	}
	port, err := strconv.Atoi(results["port"])
	if err != nil || results["token"] == "" || results["pin"] == "" {
		return nil, errors.New("installation finished without connection details")
	}
	return &ProvisionResult{
		Address:  target.Host,
		Port:     port,
		BasePath: "/" + strings.Trim(results["basePath"], "/") + "/",
		Token:    results["token"],
		Trusted:  results["trusted"] == "1",
		Pin:      results["pin"],
		Version:  results["version"],
		Fresh:    results["fresh"] == "1",
		Via:      via,
	}, nil
}

func UninstallNode(ctx context.Context, accessID int, address, via string, log func(string)) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	session, _, closeAll, err := connectSsh(ctx, accessID, address, via, log)
	if err != nil {
		return err
	}
	defer closeAll()
	output, err := session.RunScript(ctx, nodeUninstallScript, nil, func(line string) {
		if text, ok := publicLine(line); ok {
			log(text)
		}
	})
	if err != nil {
		return fmt.Errorf("uninstall failed: %s (%w)", lastScriptError(output), err)
	}
	return nil
}

func CheckSshAccess(ctx context.Context, accessID int, address string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	session, _, closeAll, err := connectSsh(ctx, accessID, address, "", func(string) {})
	if err != nil {
		return "", err
	}
	defer closeAll()
	probe := []byte(`. /etc/os-release 2>/dev/null; echo "${PRETTY_NAME:-$(uname -s)}, $(uname -m), root: $([[ $EUID -eq 0 ]] && echo yes || echo no), panel: $([[ -x /usr/local/x-ui/x-ui ]] && /usr/local/x-ui/x-ui -v 2>/dev/null | tail -n 1 || echo none)"` + "\n")
	output, err := session.RunScript(ctx, probe, nil, nil)
	if err != nil {
		return "", fmt.Errorf("%s (%w)", lastScriptError(output), err)
	}
	return lastScriptError(output), nil
}
