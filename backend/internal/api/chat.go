package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/KittiphongDev/talad/backend/internal/chat"
)

const maxMessageLen = 1000

// chatOrder loads the order a chat belongs to and checks the user is its buyer or seller.
func (s *Server) chatOrder(w http.ResponseWriter, r *http.Request, user int64) (int64, bool) {
	id, ok := pathID(w, r)
	if !ok {
		return 0, false
	}
	if _, err := s.Store.Order(r.Context(), id, user); err != nil {
		s.storeError(w, err, "")
		return 0, false
	}
	return id, true
}

func afterParam(r *http.Request) int64 {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	return max(after, 0)
}

func cleanMessage(body string) (string, string) {
	body = strings.TrimSpace(body)
	switch {
	case body == "":
		return "", "message is empty"
	case utf8.RuneCountInString(body) > maxMessageLen:
		return "", "message is too long"
	}
	return body, ""
}

// GET /api/orders/{id}/messages?after=ID: the history, or what came after ID.
func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	id, ok := s.chatOrder(w, r, userID(r))
	if !ok {
		return
	}
	msgs, err := s.Store.Messages(r.Context(), id, afterParam(r), 200)
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, msgs)
}

// POST /api/orders/{id}/messages: send without a WebSocket (and the fallback when
// one can't connect). The message still reaches live connections via NOTIFY.
func (s *Server) postMessage(w http.ResponseWriter, r *http.Request) {
	id, ok := s.chatOrder(w, r, userID(r))
	if !ok {
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if !decode(w, r, &in) {
		return
	}
	body, problem := cleanMessage(in.Body)
	if problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	m, err := s.Store.SendMessage(r.Context(), id, userID(r), body)
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

// GET /api/orders/{id}/ws?after=ID upgrades to a WebSocket.
//
// Browsers can't add an Authorization header to a WebSocket, and a token in the URL
// ends up in logs, so the client sends it as the second subprotocol:
// new WebSocket(url, ["talad", token]). The server answers with "talad".
//
// Two goroutines serve each connection: this one writes (history, then live
// messages and pings), and a reader goroutine saves what the user sends.
func (s *Server) chatSocket(w http.ResponseWriter, r *http.Request) {
	if s.Chat == nil {
		http.NotFound(w, r)
		return
	}
	user, err := s.socketUser(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "login required")
		return
	}
	info(r).userID = user
	id, ok := s.chatOrder(w, r, user)
	if !ok {
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:   []string{"talad"},
		OriginPatterns: s.WSOrigins, // the site's own host is always allowed
	})
	if err != nil {
		return // Accept has already answered the request
	}
	defer conn.CloseNow()
	conn.SetReadLimit(8 << 10)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Subscribe before reading history, so nothing sent in between is lost. A
	// message may then arrive both ways; the client drops duplicates by ID.
	sub := s.Chat.Subscribe(id)
	defer sub.Close()
	select {
	case <-sub.Ready():
	case <-time.After(5 * time.Second):
	case <-ctx.Done():
		return
	}

	last := afterParam(r)
	sendSince := func() error {
		msgs, err := s.Store.Messages(ctx, id, last, 200)
		if err != nil {
			return err
		}
		for _, m := range msgs {
			if err := writeWithTimeout(ctx, conn, m); err != nil {
				return err
			}
			last = m.ID
		}
		return nil
	}
	if err := sendSince(); err != nil {
		return
	}

	go s.readSocket(ctx, cancel, conn, id, user)

	ping := time.NewTicker(25 * time.Second) // keeps proxies from closing an idle connection
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusNormalClosure, "")
			return
		case m := <-sub.C:
			if m.ID == chat.Resync.ID { // ID 0: the listener reconnected
				if err := sendSince(); err != nil {
					return
				}
				continue
			}
			if m.ID <= last {
				continue // already sent with the history
			}
			if err := writeWithTimeout(ctx, conn, m); err != nil {
				return
			}
			last = m.ID
		case <-ping.C:
			pctx, pcancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(pctx)
			pcancel()
			if err != nil {
				return
			}
		}
	}
}

// readSocket saves messages the user types until the connection closes.
func (s *Server) readSocket(ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, orderID, user int64) {
	defer cancel()
	for {
		var in struct {
			Body string `json:"body"`
		}
		if err := wsjson.Read(ctx, conn, &in); err != nil {
			return // closed by the client, or not JSON
		}
		if s.Limits != nil && s.Limits.Chat != nil {
			if ok, _ := s.Limits.Chat.Allow("user:" + strconv.FormatInt(user, 10)); !ok {
				continue
			}
		}
		body, problem := cleanMessage(in.Body)
		if problem != "" {
			continue
		}
		// The writer goroutine sends it back to this user too, through the hub.
		if _, err := s.Store.SendMessage(ctx, orderID, user, body); err != nil {
			s.Log.Warn("chat send", "order_id", orderID, "err", err)
		}
	}
}

func writeWithTimeout(ctx context.Context, conn *websocket.Conn, v any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(ctx, conn, v)
}

// socketUser reads the login token from the subprotocol list ("talad", <token>).
func (s *Server) socketUser(r *http.Request) (int64, error) {
	var protocols []string
	for _, v := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, p := range strings.Split(v, ",") {
			protocols = append(protocols, strings.TrimSpace(p))
		}
	}
	if len(protocols) != 2 || protocols[0] != "talad" {
		return 0, errors.New("missing token")
	}
	return s.Tokens.Parse(protocols[1])
}
