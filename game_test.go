package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

// --- Helpers ---

func newTestClient() *Client {
	return &Client{
		send:     make(chan []byte, 64),
		chatSend: make(chan []byte, 64),
		cancel:   func() {},
	}
}

// drain reads every message sent to the client and returns them as decoded JSON.
func drain(t *testing.T, c *Client) []map[string]any {
	t.Helper()
	var out []map[string]any
	for {
		var raw []byte
		select {
		case raw = <-c.send:
		case raw = <-c.chatSend:
		default:
			return out
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("invalid JSON sent to client: %v", err)
		}
		out = append(out, m)
	}
}

func lastOfType(t *testing.T, msgs []map[string]any, typ string) map[string]any {
	t.Helper()
	for _, msg := range slices.Backward(msgs) {
		if msg["type"] == typ {
			return msg
		}
	}
	t.Fatalf("no %q message among %d messages", typ, len(msgs))
	return nil
}

func testQuiz(questionCount int) *Quiz {
	q := &Quiz{ID: 1, Title: "Test"}
	for i := range questionCount {
		q.Questions = append(q.Questions, Question{
			ID:            100 + i,
			Text:          "Soru",
			Options:       []string{"A", "B", "C"},
			CorrectOption: 1,
			Duration:      10 * time.Second,
		})
	}
	return q
}

type testRoom struct {
	room    *Room
	admin   *Client
	clients map[string]*Client
}

// testPlayer creates a player via NewPlayer with a fixed ID for predictable tests.
func testPlayer(id, nickname string) *Player {
	p := NewPlayer(nickname)
	p.ID = id
	return p
}

// newTestRoom creates a room with the admin and the given players connected.
func newTestRoom(t *testing.T, playerIDs ...string) *testRoom {
	t.Helper()
	tr := &testRoom{room: NewRoom("test"), admin: newTestClient(), clients: map[string]*Client{}}
	tr.room.ConnectAdmin(tr.admin)
	for _, id := range playerIDs {
		if err := tr.room.Join(testPlayer(id, id)); err != nil {
			t.Fatalf("join %s: %v", id, err)
		}
		c := newTestClient()
		if !tr.room.Connect(id, c) {
			t.Fatalf("connect %s failed", id)
		}
		tr.clients[id] = c
	}
	t.Cleanup(func() {
		tr.room.mu.Lock()
		if tr.room.game.questionTimer != nil {
			tr.room.game.questionTimer.Stop()
		}
		tr.room.mu.Unlock()
	})
	tr.drainAll(t)
	return tr
}

func (tr *testRoom) drainAll(t *testing.T) {
	t.Helper()
	drain(t, tr.admin)
	for _, c := range tr.clients {
		drain(t, c)
	}
}

// startQuestion moves straight to the question phase without waiting for the ready timer.
func (tr *testRoom) startQuestion(t *testing.T, quiz *Quiz) {
	t.Helper()
	tr.room.mu.Lock()
	tr.room.game.quiz = quiz
	tr.room.startQuestionLocked()
	tr.room.mu.Unlock()
	tr.drainAll(t)
}

func (tr *testRoom) phase() GamePhase {
	tr.room.mu.Lock()
	defer tr.room.mu.Unlock()
	return tr.room.game.phase
}

func (tr *testRoom) setPhase(p GamePhase) {
	tr.room.mu.Lock()
	defer tr.room.mu.Unlock()
	tr.room.game.phase = p
}

// --- end_game ---

func TestEndGameFromLeaderboard(t *testing.T) {
	tr := newTestRoom(t, "p1", "p2")
	tr.startQuestion(t, testQuiz(3))

	opt := 1
	tr.room.SubmitAnswer("p1", 100, &opt)
	tr.room.mu.Lock()
	tr.room.finishQuestionLocked()
	tr.room.mu.Unlock()
	if !tr.room.ShowLeaderBoard(tr.admin) {
		t.Fatal("show leaderboard rejected")
	}
	tr.drainAll(t)

	if !tr.room.EndGame(tr.admin) {
		t.Fatal("expected end_game to be accepted on the leaderboard")
	}
	if got := tr.phase(); got != PhaseFinished {
		t.Fatalf("expected PhaseFinished, got %v", got)
	}

	for name, c := range map[string]*Client{"admin": tr.admin, "p1": tr.clients["p1"], "p2": tr.clients["p2"]} {
		msg := lastOfType(t, drain(t, c), "game_finished")
		players := msg["players"].([]any)
		if len(players) != 2 {
			t.Errorf("%s: expected 2 players in game_finished, got %d", name, len(players))
		}
	}

	if tr.room.EndGame(tr.admin) {
		t.Error("expected a second end_game to be rejected")
	}
}

