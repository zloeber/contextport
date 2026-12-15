package server

import "sync"

const linkBusyMessage = "A link is already being created for this repository."

// linkGate allows one in-flight publication create per repository.
type linkGate struct {
	mu   sync.Mutex
	busy map[string]struct{}
}

func (g *linkGate) begin(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.busy == nil {
		g.busy = map[string]struct{}{}
	}
	if _, ok := g.busy[id]; ok {
		return false
	}
	g.busy[id] = struct{}{}
	return true
}

func (g *linkGate) end(id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.busy, id)
}
