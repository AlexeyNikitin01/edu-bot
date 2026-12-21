package catalog

import (
	"context"
	"errors"
	"strings"

	"bot/internal/domain/learner"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"bot/internal/ports"
)

type Management struct {
	read     ports.CatalogRead
	write    ports.CatalogWrite
	creation *Creation
	tags     ports.TagUpdater
	audio    ports.TagAudioSettings
}

func NewManagement(read ports.CatalogRead, write ports.CatalogWrite, creation *Creation) Management {
	return Management{read: read, write: write, creation: creation}
}

func (m Management) WithTagUpdater(tags ports.TagUpdater) Management {
	m.tags = tags

	return m
}

func (m Management) WithTagAudio(settings ports.TagAudioSettings) Management {
	m.audio = settings
	return m
}

func (m Management) TagAudio(ctx context.Context, id learner.ID, tagID int64) (bool, error) {
	if m.audio == nil {
		return false, nil
	}

	return m.audio.TagAudio(ctx, id, tagID)
}

func (m Management) SetTagAudio(ctx context.Context, id learner.ID, tagID int64, enabled bool) error {
	if m.audio == nil {
		return ports.ErrMissing
	}

	return m.audio.SetTagAudio(ctx, id, tagID, enabled)
}

func (m Management) Browse(ctx context.Context, id learner.ID, filter ports.BrowseFilter, index int) (ports.Page[ports.BrowseRow], error) {
	p, err := m.read.Browse(ctx, id, filter, max(0, index))
	if err == nil && p.Index >= p.Pages() {
		return m.read.Browse(ctx, id, filter, p.Pages()-1)
	}
	return p, err
}

func (m Management) Tags(ctx context.Context, id learner.ID, index int) (ports.Page[tag.TopicState], error) {
	p, err := m.read.Tags(ctx, id, max(0, index))
	if err == nil && p.Index >= p.Pages() {
		return m.read.Tags(ctx, id, p.Pages()-1)
	}

	return p, err
}

func (m Management) Questions(ctx context.Context, id learner.ID, tagName string, index int) (ports.Page[ports.QuestionRow], error) {
	p, err := m.read.Questions(ctx, id, tagName, max(0, index))
	if err == nil && p.Index >= p.Pages() {
		return m.read.Questions(ctx, id, tagName, p.Pages()-1)
	}

	return p, err
}

func (m Management) Question(ctx context.Context, id learner.ID, q int64) (ports.QuestionDetail, error) {
	return m.read.Question(ctx, id, q)
}

func (m Management) Tag(ctx context.Context, id learner.ID, t int64) (tag.TopicState, error) {
	return m.read.Tag(ctx, id, t)
}

func (m Management) Toggle(ctx context.Context, id learner.ID, q int64) error {
	return m.write.Toggle(ctx, id, q)
}

func (m Management) Pause(ctx context.Context, id learner.ID, t int64) error {
	if m.tags == nil {
		return m.write.ChangeTag(ctx, id, t, func(topic *tag.Topic) error { return topic.SetPaused(!topic.State().Paused) })
	}

	filter := ports.Filter[ports.TagCriteria]{Scope: ports.CRUDScope{LearnerID: id}, Criteria: ports.TagCriteria{ID: t}}
	opts := ports.Opts[ports.TagOpts]{
		Entity:     ports.TagOpts{TogglePaused: true},
		Repository: ports.RepositoryOpts{LockForUpdate: true},
		Decorator:  ports.DecoratorOpts{Source: ports.CRUDSourceCatalog},
	}

	_, err := m.tags.Update(ctx, filter, tag.TopicState{}, opts)
	if errors.Is(err, ports.ErrCRUDNotFound) {
		return ports.ErrMissing
	}

	return err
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
	var draft ports.Draft

	draft.Step = ports.TagStep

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

func (m Management) value(ctx context.Context, id learner.ID, draft ports.Draft, target int64) (string, error) {
	if target <= 0 {
		return "", ports.ErrMissing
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

	return "", ports.ErrMissing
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

func (m Management) edit(ctx context.Context, id learner.ID, d ports.Draft, text string) (EditField, error) {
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
