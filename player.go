package main

import "time"

// maxPlayerChatTokens is how many chat messages a player can send in a burst.
// One is refilled every second. Must be at least 1.
const maxPlayerChatTokens uint = 3

type Player struct {
	ID       string
	Nickname string
	Score    int
	Online   bool
	connGen  uint64

	chatToken       uint
	chatTokenUpdate time.Time
}

func NewPlayer(nickname string) *Player {
	return &Player{
		ID:       randHex(playerIDBytes),
		Nickname: nickname,
	}
}

func (p *Player) rateLimitCheck() bool {
	gained := uint(time.Since(p.chatTokenUpdate).Seconds())
	p.chatTokenUpdate = p.chatTokenUpdate.Add(time.Duration(gained) * time.Second)
	p.chatToken += gained

	if p.chatToken > maxPlayerChatTokens {
		p.chatToken = maxPlayerChatTokens
		p.chatTokenUpdate = time.Now()
	}

	if p.chatToken == 0 {
		return false
	}

	p.chatToken--
	return true
}
