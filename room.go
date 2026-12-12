package main

import (
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"
)

const (
	maxChatMessageRunes = 200
)

type Room struct {
	id        string
	players   map[string]*Player // keyed by player ID
	clients   map[string]*Client // keyed by player ID
	admin     *Client
	adminFeed []LobbyFeedItem
	mu        sync.Mutex

	game Game
}

type PlayerIdentity struct {
	ID       string
	Nickname string
}

var ErrGameStarted = errors.New("game has already started")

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

func (r *Room) recordAdminFeedLocked(item LobbyFeedItem) {
	r.adminFeed = append(r.adminFeed, item)
}

func (r *Room) sendFeedHistoryLocked(client *Client) {
	if len(r.adminFeed) == 0 {
		return
	}

	items := make([]LobbyFeedItem, len(r.adminFeed))
	copy(items, r.adminFeed)
	err := client.SendJSON(LobbyFeedHistoryMessage{
		Type:  "lobby_feed_history",
		Items: items,
	})
	if err != nil {
		log.Println(err)
	}
}

func (r *Room) notifyConnectionLocked(event, nickname, text string) {
	ts := time.Now().Format("15:04:05")
	r.recordAdminFeedLocked(LobbyFeedItem{
		Kind:      "system",
		Event:     event,
		Nickname:  nickname,
		Text:      text,
		Timestamp: ts,
	})

	msg, err := json.Marshal(AdminNotificationMessage{
		Type:      "admin_notification",
		Event:     event,
		Nickname:  nickname,
		Text:      text,
		Timestamp: ts,
	})
	if err != nil {
		log.Println(err)
		return
	}

	r.broadcastLocked(msg)
}

func (r *Room) SendChatMessage(playerID string, rawText string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.game.phase != PhaseLobby {
		return false
	}

	p, exists := r.players[playerID]
	if !exists || !p.Online {
		return false
	}

	text := strings.TrimSpace(rawText)
	if text == "" {
		return false
	}

	runes := []rune(text)
	if len(runes) > maxChatMessageRunes {
		text = string(runes[:maxChatMessageRunes])
	}

	ts := time.Now().Format("15:04:05")

	r.recordAdminFeedLocked(LobbyFeedItem{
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

	r.broadcastLocked(msg)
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
	isReconnect := p.hasConnected
	p.Online = true
	p.hasConnected = true
	p.connGen++

	if r.game.phase == PhaseLobby {
		r.sendFeedHistoryLocked(client)
	}

	if !wasOnline {
		if isReconnect {
			r.notifyConnectionLocked("reconnect", p.Nickname, p.Nickname+" yeniden bağlandı.")
		} else {
			r.notifyConnectionLocked("join", p.Nickname, p.Nickname+" yarışmaya katıldı.")
		}
	}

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
		r.broadcastLocked(msg)

	case PhaseFinished:
		msg, err := json.Marshal(NewGameFinishedMessage(r))
		if err != nil {
			log.Println(err)
			break
		}
		r.broadcastLocked(msg)
	}

	r.mu.Unlock()

	if ok {
		oldConn.cancel()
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
		r.notifyConnectionLocked("leave", p.Nickname, p.Nickname+" yarışmadan ayrıldı.")

		if r.game.phase != PhaseLobby {
			p.Online = false

			switch r.game.phase {
			case PhaseLeaderboard:
				msg, err := json.Marshal(NewLeaderboardMessage(r))
				if err != nil {
					log.Println(err)
					return
				}

				r.broadcastLocked(msg)

			case PhaseFinished:
				msg, err := json.Marshal(NewGameFinishedMessage(r))
				if err != nil {
					log.Println(err)
					return
				}

				r.broadcastLocked(msg)
			}
		} else {
			delete(r.players, playerID)
			r.broadcastLobbyPlayersLocked()
		}
	})
}

func (r *Room) Broadcast(msg []byte) {
	r.mu.Lock()

	if r.admin != nil {
		select {
		case r.admin.send <- msg:
		default:
			defer r.admin.cancel()
		}
	}

	for _, client := range r.clients {
		select {
		case client.send <- msg:
		default:
			defer client.cancel()
		}
	}

	r.mu.Unlock()
}

func (r *Room) broadcastLocked(msg []byte) {
	if r.admin != nil {
		select {
		case r.admin.send <- msg:
		default:
			r.admin.cancel()
		}
	}

	for _, client := range r.clients {
		select {
		case client.send <- msg:
		default:
			client.cancel()
		}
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

func (r *Room) broadcastLobbyPlayersLocked() {
	msg, err := r.msgLobbyPlayersLocked()
	if err != nil {
		log.Println(err)
		return
	}

	r.broadcastLocked(msg)
}

func (r *Room) getLobbyPlayersForAdminLocked() {
	msg, err := r.msgLobbyPlayersLocked()
	if err != nil {
		log.Println(err)
		return
	}

	select {
	case r.admin.send <- msg:
	default:
		r.admin.cancel()
	}
}

func (r *Room) ConnectAdmin(client *Client) {
	r.mu.Lock()

	oldConn := r.admin
	r.admin = client

	r.sendFeedHistoryLocked(client)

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

	r.mu.Unlock()

	if oldConn != nil {
		oldConn.cancel()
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

func (r *Room) StartGame(client *Client, quiz *Quiz) bool {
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

	r.game.quiz = quiz

	r.prepareQuestionLocked()

	return true
}

func (r *Room) prepareQuestionLocked() {
	now := time.Now()
	r.game.phase = PhaseReady
	r.game.readyGen++

	if r.game.readyTimer != nil {
		r.game.readyTimer.Stop()
		r.game.readyTimer = nil
	}

	r.game.readyDeadline = now.Add(2 * time.Second)
	rmsg := NewReadyMessage(&r.game)

	msg, err := json.Marshal(rmsg)
	if err != nil {
		log.Println(err)
		return
	}

	r.broadcastLocked(msg)

	gen := r.game.readyGen
	r.game.readyTimer = time.AfterFunc(time.Until(r.game.readyDeadline), func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		if r.game.phase != PhaseReady || r.game.readyGen != gen {
			return
		}

		r.startQuestionLocked()
	})
}

func (r *Room) startQuestionLocked() {
	if r.game.readyTimer != nil {
		r.game.readyTimer.Stop()
		r.game.readyTimer = nil
	}

	r.game.currQuestNumber++
	r.game.questionGen++
	r.game.answers = make(map[string]Answer, len(r.players))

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
	r.broadcastLocked(msg)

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
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.game.phase != PhaseQuestion {
		return false
	}

	quest := r.game.currQuestion()
	now := time.Now()

	if option == nil || *option < 0 || *option >= len(quest.Options) {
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

	r.broadcastLocked(msg)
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
	if r.game.readyTimer != nil {
		r.game.readyTimer.Stop()
		r.game.readyTimer = nil
	}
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

	r.broadcastLocked(msg)
}

func (r *Room) ResetGame(client *Client) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if client != r.admin || r.game.phase != PhaseFinished {
		return false
	}

	if r.game.readyTimer != nil {
		r.game.readyTimer.Stop()
	}
	if r.game.questionTimer != nil {
		r.game.questionTimer.Stop()
	}

	r.game = Game{currQuestNumber: -1}
	r.removeOfflinesLocked()

	for _, p := range r.players {
		p.Score = 0
	}

	r.broadcastLobbyPlayersLocked()

	return true
}

func (r *Room) EndGame(client *Client) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if client != r.admin || r.game.phase != PhaseLeaderboard {
		return false
	}

	r.finishGameLocked()
	return true
}
