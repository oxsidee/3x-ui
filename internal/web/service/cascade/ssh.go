package cascade

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/net/proxy"

	"github.com/mhsanaei/3x-ui/v3/internal/util/netsafe"
)

const sshDialTimeout = 20 * time.Second

var errHostKeyChanged = errors.New("the server host key differs from the remembered one: if the server was reinstalled, reset known hosts in this SSH access")

type SshTarget struct {
	AccessID     int
	Host         string
	Port         int
	Username     string
	AuthType     string
	Secret       string
	Passphrase   string
	SudoPassword string
	KnownHosts   map[string]string
	Remember     func(accessID int, address, fingerprint string) error
}

func (t *SshTarget) Address() string {
	return net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
}

func sameSshEndpoint(host string, port int, otherHost string, otherPort int) bool {
	if port != otherPort {
		return false
	}
	normalized, err := netsafe.NormalizeHost(otherHost)
	return err == nil && strings.EqualFold(host, normalized)
}

type SshSession struct {
	client *ssh.Client
	jump   *SshSession
	root   bool
	sudo   string
}

func (t *SshTarget) authMethods() ([]ssh.AuthMethod, error) {
	if t.AuthType == AuthKey {
		var signer ssh.Signer
		var err error
		if t.Passphrase == "" {
			signer, err = ssh.ParsePrivateKey([]byte(t.Secret))
		} else {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(t.Secret), []byte(t.Passphrase))
		}
		if err != nil {
			return nil, fmt.Errorf("read private key: %w", err)
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	}
	password := t.Secret
	return []ssh.AuthMethod{
		ssh.Password(password),
		ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = password
			}
			return answers, nil
		}),
	}, nil
}

func (t *SshTarget) hostKeyCallback() ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		address := t.Address()
		fingerprint := ssh.FingerprintSHA256(key)
		if known, ok := t.KnownHosts[address]; ok {
			if known != fingerprint {
				return errHostKeyChanged
			}
			return nil
		}
		if t.Remember == nil {
			return nil
		}
		return t.Remember(t.AccessID, address, fingerprint)
	}
}

func dialTCP(ctx context.Context, address, proxyURL string) (net.Conn, error) {
	if proxyURL == "" {
		return (&net.Dialer{}).DialContext(ctx, "tcp", address)
	}
	parsed, err := url.Parse(proxyURL)
	if err != nil {
		return nil, err
	}
	dialer, err := proxy.SOCKS5("tcp", parsed.Host, nil, &net.Dialer{})
	if err != nil {
		return nil, err
	}
	contextDialer, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return nil, errors.New("SOCKS dialer does not support cancellation")
	}
	return contextDialer.DialContext(ctx, "tcp", address)
}

func DialSsh(ctx context.Context, target *SshTarget, proxyURL string) (*SshSession, error) {
	return dialSsh(ctx, target, func(ctx context.Context, address string) (net.Conn, error) {
		return dialTCP(ctx, address, proxyURL)
	})
}

func dialSshViaJump(ctx context.Context, target, jump *SshTarget) (*SshSession, error) {
	jumpSession, err := DialSsh(ctx, jump, "")
	if err != nil {
		return nil, fmt.Errorf("SSH jump host %s: %w", jump.Address(), err)
	}
	session, err := dialSsh(ctx, target, func(ctx context.Context, address string) (net.Conn, error) {
		return jumpSession.client.DialContext(ctx, "tcp", address)
	})
	if err != nil {
		jumpSession.Close()
		return nil, fmt.Errorf("via SSH jump host %s: %w", jump.Address(), err)
	}
	session.jump = jumpSession
	return session, nil
}

func dialSsh(ctx context.Context, target *SshTarget, dial func(context.Context, string) (net.Conn, error)) (*SshSession, error) {
	auth, err := target.authMethods()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, sshDialTimeout)
	defer cancel()
	conn, err := dial(ctx, target.Address())
	if err != nil {
		return nil, fmt.Errorf("connect to %s: %w", target.Address(), err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	sshConn, channels, requests, err := ssh.NewClientConn(conn, target.Address(), &ssh.ClientConfig{
		User:            target.Username,
		Auth:            auth,
		HostKeyCallback: target.hostKeyCallback(),
	})
	if !stop() {
		_ = conn.Close()
		return nil, fmt.Errorf("SSH login to %s: %w", target.Address(), ctx.Err())
	}
	if err != nil {
		_ = conn.Close()
		if errors.Is(err, errHostKeyChanged) {
			return nil, errHostKeyChanged
		}
		return nil, fmt.Errorf("SSH login to %s: %w", target.Address(), err)
	}
	session := &SshSession{client: ssh.NewClient(sshConn, channels, requests), root: target.Username == "root", sudo: target.SudoPassword}
	if session.sudo == "" && target.AuthType == AuthPassword {
		session.sudo = target.Secret
	}
	return session, nil
}

func (s *SshSession) Close() {
	if s != nil && s.client != nil {
		_ = s.client.Close()
		s.jump.Close()
	}
}

type lineWriter struct {
	mu      sync.Mutex
	pending []byte
	all     bytes.Buffer
	onLine  func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.all.Len() < 1<<20 {
		w.all.Write(p)
	}
	w.pending = append(w.pending, p...)
	for {
		i := bytes.IndexByte(w.pending, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimRight(string(w.pending[:i]), "\r")
		w.pending = w.pending[i+1:]
		if w.onLine != nil {
			w.onLine(line)
		}
	}
	return len(p), nil
}

func (s *SshSession) exec(ctx context.Context, command string, stdin io.Reader, onLine func(string)) (string, error) {
	session, err := s.client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	out := &lineWriter{onLine: onLine}
	session.Stdin = stdin
	session.Stdout = out
	session.Stderr = out
	if err := session.Start(command); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = session.Close()
		s.Close()
		return out.all.String(), ctx.Err()
	}
	return out.all.String(), err
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func (s *SshSession) RunScript(ctx context.Context, script []byte, env map[string]string, onLine func(string)) (string, error) {
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	path := "/var/tmp/x-ui-cascade-" + hex.EncodeToString(suffix) + ".sh"
	upload := "umask 077 && cat > " + shellQuote(path)
	if out, err := s.exec(ctx, upload, bytes.NewReader(script), nil); err != nil {
		return out, fmt.Errorf("upload script: %w: %s", err, strings.TrimSpace(out))
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = s.exec(cleanup, "rm -f "+shellQuote(path), nil, nil)
	}()

	var assignments strings.Builder
	for _, key := range sortedKeys(env) {
		assignments.WriteString(" " + key + "=" + shellQuote(env[key]))
	}
	envCommand := "env" + assignments.String()
	command := envCommand + " bash " + shellQuote(path)
	var stdin io.Reader
	if !s.root {
		if s.sudo != "" {
			command = "sudo -k -S -p '' " + envCommand + ` bash -c 'exec bash "$1" </dev/null' bash ` + shellQuote(path)
			stdin = strings.NewReader(s.sudo + "\n")
		} else {
			command = "sudo -n " + command
		}
	}
	return s.exec(ctx, command, stdin, onLine)
}