func TestEndGameRejectedOutsideLeaderboard(t *testing.T) {
	for _, phase := range []GamePhase{PhaseLobby, PhaseReady, PhaseQuestion, PhaseResults, PhaseFinished} {
		tr := newTestRoom(t, "p1")
		tr.setPhase(phase)
		if tr.room.EndGame(tr.admin) {
			t.Errorf("end_game accepted in phase %v", phase)
		}
		if got := tr.phase(); got != phase {
			t.Errorf("phase changed from %v to %v", phase, got)
		}
	}
}

func TestEndGameRejectedForNonAdmin(t *testing.T) {
	tr := newTestRoom(t, "p1")
	tr.setPhase(PhaseLeaderboard)
	if tr.room.EndGame(tr.clients["p1"]) {
		t.Error("end_game accepted from a player client")
	}
	if tr.room.EndGame(newTestClient()) {
		t.Error("end_game accepted from an unknown client")
	}
	if got := tr.phase(); got != PhaseLeaderboard {
		t.Errorf("expected PhaseLeaderboard, got %v", got)
	}
}

// --- Admin commands ---

func TestStartGame(t *testing.T) {
	tr := newTestRoom(t, "p1")

	if tr.room.StartGame(tr.clients["p1"], testQuiz(1), 0) {
		t.Error("start accepted from a non-admin client")
	}
	if tr.room.StartGame(tr.admin, nil, 0) {
		t.Error("start accepted with nil quiz")
	}
	if tr.room.StartGame(tr.admin, testQuiz(0), 0) {
		t.Error("start accepted with an empty quiz")
	}

	// A player who joined via HTTP but never connected over WebSocket must be removed.
	if err := tr.room.Join(testPlayer("ghost", "ghost")); err != nil {
		t.Fatal(err)
	}

	if !tr.room.StartGame(tr.admin, testQuiz(1), 0) {
		t.Fatal("expected start to be accepted")
	}
	if got := tr.phase(); got != PhaseReady {
		t.Fatalf("expected PhaseReady, got %v", got)
	}
	if _, ok := tr.room.GetPlayer("ghost"); ok {
		t.Error("offline player should be removed when the game starts")
	}
	lastOfType(t, drain(t, tr.clients["p1"]), "ready")

	if tr.room.StartGame(tr.admin, testQuiz(1), 0) {
		t.Error("start accepted while a game is running")
	}
}

func TestStartGameWithoutOnlinePlayers(t *testing.T) {
	tr := newTestRoom(t)
	if err := tr.room.Join(testPlayer("ghost", "ghost")); err != nil {
		t.Fatal(err)
	}
	if tr.room.StartGame(tr.admin, testQuiz(1), 0) {
		t.Error("start accepted without any connected player")
	}
	if got := tr.phase(); got != PhaseLobby {
		t.Errorf("expected PhaseLobby, got %v", got)
	}
}

func TestShowLeaderboardOnlyFromResults(t *testing.T) {
	for _, phase := range []GamePhase{PhaseLobby, PhaseReady, PhaseQuestion, PhaseLeaderboard, PhaseFinished} {
		tr := newTestRoom(t, "p1")
		tr.setPhase(phase)
		if tr.room.ShowLeaderBoard(tr.admin) {
			t.Errorf("show_leaderboard accepted in phase %v", phase)
		}
	}

	tr := newTestRoom(t, "p1")
	tr.setPhase(PhaseResults)
	if tr.room.ShowLeaderBoard(tr.clients["p1"]) {
		t.Error("show_leaderboard accepted from a non-admin client")
	}
	if !tr.room.ShowLeaderBoard(tr.admin) {
		t.Fatal("expected show_leaderboard to be accepted")
	}
	if got := tr.phase(); got != PhaseLeaderboard {
		t.Errorf("expected PhaseLeaderboard, got %v", got)
	}
	lastOfType(t, drain(t, tr.clients["p1"]), "leaderboard")
}

