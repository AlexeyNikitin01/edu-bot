package postgres

import (
	"context"
	"errors"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

type PracticeStore struct{ ReviewStore }

func NewPracticeStore(db reviewDB, observe func(context.Context, func(context.Context) error) error) PracticeStore {
	return PracticeStore{ReviewStore: NewReviewStore(db, observe)}
}

const practiceEligible = ` uq.user_id=$1 AND uq.is_edu AND NOT uq.is_pause AND uq.deleted_at IS NULL
	AND q.is_task AND q.deleted_at IS NULL AND NOT t.is_pause AND t.deleted_at IS NULL
	AND EXISTS (SELECT 1 FROM answers answer WHERE answer.question_id=q.id AND answer.is_correct AND answer.deleted_at IS NULL)`

func (s PracticeStore) Topics(ctx context.Context, id learner.ID) (topics []ports.Topic, err error) {
	err = s.run(ctx, func(ctx context.Context) error {
		rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT t.id,t.tag FROM tags t
			JOIN questions q ON q.tag_id=t.id JOIN users_questions uq ON uq.question_id=q.id
			WHERE `+practiceEligible+` ORDER BY t.id`, id)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var t ports.Topic
			if err = rows.Scan(&t.ID, &t.Name); err != nil {
				return err
			}

			topics = append(topics, t)
		}

		return rows.Err()
	})

	return topics, err
}

func (s PracticeStore) Pick(ctx context.Context, id learner.ID, topic ports.Topic, exclude int64) (card ports.Card, err error) {
	err = s.run(ctx, func(ctx context.Context) error {
		var err error

		card, err = readCard(s.db.QueryContext(ctx, cardColumns+` AND q.id=(
			SELECT q.id FROM questions q JOIN tags t ON t.id=q.tag_id
			JOIN users_questions uq ON uq.question_id=q.id
			WHERE `+practiceEligible+` AND q.id<>$4
			AND (($2::bigint>0 AND t.id=$2) OR ($2::bigint=0 AND t.tag=$3))
			ORDER BY uq.total_serial,random() LIMIT 1
		) LIMIT 2`, id, topic.ID, topic.Name, exclude))
		if errors.Is(err, ports.ErrNotFound) {
			return nil
		}

		return err
	})
	if err == nil && card.ID == 0 {
		err = ports.ErrNotFound
	}

	return card, err
}
