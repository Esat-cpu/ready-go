package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const validQuizJSON = `{"title":"Tarih","questions":[
	{"text":"Soru 1","options":["A","B","C"],"correct_option":2,"duration_seconds":15},
	{"text":"Soru 2","options":["A","B"],"correct_option":0,"duration_seconds":10}
]}`

// quizWithQuestion returns a quiz file whose only question has the given fields.
func quizWithQuestion(fields string) string {
	return `{"title":"Tarih","questions":[{` + fields + `}]}`
}

func TestDecodeQuizFile(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		wantErr string // empty if the file is valid
	}{
		{"Valid", validQuizJSON, ""},
		{"NotJSON", `{`, "invalid JSON"},
		{"UnknownField", quizWithQuestion(`"text":"S","options":["A","B"],"correct":1,"duration_seconds":5`), "unknown field"},
		{"SecondQuiz", validQuizJSON + validQuizJSON, "unexpected data"},
		{"ExtraBrace", validQuizJSON + "}", "unexpected data"},
		{"BlankTitle", `{"title":" ","questions":[]}`, "title is empty"},
		{"NoQuestions", `{"title":"Tarih","questions":[]}`, "no questions"},
		{"BlankText", quizWithQuestion(`"text":" ","options":["A","B"],"correct_option":0,"duration_seconds":5`), "question 1: text is empty"},
		{"OneOption", quizWithQuestion(`"text":"S","options":["A"],"correct_option":0,"duration_seconds":5`), "at least 2 options"},
		{"BlankOption", quizWithQuestion(`"text":"S","options":["A"," "],"correct_option":0,"duration_seconds":5`), "option 1 is empty"},
		{"MissingCorrectOption", quizWithQuestion(`"text":"S","options":["A","B"],"duration_seconds":5`), "correct_option is missing"},
		{"NegativeCorrectOption", quizWithQuestion(`"text":"S","options":["A","B"],"correct_option":-1,"duration_seconds":5`), "out of range"},
		{"CorrectOptionTooBig", quizWithQuestion(`"text":"S","options":["A","B"],"correct_option":2,"duration_seconds":5`), "out of range"},
		{"ZeroDuration", quizWithQuestion(`"text":"S","options":["A","B"],"correct_option":0,"duration_seconds":0`), "must be positive"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decodeQuizFile([]byte(tt.data))

			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
				return
			}

			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected an error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestLoadQuizzes(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "valid.json")
	invalid := filepath.Join(dir, "invalid.json")

	for path, data := range map[string]string{valid: validQuizJSON, invalid: `{}`} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	quizzes, err := loadQuizzes([]string{valid, valid}, 6)
	if err != nil {
		t.Fatal(err)
	}

	if len(quizzes) != 2 || quizzes[0].ID != 6 || quizzes[1].ID != 7 {
		t.Fatalf("expected quizzes with IDs 6 and 7, got %+v", quizzes)
	}

	q := quizzes[0].Questions[0]
	if q.ID != 1 || quizzes[0].Questions[1].ID != 2 {
		t.Error("question IDs should follow the order in the file")
	}
	if q.Text != "Soru 1" || len(q.Options) != 3 || q.CorrectOption != 2 || q.Duration != 15*time.Second {
		t.Errorf("question was not converted correctly: %+v", q)
	}

	_, err = loadQuizzes([]string{valid, invalid}, 6)
	if err == nil || !strings.Contains(err.Error(), "invalid.json") {
		t.Errorf("the error should name the invalid file, got %v", err)
	}
}

func TestDefaultQuizzesHaveUniqueIDs(t *testing.T) {
	seen := map[int]bool{}
	for _, quiz := range defaultQuizzes() {
		if seen[quiz.ID] {
			t.Errorf("quiz ID %d is used twice", quiz.ID)
		}
		seen[quiz.ID] = true
	}
}
