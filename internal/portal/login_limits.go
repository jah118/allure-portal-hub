package portal

import (
	"crypto/sha256"
	"time"
)

const (
	loginsPerMinute        = 60
	accountLoginsPerMinute = 5
	concurrentLogins       = 4
)

type loginAttempt struct {
	account [32]byte
	at      time.Time
}

type loginLimiter struct {
	attempts [loginsPerMinute]loginAttempt
	next     int
	active   int
}

// allowLogin bounds hashing work and account guesses in a rolling minute. A fixed-size ring
// also bounds memory when an attacker submits an unlimited number of different usernames.
func (p *Portal) allowLogin(username string, now time.Time) bool {
	p.loginMu.Lock()
	defer p.loginMu.Unlock()
	account := sha256.Sum256([]byte(username))
	total, matching := 0, 0
	for _, attempt := range p.loginLimiter.attempts {
		if !attempt.at.IsZero() && now.Sub(attempt.at) < time.Minute {
			total++
			if attempt.account == account {
				matching++
			}
		}
	}
	if total >= loginsPerMinute || matching >= accountLoginsPerMinute || p.loginLimiter.active >= concurrentLogins {
		return false
	}
	p.loginLimiter.attempts[p.loginLimiter.next] = loginAttempt{account: account, at: now}
	p.loginLimiter.next = (p.loginLimiter.next + 1) % loginsPerMinute
	p.loginLimiter.active++
	return true
}

func (p *Portal) finishLogin() {
	p.loginMu.Lock()
	p.loginLimiter.active--
	p.loginMu.Unlock()
}
