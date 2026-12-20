package main

import "time"

type TokenBucket struct {
	maxTokens   uint
	interval    time.Duration
	token       uint
	tokenUpdate time.Time
}

func (tk *TokenBucket) rateLimitCheck() bool {
	gained := uint(time.Since(tk.tokenUpdate) / tk.interval)
	tk.tokenUpdate = tk.tokenUpdate.Add(time.Duration(gained) * tk.interval)
	tk.token += gained

	if tk.token > tk.maxTokens {
		tk.token = tk.maxTokens
		tk.tokenUpdate = time.Now()
	}

	if tk.token == 0 {
		return false
	}

	tk.token--
	return true
}
