package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const sessionCookieMaxAge = int(8 * time.Hour / time.Second)
const maxLoginTokens = 3
const loginInterval = 10 * time.Second
const maxNicknameRunes = 25
const maxRequestBodyBytes = 4 << 10
const maxQuizBodyBytes = 1 << 20

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if _, ok := a.GetPlayerFromRequest(r); ok {
		http.Redirect(w, r, "/play", http.StatusSeeOther)
		return
	}

	http.ServeFileFS(w, r, webFS, "web/index.html")
}

func (a *App) handlePlay(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	player, ok := a.GetPlayerFromRequest(r)
	if !ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	data := PlayerIdentity{
		ID:       player.ID,
		Nickname: player.Nickname,
	}

	err := a.templates.ExecuteTemplate(w, "player.html", data)
	if err != nil {
		log.Println(err)
		return
	}
}

func (a *App) handleJoin(w http.ResponseWriter, r *http.Request) {
	if p, ok := a.GetPlayerFromRequest(r); ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(p)
		return
	}

	var body struct {
		Nickname string `json:"nickname"`
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

	err := json.NewDecoder(r.Body).Decode(&body)
	if err != nil {
		http.Error(w, "Geçersiz JSON", http.StatusBadRequest)
		return
	}

	body.Nickname = strings.TrimSpace(body.Nickname)

	if body.Nickname == "" {
		http.Error(w, "nickname alanı gereklidir", http.StatusBadRequest)
		return
	}

	if utf8.RuneCountInString(body.Nickname) > maxNicknameRunes {
		http.Error(w, "Takma ad en fazla 25 karakter olabilir", http.StatusBadRequest)
		return
	}

	if strings.ContainsFunc(body.Nickname, unicode.IsControl) {
		http.Error(w, "Takma ad geçersiz karakter içeriyor", http.StatusBadRequest)
		return
	}

	p := NewPlayer(body.Nickname)

	err = a.Room.Join(p)
	if err != nil {
		if errors.Is(err, ErrGameStarted) {
			http.Error(w, "Oyun zaten başladı", http.StatusConflict)
			return
		}
		if errors.Is(err, ErrNicknameTaken) {
			http.Error(w, "Bu takma ad alınmış, başka bir tane seç", http.StatusConflict)
			return
		}
		http.Error(w, "Server hatası", http.StatusInternalServerError)
		return
	}

	// The session is created only after a successful join, so a rejected
	// request does not leave an unused session behind.
	token := a.CreateSession(p.ID)

	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   sessionCookieMaxAge,
	})

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(p)
}

func (a *App) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	if a.IsAdmin(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		http.Error(w, "SplitHostPort hatası", http.StatusInternalServerError)
		return
	}

	a.loginLimitsMu.Lock()

	bucket, ok := a.loginLimits[ip]
	if !ok {
		bucket = &TokenBucket{
			maxTokens: maxLoginTokens,
			interval:  loginInterval,
		}
		a.loginLimits[ip] = bucket
	}

	if !bucket.rateLimitCheck() {
		a.loginLimitsMu.Unlock()
		http.Error(w, "Çok fazla deneme", http.StatusTooManyRequests)
		return
	}

	a.loginLimitsMu.Unlock()

	var body struct {
		Code string `json:"code"`
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

	err = json.NewDecoder(r.Body).Decode(&body)
	if err != nil {
		http.Error(w, "Geçersiz JSON", http.StatusBadRequest)
		return
	}

	if subtle.ConstantTimeCompare([]byte(a.adminCode), []byte(body.Code)) == 1 {
		http.SetCookie(w, &http.Cookie{
			Name:     "admin_session",
			Value:    a.adminSession,
			Path:     "/admin",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
			MaxAge:   sessionCookieMaxAge,
		})
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusUnauthorized)
	}
}

func (a *App) handleAdmin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if a.IsAdmin(r) {
		http.ServeFileFS(w, r, webFS, "web/admin.html")
	} else {
		http.ServeFileFS(w, r, webFS, "web/admin_login.html")
	}
}

func (a *App) handleQuizzes(w http.ResponseWriter, r *http.Request) {
	if !a.IsAdmin(r) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	a.quizzesMu.RLock()

	qs := make([]QuizInfo, 0, len(a.quizzes))

	for _, quiz := range a.quizzes {
		qs = append(qs, QuizInfo{ID: quiz.ID, Title: quiz.Title})
	}

	a.quizzesMu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(qs)
}

func (a *App) handleAddQuiz(w http.ResponseWriter, r *http.Request) {
	if !a.IsAdmin(r) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxQuizBodyBytes)

	data, err := io.ReadAll(r.Body)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			http.Error(w, "Yarışma dosyası çok büyük", http.StatusRequestEntityTooLarge)
			return
		}

		http.Error(w, "İstek okunamadı", http.StatusBadRequest)
		return
	}

	qf, err := decodeQuizFile(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	quiz := a.AddQuiz(qf)
	log.Printf("Quiz added: ID=%d, Title=%q", quiz.ID, quiz.Title)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(QuizInfo{ID: quiz.ID, Title: quiz.Title})
}

func (a *App) handleQuizEditor(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	if !a.IsAdmin(r) {
		http.Redirect(w, r, "/admin", http.StatusSeeOther)
		return
	}

	http.ServeFileFS(w, r, webFS, "web/quiz_editor.html")
}
