package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func TestEarlyQuestionFinishWhenAllPlayersAnswer(t *testing.T) {
	r := NewRoom("test")

	p1 := testPlayer("p1", "Ali")
	p1.Online = true
	p2 := testPlayer("p2", "Ayse")
	p2.Online = true

	if err := r.Join(p1); err != nil {
		t.Fatalf("join p1 failed: %v", err)
	}
	if err := r.Join(p2); err != nil {
		t.Fatalf("join p2 failed: %v", err)
	}

	quiz := &Quiz{
		ID:    1,
		Title: "Test Quiz",
		Questions: []Question{
			{
				ID:            101,
				Text:          "2 + 2?",
				Options:       []string{"3", "4", "5"},
				CorrectOption: 1,
				Duration:      5 * time.Second,
			},
		},
	}

	r.mu.Lock()
	r.game.quiz = quiz
	r.startQuestionLocked()
	originalDeadline := r.game.questionDeadline
	r.mu.Unlock()

	optCorrect := 1
	optWrong := 0

	// First player answers: question should stay open.
	if !r.SubmitAnswer("p1", 101, &optCorrect) {
		t.Fatal("expected p1 answer to be accepted")
	}

	r.mu.Lock()
	if r.game.phase != PhaseQuestion {
		t.Fatalf("expected PhaseQuestion after 1/2 answers, got %v", r.game.phase)
	}
	r.mu.Unlock()

	// Second (last) player answers: question should finish immediately.
	if !r.SubmitAnswer("p2", 101, &optWrong) {
		t.Fatal("expected p2 answer to be accepted")
	}

	r.mu.Lock()
	if r.game.phase != PhaseResults {
		t.Fatalf("expected PhaseResults immediately after all players answered, got %v", r.game.phase)
	}
	if !r.game.questionDeadline.Equal(originalDeadline) {
		t.Error("expected original questionDeadline to remain unchanged for scoring")
	}
	scoreAfterEarlyFinish := p1.Score
	if scoreAfterEarlyFinish <= 10 {
		t.Errorf("expected speed bonus score > 10 for p1, got %d", scoreAfterEarlyFinish)
	}
	if p2.Score != 0 {
		t.Errorf("expected score 0 for wrong answer, got %d", p2.Score)
	}
	r.mu.Unlock()

	// Late duplicate submission after early finish must be rejected.
	if r.SubmitAnswer("p1", 101, &optCorrect) {
		t.Error("expected duplicate answer after early finish to be rejected")
	}

	// Even if an old timer callback executes after finish, scores must not double.
	r.mu.Lock()
	r.finishQuestionLocked()
	if p1.Score != scoreAfterEarlyFinish {
		t.Errorf("expected p1 score to remain %d, got %d", scoreAfterEarlyFinish, p1.Score)
	}
	r.mu.Unlock()
}

