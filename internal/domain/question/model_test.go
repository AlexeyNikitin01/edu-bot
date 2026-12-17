package question

import (
	"errors"
	"strings"
	"testing"
)

func TestNewAggregate(t *testing.T) {
	tests := []struct {
		name    string
		tag     int64
		text    string
		answers []string
		kind    Kind
		invalid bool
	}{
		{"обычная карточка", 4, "Вопрос", []string{"Ответ", "Вариант"}, Card, false},
		{"префикс задачи", 4, "ЗАДАЧА: сумма", []string{"Ответ"}, Task, false},
		{"без тега", 0, "Вопрос", []string{"Ответ"}, Card, true},
		{"пустой вопрос", 4, " ", []string{"Ответ"}, Card, true},
		{"пустой ответ", 4, "Вопрос", []string{" "}, Card, true},
		{"без ответов", 4, "Вопрос", nil, Card, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := NewAggregate(tt.tag, tt.text, tt.answers)
			if (err != nil) != tt.invalid {
				t.Fatalf("ошибка: %v", err)
			}

			if tt.invalid {
				return
			}

			s := q.State()
			if s.Kind != tt.kind || s.TagID != tt.tag || len(s.Answers) != len(tt.answers) || !s.Answers[0].Correct {
				t.Fatalf("неверное состояние: %+v", s)
			}
		})
	}
}

func TestQuestionTextLength(t *testing.T) {
	limit := strings.Repeat("🙂", MaxTextLength/2)
	over := limit + "я"
	if _, err := NewAggregate(4, limit, []string{"Ответ"}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAggregate(4, over, []string{"Ответ"}); !errors.Is(err, ErrTextTooLong) {
		t.Fatalf("создание длинного вопроса: %v", err)
	}

	legacy, err := Restore(State{ID: 7, TagID: 4, Text: over, Kind: Card,
		Answers: []Answer{{ID: 1, QuestionID: 7, Text: "Ответ", Correct: true}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = legacy.EditAnswer(1, "Новый ответ"); err != nil {
		t.Fatal(err)
	}
	if err = legacy.Rename(over + "x"); !errors.Is(err, ErrTextTooLong) || legacy.State().Text != over {
		t.Fatalf("редактирование длинного вопроса: %v", err)
	}
	if err = legacy.Rename(limit); err != nil || legacy.State().Text != limit {
		t.Fatalf("сокращение вопроса: %v", err)
	}
}

func TestRestoreAggregate(t *testing.T) {
	for _, tt := range []struct {
		name    string
		answers []Answer
		valid   bool
	}{
		{"один правильный", []Answer{{ID: 1, QuestionID: 7, Text: "Ответ", Correct: true}}, true},
		{"чужой ответ", []Answer{{ID: 1, QuestionID: 8, Text: "Ответ", Correct: true}}, false},
		{"нет активного правильного", []Answer{{ID: 1, QuestionID: 7, Text: "Ответ", Correct: true, Deleted: true}}, false},
		{"два правильных", []Answer{{ID: 1, QuestionID: 7, Text: "Ответ", Correct: true}, {ID: 2, QuestionID: 7, Text: "Ещё", Correct: true}}, false},
		{"две строки с одним ID", []Answer{{ID: 1, QuestionID: 7, Text: "Ответ", Correct: true}, {ID: 1, QuestionID: 7, Text: "Ещё"}}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Restore(State{ID: 7, TagID: 4, Text: "Вопрос", Kind: Card, Answers: tt.answers})
			if (err == nil) != tt.valid {
				t.Fatalf("ошибка: %v", err)
			}
		})
	}
}

func TestAggregateEditsKeepKindAndAnswerIdentity(t *testing.T) {
	q, err := Restore(State{ID: 7, TagID: 4, Text: "Вопрос", Kind: Card, Answers: []Answer{{ID: 1, QuestionID: 7, Text: "Ответ", Correct: true}}})
	if err != nil {
		t.Fatal(err)
	}

	if err = q.Rename("ЗАДАЧА: новый текст"); err != nil {
		t.Fatal(err)
	}

	if err = q.Move(5); err != nil {
		t.Fatal(err)
	}

	if err = q.EditAnswer(2, "Чужой"); !errors.Is(err, ErrAnswerNotFound) {
		t.Fatalf("ошибка: %v", err)
	}

	if err = q.EditAnswer(1, "Новый ответ"); err != nil {
		t.Fatal(err)
	}

	s := q.State()

	s.Answers[0].Text = "Изменение копии"
	if got := q.State(); got.Kind != Card || got.TagID != 5 || got.Answers[0].ID != 1 || got.Answers[0].Text != "Новый ответ" {
		t.Fatalf("неверное состояние: %+v", got)
	}

	q.Delete()

	if err = q.Rename("Изменение удалённого"); !errors.Is(err, ErrDeleted) {
		t.Fatalf("ошибка: %v", err)
	}
}
