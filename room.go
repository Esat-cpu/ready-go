package main

import (
	"encoding/json"
	"errors"
	"log"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxChatMessageRunes  = 200
	maxFeedItems         = 50
	lobbyPlayersThrottle = 250 * time.Millisecond
	maxCheats            = 20 // cheats per player in a game
	maxCheatsPerQuestion = 2  // cheats a player can use on one question
)

type Room struct {
	id        string
	players   map[string]*Player // keyed by player ID
	clients   map[string]*Client // keyed by player ID
	admin     *Client
	lobbyFeed []LobbyFeedItem
	mu        sync.Mutex

	sendWindow bool
	sendDirty  bool

	game Game
}

type PlayerIdentity struct {
	ID       string
	Nickname string
}

var ErrGameStarted = errors.New("game has already started")
var ErrNicknameTaken = errors.New("nickname is already taken")

func NewRoom(id string) *Room {
	return &Room{
		id:      id,
		players: make(map[string]*Player),
		clients: make(map[string]*Client),

		game: Game{
			currQuestNumber: -1,
		},
	}
}

func (r *Room) Join(player *Player) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.players[player.ID]; exists {
		return nil
	}

	if r.game.phase != PhaseLobby {
		return ErrGameStarted
	}

	for _, p := range r.players {
		if p.Nickname == player.Nickname {
			return ErrNicknameTaken
		}
	}

	r.players[player.ID] = player
	return nil
}

func (r *Room) GetPlayer(playerID string) (Player, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	p, exists := r.players[playerID]
	if !exists {
		return Player{}, false
	}

	return *p, true
}

func (r *Room) recordLobbyFeedLocked(item LobbyFeedItem) {
	if len(r.lobbyFeed) >= maxFeedItems {
		r.lobbyFeed = r.lobbyFeed[1:]
	}
	r.lobbyFeed = append(r.lobbyFeed, item)
}

func (r *Room) sendFeedHistoryLocked(client *Client) {
	if len(r.lobbyFeed) == 0 {
		return
	}

	items := make([]LobbyFeedItem, len(r.lobbyFeed))
	copy(items, r.lobbyFeed)
	err := client.ChatSendJSON(LobbyFeedHistoryMessage{
		Type:  "lobby_feed_history",
		Items: items,
	})
	if err != nil {
		log.Println(err)
	}
}

func (r *Room) notifyLobbyLocked(event, text string) {
	if r.game.phase != PhaseLobby {
		return
	}

	ts := time.Now().Format(time.TimeOnly)
	r.recordLobbyFeedLocked(LobbyFeedItem{
		Kind:      "system",
		Event:     event,
		Text:      text,
		Timestamp: ts,
	})

	msg, err := json.Marshal(LobbyNotificationMessage{
		Type:      "lobby_notification",
		Event:     event,
		Text:      text,
		Timestamp: ts,
	})
	if err != nil {
		log.Println(err)
		return
	}

	r.broadcastToLocked(chatSendQ, msg)
}

