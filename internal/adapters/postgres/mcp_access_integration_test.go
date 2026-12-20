package postgres_test

import (
	"errors"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/application/catalog"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

func TestMCPAccessIsolation(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	seedCRUD(exec)
	execMCPKeys(t, exec)
	exec("UPDATE users_questions SET user_id=22 WHERE question_id=2")

	store := postgres.NewQuestionCRUD(conn)
	own := ports.CRUDScope{LearnerID: 21}
	other := ports.CRUDScope{LearnerID: 22}

	for _, kind := range []struct {
		name            string
		value, opposite question.Kind
	}{{"question", question.Card, question.Task}, {"task", question.Task, question.Card}} {
		t.Run(kind.name, func(t *testing.T) {
			service := catalog.NewMCPCardService(store, kind.value)
			wrongKind := catalog.NewMCPCardService(store, kind.opposite)

			local, err := service.Create(ctx, own, mcpPut(0, "", "local").State)
			if err != nil {
				t.Fatal(err)
			}

			foreignPut := mcpPut(0, firstMCPKey, "private")
			foreignPut.State.TagID = 2

			foreign, err := service.Put(ctx, other, foreignPut)
			if err != nil {
				t.Fatal(err)
			}

			list, _, err := service.List(ctx, own, ports.QuestionCriteria{TagID: 2}, 25)
			if err != nil || len(list) != 0 {
				t.Fatalf("foreign tag returned %d results: %v", len(list), err)
			}

			list, _, err = service.List(ctx, own, ports.QuestionCriteria{}, 25)
			if err != nil {
				t.Fatal(err)
			}

			for _, card := range list {
				if card.ID == foreign.ID {
					t.Fatal("foreign card was listed")
				}
			}

			for _, target := range []struct {
				name    string
				service catalog.MCPCardService
				scope   ports.CRUDScope
				id      int64
			}{{"foreign", service, own, foreign.ID}, {"wrong kind", wrongKind, other, foreign.ID}, {"missing", service, own, 99999}} {
				t.Run(target.name, func(t *testing.T) {
					s, scope, id := target.service, target.scope, target.id
					put := mcpPut(id, "", "changed")
					patch := catalog.CardPatch{State: question.State{ID: id, Text: "changed"}, Fields: ports.QuestionText}
					_, readErr := s.Get(ctx, scope, put.Target)
					_, keyErr := s.Get(ctx, scope, ports.QuestionCriteria{ClientKey: firstMCPKey})
					_, updateErr := s.Update(ctx, scope, patch.State, patch.Fields)
					_, putErr := s.Put(ctx, scope, put)
					deleteErr := s.Delete(ctx, scope, id)
					batchPatch, batchPatchErr := s.UpdateMany(ctx, scope, []catalog.CardPatch{patch})
					batchPut, batchPutErr := s.PutMany(ctx, scope, []catalog.CardPut{put})

					for _, check := range []struct {
						name string
						err  error
					}{{"get", readErr}, {"get by key", keyErr}, {"update", updateErr}, {"put", putErr}, {"delete", deleteErr}, {"update many", batchPatchErr}, {"put many", batchPutErr}} {
						if !errors.Is(check.err, ports.ErrCRUDNotFound) {
							t.Errorf("%s returned %v", check.name, check.err)
						}
					}

					if batchPatch != nil || batchPut != nil {
						t.Error("rejected batch returned cards")
					}
				})
			}

			_, err = wrongKind.PutMany(ctx, other, []catalog.CardPut{
				mcpPut(foreign.ID, "", "changed"), mcpPut(0, firstMCPKey, "changed"),
			})
			if !errors.Is(err, ports.ErrCRUDNotFound) {
				t.Errorf("wrong kind through ID and key returned %v", err)
			}

			_, err = service.Create(ctx, own, foreignPut.State)
			if !errors.Is(err, ports.ErrCRUDNotFound) {
				t.Errorf("create with foreign tag returned %v", err)
			}

			_, err = service.Update(ctx, own, question.State{ID: local.ID, TagID: 2}, ports.QuestionTag)
			if !errors.Is(err, ports.ErrCRUDNotFound) {
				t.Errorf("update with foreign tag returned %v", err)
			}

			foreignAnswer := question.State{ID: local.ID, Answers: foreign.Answers}

			_, err = service.Update(ctx, own, foreignAnswer, ports.QuestionAnswers)
			if !errors.Is(err, question.ErrInvalidQuestion) {
				t.Errorf("update with foreign answer returned %v", err)
			}

			saved, err := service.Get(ctx, other, ports.QuestionCriteria{ID: foreign.ID})
			if err != nil || saved.Text != foreign.Text {
				t.Fatalf("foreign card changed: %+v, %v", saved, err)
			}

			exec("DELETE FROM mcp_card_keys")
		})
	}
}

func TestMCPSharedQuestionDoesNotChangeOtherLearners(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	seedCRUD(exec)
	exec("INSERT INTO users_questions(question_id,user_id) VALUES (1,22)")
	cards := catalog.NewMCPCardService(postgres.NewQuestionCRUD(conn), question.Card)
	own, other := ports.CRUDScope{LearnerID: 21}, ports.CRUDScope{LearnerID: 22}

	_, err := cards.Update(ctx, own, question.State{ID: 1, Text: "подмена"}, ports.QuestionText)
	if !errors.Is(err, ports.ErrCRUDConflict) {
		t.Fatalf("shared update: %v", err)
	}
	if err := cards.Delete(ctx, own, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := cards.Get(ctx, own, ports.QuestionCriteria{ID: 1}); !errors.Is(err, ports.ErrCRUDNotFound) {
		t.Fatalf("deleted local link: %v", err)
	}
	saved, err := cards.Get(ctx, other, ports.QuestionCriteria{ID: 1})
	if err != nil || saved.Text != "исходный" {
		t.Fatalf("other learner's question changed: %+v, %v", saved, err)
	}
}
