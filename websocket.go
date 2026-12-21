package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

const (
	sendQueueSize                       = 32
	statusReplaced websocket.StatusCode = 4001
)

type QueueType int

const (
	sendQ QueueType = iota
	chatSendQ
)

type Client struct {
	conn     *websocket.Conn
	cancel   context.CancelFunc
	send     chan []byte
	chatSend chan []byte
}

func (c *Client) writeMsg(ctx context.Context, msg []byte) bool {
	writeCtx, writeCancel := context.WithTimeout(ctx, 2*time.Second)

	err := c.conn.Write(writeCtx, websocket.MessageText, msg)
	writeCancel()
	if err != nil {
		c.cancel()

		if !isExpectedClose(err) {
			log.Println(err)
		}
		return false
	}

	return true
}

func (c *Client) writePump(ctx context.Context) {
	for {
		// System messages have priority: the first select drains c.send,
		// and chat is written only when no system message is waiting.
		select {
		case msg := <-c.send:
			ok := c.writeMsg(ctx, msg)
			if !ok {
				return
			}
			continue
		default:
		}

		select {
		case msg := <-c.send:
			ok := c.writeMsg(ctx, msg)
			if !ok {
				return
			}

		case msg := <-c.chatSend:
			ok := c.writeMsg(ctx, msg)
			if !ok {
				return
			}

		case <-ctx.Done():
			return
		}
	}
}

func (c *Client) closeReplaced() {
	if c.conn != nil {
		// Close waits for the peer's reply, which never comes from a dead connection.
		go c.conn.Close(statusReplaced, "opened in another tab")
	}
}

func (c *Client) SendOrCancel(to QueueType, msg []byte) {
	var ch chan []byte

	switch to {
	case sendQ:
		ch = c.send
	case chatSendQ:
		ch = c.chatSend
	default:
		panic(fmt.Sprintf("SendOrCancel: unknown queue type %d", to))
	}

	select {
	case ch <- msg:
	default:
		if to == chatSendQ {
			return
		}
		c.cancel()
	}
}

func (c *Client) SendJSONTo(qt QueueType, st any) error {
	msg, err := json.Marshal(st)
	if err != nil {
		return err
	}

	c.SendOrCancel(qt, msg)

	return nil
}
func (c *Client) SendJSON(st any) error     { return c.SendJSONTo(sendQ, st) }
func (c *Client) ChatSendJSON(st any) error { return c.SendJSONTo(chatSendQ, st) }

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
		conn:     conn,
		cancel:   cancel,
		send:     make(chan []byte, sendQueueSize),
		chatSend: make(chan []byte, sendQueueSize),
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

			client.SendJSON(ackMsg)

		case "chat_message":
			var s ChatMessage

			err = json.Unmarshal(msg, &s)
			if err != nil {
				log.Println(err)
				continue
			}

			a.Room.SendChatMessage(p.ID, s.Text)

		case "cheat":
			var s CheatMessage

			err = json.Unmarshal(msg, &s)
			if err != nil {
				log.Println(err)
				continue
			}

			cheatMsg := a.Room.UseCheat(p.ID, s.QuestionID)

			client.SendJSON(cheatMsg)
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
		conn:     conn,
		cancel:   cancel,
		send:     make(chan []byte, sendQueueSize),
		chatSend: make(chan []byte, sendQueueSize),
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

			if a.Room.StartGame(client, quiz, s.Cheats) {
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
			if a.Room.ResetGame(client) {
				log.Println("Game session ended")
			} else {
				log.Println("Reset request rejected")
			}

		case "end_game":
			if !a.Room.EndGame(client) {
				log.Println("End game request rejected")
			}
		}
	}
}
