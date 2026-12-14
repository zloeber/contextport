// Copyright 2025 soub4i.
// Adapted from https://github.com/soub4i/gh-relay (MIT) for ContextPort.

package tunnel

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"time"

	"github.com/zloeber/contextport/internal/config"
)

const (
	ErrNotInstalled = "cloudflared is not installed"
	ErrTimedOut     = "timed out waiting for the tunnel URL"
	ErrStopped      = "the tunnel stopped"
	ErrGuestBind    = "the guest listener could not be bound"
)

// Tunnel is a running cloudflared process.
type Tunnel interface {
	URL() string
	Close() error
	Done() <-chan struct{}
}

// LookPath resolves the cloudflared binary. Tests replace it.
var LookPath = exec.LookPath

var cfURLPattern = regexp.MustCompile(`https://[a-z0-9\-]+\.trycloudflare\.com`)

// NamedOrigin is the public origin for a named tunnel.
func NamedOrigin(hostname string) string {
	return "https://" + hostname
}

// ReadCloudflareURL scans r until it finds a trycloudflare URL or timeout.
func ReadCloudflareURL(r io.Reader, timeout time.Duration) (string, error) {
	type result struct {
		url string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			if match := cfURLPattern.FindString(scanner.Text()); match != "" {
				ch <- result{url: match}
				return
			}
		}
		ch <- result{err: errors.New(ErrStopped)}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		if res.err != nil {
			return "", res.err
		}
		return res.url, nil
	case <-timer.C:
		return "", errors.New(ErrTimedOut)
	}
}

// Open starts cloudflared for the configured mode. The token is placed in the
// child environment for named mode and is never included in a returned error.
func Open(ctx context.Context, cfg config.TunnelConfig, guestURL string) (Tunnel, error) {
	bin, err := LookPath("cloudflared")
	if err != nil {
		return nil, errors.New(ErrNotInstalled)
	}
	switch cfg.Mode {
	case config.TunnelNamed:
		return startNamed(bin, cfg.Hostname, cfg.Token)
	default:
		return startQuick(ctx, bin, guestURL)
	}
}

func startQuick(ctx context.Context, bin, guestURL string) (Tunnel, error) {
	cmd := exec.Command(bin, "tunnel", "--url", guestURL)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, errors.New(ErrStopped)
	}
	if err := cmd.Start(); err != nil {
		return nil, errors.New(ErrStopped)
	}
	url, err := ReadCloudflareURL(stderr, 30*time.Second)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return nil, errors.New(ErrStopped)
		}
		return nil, err
	}
	go func() { _, _ = io.Copy(io.Discard, stderr) }()
	tun := newCommandTunnel(cmd, url)
	go tun.wait()
	return tun, nil
}

func startNamed(bin, hostname, token string) (Tunnel, error) {
	cmd := exec.Command(bin, "tunnel", "run")
	cmd.Env = append(os.Environ(), "TUNNEL_TOKEN="+token)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, errors.New(ErrStopped)
	}
	tun := newCommandTunnel(cmd, NamedOrigin(hostname))
	go tun.wait()
	return tun, nil
}

type commandTunnel struct {
	cmd  *exec.Cmd
	url  string
	done chan struct{}
}

func newCommandTunnel(cmd *exec.Cmd, url string) *commandTunnel {
	return &commandTunnel{cmd: cmd, url: url, done: make(chan struct{})}
}

func (t *commandTunnel) URL() string { return t.url }

func (t *commandTunnel) Done() <-chan struct{} { return t.done }

func (t *commandTunnel) Close() error {
	if t.cmd != nil && t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
	return nil
}

func (t *commandTunnel) wait() {
	_ = t.cmd.Wait()
	close(t.done)
}