func TestNextGoesToReadyOrFinished(t *testing.T) {
	tr := newTestRoom(t, "p1")
	tr.startQuestion(t, testQuiz(2))
	tr.setPhase(PhaseLeaderboard)

	if tr.room.Next(tr.clients["p1"]) {
		t.Error("next accepted from a non-admin client")
	}
	if !tr.room.Next(tr.admin) {
		t.Fatal("expected next to be accepted")
	}
	if got := tr.phase(); got != PhaseReady {
		t.Fatalf("expected PhaseReady when questions remain, got %v", got)
	}

	// On the last question, next finishes the game.
	tr.room.mu.Lock()
	tr.room.game.currQuestNumber = 1
	tr.room.game.phase = PhaseLeaderboard
	tr.room.mu.Unlock()
	if !tr.room.Next(tr.admin) {
		t.Fatal("expected next to be accepted on the last question")
	}
	if got := tr.phase(); got != PhaseFinished {
		t.Fatalf("expected PhaseFinished after the last question, got %v", got)
	}

	if tr.room.Next(tr.admin) {
		t.Error("next accepted after the game finished")
	}
}

func TestResetGame(t *testing.T) {
	tr := newTestRoom(t, "p1", "p2")
	tr.startQuestion(t, testQuiz(1))

	if tr.room.ResetGame(tr.admin) {
		t.Error("reset accepted while the game is running")
	}

	tr.room.mu.Lock()
	tr.room.players["p1"].Score = 42
	tr.room.players["p2"].Online = false
	tr.room.game.phase = PhaseFinished
	tr.room.mu.Unlock()

	if tr.room.ResetGame(tr.clients["p1"]) {
		t.Error("reset accepted from a non-admin client")
	}
	if !tr.room.ResetGame(tr.admin) {
		t.Fatal("expected reset to be accepted")
	}

	tr.room.mu.Lock()
	defer tr.room.mu.Unlock()
	if tr.room.game.phase != PhaseLobby || tr.room.game.currQuestNumber != -1 {
		t.Errorf("expected a fresh lobby game, got phase %v question %d", tr.room.game.phase, tr.room.game.currQuestNumber)
	}
	if p := tr.room.players["p1"]; p == nil || p.Score != 0 {
		t.Errorf("expected p1 to stay with score 0, got %+v", p)
	}
	if _, ok := tr.room.players["p2"]; ok {
		t.Error("offline player should be removed on reset")
	}
}

// --- Joining and reconnection ---

func TestJoinAfterGameStarted(t *testing.T) {
	tr := newTestRoom(t, "p1")
	tr.startQuestion(t, testQuiz(1))

	if err := tr.room.Join(testPlayer("late", "late")); err != ErrGameStarted {
		t.Errorf("expected ErrGameStarted for a new player, got %v", err)
	}
	if err := tr.room.Join(testPlayer("p1", "p1")); err != nil {
		t.Errorf("an existing player should be able to rejoin, got %v", err)
	}
}

func TestJoinNicknameTaken(t *testing.T) {
	tr := newTestRoom(t, "p1")

	if err := tr.room.Join(testPlayer("p2", "p1")); err != ErrNicknameTaken {
		t.Errorf("expected ErrNicknameTaken for a taken nickname, got %v", err)
	}
	if err := tr.room.Join(testPlayer("p3", "P1")); err != nil {
		t.Errorf("nicknames should be case sensitive, got %v", err)
	}
}

func TestReconnectDuringQuestion(t *testing.T) {
	tr := newTestRoom(t, "p1", "p2")
	tr.startQuestion(t, testQuiz(1))

	opt := 2
	if !tr.room.SubmitAnswer("p1", 100, &opt) {
		t.Fatal("answer rejected")
	}

	tr.room.mu.Lock()
	deadline := tr.room.game.questionDeadline.UnixMilli()
	tr.room.mu.Unlock()

	c := newTestClient()
	before := time.Now().UnixMilli()
	if !tr.room.Connect("p1", c) {
		t.Fatal("reconnect failed")
	}
	after := time.Now().UnixMilli()

	msg := lastOfType(t, drain(t, c), "question")
	if got := msg["selected_option"]; got != float64(opt) {
		t.Errorf("expected selected_option %d after reconnect, got %v", opt, got)
	}
	if got := int64(msg["deadline"].(float64)); got != deadline {
		t.Errorf("deadline changed on reconnect: %d != %d", got, deadline)
	}
	// server_time must be the send time, not the question start time.
	if st := int64(msg["server_time"].(float64)); st < before || st > after {
		t.Errorf("server_time %d not within send window [%d, %d]", st, before, after)
	}
}