func (r *Room) SendChatMessage(playerID string, rawText string) bool {
	text := strings.TrimSpace(rawText)
	if text == "" {
		return false
	}

	runes := []rune(text)
	if len(runes) > maxChatMessageRunes {
		text = string(runes[:maxChatMessageRunes])
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.game.phase != PhaseLobby {
		return false
	}

	p, exists := r.players[playerID]
	if !exists || !p.Online {
		return false
	}

	if !p.tokenBucket.rateLimitCheck() {
		if c, ok := r.clients[p.ID]; ok {
			c.ChatSendJSON(ChatRejectMessage{Type: "chat_reject"})
		}
		return false
	}

	ts := time.Now().Format(time.TimeOnly)
	r.recordLobbyFeedLocked(LobbyFeedItem{
		Kind:      "chat",
		PlayerID:  p.ID,
		Nickname:  p.Nickname,
		Text:      text,
		Timestamp: ts,
	})

	msg, err := json.Marshal(LobbyChatBroadcast{
		Type:      "lobby_chat",
		PlayerID:  p.ID,
		Nickname:  p.Nickname,
		Text:      text,
		Timestamp: ts,
	})
	if err != nil {
		log.Println(err)
		return false
	}

	r.broadcastToLocked(chatSendQ, msg)
	return true
}

func (r *Room) Connect(playerID string, client *Client) bool {
	r.mu.Lock()

	p, exists := r.players[playerID]

	if !exists {
		r.mu.Unlock()
		return false
	}

	oldConn, ok := r.clients[playerID]

	r.clients[playerID] = client

	wasOnline := p.Online
	p.Online = true
	p.connGen++

	switch r.game.phase {
	case PhaseLobby:
		r.broadcastLobbyPlayersLocked()

	case PhaseReady:
		err := client.SendJSON(NewReadyMessage(&r.game))
		if err != nil {
			log.Println(err)
		}

	case PhaseQuestion:
		m := NewQuestionMessage(&r.game)

		if ans, answered := r.game.answers[p.ID]; answered {
			m.SelectedOption = new(ans.Option)
		}
		m.Eliminated = r.game.eliminated[p.ID]

		err := client.SendJSON(m)
		if err != nil {
			log.Println(err)
		}

	case PhaseResults:
		err := client.SendJSON(NewPlayerResultMessage(p, &r.game))
		if err != nil {
			log.Println(err)
		}

	case PhaseLeaderboard:
		msg, err := json.Marshal(NewLeaderboardMessage(r))
		if err != nil {
			log.Println(err)
			break
		}
		r.broadcastToLocked(sendQ, msg)

	case PhaseFinished:
		msg, err := json.Marshal(NewGameFinishedMessage(r))
		if err != nil {
			log.Println(err)
			break
		}
		r.broadcastToLocked(sendQ, msg)
	}

	if r.game.phase != PhaseLobby && r.game.phase != PhaseFinished {
		err := client.SendJSON(RemainingCheatsMessage{
			Type:            "remaining_cheats",
			RemainingCheats: p.cheats,
		})
		if err != nil {
			log.Println(err)
		}
	}

	if r.game.phase == PhaseLobby {
		r.sendFeedHistoryLocked(client)
	}

	if !wasOnline {
		r.notifyLobbyLocked("join", p.Nickname+" yarışmaya katıldı.")
	}

	r.mu.Unlock()

	if ok {
		oldConn.closeReplaced()
	}

	if !wasOnline {
		log.Printf("Player connected: Nickname: [%s] ID: [%s]\n", p.Nickname, p.ID)
	}

	return true
}

func (r *Room) Disconnect(playerID string, client *Client) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.clients[playerID] != client {
		return
	}

	p, exists := r.players[playerID]
	if !exists {
		return
	}

	delete(r.clients, playerID)

	gen := p.connGen

	time.AfterFunc(2*time.Second, func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		p, exists := r.players[playerID]
		if !exists {
			return
		}

		if p.connGen != gen {
			return
		}

		log.Printf("Player disconnected: Nickname: [%s]\n", p.Nickname)
		r.notifyLobbyLocked("leave", p.Nickname+" yarışmadan ayrıldı.")

		if r.game.phase != PhaseLobby {
			p.Online = false

			switch r.game.phase {
			case PhaseLeaderboard:
				msg, err := json.Marshal(NewLeaderboardMessage(r))
				if err != nil {
					log.Println(err)
					return
				}

				r.broadcastToLocked(sendQ, msg)

			case PhaseFinished:
				msg, err := json.Marshal(NewGameFinishedMessage(r))
				if err != nil {
					log.Println(err)
					return
				}

				r.broadcastToLocked(sendQ, msg)
			}
		} else {
			delete(r.players, playerID)
			r.broadcastLobbyPlayersLocked()
		}
	})
}

func (r *Room) broadcastToLocked(qt QueueType, msg []byte) {
	if r.admin != nil {
		r.admin.SendOrCancel(qt, msg)
	}

	for _, client := range r.clients {
		client.SendOrCancel(qt, msg)
	}
}

func (r *Room) onlineLobbyPlayersLocked() []PlayerIdentity {
	li := make([]PlayerIdentity, 0, 10)

	for _, player := range r.players {
		if player.Online {
			li = append(li, PlayerIdentity{
				ID:       player.ID,
				Nickname: player.Nickname,
			})
		}
	}

	return li
}

