package sqlite_test

import (
	"path/filepath"
	"testing"
	"time"

	"bot/internal/adapters/sqlite"
	"bot/internal/ports"
)

func TestSQLiteDialogState(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "dialog.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	drafts := sqlite.NewDrafts(db, time.Hour)
	draft := ports.Draft{Step: ports.TitleStep, Tag: "Go"}
	if err := drafts.Put(ctx, 42, draft); err != nil {
		t.Fatal(err)
	}
	if saved, found, err := drafts.Get(ctx, 42); err != nil || !found || saved.Step != draft.Step || saved.Tag != draft.Tag {
		t.Fatalf("saved draft = %+v, found = %t, err = %v", saved, found, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE dialog_drafts SET expires_at=0 WHERE learner_id=42"); err != nil {
		t.Fatal(err)
	}
	if _, found, err := drafts.Get(ctx, 42); err != nil || found {
		t.Fatalf("expired draft: found = %t, err = %v", found, err)
	}

	reservations := sqlite.NewReservations(db, time.Hour)
	old := ports.Claim{Owner: "first", QuestionID: 15}
	newClaim := ports.Claim{Owner: "second", QuestionID: 16}
	type result struct {
		claim ports.Claim
		won   bool
		err   error
	}
	results := make(chan result, 2)
	for _, claim := range []ports.Claim{old, newClaim} {
		go func() {
			won, err := reservations.Replace(ctx, 42, ports.Claim{}, claim)
			results <- result{claim: claim, won: won, err: err}
		}()
	}

	var winner ports.Claim
	for range 2 {
		res := <-results
		if res.err != nil {
			t.Fatal(res.err)
		}
		if res.won {
			if winner.Owner != "" {
				t.Fatal("two concurrent claims won")
			}
			winner = res.claim
		}
	}
	active, err := reservations.Current(ctx, 42)
	if err != nil || winner.Owner == "" || active != winner {
		t.Fatalf("current = %+v, winner = %+v, err = %v", active, winner, err)
	}

	replacement := ports.Claim{Owner: "third", QuestionID: 17}
	if won, err := reservations.Replace(ctx, 42, winner, replacement); err != nil || !won {
		t.Fatalf("replace: won = %t, err = %v", won, err)
	}
	if err := reservations.Release(ctx, 42, winner); err != nil {
		t.Fatal(err)
	}
	if active, err := reservations.Current(ctx, 42); err != nil || active != replacement {
		t.Fatalf("stale release affected current claim: %+v, %v", active, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE review_reservations SET expires_at=0 WHERE learner_id=42"); err != nil {
		t.Fatal(err)
	}
	if won, err := reservations.Replace(ctx, 42, ports.Claim{}, old); err != nil || !won {
		t.Fatalf("claim after expiry: won = %t, err = %v", won, err)
	}
}