// --- Server time ---

func TestReadyAndQuestionMessagesCarryServerTime(t *testing.T) {
	tr := newTestRoom(t, "p1")
	quiz := testQuiz(1)

	before := time.Now().UnixMilli()
	if !tr.room.StartGame(tr.admin, quiz, 0) {
		t.Fatal("start rejected")
	}
	ready := lastOfType(t, drain(t, tr.clients["p1"]), "ready")
	st := int64(ready["server_time"].(float64))
	if st < before || st > time.Now().UnixMilli() {
		t.Errorf("ready server_time %d is not the send time", st)
	}
	if remaining := int64(ready["deadline"].(float64)) - st; remaining <= 0 || remaining > 2000 {
		t.Errorf("ready deadline - server_time = %d ms, want (0, 2000]", remaining)
	}

	tr.room.mu.Lock()
	tr.room.startQuestionLocked()
	tr.room.mu.Unlock()
	q := lastOfType(t, drain(t, tr.clients["p1"]), "question")
	remaining := int64(q["deadline"].(float64)) - int64(q["server_time"].(float64))
	if full := quiz.Questions[0].Duration.Milliseconds(); remaining < full-50 || remaining > full {
		t.Errorf("question deadline - server_time = %d ms, want about %d", remaining, full)
	}
}

// --- Answers and scoring ---

func TestSubmitAnswerValidation(t *testing.T) {
	tr := newTestRoom(t, "p1", "p2")
	tr.startQuestion(t, testQuiz(1))

	valid, negative, tooLarge := 1, -1, 3
	cases := []struct {
		name     string
		player   string
		question int
		option   *int
	}{
		{"nil option", "p1", 100, nil},
		{"negative option", "p1", 100, &negative},
		{"option out of range", "p1", 100, &tooLarge},
		{"wrong question id", "p1", 999, &valid},
		{"unknown player", "nobody", 100, &valid},
	}
	for _, c := range cases {
		if tr.room.SubmitAnswer(c.player, c.question, c.option) {
			t.Errorf("%s: answer accepted", c.name)
		}
	}

	if !tr.room.SubmitAnswer("p1", 100, &valid) {
		t.Fatal("valid answer rejected")
	}
	if tr.room.SubmitAnswer("p1", 100, &valid) {
		t.Error("duplicate answer accepted")
	}

	tr.room.mu.Lock()
	tr.room.game.questionDeadline = time.Now().Add(-time.Millisecond)
	tr.room.mu.Unlock()
	if tr.room.SubmitAnswer("p2", 100, &valid) {
		t.Error("answer accepted after the deadline")
	}

	tr.setPhase(PhaseResults)
	if tr.room.SubmitAnswer("p2", 100, &valid) {
		t.Error("answer accepted outside the question phase")
	}
}