func TestOfflinePlayerIncludedInTotalCount(t *testing.T) {
	r := NewRoom("test")

	p1 := testPlayer("p1", "Ali")
	p1.Online = true
	p2 := testPlayer("p2", "Veli")
	p2.Online = false

	r.players[p1.ID] = p1
	r.players[p2.ID] = p2

	quiz := &Quiz{
		ID:    1,
		Title: "Test Quiz",
		Questions: []Question{
			{
				ID:            201,
				Text:          "Test?",
				Options:       []string{"A", "B"},
				CorrectOption: 0,
				Duration:      10 * time.Second,
			},
		},
	}

	r.mu.Lock()
	r.game.quiz = quiz
	r.startQuestionLocked()
	r.mu.Unlock()

	opt := 0
	if !r.SubmitAnswer("p1", 201, &opt) {
		t.Fatal("expected p1 answer to be accepted")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.game.phase != PhaseQuestion {
		t.Fatalf("expected PhaseQuestion while offline player has not answered, got %v", r.game.phase)
	}
	if r.game.questionTimer != nil {
		r.game.questionTimer.Stop()
	}
}

func TestNetworkAddressValidationAndEndpoints(t *testing.T) {
	if _, ok := parseValidLocalIPv4("127.0.0.1"); ok {
		t.Error("127.0.0.1 must not be accepted as a local LAN IP")
	}
	if _, ok := parseValidLocalIPv4("localhost"); ok {
		t.Error("localhost must not be accepted")
	}
	if _, ok := parseValidLocalIPv4("169.254.10.20"); ok {
		t.Error("link-local IP must not be accepted")
	}

	ip, ok := parseValidLocalIPv4("192.168.1.10")
	if !ok || ip.String() != "192.168.1.10" {
		t.Fatalf("expected 192.168.1.10 to be valid, got %v (ok=%v)", ip, ok)
	}

	wifiScore := scoreAddress(net.ParseIP("192.168.1.10").To4(), "Wi-Fi", false)
	linuxWifiScore := scoreAddress(net.ParseIP("192.168.1.11").To4(), "wlo1", false)
	vboxScore := scoreAddress(net.ParseIP("192.168.56.1").To4(), "VirtualBox Host-Only Network", true)
	if wifiScore <= vboxScore {
		t.Errorf("expected Wi-Fi score (%d) > VirtualBox score (%d)", wifiScore, vboxScore)
	}
	if linuxWifiScore != wifiScore {
		t.Errorf("expected Linux wlo1 score (%d) to match Wi-Fi score (%d)", linuxWifiScore, wifiScore)
	}

	app := &App{
		adminCode:    "abcd1234",
		adminSession: "admin-token",
		port:         8080,
		configuredIP: "192.168.1.10",
		loginLimits:  map[string]*TokenBucket{},
	}

	// Unauthorized access must fail
	unauthReq := httptest.NewRequest(http.MethodGet, "/admin/qr", nil)
	unauthRec := httptest.NewRecorder()
	app.handleAdminQR(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthorized QR request, got %d", unauthRec.Code)
	}

	// Network info endpoint
	netReq := httptest.NewRequest(http.MethodGet, "/admin/network", nil)
	netReq.AddCookie(&http.Cookie{Name: "admin_session", Value: app.adminSession})
	netRec := httptest.NewRecorder()
	app.handleAdminNetwork(netRec, netReq)
	if netRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/network, got %d", netRec.Code)
	}
	var info NetworkInfoResponse
	if err := json.NewDecoder(netRec.Body).Decode(&info); err != nil {
		t.Fatalf("failed to decode network info: %v", err)
	}
	if info.Selected == nil || info.Selected.URL != "http://192.168.1.10:8080/" {
		t.Fatalf("unexpected selected URL: %+v", info.Selected)
	}

	// QR PNG endpoint
	qrReq := httptest.NewRequest(http.MethodGet, "/admin/qr?ip=192.168.1.10", nil)
	qrReq.AddCookie(&http.Cookie{Name: "admin_session", Value: app.adminSession})
	qrRec := httptest.NewRecorder()
	app.handleAdminQR(qrRec, qrReq)
	if qrRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /admin/qr, got %d", qrRec.Code)
	}
	if ct := qrRec.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("expected image/png Content-Type, got %q", ct)
	}
	pngHeader := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if !bytes.HasPrefix(qrRec.Body.Bytes(), pngHeader) {
		t.Error("expected response body to be a valid PNG image")
	}

	// Loopback IP query must be rejected
	badQRReq := httptest.NewRequest(http.MethodGet, "/admin/qr?ip=127.0.0.1", nil)
	badQRReq.AddCookie(&http.Cookie{Name: "admin_session", Value: app.adminSession})
	badQRRec := httptest.NewRecorder()
	app.handleAdminQR(badQRRec, badQRReq)
	if badQRRec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for loopback IP in /admin/qr, got %d", badQRRec.Code)
	}
}

