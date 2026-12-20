package sqlite_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"bot/internal/adapters/sqlite"
	"bot/internal/domain/progress"
	"bot/internal/domain/question"
	"bot/internal/ports"
)

func TestCardProgressSurvivesReopeningSQLite(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "cards.sqlite3")
	db, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	const owner = 42
	if _, err := sqlite.NewLearners(db, nil).Register(ctx, ports.Registration{ID: owner, ChatID: owner}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	writer := sqlite.NewQuestionWriter(db, nil)
	if err := writer.Create(ctx, "Базы", func(tagID int64) (question.State, progress.State, error) {
		card, err := question.NewAggregate(tagID, "Транзакции SQLite", []string{"Атомарность"})
		if err != nil {
			return question.State{}, progress.State{}, err
		}
		state, err := progress.Initial(owner, now)
		return card.State(), state, err
	}); err != nil {
		t.Fatal(err)
	}

	catalog := sqlite.NewCatalogStore(db, nil)
	items, err := catalog.Browse(ctx, owner, ports.BrowseFilter{Kind: ports.BrowseQuestions, CreatedDays: 7}, 0)
	if err != nil || len(items.Entries) != 1 {
		t.Fatalf("browse: %+v, %v", items, err)
	}
	cardID := items.Entries[0].ID

	review := sqlite.NewReviewStore(db, nil)
	next, err := review.Nearest(ctx, owner, now)
	if err != nil || !next.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("nearest: %s, %v", next, err)
	}
	if _, err := review.DueCard(ctx, owner, now, 0); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("early card lookup: %v", err)
	}
	if _, err := review.DueCard(ctx, owner, next, 0); err != nil {
		t.Fatalf("due card lookup: %v", err)
	}
	if _, err := review.Apply(ctx, owner, ports.Rating{QuestionID: cardID, Correct: true}, func(current progress.State, correct bool) (progress.State, error) {
		return current.Rated(next, correct, func(int) int { return 0 })
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx, "UPDATE study_reminders SET next_on=date('now') WHERE learner_id=?1", owner); err != nil {
		t.Fatal(err)
	}
	queue := sqlite.NewStudyReminders(db)
	claim, ok, err := queue.Claim(ctx)
	if err != nil || !ok || claim.LearnerID != owner || claim.LeaseUntil.IsZero() {
		t.Fatalf("reminder claim: %+v, %t, %v", claim, ok, err)
	}
	if err := queue.Complete(ctx, claim, ports.ReminderSent); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := queue.Claim(ctx); err != nil || ok {
		t.Fatalf("reminder remained due: %t, %v", ok, err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	saved, err := sqlite.NewReviewStore(reopened, nil).Card(ctx, owner, cardID)
	if err != nil || saved.Correct != 1 || saved.Tag != "Базы" || saved.Answer != "Атомарность" {
		t.Fatalf("saved card: %+v, %v", saved, err)
	}
}
