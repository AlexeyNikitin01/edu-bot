package postgres_test

import (
	"bot/internal/adapters/postgres/edu"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/aarondl/sqlboiler/v4/boil"
	"github.com/aarondl/sqlboiler/v4/queries/qm"
	"log"
	"strings"
	"time"
)

type legacyQuestion struct{}
type legacyReview struct{}
type legacyTag struct{}

func (legacyQuestion) SaveQuestions(ctx context.Context, question, tag string, answers []string, userID int64) (err error) {
	eduTag, err := edu.Tags(
		edu.TagWhere.Tag.EQ(tag),
	).One(ctx, boil.GetContextDB())
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	} else if errors.Is(err, sql.ErrNoRows) {
		eduTag = &edu.Tag{
			Tag: tag,
		}
		if err = eduTag.Insert(ctx, boil.GetContextDB(), boil.Infer()); err != nil {
			return err
		}

		if err = eduTag.Reload(ctx, boil.GetContextDB()); err != nil {
			return err
		}
	}

	newQuestion := &edu.Question{
		Question: question,
		TagID:    eduTag.ID,
	}
	if strings.HasPrefix(question, "ЗАДАЧА") {
		newQuestion.IsTask = true
	}

	if err = newQuestion.Insert(ctx, boil.GetContextDB(), boil.Infer()); err != nil {
		return err
	}

	if err = newQuestion.Reload(ctx, boil.GetContextDB()); err != nil {
		return err
	}

	for i, answer := range answers {
		answr := edu.Answer{
			QuestionID: newQuestion.ID,
			Answer:     answer,
			IsCorrect:  i == 0,
		}
		if err = answr.Insert(ctx, boil.GetContextDB(), boil.Infer()); err != nil {
			return err
		}
	}

	uq := edu.UsersQuestion{
		QuestionID: newQuestion.ID,
		UserID:     userID,
		IsEdu:      true,
		TimeRepeat: time.Now().Add(time.Minute * 5),
	}
	if err = uq.Insert(ctx, boil.GetContextDB(), boil.Infer()); err != nil {
		return
	}

	return nil
}

func (legacyReview) GetRandomNearestQuestionWithAnswer(ctx context.Context, userID int64) (*edu.UsersQuestion, error) {
	now := time.Now().UTC()

	questions, err := edu.UsersQuestions(
		qm.Load(qm.Rels(edu.UsersQuestionRels.Question, edu.QuestionRels.Answers)),
		qm.Load(qm.Rels(edu.UsersQuestionRels.Question, edu.QuestionRels.Tag)),
		qm.InnerJoin(
			fmt.Sprintf("%s ON %s = %s",
				edu.TableNames.Questions,
				edu.QuestionTableColumns.ID,
				edu.UsersQuestionTableColumns.QuestionID)),
		qm.InnerJoin(
			fmt.Sprintf("%s ON %s = %s",
				edu.TableNames.Answers,
				edu.QuestionTableColumns.ID,
				edu.AnswerTableColumns.QuestionID)),
		qm.InnerJoin(
			fmt.Sprintf("%s ON %s = %s",
				edu.TableNames.Tags,
				edu.TagTableColumns.ID,
				edu.QuestionTableColumns.TagID)),
		edu.UsersQuestionWhere.TimeRepeat.LTE(now),
		edu.UsersQuestionWhere.UserID.EQ(userID),
		edu.UsersQuestionWhere.IsEdu.EQ(true),
		edu.UsersQuestionWhere.DeletedAt.IsNull(),
		edu.QuestionWhere.DeletedAt.IsNull(),
		edu.QuestionWhere.IsTask.EQ(false),
		edu.TagWhere.IsPause.EQ(false),
		edu.AnswerWhere.DeletedAt.IsNull(),
		edu.AnswerWhere.IsCorrect.EQ(true),
		qm.OrderBy("RANDOM()"),
	).One(ctx, boil.GetContextDB())
	if err != nil {
		log.Println("Ошибка при выборке вопросов:", err)
		return nil, err
	}

	return questions, nil
}

func (legacyTag) DeleteQuestionsByTag(ctx context.Context, userID int64, tag string) error {
	uq, err := edu.UsersQuestions(
		qm.InnerJoin(
			fmt.Sprintf("%s ON %s = %s",
				edu.TableNames.Questions,
				edu.UsersQuestionTableColumns.QuestionID,
				edu.QuestionTableColumns.ID,
			),
		),
		qm.InnerJoin(
			fmt.Sprintf("%s ON %s = %s",
				edu.TableNames.Tags,
				edu.QuestionTableColumns.TagID,
				edu.TagTableColumns.ID,
			),
		),
		edu.TagWhere.Tag.EQ(tag),
		edu.UsersQuestionWhere.UserID.EQ(userID),
	).All(ctx, boil.GetContextDB())
	if err != nil {
		return err
	}

	if _, err = uq.DeleteAll(ctx, boil.GetContextDB(), false); err != nil {
		return err
	}

	return nil
}