func (r *Room) msgLobbyPlayersLocked() ([]byte, error) {
	players := r.onlineLobbyPlayersLocked()

	l := LobbyPlayersMessage{
		Type:    "lobby_players",
		Players: players,
	}

	return json.Marshal(l)
}

func (r *Room) sendLobbyPlayersNowLocked() {
	msg, err := r.msgLobbyPlayersLocked()
	if err != nil {
		log.Println(err)
		return
	}

	r.broadcastToLocked(sendQ, msg)
}

// broadcastLobbyPlayersLocked sends the lobby player list with a leading +
// trailing throttle: the first change goes out immediately, later changes
// within the window are coalesced into one send when the window ends.
func (r *Room) broadcastLobbyPlayersLocked() {
	if r.sendWindow {
		r.sendDirty = true
		return
	}

	r.sendLobbyPlayersNowLocked()
	r.sendWindow = true
	time.AfterFunc(lobbyPlayersThrottle, r.lobbyPlayersWindowEnd)
}

// lobbyPlayersWindowEnd closes the throttle window, or sends the pending
// list and keeps the window open for another period.
func (r *Room) lobbyPlayersWindowEnd() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if !r.sendDirty || r.game.phase != PhaseLobby {
		r.sendWindow = false
		r.sendDirty = false
		return
	}

	r.sendDirty = false
	r.sendLobbyPlayersNowLocked()
	time.AfterFunc(lobbyPlayersThrottle, r.lobbyPlayersWindowEnd)
}

func (r *Room) getLobbyPlayersForAdminLocked() {
	msg, err := r.msgLobbyPlayersLocked()
	if err != nil {
		log.Println(err)
		return
	}

	r.admin.SendOrCancel(sendQ, msg)
}

func (r *Room) ConnectAdmin(client *Client) {
	r.mu.Lock()

	oldConn := r.admin
	r.admin = client

	switch r.game.phase {
	case PhaseLobby:
		r.getLobbyPlayersForAdminLocked()

	case PhaseReady:
		err := client.SendJSON(NewReadyMessage(&r.game))
		if err != nil {
			log.Println(err)
		}

	case PhaseQuestion:
		err := client.SendJSON(NewQuestionMessage(&r.game))
		if err != nil {
			log.Println(err)
		}

	case PhaseResults:
		err := client.SendJSON(NewQuestionResultMessage(&r.game))
		if err != nil {
			log.Println(err)
		}

	case PhaseLeaderboard:
		err := client.SendJSON(NewLeaderboardMessage(r))
		if err != nil {
			log.Println(err)
		}

	case PhaseFinished:
		err := client.SendJSON(NewGameFinishedMessage(r))
		if err != nil {
			log.Println(err)
		}
	}

	r.sendFeedHistoryLocked(client)

	r.mu.Unlock()

	if oldConn != nil {
		oldConn.closeReplaced()
	}
}

func (r *Room) DisconnectAdmin(client *Client) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if client == r.admin {
		r.admin = nil
	}
}

func (r *Room) removeOfflinesLocked() {
	for id, player := range r.players {
		if !player.Online {
			delete(r.players, id)
		}
	}
}

func (r *Room) StartGame(client *Client, quiz *Quiz, cheats uint) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if client != r.admin || r.game.phase != PhaseLobby {
		return false
	}
	if quiz == nil || len(quiz.Questions) == 0 {
		return false
	}

	// Remove players who joined via HTTP but never established
	// a WebSocket connection. They are not eligible to participate.
	r.removeOfflinesLocked()

	if len(r.players) == 0 {
		return false
	}

	if cheats > maxCheats {
		cheats = 0
	}

	for _, p := range r.players {
		p.cheats = cheats

		if c, ok := r.clients[p.ID]; ok {
			err := c.SendJSON(RemainingCheatsMessage{
				Type:            "remaining_cheats",
				RemainingCheats: p.cheats,
			})
			if err != nil {
				log.Println(err)
			}
		}
	}

	r.game.quiz = quiz

	r.prepareQuestionLocked()

	return true
}

