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

	cheats uint

	tokenBucket TokenBucket
}

func NewPlayer(nickname string) *Player {
	return &Player{
		ID:       randHex(playerIDBytes),
		Nickname: nickname,
		tokenBucket: TokenBucket{
			maxTokens: maxPlayerChatTokens,
			interval:  time.Second,
		},
	}
}
