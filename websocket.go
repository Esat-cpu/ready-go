package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

type Client struct {
	conn   *websocket.Conn
	cancel context.CancelFunc
	send   chan []byte
}

func (c *Client) writePump(ctx context.Context) {
	for {
		select {
		case msg := <-c.send:
			writeCtx, writeCancel := context.WithTimeout(ctx, 2*time.Second)

			err := c.conn.Write(writeCtx, websocket.MessageText, msg)
			writeCancel()
			if err != nil {
				c.cancel()

				if !isExpectedClose(err) {
					log.Println(err)
				}

				return
			}
		case <-ctx.Done():
			return
		}
	}
}

func (c *Client) SendJSON(st any) error {
	msg, err := json.Marshal(st)
	if err != nil {
		return err
	}

	select {
	case c.send <- msg:
	default:
		c.cancel()
	}

	return nil
}

func isExpectedClose(err error) bool {
	switch websocket.CloseStatus(err) {
	case websocket.StatusNormalClosure,
		websocket.StatusGoingAway,
		websocket.StatusNoStatusRcvd:
		return true
	}

	return errors.Is(err, context.Canceled)
}

func (a *App) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	p, ok := a.GetPlayerFromRequest(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		log.Println(err)
		return
	}
	defer conn.CloseNow()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := &Client{
		conn:   conn,
		cancel: cancel,
		send:   make(chan []byte, 32),
	}

	ok = a.Room.Connect(p.ID, client)
	if !ok {
		conn.Close(websocket.StatusPolicyViolation, "Connection rejected")
		return
	}
	defer a.Room.Disconnect(p.ID, client)

	go heartbeat(ctx, conn, cancel)
	go client.writePump(ctx)

	for {
		msgType, msg, err := conn.Read(ctx)
		if err != nil {
			if !isExpectedClose(err) {
				log.Println(err)
			}

			return
		}

		if msgType != websocket.MessageText {
			continue
		}

		var s Signal

		err = json.Unmarshal(msg, &s)
		if err != nil {
			log.Println(err)
			continue
		}

		switch s.Type {
		case "answer":
			var s AnswerMessage

			err = json.Unmarshal(msg, &s)
			if err != nil {
				log.Println(err)
				continue
			}

			ok := a.Room.SubmitAnswer(p.ID, s.QuestionID, s.Option)

			ackMsg := AnswerAckMessage{
				Type:       "answer_ack",
				QuestionID: s.QuestionID,
				Accepted:   ok,
			}

			msg, err := json.Marshal(ackMsg)
			if err != nil {
				log.Println(err)
				return
			}

			select {
			case client.send <- msg:
			default:
				client.cancel()
			}

		case "chat_message":
			var s ChatMessage

			err = json.Unmarshal(msg, &s)
			if err != nil {
				log.Println(err)
				continue
			}

			a.Room.SendChatMessage(p.ID, s.Text)
		}
	}
}

func heartbeat(ctx context.Context, conn *websocket.Conn, cancel context.CancelFunc) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()

	for {
		select {
		case <-t.C:
			pingCtx, pingCancel := context.WithTimeout(ctx, 3*time.Second)

			err := conn.Ping(pingCtx)
			pingCancel()

			if err != nil {
				log.Println(err)
				cancel()
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

func (a *App) handleAdminWebSocket(w http.ResponseWriter, r *http.Request) {
	if !a.IsAdmin(r) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		log.Println(err)
		return
	}
	defer conn.CloseNow()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	client := &Client{
		conn:   conn,
		cancel: cancel,
		send:   make(chan []byte, 32),
	}

	a.Room.ConnectAdmin(client)
	defer a.Room.DisconnectAdmin(client)

	go heartbeat(ctx, conn, cancel)
	go client.writePump(ctx)

	for {
		msgType, msg, err := conn.Read(ctx)
		if err != nil {
			if !isExpectedClose(err) {
				log.Println(err)
			}

			return
		}

		if msgType != websocket.MessageText {
			continue
		}

		var s Signal

		err = json.Unmarshal(msg, &s)
		if err != nil {
			log.Println(err)
			continue
		}

		switch s.Type {
		case "start_game":
			var s StartGameMessage

			err := json.Unmarshal(msg, &s)
			if err != nil {
				log.Println(err)
				continue
			}

			quiz, ok := a.GetQuiz(s.QuizID)
			if !ok {
				log.Printf("Quiz not found: ID=%d", s.QuizID)
				continue
			}

			if a.Room.StartGame(client, quiz) {
				log.Println("Game started")
			} else {
				log.Println("Start game request rejected")
			}

		case "show_leaderboard":
			if !a.Room.ShowLeaderBoard(client) {
				log.Println("Show leaderboard request rejected")
			}

		case "next":
			if !a.Room.Next(client) {
				log.Println("The next request rejected")
			}

		case "reset_game":
			if !a.Room.ResetGame(client) {
				log.Println("Reset request rejected")
			}

		case "end_game":
			if !a.Room.EndGame(client) {
				log.Println("End game request rejected")
			}
		}
	}
}
