package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
