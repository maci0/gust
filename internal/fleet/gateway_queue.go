package fleet

import (
	"os"
	"time"
)

// waitForClient runs under p.mu before the first cold gateway reservation.
// Local slots keep serving the same queue while the timer runs.
func (p *Pool) waitForClient() bool {
	if p.gatewayQueue == 0 || len(p.hosts) != 0 || len(p.discovery.sparse) != 0 || p.waiting.Len()+p.gatewayPending > p.gatewayQueue {
		return false
	}
	if p.gatewayTimer {
		return true
	}
	if p.config.Idle > 0 {
		// A keeper socket is a hint only. The normal lease checks still apply.
		if dir, err := keepDir(); err == nil {
			if info, err := os.Lstat(socketPath(dir)); err == nil && info.Mode()&os.ModeSocket != 0 {
				return false
			}
		}
	}
	p.gatewayTimer = true
	p.gatewayReady = make(chan struct{})
	expired := time.After(time.Second)
	p.background.Go(func() {
		select {
		case <-expired:
			p.mu.Lock()
			defer p.mu.Unlock()
			p.releaseGateway()
			if p.spare.Err() == nil {
				p.dispatch()
			}
		case <-p.spare.Done():
		}
	})
	return true
}

func (p *Pool) releaseGateway() {
	p.gatewayQueue = 0
	if p.gatewayReady != nil {
		close(p.gatewayReady)
		p.gatewayReady = nil
	}
}

// Preserve the automatic local-first window before an initial gateway
// lookup. Join the existing deadline, never start a new one per action.
func (p *Pool) localBeforeGateway() bool {
	// An expired queue deadline need not have opened a gateway. Local
	// compiles may have drained every pending job before that deadline.
	if p.gateway.connected.Load() {
		return false
	}
	local := p.local.request(false)
	select {
	case <-local:
		return true
	default:
	}
	p.mu.Lock()
	p.gatewayPending++
	if !p.waitForClient() {
		p.releaseGateway()
	}
	ready := p.gatewayReady
	p.mu.Unlock()
	var granted bool
	if ready != nil {
		select {
		case <-local:
			granted = true
		case <-ready:
		case <-p.spare.Done():
		}
	}
	p.mu.Lock()
	p.gatewayPending--
	p.mu.Unlock()
	if !granted {
		p.local.withdraw(local)
	}
	return granted
}