func TestConnectionNotificationsForAdminAndPlayers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := NewRoom("test")
		admin := newTestClient()
		r.ConnectAdmin(admin)
		drain(t, admin)

		p1 := NewPlayer("Ahmet")
		p2 := NewPlayer("Mehmet")
		if err := r.Join(p1); err != nil {
			t.Fatalf("join p1: %v", err)
		}
		if err := r.Join(p2); err != nil {
			t.Fatalf("join p2: %v", err)
		}

		c1 := newTestClient()
		c2 := newTestClient()
		if !r.Connect(p1.ID, c1) {
			t.Fatal("connect p1 failed")
		}
		if !r.Connect(p2.ID, c2) {
			t.Fatal("connect p2 failed")
		}

		adminMsgs := drain(t, admin)
		var notifTexts []string
		for _, m := range adminMsgs {
			if m["type"] == "lobby_notification" {
				notifTexts = append(notifTexts, m["text"].(string))
			}
		}
		if len(notifTexts) != 2 {
			t.Fatalf("expected 2 join notifications for admin, got %d: %v", len(notifTexts), notifTexts)
		}
		if notifTexts[0] != "Ahmet yarışmaya katıldı." || notifTexts[1] != "Mehmet yarışmaya katıldı." {
			t.Errorf("unexpected join notification texts: %v", notifTexts)
		}

		// Regular players must ALSO receive lobby_notification system messages.
		var p1NotifTexts []string
		for _, m := range drain(t, c1) {
			if m["type"] == "lobby_notification" {
				p1NotifTexts = append(p1NotifTexts, m["text"].(string))
			}
		}
		if len(p1NotifTexts) != 2 {
			t.Fatalf("expected 2 join notifications for player 1, got %d: %v", len(p1NotifTexts), p1NotifTexts)
		}
		if p1NotifTexts[0] != "Ahmet yarışmaya katıldı." || p1NotifTexts[1] != "Mehmet yarışmaya katıldı." {
			t.Errorf("unexpected player 1 join notification texts: %v", p1NotifTexts)
		}
		drain(t, c2)

		// Simulate page refresh for p1 within the 2-second grace window: no leave/reconnect should fire.
		r.Disconnect(p1.ID, c1)
		c1Refreshed := newTestClient()
		if !r.Connect(p1.ID, c1Refreshed) {
			t.Fatal("reconnect p1 after refresh failed")
		}
		for _, m := range drain(t, admin) {
			if m["type"] == "lobby_notification" {
				t.Fatalf("unexpected notification on quick page refresh: %v", m)
			}
		}
		drain(t, c1Refreshed)

		// Genuine disconnect (> 2 seconds) and reconnect during a game:
		// connection notifications are lobby-only, so nothing is sent or recorded.
		r.mu.Lock()
		r.game.phase = PhaseQuestion
		r.game.quiz = testQuiz(1)
		r.game.currQuestNumber = 0
		r.game.questionDeadline = time.Now().Add(10 * time.Second)
		feedLenBefore := len(r.lobbyFeed)
		r.mu.Unlock()

		r.Disconnect(p2.ID, c2)
		time.Sleep(2150 * time.Millisecond)

		c2Rejoined := newTestClient()
		if !r.Connect(p2.ID, c2Rejoined) {
			t.Fatal("reconnect p2 failed")
		}

		for name, c := range map[string]*Client{"admin": admin, "player 1": c1Refreshed} {
			for _, m := range drain(t, c) {
				if m["type"] == "lobby_notification" {
					t.Errorf("unexpected notification on %s during a game: %v", name, m)
				}
			}
		}

		r.mu.Lock()
		feedLenAfter := len(r.lobbyFeed)
		r.mu.Unlock()
		if feedLenAfter != feedLenBefore {
			t.Errorf("lobbyFeed changed during a game: %d -> %d items", feedLenBefore, feedLenAfter)
		}
	})
}

func TestLobbyChatAndHistoryLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tr := newTestRoom(t, "p1", "p2")
		tr.room.mu.Lock()
		tr.room.players["p1"].Nickname = "Zeynep"
		tr.room.players["p2"].Nickname = "Can"
		tr.room.mu.Unlock()

		if tr.room.SendChatMessage("p1", "   ") {
			t.Error("blank chat message must be rejected")
		}

		if !tr.room.SendChatMessage("p1", "Herkese bol şans!") {
			t.Fatal("valid lobby chat message rejected")
		}

		adminChat := lastOfType(t, drain(t, tr.admin), "lobby_chat")
		if adminChat["nickname"] != "Zeynep" || adminChat["text"] != "Herkese bol şans!" {
			t.Errorf("unexpected lobby_chat on admin: %v", adminChat)
		}

		playerChat := lastOfType(t, drain(t, tr.clients["p2"]), "lobby_chat")
		if playerChat["nickname"] != "Zeynep" || playerChat["text"] != "Herkese bol şans!" {
			t.Errorf("unexpected lobby_chat on player: %v", playerChat)
		}

		// Send more than maxFeedItems messages: lobbyFeed must keep only the
		// newest maxFeedItems items, in chronological order.
		const sent = maxFeedItems + 10
		tr.drainAll(t)
		for i := range sent {
			// Wait for a chat token so the rate limit does not drop messages.
			time.Sleep(time.Second)
			tr.room.SendChatMessage("p2", fmt.Sprintf("Mesaj %d", i))
		}
		tr.drainAll(t)

		tr.room.mu.Lock()
		feedLen := len(tr.room.lobbyFeed)
		oldestText := tr.room.lobbyFeed[0].Text
		newestText := tr.room.lobbyFeed[feedLen-1].Text
		tr.room.mu.Unlock()

		if feedLen != maxFeedItems {
			t.Errorf("expected lobbyFeed length %d, got %d", maxFeedItems, feedLen)
		}
		if want := fmt.Sprintf("Mesaj %d", sent-maxFeedItems); oldestText != want {
			t.Errorf("expected oldest feed item %q, got %q", want, oldestText)
		}
		if want := fmt.Sprintf("Mesaj %d", sent-1); newestText != want {
			t.Errorf("expected newest feed item %q, got %q", want, newestText)
		}

		// Chat outside lobby must be rejected.
		tr.setPhase(PhaseQuestion)
		if tr.room.SendChatMessage("p1", "Soru sırasında mesaj") {
			t.Error("chat message outside lobby must be rejected")
		}
	})
}

func TestChatRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tr := newTestRoom(t, "p1", "p2")

		// sendBurst sends n messages at once and returns how many were accepted.
		// Every rejected message must be answered with a chat_reject to the
		// sender only.
		sendBurst := func(id string, n int) int {
			t.Helper()
			accepted := 0
			for i := range n {
				if tr.room.SendChatMessage(id, fmt.Sprintf("%s mesaj %d", id, i)) {
					accepted++
				}
			}

			for name, c := range map[string]*Client{"admin": tr.admin, "p1": tr.clients["p1"], "p2": tr.clients["p2"]} {
				rejects := 0
				for _, m := range drain(t, c) {
					if m["type"] == "chat_reject" {
						rejects++
					}
				}
				want := 0
				if name == id {
					want = n - accepted
				}
				if rejects != want {
					t.Errorf("%s: expected %d chat_reject, got %d", name, want, rejects)
				}
			}
			return accepted
		}

		burst := int(maxPlayerChatTokens)

		// A burst is accepted up to the limit; the rest is rejected.
		if got := sendBurst("p1", burst+2); got != burst {
			t.Fatalf("initial burst: expected %d accepted, got %d", burst, got)
		}

		// The limit is per player.
		if got := sendBurst("p2", 1); got != 1 {
			t.Fatalf("other player: expected 1 accepted, got %d", got)
		}

		// Less than a second later no token has been refilled.
		time.Sleep(500 * time.Millisecond)
		if got := sendBurst("p1", 1); got != 0 {
			t.Fatalf("after 0.5s: expected 0 accepted, got %d", got)
		}

		// One token is refilled every second.
		time.Sleep(500 * time.Millisecond)
		if got := sendBurst("p1", 2); got != 1 {
			t.Fatalf("after 1s: expected 1 accepted, got %d", got)
		}

		// A long pause refills tokens only up to the limit.
		time.Sleep(10 * time.Second)
		if got := sendBurst("p1", burst+2); got != burst {
			t.Fatalf("after a long pause: expected %d accepted, got %d", burst, got)
		}
	})
}

func TestStaleReadyTimerDoesNotAdvancePastQuizEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tr := newTestRoom(t, "p1")
		tr.startQuestion(t, testQuiz(2))
		tr.setPhase(PhaseLeaderboard)

		if !tr.room.Next(tr.admin) {
			t.Fatal("expected next to enter PhaseReady")
		}

		// Immediately advance to the final question and finish the game before the 2s ready timer fires.
		tr.room.mu.Lock()
		tr.room.game.currQuestNumber = 1
		tr.room.game.phase = PhaseLeaderboard
		tr.room.mu.Unlock()

		if !tr.room.Next(tr.admin) {
			t.Fatal("expected next to finish the game")
		}

		// Wait past the 2-second ready window; stale timer must not panic or change phase.
		time.Sleep(2100 * time.Millisecond)

		if got := tr.phase(); got != PhaseFinished {
			t.Fatalf("expected phase to remain PhaseFinished, got %v", got)
		}
	})
}
