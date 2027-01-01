package fleet

import (
	"os"
	"time"
)

// waitForClient runs under p.mu before the first cold gateway reservation.
// Local slots keep serving the same queue while the timer runs.
func (p *Pool) waitForClient() bool {
	if p.gatewayQueue == 0 || len(p.hosts) != 0 || p.waiting.Len() > p.gatewayQueue {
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
	expired := time.After(time.Second)
	p.background.Go(func() {
		select {
		case <-expired:
			p.mu.Lock()
			defer p.mu.Unlock()
			p.gatewayQueue = 0
			if p.spare.Err() == nil {
				p.dispatch()
			}
		case <-p.spare.Done():
		}
	})
	return true
}
