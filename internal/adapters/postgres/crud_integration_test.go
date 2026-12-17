package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"bot/internal/adapters/postgres"
	"bot/internal/domain/learner"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"bot/internal/domain/tag"
	"bot/internal/ports"
)

func crudFilter[C any](id learner.ID, criteria C) ports.Filter[C] {
	return ports.Filter[C]{Scope: ports.CRUDScope{LearnerID: id}, Criteria: criteria}
}

func checkCRUD[E, C, O any](t *testing.T, ctx context.Context, store ports.CRUD[E, C, O], create ports.Filter[C], entity E, createOpts ports.Opts[O], target func(E) ports.Filter[C], change func(E) E) {
	t.Helper()

	var (
		opts  ports.Opts[O]
		empty E
	)

	saved, err := store.Create(ctx, create, entity, createOpts)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	f := target(saved)

	saved, err = store.Get(ctx, f, opts)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	all, err := store.All(ctx, f, opts)
	if err != nil || len(all) != 1 {
		t.Fatalf("All: %v %v", all, err)
	}

	saved, err = store.Update(ctx, f, change(saved), opts)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	saved, err = store.Put(ctx, f, saved, opts)
	if err != nil {
		t.Fatalf("Put: %v", err)
	}

	item := ports.CRUDItem[E, C, O]{Filter: f, Entity: saved}

	for _, check := range []struct {
		name string
		call func(context.Context, []ports.CRUDItem[E, C, O]) ([]E, error)
	}{
		{"UpdateMany", store.UpdateMany}, {"PutMany", store.PutMany},
	} {
		t.Run(check.name, func(t *testing.T) {
			if got, err := check.call(ctx, nil); err != nil || len(got) != 0 {
				t.Fatalf("пустой пакет: %v %v", got, err)
			}

			if got, err := check.call(ctx, []ports.CRUDItem[E, C, O]{item}); err != nil || len(got) != 1 {
				t.Fatalf("пакет: %v %v", got, err)
			}

			if _, err := check.call(ctx, []ports.CRUDItem[E, C, O]{item, item}); !errors.Is(err, ports.ErrCRUDConflict) {
				t.Fatalf("повтор: %v", err)
			}
		})
	}

	if err = store.Delete(ctx, f, empty, opts); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if _, err = store.Get(ctx, f, opts); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("Get после удаления: %v", err)
	}
}

func seedCRUD(exec func(string)) {
	exec("INSERT INTO users(tg_user_id,chat_id) VALUES (21,21),(22,22)")
	exec("INSERT INTO tags(tag) VALUES ('основание'),('второй')")
	exec("INSERT INTO questions(question,tag_id) VALUES ('исходный',1),('другой',2)")
	exec("INSERT INTO answers(question_id,answer,is_correct) VALUES (1,'да',true),(2,'да',true)")
	exec("INSERT INTO users_questions(question_id,user_id) VALUES (1,21),(2,21)")
}

func TestPostgresCRUD(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	seedCRUD(exec)

	t.Run("тег", func(t *testing.T) {
		checkCRUD(t, ctx, postgres.NewTagCRUD(conn), crudFilter(21, ports.TagCriteria{}), tag.TopicState{Name: "новый"}, ports.Opts[ports.TagOpts]{Entity: ports.TagOpts{AttachQuestionID: 2}}, func(e tag.TopicState) ports.Filter[ports.TagCriteria] {
			return crudFilter(21, ports.TagCriteria{ID: e.ID})
		}, func(e tag.TopicState) tag.TopicState { e.Name = "переименован"; return e })
	})
	t.Run("вопрос", func(t *testing.T) {
		entity := question.State{TagID: 1, Text: "новый", Kind: question.Card, Answers: []question.Answer{{Text: "ответ", Correct: true}}}
		checkCRUD(t, ctx, postgres.NewQuestionCRUD(conn), crudFilter(21, ports.QuestionCriteria{}), entity, ports.Opts[ports.QuestionOpts]{}, func(e question.State) ports.Filter[ports.QuestionCriteria] {
			return crudFilter(21, ports.QuestionCriteria{ID: e.ID})
		}, func(e question.State) question.State { e.Text = "изменён"; return e })
	})
	t.Run("ответ", func(t *testing.T) {
		checkCRUD(t, ctx, postgres.NewAnswerCRUD(conn), crudFilter(21, ports.AnswerCriteria{QuestionID: 1}), question.Answer{QuestionID: 1, Text: "нет"}, ports.Opts[ports.AnswerOpts]{}, func(e question.Answer) ports.Filter[ports.AnswerCriteria] {
			return crudFilter(21, ports.AnswerCriteria{ID: e.ID})
		}, func(e question.Answer) question.Answer { e.Text = "другой ответ"; return e })
	})
	t.Run("прогресс", func(t *testing.T) {
		entity := progress.State{LearnerID: 21, QuestionID: 1, Next: time.Now(), Active: true}
		checkCRUD(t, ctx, postgres.NewProgressCRUD(conn), crudFilter(21, ports.ProgressCriteria{QuestionID: 1}), entity, ports.Opts[ports.ProgressOpts]{}, func(e progress.State) ports.Filter[ports.ProgressCriteria] {
			return crudFilter(21, ports.ProgressCriteria{ID: e.ID})
		}, func(e progress.State) progress.State { e.Correct++; return e })
	})
	t.Run("обучающийся", func(t *testing.T) {
		entity := ports.LearnerRecord{Registration: ports.Registration{ID: 23, ChatID: 230}, Learner: restoreCRUDLearner(t, 23)}
		checkCRUD(t, ctx, postgres.NewLearnerCRUD(conn), crudFilter(23, ports.LearnerCriteria{}), entity, ports.Opts[ports.LearnerOpts]{}, func(e ports.LearnerRecord) ports.Filter[ports.LearnerCriteria] {
			return crudFilter(23, ports.LearnerCriteria{ID: e.Registration.ID})
		}, func(e ports.LearnerRecord) ports.LearnerRecord { e.Registration.Name = "обновлён"; return e })
	})
}

