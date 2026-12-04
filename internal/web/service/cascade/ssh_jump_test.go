package cascade

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func jumpTestSSH(t *testing.T, user, password string, handle func(<-chan ssh.NewChannel, <-chan *ssh.Request)) (*SshTarget, <-chan struct{}) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, secret []byte) (*ssh.Permissions, error) {
			if conn.User() != user || string(secret) != password {
				return nil, errors.New("unexpected credentials")
			}
			return nil, nil
		},
	}
	config.AddHostKey(signer)
	listener, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().(*net.TCPAddr)
	target := &SshTarget{
		Host: address.IP.String(), Port: address.Port, Username: user, AuthType: AuthPassword, Secret: password,
		KnownHosts: map[string]string{address.String(): ssh.FingerprintSHA256(signer.PublicKey())},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		server, channels, requests, err := ssh.NewServerConn(conn, config)
		if err != nil {
			return
		}
		defer server.Close()
		handle(channels, requests)
	}()
	return target, done
}

func TestDialSshViaJumpAuthenticatesTargetAndClosesBothConnections(t *testing.T) {
	target, targetDone := jumpTestSSH(t, "installer", "target-password", func(channels <-chan ssh.NewChannel, requests <-chan *ssh.Request) {
		go func() {
			for request := range requests {
				_ = request.Reply(request.Type == "target-check", []byte("target"))
			}
		}()
		for channel := range channels {
			_ = channel.Reject(ssh.UnknownChannelType, "unexpected")
		}
	})
	jump, jumpDone := jumpTestSSH(t, "jump", "jump-password", func(channels <-chan ssh.NewChannel, requests <-chan *ssh.Request) {
		go ssh.DiscardRequests(requests)
		for next := range channels {
			var destination struct {
				Host       string
				Port       uint32
				OriginHost string
				OriginPort uint32
			}
			if next.ChannelType() != "direct-tcpip" || ssh.Unmarshal(next.ExtraData(), &destination) != nil ||
				destination.Host != target.Host || int(destination.Port) != target.Port {
				_ = next.Reject(ssh.Prohibited, "unexpected destination")
				continue
			}
			conn, err := net.DialTimeout("tcp", target.Address(), time.Second)
			if err != nil {
				_ = next.Reject(ssh.ConnectionFailed, err.Error())
				continue
			}
			channel, channelRequests, err := next.Accept()
			if err != nil {
				_ = conn.Close()
				continue
			}
			go ssh.DiscardRequests(channelRequests)
			go func() {
				defer conn.Close()
				defer channel.Close()
				go func() {
					_, _ = io.Copy(conn, channel)
					_ = conn.Close()
				}()
				_, _ = io.Copy(channel, conn)
			}()
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := dialSshViaJump(ctx, target, jump)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	ok, reply, err := session.client.SendRequest("target-check", true, nil)
	if err != nil || !ok || string(reply) != "target" {
		t.Fatalf("target replied %q, ok=%t: %v", reply, ok, err)
	}
	session.Close()
	for _, done := range []<-chan struct{}{targetDone, jumpDone} {
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("SSH connection remained open after closing the session")
		}
	}
}

func TestPlanAddChecksSshJumpAccess(t *testing.T) {
	w := newWorld(t)
	request := w.bridgeRequest()
	accesses := &SshAccessService{}
	create := func(name, host string) int {
		t.Helper()
		access, err := accesses.Create(&SshAccessInput{Name: name, Host: host, Username: "root", Secret: "password"})
		if err != nil {
			t.Fatal(err)
		}
		return access.Id
	}
	jumpID := create("RU-1 jump", ru1Address)
	noHostID := create("No host", "")
	sameEndpointID := create("Target alias", request.Address)

	for _, tc := range []struct {
		name    string
		id      int
		blocker string
	}{
		{name: "saved jump", id: jumpID},
		{name: "missing access", id: jumpID + 100, blocker: "sshJumpUnavailable"},
		{name: "access without host", id: noHostID, blocker: "sshJumpUnavailable"},
		{name: "target access", id: request.SshAccessID, blocker: "sshJumpSameTarget"},
		{name: "same endpoint", id: sameEndpointID, blocker: "sshJumpSameTarget"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := request
			req.SshJumpAccessID = tc.id
			plan, err := w.engine.PlanAdd(req)
			if err != nil {
				t.Fatal(err)
			}
			if tc.blocker != "" {
				if len(plan.Blockers) != 1 || plan.Blockers[0].Code != tc.blocker {
					t.Fatalf("plan blockers = %+v, want %s", plan.Blockers, tc.blocker)
				}
				return
			}
			if len(plan.Blockers) != 0 || len(plan.Actions) == 0 || plan.Actions[0].Code != "sshJump" || plan.Actions[0].Params["jump"] != "RU-1 jump" {
				t.Fatalf("plan did not show the selected jump host: %+v", plan)
			}
		})
	}
}
