package tunnel

import (
	"context"
	"sync"

	"github.com/zloeber/contextport/internal/config"
)

// Status is the dashboard view of the tunnel.
type Status struct {
	Mode    string
	Origin  string
	Err     string
	Running bool
}

// Controller starts and stops one cloudflared process for the life of the server.
type Controller struct {
	mu       sync.Mutex
	cfg      config.TunnelConfig
	guestURL string
	open     func(context.Context, config.TunnelConfig, string) (Tunnel, error)
	current  Tunnel
	origin   string
	errMsg   string
	running  bool
	userStop bool
}

// NewController builds a process-local tunnel controller. A nil opener uses Open.
func NewController(cfg config.TunnelConfig, guestURL string, open func(context.Context, config.TunnelConfig, string) (Tunnel, error)) *Controller {
	if open == nil {
		open = Open
	}
	return &Controller{cfg: cfg, guestURL: guestURL, open: open}
}

// Start launches cloudflared unless one is already running.
func (c *Controller) Start(ctx context.Context) Status {
	c.mu.Lock()
	if c.running {
		st := c.snapshot()
		c.mu.Unlock()
		return st
	}
	c.userStop = false
	c.errMsg = ""
	open := c.open
	cfg := c.cfg
	guestURL := c.guestURL
	c.mu.Unlock()

	tun, err := open(ctx, cfg, guestURL)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.userStop {
		if tun != nil {
			_ = tun.Close()
		}
		return c.snapshot()
	}
	if err != nil {
		c.running = false
		c.current = nil
		c.origin = ""
		c.errMsg = err.Error()
		return c.snapshot()
	}
	c.current = tun
	c.running = true
	c.origin = tun.URL()
	c.errMsg = ""
	go c.watch(tun)
	return c.snapshot()
}

// Stop kills the running process. A stopped controller keeps its last error.
func (c *Controller) Stop() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.running {
		return c.snapshot()
	}
	c.userStop = true
	if c.current != nil {
		_ = c.current.Close()
		c.current = nil
	}
	c.running = false
	c.origin = ""
	c.errMsg = ""
	return c.snapshot()
}

// Fail records a startup error without launching cloudflared.
func (c *Controller) Fail(message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.running = false
	c.origin = ""
	c.current = nil
	c.errMsg = message
}

// Status returns the current tunnel state.
func (c *Controller) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshot()
}

func (c *Controller) snapshot() Status {
	return Status{
		Mode:    string(c.cfg.Mode),
		Origin:  c.origin,
		Err:     c.errMsg,
		Running: c.running,
	}
}

func (c *Controller) watch(tun Tunnel) {
	<-tun.Done()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != tun {
		return
	}
	c.current = nil
	c.running = false
	c.origin = ""
	if !c.userStop {
		c.errMsg = ErrStopped
	}
}
