package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const minOptions = 2 // a question needs at least two options to be a choice
const maxQuestionDurationSeconds = 600

type quizFile struct {
	Title     string         `json:"title"`
	Questions []questionFile `json:"questions"`
}

type questionFile struct {
	Text            string   `json:"text"`
	Options         []string `json:"options"`
	CorrectOption   *int     `json:"correct_option"` // pointer, so a missing field is not read as option 0
	DurationSeconds int      `json:"duration_seconds"`
}

// loadQuizzes reads the quiz files in order and numbers them from firstID.
func loadQuizzes(paths []string, firstID int) ([]Quiz, error) {
	quizzes := make([]Quiz, 0, len(paths))

	for i, path := range paths {
		quiz, err := loadQuiz(path, firstID+i)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}

		quizzes = append(quizzes, quiz)
	}

	return quizzes, nil
}

func loadQuiz(path string, id int) (Quiz, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Quiz{}, err
	}

	qf, err := decodeQuizFile(data)
	if err != nil {
		return Quiz{}, err
	}

	return qf.toQuiz(id), nil
}

// decodeQuizFile parses and validates a quiz file read from disk or sent by the admin.
func decodeQuizFile(data []byte) (quizFile, error) {
	qf, err := parseQuizFile(data)
	if err != nil {
		return quizFile{}, err
	}

	err = qf.validate()
	if err != nil {
		return quizFile{}, err
	}

	return qf, nil
}

func parseQuizFile(data []byte) (quizFile, error) {
	var qf quizFile

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(&qf)
	if err != nil {
		return quizFile{}, fmt.Errorf("invalid JSON: %w", err)
	}

	// Only whitespace may follow the quiz.
	_, err = decoder.Token()
	if err != io.EOF {
		return quizFile{}, errors.New("invalid JSON: unexpected data after the quiz")
	}

	return qf, nil
}

func (qf quizFile) validate() error {
	if strings.TrimSpace(qf.Title) == "" {
		return errors.New("title is empty")
	}

	if len(qf.Questions) == 0 {
		return errors.New("quiz has no questions")
	}

	for i, q := range qf.Questions {
		err := q.validate()
		if err != nil {
			return fmt.Errorf("question %d: %w", i+1, err)
		}
	}

	return nil
}

func (q questionFile) validate() error {
	if strings.TrimSpace(q.Text) == "" {
		return errors.New("text is empty")
	}

	if len(q.Options) < minOptions {
		return fmt.Errorf("needs at least %d options", minOptions)
	}

	for i, option := range q.Options {
		if strings.TrimSpace(option) == "" {
			return fmt.Errorf("option %d is empty", i)
		}
	}

	if q.CorrectOption == nil {
		return errors.New("correct_option is missing")
	}

	if *q.CorrectOption < 0 || *q.CorrectOption >= len(q.Options) {
		return fmt.Errorf("correct_option %d is out of range 0-%d", *q.CorrectOption, len(q.Options)-1)
	}

	if q.DurationSeconds <= 0 {
		return errors.New("duration_seconds must be positive")
	}

	if q.DurationSeconds > maxQuestionDurationSeconds {
		return fmt.Errorf("duration_seconds must be at most %d", maxQuestionDurationSeconds)
	}

	return nil
}

// toQuiz assumes qf is validated. Question IDs follow the order in the file.
func (qf quizFile) toQuiz(id int) Quiz {
	quiz := Quiz{
		ID:        id,
		Title:     qf.Title,
		Questions: make([]Question, 0, len(qf.Questions)),
	}

	for i, q := range qf.Questions {
		quiz.Questions = append(quiz.Questions, Question{
			ID:            i + 1,
			Text:          q.Text,
			Options:       q.Options,
			CorrectOption: *q.CorrectOption,
			Duration:      time.Duration(q.DurationSeconds) * time.Second,
		})
	}

	return quiz
}

// nextQuizID returns an ID that no quiz in the list uses yet.
func nextQuizID(quizzes []Quiz) int {
	maxID := 0
	for _, quiz := range quizzes {
		maxID = max(maxID, quiz.ID)
	}

	return maxID + 1
}