func restoreCRUDLearner(t *testing.T, id learner.ID) learner.Learner {
	t.Helper()

	result, err := learner.Restore(id, false)
	if err != nil {
		t.Fatal(err)
	}

	return result
}

func TestPostgresCRUDMixedBatch(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	seedCRUD(exec)

	store := postgres.NewProgressCRUD(conn)
	existing := crudFilter(21, ports.ProgressCriteria{ID: 1})

	old, err := store.Get(ctx, existing, ports.Opts[ports.ProgressOpts]{})
	if err != nil {
		t.Fatal(err)
	}

	id, err := store.ReserveID(ctx)
	if err != nil {
		t.Fatal(err)
	}

	next := old
	next.Correct++

	items := []ports.CRUDItem[progress.State, ports.ProgressCriteria, ports.ProgressOpts]{
		{Filter: existing, Entity: next},
		{Filter: crudFilter(21, ports.ProgressCriteria{ID: id}), Entity: progress.State{LearnerID: 22, QuestionID: 1, Next: time.Now()}},
	}
	if _, err = store.PutMany(ctx, items); err == nil {
		t.Fatal("неверный пакет принят")
	}

	current, err := store.Get(ctx, existing, ports.Opts[ports.ProgressOpts]{})
	if err != nil || current.Correct != old.Correct {
		t.Fatalf("частичная запись: %+v %v", current, err)
	}

	invalidUpdate := items[1]
	invalidUpdate.Filter = crudFilter(21, ports.ProgressCriteria{ID: 2})
	invalidUpdate.Entity.QuestionID = 2

	if _, err = store.UpdateMany(ctx, []ports.CRUDItem[progress.State, ports.ProgressCriteria, ports.ProgressOpts]{items[0], invalidUpdate}); !errors.Is(err, progress.ErrInvalidProgress) {
		t.Fatalf("UpdateMany с неверным вторым элементом: %v", err)
	}

	items[1].Entity.LearnerID = 21
	if _, err = store.UpdateMany(ctx, items); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("UpdateMany с отсутствующим ключом: %v", err)
	}

	current, err = store.Get(ctx, existing, ports.Opts[ports.ProgressOpts]{})
	if err != nil || current.Correct != old.Correct {
		t.Fatalf("частичное обновление: %+v %v", current, err)
	}

	saved, err := store.PutMany(ctx, items)
	if err != nil || len(saved) != 2 || saved[0].ID != 1 || saved[1].ID != id {
		t.Fatalf("смешанный пакет: %+v %v", saved, err)
	}

	if _, err = store.Get(ctx, crudFilter(21, ports.ProgressCriteria{QuestionID: 1}), ports.Opts[ports.ProgressOpts]{}); !errors.Is(err, ports.ErrCRUDAmbiguous) {
		t.Fatalf("неоднозначность: %v", err)
	}

	if _, err = store.Get(ctx, crudFilter(22, ports.ProgressCriteria{ID: 1}), ports.Opts[ports.ProgressOpts]{}); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("область доступа: %v", err)
	}
}

func TestPostgresCRUDConcurrentPut(t *testing.T) {
	ctx, db, conn, schema, exec := openCommitted(t)
	seedCRUD(exec)

	store := postgres.NewProgressCRUD(conn)

	id, err := store.ReserveID(ctx)
	if err != nil {
		t.Fatal(err)
	}

	other := scopedCRUDConn(t, ctx, db, schema)
	filter := crudFilter(21, ports.ProgressCriteria{ID: id})
	opts := ports.Opts[ports.ProgressOpts]{}
	values := []progress.State{
		{LearnerID: 21, QuestionID: 1, Next: time.Now(), Correct: 1, Wrong: 2},
		{LearnerID: 21, QuestionID: 1, Next: time.Now(), Correct: 3, Wrong: 4},
	}
	start, results := make(chan struct{}), make(chan error, 2)

	for i, repository := range []ports.ProgressCRUD{store, postgres.NewProgressCRUD(other)} {
		go func() {
			<-start

			_, err := repository.Put(ctx, filter, values[i], opts)
			results <- err
		}()
	}

	close(start)

	for range values {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}

	rows, err := store.All(ctx, filter, opts)
	if err != nil || len(rows) != 1 {
		t.Fatalf("результат конкурентного Put: %+v, %v", rows, err)
	}

	if got := rows[0]; got.Wrong != got.Correct+1 || got.Correct != 1 && got.Correct != 3 {
		t.Fatalf("частично сохранённая модель: %+v", got)
	}
}

func scopedCRUDConn(t *testing.T, ctx context.Context, db *sql.DB, schema string) *sql.Conn {
	t.Helper()

	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	if _, err = conn.ExecContext(ctx, "SET search_path TO "+schema); err != nil {
		t.Fatal(err)
	}

	return conn
}
