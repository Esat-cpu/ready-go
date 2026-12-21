package main

// Common types

type Signal struct {
	Type string `json:"type"`
}

type LeaderboardEntry struct {
	PlayerIdentity
	Score  int  `json:"score"`
	Online bool `json:"online"`
}

// Client -> Server (Admin)

type StartGameMessage struct {
	Signal      // "start_game"
	QuizID int  `json:"quiz_id"`
	Cheats uint `json:"cheats"`
}

type ShowLeaderboardMessage Signal // "show_leaderboard"
type NextMessage Signal            // "next"
type ResetGameMessage Signal       // "reset_game"
type EndGameMessage Signal         // "end_game"

// Client -> Server (Player)

type AnswerMessage struct {
	Signal          // "answer"
	QuestionID int  `json:"question_id"`
	Option     *int `json:"option"`
}

type ChatMessage struct {
	Signal        // "chat_message"
	Text   string `json:"text"`
}

type CheatMessage struct {
	Signal         // "cheat"
	QuestionID int `json:"question_id"`
}

// Server -> Client (All)

type LobbyPlayersMessage struct {
	Signal                   // "lobby_players"
	Players []PlayerIdentity `json:"players"`
}

type LobbyChatBroadcast struct {
	Signal           // "lobby_chat"
	PlayerID  string `json:"player_id"`
	Nickname  string `json:"nickname"`
	Text      string `json:"text"`
	Timestamp string `json:"timestamp"`
}

type LobbyNotificationMessage struct {
	Signal           // "lobby_notification"
	Event     string `json:"event"`
	Text      string `json:"text"`
	Timestamp string `json:"timestamp"`
}

type LobbyFeedItem struct {
	Kind      string `json:"kind"`
	Event     string `json:"event,omitempty"`
	PlayerID  string `json:"player_id,omitempty"`
	Nickname  string `json:"nickname,omitempty"`
	Text      string `json:"text"`
	Timestamp string `json:"timestamp"`
}

type LobbyFeedHistoryMessage struct {
	Signal                 // "lobby_feed_history"
	Items  []LobbyFeedItem `json:"items"`
}

type ReadyMessage struct {
	Signal           // "ready"
	ServerTime int64 `json:"server_time"`
	Deadline   int64 `json:"deadline"`
}

type QuestionMessage struct {
	Signal                  // "question"
	ID             int      `json:"id"`
	Text           string   `json:"text"`
	Options        []string `json:"options"`
	ServerTime     int64    `json:"server_time"`
	Deadline       int64    `json:"deadline"`
	SelectedOption *int     `json:"selected_option,omitempty"`
	CheatLimit     int      `json:"cheat_limit"`
	Eliminated     []int    `json:"eliminated,omitempty"`
}

type LeaderboardMessage struct {
	Signal                     // "leaderboard"
	Players []LeaderboardEntry `json:"players"`
}

type GameFinishedMessage LeaderboardMessage // "game_finished"

// Server -> Client (Admin)

type QuestionResultMessage struct {
	Signal                 // "question_result"
	QuestionID    int      `json:"question_id"`
	Text          string   `json:"text"`
	Options       []string `json:"options"`
	CorrectOption int      `json:"correct_option"`
	Distribution  []int    `json:"distribution"`
}

// Server -> Client (Player)

type AnswerAckMessage struct {
	Signal          // "answer_ack"
	QuestionID int  `json:"question_id"`
	Accepted   bool `json:"accepted"`
}

type PlayerResultMessage struct {
	QuestionResultMessage      // "question_result"
	SelectedOption        *int `json:"selected_option"`
	Correct               bool `json:"correct"`
	GainedScore           int  `json:"gained_score"`
	TotalScore            int  `json:"total_score"`
}

type ChatRejectMessage Signal // "chat_reject"

type CheatResponseMessage struct {
	Signal                // "cheat_response"
	QuestionID      int   `json:"question_id"`
	Accepted        bool  `json:"accepted"`
	Eliminated      []int `json:"eliminated"`
	RemainingCheats uint  `json:"remaining_cheats"`
}

type RemainingCheatsMessage struct {
	Signal               // "remaining_cheats"
	RemainingCheats uint `json:"remaining_cheats"`
}