func (r *Room) prepareQuestionLocked() {
	now := time.Now()
	r.game.phase = PhaseReady
	r.game.readyGen++

	r.game.readyDeadline = now.Add(2 * time.Second)
	rmsg := NewReadyMessage(&r.game)

	msg, err := json.Marshal(rmsg)
	if err != nil {
		log.Println(err)
		return
	}

	r.broadcastToLocked(sendQ, msg)

	gen := r.game.readyGen
	time.AfterFunc(time.Until(r.game.readyDeadline), func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		if r.game.phase != PhaseReady || r.game.readyGen != gen {
			return
		}

		r.startQuestionLocked()
	})
}

func (r *Room) startQuestionLocked() {
	r.game.currQuestNumber++
	r.game.questionGen++
	r.game.answers = make(map[string]Answer, len(r.players))
	r.game.eliminated = make(map[string][]int)

	if r.game.questionTimer != nil {
		r.game.questionTimer.Stop()
		r.game.questionTimer = nil
	}

	quest := r.game.currQuestion()
	r.game.questionDeadline = time.Now().Add(quest.Duration)
	q := NewQuestionMessage(&r.game)

	msg, err := json.Marshal(q)
	if err != nil {
		log.Println(err)
		return
	}

	r.game.readyDeadline = time.Time{}
	r.game.phase = PhaseQuestion
	r.broadcastToLocked(sendQ, msg)

	gen := r.game.questionGen
	r.game.questionTimer = time.AfterFunc(time.Until(r.game.questionDeadline), func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		if r.game.phase != PhaseQuestion || r.game.questionGen != gen {
			return
		}

		r.finishQuestionLocked()
	})
}

func (r *Room) finishQuestionLocked() {
	if r.game.phase != PhaseQuestion {
		return
	}

	if r.game.questionTimer != nil {
		r.game.questionTimer.Stop()
		r.game.questionTimer = nil
	}

	r.game.phase = PhaseResults

	quest := r.game.currQuestion()
	r.game.distribution = make([]int, len(quest.Options))

	for pid, p := range r.players {
		ans, ok := r.game.answers[pid]
		if ok {
			if ans.Option == quest.CorrectOption {
				p.Score += gainedScore(ans.ReceivedAt, r.game.questionDeadline, quest.Duration)
			}

			r.game.distribution[ans.Option]++
		}
	}

	if r.admin != nil {
		err := r.admin.SendJSON(NewQuestionResultMessage(&r.game))
		if err != nil {
			log.Println(err)
		}
	}

	for pid, client := range r.clients {
		player := r.players[pid]

		err := client.SendJSON(NewPlayerResultMessage(player, &r.game))
		if err != nil {
			log.Println(err)
		}
	}
}

func (r *Room) SubmitAnswer(playerID string, questionID int, option *int) bool {
	if option == nil || *option < 0 {
		return false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.game.phase != PhaseQuestion {
		return false
	}

	quest := r.game.currQuestion()
	now := time.Now()

	if *option >= len(quest.Options) {
		return false
	}

	if _, ok := r.players[playerID]; !ok {
		return false
	}

	if quest.ID != questionID || !now.Before(r.game.questionDeadline) {
		return false
	}

	if _, ok := r.game.answers[playerID]; ok {
		return false
	}

	r.game.answers[playerID] = Answer{
		Option:     *option,
		ReceivedAt: now,
	}

	if len(r.game.answers) >= len(r.players) {
		r.finishQuestionLocked()
	}

	return true
}

func gainedScore(receiveTime time.Time, deadline time.Time, questionDuration time.Duration) int {
	remainingTime := deadline.Sub(receiveTime)
	score := 10 + 10*(remainingTime.Seconds()/questionDuration.Seconds())
	return int(score)
}

func (r *Room) leaderboardLocked() []LeaderboardEntry {
	li := make([]LeaderboardEntry, 0, len(r.players))

	for _, p := range r.players {
		li = append(li, LeaderboardEntry{
			ID:       p.ID,
			Nickname: p.Nickname,
			Score:    p.Score,
			Online:   p.Online,
		})
	}

	return li
}

func (r *Room) ShowLeaderBoard(client *Client) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if client != r.admin {
		return false
	}

	if r.game.phase != PhaseResults {
		return false
	}

	msg, err := json.Marshal(LeaderboardMessage{
		Type:    "leaderboard",
		Players: r.leaderboardLocked(),
	})
	if err != nil {
		log.Println(err)
		return false
	}

	r.broadcastToLocked(sendQ, msg)
	r.game.phase = PhaseLeaderboard
	return true
}

