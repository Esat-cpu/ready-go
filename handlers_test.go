package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestAdminLogin(t *testing.T) {
	app := &App{
		adminCode:    "abcd1234",
		adminSession: "test-session-token",
		loginLimits:  map[string]*TokenBucket{},
	}

	tests := []struct {
		name       string
		body       string
		session    string
		wantStatus int
		wantCookie bool
	}{
		{
			name:       "CorrectCode",
			body:       `{"code":"abcd1234"}`,
			wantStatus: http.StatusNoContent,
			wantCookie: true,
		},
		{
			name:       "IncorrectCode",
			body:       `{"code":"wrong"}`,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "ExistingSession",
			session:    app.adminSession,
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "InvalidSession",
			session:    "invalid-token",
			body:       `{"code":"wrong"}`,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "InvalidJSON",
			body:       `{`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "EmptyCode",
			body:       `{"code":""}`,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "MissingCode",
			body:       `{}`,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "EmptyBody",
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Each case comes from the same IP; reset so the login limit does not interfere.
			app.loginLimits = map[string]*TokenBucket{}

			req := httptest.NewRequest(
				http.MethodPost,
				"/admin/login",
				strings.NewReader(tt.body),
			)

			req.Header.Set("Content-Type", "application/json")

			if tt.session != "" {
				req.AddCookie(&http.Cookie{
					Name:  "admin_session",
					Value: tt.session,
				})
			}

			recorder := httptest.NewRecorder()
			app.handleAdminLogin(recorder, req)

			if recorder.Code != tt.wantStatus {
				t.Errorf("expected status %d, got %d",
					tt.wantStatus, recorder.Code)
			}

			resp := recorder.Result()
			defer resp.Body.Close()

			cookies := resp.Cookies()

			if !tt.wantCookie {
				if len(cookies) != 0 {
					t.Errorf("expected no cookies, got %d",
						len(cookies))
				}
				return
			}

			if len(cookies) != 1 {
				t.Fatalf("expected 1 cookie, got %d",
					len(cookies))
			}

			c := cookies[0]

			if c.Name != "admin_session" {
				t.Errorf("unexpected cookie name: %s", c.Name)
			}

			if c.Value != app.adminSession {
				t.Error("unexpected session token")
			}

			if c.Path != "/admin" {
				t.Errorf("unexpected cookie path: %s", c.Path)
			}

			if !c.HttpOnly {
				t.Error("expected HttpOnly cookie")
			}

			if c.SameSite != http.SameSiteStrictMode {
				t.Error("expected SameSiteStrictMode")
			}

			if c.Secure {
				t.Error("expected non-Secure cookie for HTTP")
			}
		})
	}
}

func TestJoin(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{"Valid", `{"nickname":"Ece"}`, http.StatusCreated},
		{"MaxLength", `{"nickname":"` + strings.Repeat("ş", maxNicknameRunes) + `"}`, http.StatusCreated},
		{"TooLong", `{"nickname":"` + strings.Repeat("ş", maxNicknameRunes+1) + `"}`, http.StatusBadRequest},
		{"Blank", `{"nickname":"  "}`, http.StatusBadRequest},
		{"ControlCharacter", `{"nickname":"a\nb"}`, http.StatusBadRequest},
		{"Taken", `{"nickname":" Burak "}`, http.StatusConflict},
		{"InvalidJSON", `{`, http.StatusBadRequest},
		{"BodyTooLarge", `{"nickname":"Ece","x":"` + strings.Repeat("a", maxRequestBodyBytes) + `"}`, http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := &App{Room: NewRoom("test"), Sessions: map[string]Session{}}
			if err := app.Room.Join(testPlayer("p1", "Burak")); err != nil {
				t.Fatal(err)
			}

			recorder := httptest.NewRecorder()
			app.handleJoin(recorder, httptest.NewRequest(http.MethodPost, "/join", strings.NewReader(tt.body)))

			if recorder.Code != tt.wantStatus {
				t.Errorf("expected status %d, got %d", tt.wantStatus, recorder.Code)
			}

			wantSessions := 0
			if tt.wantStatus == http.StatusCreated {
				wantSessions = 1
			}

			if len(app.Sessions) != wantSessions {
				t.Errorf("expected %d sessions, got %d", wantSessions, len(app.Sessions))
			}
			if got := len(recorder.Result().Cookies()); got != wantSessions {
				t.Errorf("expected %d cookies, got %d", wantSessions, got)
			}
		})
	}
}

// quizRequest calls the handler as the admin.
func quizRequest(app *App, handler http.HandlerFunc, method, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/admin/quizzes", strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: "admin_session", Value: app.adminSession})

	recorder := httptest.NewRecorder()
	handler(recorder, req)
	return recorder
}

func TestAddQuiz(t *testing.T) {
	app := &App{adminSession: "test-session-token", quizzes: []Quiz{{ID: 4, Title: "Matematik"}}}

	recorder := httptest.NewRecorder()
	app.handleAddQuiz(recorder, httptest.NewRequest(http.MethodPost, "/admin/quizzes", strings.NewReader(validQuizJSON)))
	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401 without a session, got %d", recorder.Code)
	}

	recorder = quizRequest(app, app.handleAddQuiz, http.MethodPost, `{"title":"Tarih"}`)
	if recorder.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 for an invalid quiz, got %d", recorder.Code)
	}

	recorder = quizRequest(app, app.handleAddQuiz, http.MethodPost, strings.Repeat(" ", maxQuizBodyBytes+1))
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected status 413 for a large body, got %d", recorder.Code)
	}

	if len(app.quizzes) != 1 {
		t.Fatalf("rejected requests changed the quiz list: %+v", app.quizzes)
	}

	recorder = quizRequest(app, app.handleAddQuiz, http.MethodPost, validQuizJSON)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("expected status 201, got %d", recorder.Code)
	}

	want := QuizInfo{ID: 5, Title: "Tarih", QuestionCount: 2}

	var added QuizInfo
	if err := json.NewDecoder(recorder.Body).Decode(&added); err != nil {
		t.Fatal(err)
	}
	if added != want {
		t.Errorf("expected %+v, got %+v", want, added)
	}

	var list []QuizInfo
	recorder = quizRequest(app, app.handleQuizzes, http.MethodGet, "")
	if err := json.NewDecoder(recorder.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[1] != want {
		t.Errorf("the added quiz is missing from the list: %+v", list)
	}

	if quiz, ok := app.GetQuiz(5); !ok || len(quiz.Questions) != 2 {
		t.Error("the added quiz cannot be found by its ID")
	}
}

// Run with -race to check that the quiz list is guarded.
func TestAddQuizConcurrent(t *testing.T) {
	const count = 50
	app := &App{adminSession: "test-session-token"}

	var wg sync.WaitGroup
	for range count {
		wg.Go(func() { quizRequest(app, app.handleAddQuiz, http.MethodPost, validQuizJSON) })
		wg.Go(func() { quizRequest(app, app.handleQuizzes, http.MethodGet, "") })
		wg.Go(func() { app.GetQuiz(1) })
	}
	wg.Wait()

	// IDs start from 1, so 50 unique IDs without gaps means every quiz was kept.
	for id := 1; id <= count; id++ {
		if _, ok := app.GetQuiz(id); !ok {
			t.Errorf("quiz %d is missing", id)
		}
	}
}
