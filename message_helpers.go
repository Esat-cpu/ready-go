package main

import "time"

// Callers must hold the associated Room's mutex while
// constructing and serializing these messages.

func NewReadyMessage(g *Game) ReadyMessage {
	return ReadyMessage{
		Type:       "ready",
		ServerTime: time.Now().UnixMilli(),
		Deadline:   g.readyDeadline.UnixMilli(),
	}
}

func NewQuestionMessage(g *Game) QuestionMessage {
	quest := g.currQuestion()

	return QuestionMessage{
		Type:       "question",
		ID:         quest.ID,
		Text:       quest.Text,
		Options:    quest.Options,
		ServerTime: time.Now().UnixMilli(),
		Deadline:   g.questionDeadline.UnixMilli(),
		CheatLimit: cheatLimit(quest),
	}
}

func NewQuestionResultMessage(g *Game) QuestionResultMessage {
	quest := g.currQuestion()

	return QuestionResultMessage{
		Type:          "question_result",
		QuestionID:    quest.ID,
		Text:          quest.Text,
		Options:       quest.Options,
		CorrectOption: quest.CorrectOption,
		Distribution:  g.distribution,
	}
}

func NewPlayerResultMessage(p *Player, g *Game) PlayerResultMessage {
	quest := g.currQuestion()

	ans, ok := g.answers[p.ID]
	correct := ok && ans.Option == quest.CorrectOption

	var gained int
	var selected *int

	if ok {
		selected = new(ans.Option)
	}

	if correct {
		gained = gainedScore(ans.ReceivedAt, g.questionDeadline, quest.Duration)
	}

	return PlayerResultMessage{
		QuestionResultMessage: NewQuestionResultMessage(g),
		SelectedOption:        selected,
		Correct:               correct,
		GainedScore:           gained,
		TotalScore:            p.Score,
	}
}

func NewLeaderboardMessage(r *Room) LeaderboardMessage {
	entries := r.leaderboardLocked()

	return LeaderboardMessage{
		Type:    "leaderboard",
		Players: entries,
	}
}

func NewGameFinishedMessage(r *Room) GameFinishedMessage {
	entries := r.leaderboardLocked()

	return GameFinishedMessage{
		Type:    "game_finished",
		Players: entries,
	}
}