func (r *Room) Next(client *Client) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if client != r.admin || r.game.phase != PhaseLeaderboard {
		return false
	}

	if r.game.currQuestNumber+1 < len(r.game.quiz.Questions) {
		r.prepareQuestionLocked()
	} else {
		r.finishGameLocked()
	}

	return true
}

func (r *Room) finishGameLocked() {
	if r.game.questionTimer != nil {
		r.game.questionTimer.Stop()
		r.game.questionTimer = nil
	}

	r.game.phase = PhaseFinished

	msg, err := json.Marshal(NewGameFinishedMessage(r))
	if err != nil {
		log.Println(err)
		return
	}

	r.broadcastToLocked(sendQ, msg)
}

// ResetGame returns the room to the lobby after the final standings.
func (r *Room) ResetGame(client *Client) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if client != r.admin || r.game.phase != PhaseFinished {
		return false
	}

	if r.game.questionTimer != nil {
		r.game.questionTimer.Stop()
	}

	// This sets game phase to PhaseLobby
	r.game = Game{currQuestNumber: -1}
	r.removeOfflinesLocked()

	for _, p := range r.players {
		p.Score = 0
	}

	r.broadcastLobbyPlayersLocked()
	r.notifyLobbyLocked("game_ended", "Yarışma sonlandı, kazananlara tebrikler.")

	return true
}

// EndGame finishes the game early from the leaderboard and shows the final standings.
func (r *Room) EndGame(client *Client) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if client != r.admin || r.game.phase != PhaseLeaderboard {
		return false
	}

	r.finishGameLocked()
	return true
}

// cheatLimit is how many options of q a player can remove with cheats.
// At least one wrong option always stays next to the correct one.
func cheatLimit(q *Question) int {
	return max(0, min(maxCheatsPerQuestion, len(q.Options)-2))
}

// UseCheat removes a random wrong option of the current question for the player.
// The response carries the player's current state even when it is rejected.
func (r *Room) UseCheat(playerID string, questionID int) CheatResponseMessage {
	r.mu.Lock()
	defer r.mu.Unlock()

	responseMessage := CheatResponseMessage{
		Type:       "cheat_response",
		QuestionID: questionID,
	}

	p, ok := r.players[playerID]
	if !ok {
		return responseMessage
	}

	responseMessage.RemainingCheats = p.cheats

	if r.game.phase != PhaseQuestion {
		return responseMessage
	}

	quest := r.game.currQuestion()

	if quest.ID != questionID {
		return responseMessage
	}

	eliminated := r.game.eliminated[playerID]
	responseMessage.Eliminated = slices.Clone(eliminated)

	if p.cheats == 0 {
		return responseMessage
	}

	if len(eliminated) >= cheatLimit(quest) {
		return responseMessage
	}

	if _, ok := r.game.answers[playerID]; ok {
		return responseMessage
	}

	if !time.Now().Before(r.game.questionDeadline) {
		return responseMessage
	}

	candidates := make([]int, 0, len(quest.Options))

	for i := range quest.Options {
		if i != quest.CorrectOption && !slices.Contains(eliminated, i) {
			candidates = append(candidates, i)
		}
	}

	// cheatLimit keeps candidates non-empty
	eliminated = append(eliminated, candidates[rand.IntN(len(candidates))])
	r.game.eliminated[playerID] = eliminated
	p.cheats--

	responseMessage.Accepted = true
	responseMessage.Eliminated = slices.Clone(eliminated)
	responseMessage.RemainingCheats = p.cheats

	return responseMessage
}
