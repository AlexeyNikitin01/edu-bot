package catalog

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

var (
	ErrNoDraft      = errors.New("черновик не найден")
	ErrWrongStep    = errors.New("действие не относится к текущему шагу черновика")
	ErrEmptyInput   = errors.New("значение не может быть пустым")
	ErrDraftCleanup = errors.New("карточка сохранена, черновик не очищен")
)

type Creation struct {
	drafts ports.Drafts
	writer ports.QuestionWriter
	now    func() time.Time
	locks  [64]sync.Mutex
}

func NewCreation(drafts ports.Drafts, writer ports.QuestionWriter, now func() time.Time) *Creation {
	return &Creation{drafts: drafts, writer: writer, now: now}
}

func (c *Creation) Load(ctx context.Context, id learner.ID) (ports.Draft, bool, error) {
	return c.drafts.Get(ctx, id)
}

func (c *Creation) Begin(ctx context.Context, id learner.ID) error {
	m := c.lock(id)
	defer m.Unlock()

	_, exists, err := c.drafts.Get(ctx, id)
	if err != nil {
		return err
	}

	if exists {
		return ErrWrongStep
	}

	return c.drafts.Put(ctx, id, ports.Draft{Step: ports.TagStep})
}

func (c *Creation) Cancel(ctx context.Context, id learner.ID) error {
	m := c.lock(id)
	defer m.Unlock()

	return c.drafts.Delete(ctx, id)
}

func (c *Creation) Advance(ctx context.Context, id learner.ID, text string, tagButton bool) (ports.Step, error) {
	m := c.lock(id)
	defer m.Unlock()

	d, exists, err := c.drafts.Get(ctx, id)
	if err != nil {
		return 0, err
	}

	if !exists {
		return 0, ErrNoDraft
	}

	if d.Editing() || tagButton && d.Step != ports.TagStep {
		return d.Step, ErrWrongStep
	}

	if d.Step == ports.SavingStep {
		return d.Step, ports.ErrSaveUnknown
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return d.Step, ErrEmptyInput
	}

	switch d.Step {
	case ports.TagStep:
		d.Tag, d.Step = text, ports.TitleStep
	case ports.TitleStep:
		if err := question.ValidateTextLength(text); err != nil {
			return d.Step, err
		}
		d.Question, d.Step = text, ports.AnswerStep
	case ports.AnswerStep:
		if err := question.ValidateTextLength(d.Question); err != nil {
			d.Question, d.Step = "", ports.TitleStep
			if saveErr := c.drafts.Put(ctx, id, d); saveErr != nil {
				return ports.AnswerStep, saveErr
			}
			return d.Step, err
		}
		return c.finish(ctx, id, d, text)
	default:
		return d.Step, ErrWrongStep
	}

	return d.Step, c.drafts.Put(ctx, id, d)
}

func (c *Creation) finish(ctx context.Context, id learner.ID, original ports.Draft, text string) (ports.Step, error) {
	pending := original

	pending.Step = ports.SavingStep
	if err := c.drafts.Put(ctx, id, pending); err != nil {
		return ports.AnswerStep, err
	}

	answers := append(slices.Clone(original.Answers), text)

	err := c.write(ctx, id, original.Tag, original.Question, answers)
	if err != nil {
		if errors.Is(err, ports.ErrSaveUnknown) {
			return ports.SavingStep, err
		}

		if restoreErr := c.drafts.Put(ctx, id, original); restoreErr != nil {
			return ports.SavingStep, errors.Join(ports.ErrSaveUnknown, err, restoreErr)
		}

		return ports.AnswerStep, err
	}

	if err = c.drafts.Delete(ctx, id); err != nil {
		return ports.CompleteStep, errors.Join(ErrDraftCleanup, err)
	}

	return ports.CompleteStep, nil
}

type ImportIssue struct {
	Line   int
	Reason error
}

type ImportResult struct {
	Saved  int
	Issues []ImportIssue
}

var (
	ErrImportColumns = errors.New("нужны вопрос, тег и правильный ответ")
	ErrImportEmpty   = errors.New("вопрос, тег и правильный ответ не могут быть пустыми")
	ErrImportWrite   = errors.New("не удалось сохранить запись")
)

func (c *Creation) Import(ctx context.Context, id learner.ID, rows [][]string) ImportResult {
	var result ImportResult

	for i, row := range rows {
		if err := c.importRow(ctx, id, row); err != nil {
			result.Issues = append(result.Issues, ImportIssue{Line: i + 1, Reason: err})
		} else {
			result.Saved++
		}
	}

	return result
}

func (c *Creation) importRow(ctx context.Context, id learner.ID, row []string) error {
	if len(row) < 3 {
		return ErrImportColumns
	}

	text, tag, answer := strings.TrimSpace(row[0]), strings.TrimSpace(row[1]), strings.TrimSpace(row[2])
	if text == "" || tag == "" || answer == "" {
		return ErrImportEmpty
	}

	answers := []string{answer}

	for _, value := range row[3:] {
		if value = strings.TrimSpace(value); value != "" {
			answers = append(answers, value)
		}
	}

	if err := c.write(ctx, id, tag, text, answers); err != nil {
		if errors.Is(err, ports.ErrSaveUnknown) {
			return ports.ErrSaveUnknown
		}

		return ErrImportWrite
	}

	return nil
}

func (c *Creation) write(ctx context.Context, id learner.ID, tag, text string, answers []string) error {
	state, err := progress.Initial(id, c.now())
	if err != nil {
		return err
	}

	return c.writer.Create(ctx, tag, func(tagID int64) (question.State, progress.State, error) {
		entity, err := question.NewAggregate(tagID, text, answers)
		if err != nil {
			return question.State{}, progress.State{}, err
		}

		return entity.State(), state, nil
	})
}

func (c *Creation) lock(id learner.ID) *sync.Mutex {
	m := &c.locks[uint64(id)%uint64(len(c.locks))]
	m.Lock()

	return m
}
