package tunnel

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/zloeber/contextport/internal/config"
)

type fakeTunnel struct {
	url  string
	done chan struct{}
	once sync.Once
}

func (f *fakeTunnel) URL() string { return f.url }

func (f *fakeTunnel) Done() <-chan struct{} { return f.done }

func (f *fakeTunnel) Close() error {
	f.once.Do(func() { close(f.done) })
	return nil
}

func TestControllerStartIsIdempotent(t *testing.T) {
	calls := 0
	ft := &fakeTunnel{url: "https://abc.trycloudflare.com", done: make(chan struct{})}
	c := NewController(config.TunnelConfig{Mode: config.TunnelQuick}, "http://127.0.0.1:8081", func(context.Context, config.TunnelConfig, string) (Tunnel, error) {
		calls++
		return ft, nil
	})
	st := c.Start(context.Background())
	if !st.Running || st.Origin != ft.url || calls != 1 {
		t.Fatalf("status = %#v calls = %d", st, calls)
	}
	again := c.Start(context.Background())
	if calls != 1 || again.Origin != ft.url {
		t.Fatalf("second start calls = %d status = %#v", calls, again)
	}
	stopped := c.Stop()
	if stopped.Running || stopped.Origin != "" || stopped.Err != "" {
		t.Fatalf("stopped = %#v", stopped)
	}
}

func TestControllerExitSetsStopped(t *testing.T) {
	done := make(chan struct{})
	c := NewController(config.TunnelConfig{Mode: config.TunnelQuick}, "http://127.0.0.1:8081", func(context.Context, config.TunnelConfig, string) (Tunnel, error) {
		return &fakeTunnel{url: "https://abc.trycloudflare.com", done: done}, nil
	})
	if st := c.Start(context.Background()); !st.Running {
		t.Fatalf("start = %#v", st)
	}
	close(done)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		st := c.Status()
		if !st.Running && st.Origin == "" && st.Err == ErrStopped {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("status = %#v", c.Status())
}

func TestControllerStartError(t *testing.T) {
	c := NewController(config.TunnelConfig{Mode: config.TunnelQuick}, "http://127.0.0.1:8081", func(context.Context, config.TunnelConfig, string) (Tunnel, error) {
		return nil, errors.New(ErrNotInstalled)
	})
	st := c.Start(context.Background())
	if st.Running || st.Err != ErrNotInstalled {
		t.Fatalf("status = %#v", st)
	}
}

func TestControllerFailBind(t *testing.T) {
	c := NewController(config.TunnelConfig{Mode: config.TunnelNamed}, "http://127.0.0.1:8081", nil)
	c.Fail(ErrGuestBind)
	st := c.Status()
	if st.Running || st.Err != ErrGuestBind {
		t.Fatalf("status = %#v", st)
	}
}
