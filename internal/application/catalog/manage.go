package catalog

import (
	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"context"
	"strings"
)

type Management struct {
	read     CatalogRead
	write    CatalogWrite
	creation *Creation
}

func NewManagement(read CatalogRead, write CatalogWrite, creation *Creation) Management {
	return Management{read: read, write: write, creation: creation}
}

func (m Management) Tags(ctx context.Context, id learner.ID, index int) (Page[tag.TopicState], error) {
	p, err := m.read.Tags(ctx, id, max(0, index))
	if err == nil && p.Index >= p.Pages() {
		return m.read.Tags(ctx, id, p.Pages()-1)
	}
	return p, err
}

func (m Management) Questions(ctx context.Context, id learner.ID, tagName string, index int) (Page[QuestionRow], error) {
	p, err := m.read.Questions(ctx, id, tagName, max(0, index))
	if err == nil && p.Index >= p.Pages() {
		return m.read.Questions(ctx, id, tagName, p.Pages()-1)
	}
	return p, err
}

func (m Management) Question(ctx context.Context, id learner.ID, q int64) (QuestionDetail, error) {
	return m.read.Question(ctx, id, q)
}

func (m Management) Tag(ctx context.Context, id learner.ID, t int64) (tag.TopicState, error) {
	return m.read.Tag(ctx, id, t)
}

func (m Management) Toggle(ctx context.Context, id learner.ID, q int64) error {
	return m.write.Toggle(ctx, id, q)
}

func (m Management) Pause(ctx context.Context, id learner.ID, t int64) error {
	return m.write.ChangeTag(ctx, id, t, func(topic *tag.Topic) error { return topic.SetPaused(!topic.State().Paused) })
}

func (m Management) Delete(ctx context.Context, id learner.ID, q int64) error {
	return m.write.ChangeQuestion(ctx, id, q, "", func(entity *question.Aggregate, _ int64) error {
		entity.Delete()
		return nil
	})
}

func (m Management) DeleteTagQuestions(ctx context.Context, id learner.ID, name string) error {
	return m.write.DeleteTagQuestions(ctx, id, name)
}

type EditField uint8

const (
	TagName EditField = iota + 1
	QuestionTitle
	QuestionTag
	AnswerText
)

func (m Management) BeginEdit(ctx context.Context, id learner.ID, field EditField, target int64) error {
	var draft Draft
	draft.Step = TagStep
	switch field {
	case TagName:
		draft.TagID = target
	case QuestionTitle:
		draft.QuestionIDByName = target
	case QuestionTag:
		draft.QuestionIDByTag = target
	case AnswerText:
		draft.AnswerID = target
	default:
		return ErrWrongStep
	}
	lock := m.creation.lock(id)
	defer lock.Unlock()
	current, found, err := m.creation.Load(ctx, id)
	if err != nil {
		return err
	}
	if found && !current.Editing() {
		return ErrWrongStep
	}
	if _, err = m.value(ctx, id, draft, target); err != nil {
		return err
	}
	return m.creation.drafts.Put(ctx, id, draft)
}

func (m Management) Value(ctx context.Context, id learner.ID, target int64) (string, error) {
	d, found, err := m.creation.Load(ctx, id)
	if err != nil {
		return "", err
	}
	if !found {
		return "", ErrNoDraft
	}
	return m.value(ctx, id, d, target)
}

func (m Management) value(ctx context.Context, id learner.ID, draft Draft, target int64) (string, error) {
	if target <= 0 {
		return "", ErrMissing
	}
	switch target {
	case draft.TagID:
		topic, err := m.read.Tag(ctx, id, target)
		return topic.Name, err
	case draft.QuestionIDByName, draft.QuestionIDByTag:
		q, err := m.read.Question(ctx, id, target)
		if target == draft.QuestionIDByTag {
			return q.Tag, err
		}
		return q.State.Text, err
	case draft.AnswerID:
		qid, err := m.read.QuestionByAnswer(ctx, id, target)
		if err != nil {
			return "", err
		}
		q, err := m.read.Question(ctx, id, qid)
		if err != nil {
			return "", err
		}
		for _, answer := range q.State.Answers {
			if answer.ID == target && !answer.Deleted {
				return answer.Text, nil
			}
		}
	}
	return "", ErrMissing
}

func (m Management) Edit(ctx context.Context, id learner.ID, text string) (EditField, error) {
	lock := m.creation.lock(id)
	defer lock.Unlock()
	d, found, err := m.creation.Load(ctx, id)
	if err != nil {
		return 0, err
	}
	if !found || !d.Editing() {
		return 0, ErrNoDraft
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, ErrEmptyInput
	}
	field, err := m.edit(ctx, id, d, text)
	if err != nil {
		return field, err
	}
	return field, m.creation.drafts.Delete(ctx, id)
}

func (m Management) edit(ctx context.Context, id learner.ID, d Draft, text string) (EditField, error) {
	switch {
	case d.TagID > 0:
		return TagName, m.write.ChangeTag(ctx, id, d.TagID, func(t *tag.Topic) error { return t.Rename(text) })
	case d.QuestionIDByName > 0:
		return QuestionTitle, m.write.ChangeQuestion(ctx, id, d.QuestionIDByName, "", func(q *question.Aggregate, _ int64) error { return q.Rename(text) })
	case d.AnswerID > 0:
		qid, err := m.read.QuestionByAnswer(ctx, id, d.AnswerID)
		if err != nil {
			return AnswerText, err
		}
		return AnswerText, m.write.ChangeQuestion(ctx, id, qid, "", func(q *question.Aggregate, _ int64) error { return q.EditAnswer(d.AnswerID, text) })
	default:
		return QuestionTag, m.write.ChangeQuestion(ctx, id, d.QuestionIDByTag, text, func(q *question.Aggregate, tagID int64) error { return q.Move(tagID) })
	}
}
