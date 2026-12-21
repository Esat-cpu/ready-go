package main

import "time"

type Game struct {
	phase            GamePhase
	quiz             *Quiz
	currQuestNumber  int
	questionGen      uint64
	questionDeadline time.Time
	questionTimer    *time.Timer
	readyGen         uint64
	readyDeadline    time.Time
	answers          map[string]Answer // keyed by player ID
	eliminated       map[string][]int  // keyed by player ID; options removed by cheats
	distribution     []int
}

func (g *Game) currQuestion() *Question {
	return &g.quiz.Questions[g.currQuestNumber]
}

type Answer struct {
	Option     int
	ReceivedAt time.Time
}

type GamePhase uint8

const (
	PhaseLobby GamePhase = iota
	PhaseReady
	PhaseQuestion
	PhaseResults
	PhaseLeaderboard
	PhaseFinished
)