func TestGainedScore(t *testing.T) {
	deadline := time.Now()
	d := 10 * time.Second
	cases := []struct {
		name     string
		received time.Time
		want     int
	}{
		{"instant answer", deadline.Add(-d), 20},
		{"half time", deadline.Add(-d / 2), 15},
		{"at the deadline", deadline, 10},
	}
	for _, c := range cases {
		if got := gainedScore(c.received, deadline, d); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

func TestFinishQuestionScoresAndResults(t *testing.T) {
	tr := newTestRoom(t, "p1", "p2", "p3")
	tr.startQuestion(t, testQuiz(1))

	correct, wrong := 1, 0
	tr.room.SubmitAnswer("p1", 100, &correct)
	tr.room.SubmitAnswer("p2", 100, &wrong)
	// p3 does not answer.

	tr.room.mu.Lock()
	tr.room.finishQuestionLocked()
	scores := map[string]int{}
	for id, p := range tr.room.players {
		scores[id] = p.Score
	}
	tr.room.mu.Unlock()

	if scores["p1"] < 10 || scores["p1"] > 20 {
		t.Errorf("p1 answered correctly, expected 10..20 points, got %d", scores["p1"])
	}
	if scores["p2"] != 0 || scores["p3"] != 0 {
		t.Errorf("expected 0 points for wrong/no answer, got p2=%d p3=%d", scores["p2"], scores["p3"])
	}

	adminRes := lastOfType(t, drain(t, tr.admin), "question_result")
	dist := adminRes["distribution"].([]any)
	if dist[0] != float64(1) || dist[1] != float64(1) || dist[2] != float64(0) {
		t.Errorf("unexpected distribution %v", dist)
	}
	if adminRes["correct_option"] != float64(1) {
		t.Errorf("unexpected correct_option %v", adminRes["correct_option"])
	}

	p1 := lastOfType(t, drain(t, tr.clients["p1"]), "question_result")
	if p1["correct"] != true || p1["gained_score"] != float64(scores["p1"]) || p1["total_score"] != float64(scores["p1"]) {
		t.Errorf("unexpected p1 result %v", p1)
	}
	p3 := lastOfType(t, drain(t, tr.clients["p3"]), "question_result")
	if p3["selected_option"] != nil || p3["correct"] != false || p3["gained_score"] != float64(0) {
		t.Errorf("unexpected p3 result %v", p3)
	}
}

// --- Cheats ---

func TestCheatLimit(t *testing.T) {
	cases := []struct{ options, want int }{{2, 0}, {3, 1}, {4, 2}, {5, 2}}
	for _, c := range cases {
		q := &Question{Options: make([]string, c.options)}
		if got := cheatLimit(q); got != c.want {
			t.Errorf("%d options: expected limit %d, got %d", c.options, c.want, got)
		}
	}
}

func TestUseCheat(t *testing.T) {
	tr := newTestRoom(t, "p1", "p2")
	quiz := testQuiz(1)
	quiz.Questions[0].Options = []string{"A", "B", "C", "D"}
	correct := quiz.Questions[0].CorrectOption

	tr.room.mu.Lock()
	tr.room.players["p1"].cheats = 3
	tr.room.players["p2"].cheats = 1
	tr.room.mu.Unlock()

	if resp := tr.room.UseCheat("p1", 100); resp.Accepted {
		t.Error("cheat accepted outside the question phase")
	}

	tr.startQuestion(t, quiz)

	if resp := tr.room.UseCheat("p1", 999); resp.Accepted {
		t.Error("cheat accepted for the wrong question")
	}
	if resp := tr.room.UseCheat("nobody", 100); resp.Accepted {
		t.Error("cheat accepted for an unknown player")
	}

	var resp CheatResponseMessage
	for i := 1; i <= 2; i++ {
		resp = tr.room.UseCheat("p1", 100)
		if !resp.Accepted {
			t.Fatalf("cheat %d rejected", i)
		}
		if len(resp.Eliminated) != i {
			t.Fatalf("cheat %d: expected %d eliminated, got %v", i, i, resp.Eliminated)
		}
		if uint(3-i) != resp.RemainingCheats {
			t.Errorf("cheat %d: expected %d remaining, got %d", i, 3-i, resp.RemainingCheats)
		}
	}
	eliminated := resp.Eliminated
	if eliminated[0] == eliminated[1] {
		t.Errorf("the same option was eliminated twice: %v", eliminated)
	}
	if slices.Contains(eliminated, correct) {
		t.Errorf("the correct option was eliminated: %v", eliminated)
	}

	resp = tr.room.UseCheat("p1", 100)
	if resp.Accepted {
		t.Error("cheat accepted over the per-question limit")
	}
	if resp.RemainingCheats != 1 || !slices.Equal(resp.Eliminated, eliminated) {
		t.Errorf("rejected cheat changed state: %+v", resp)
	}

	// A reconnecting player gets the eliminated options back.
	c := newTestClient()
	if !tr.room.Connect("p1", c) {
		t.Fatal("reconnect failed")
	}
	q := lastOfType(t, drain(t, c), "question")
	got, _ := q["eliminated"].([]any)
	if len(got) != len(eliminated) || got[0] != float64(eliminated[0]) || got[1] != float64(eliminated[1]) {
		t.Errorf("expected eliminated %v after reconnect, got %v", eliminated, q["eliminated"])
	}

	// A player who already answered cannot use a cheat.
	opt := 0
	if !tr.room.SubmitAnswer("p2", 100, &opt) {
		t.Fatal("answer rejected")
	}
	if resp := tr.room.UseCheat("p2", 100); resp.Accepted || resp.RemainingCheats != 1 {
		t.Errorf("cheat accepted after answering: %+v", resp)
	}
}
