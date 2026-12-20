package postgres_test

import (
	"slices"
	"testing"

	"bot/internal/adapters/postgres"
	"bot/internal/application/study"
	"bot/internal/ports"
)

func TestStudyReminderSchedule(t *testing.T) {
	ctx, _, conn, _, exec := openCommitted(t)
	exec(readUpMigration(t, "00010_study_reminders.sql"))
	seedCRUD(exec)
	exec("INSERT INTO users_questions (question_id, user_id) VALUES (2,22)")

	queue := postgres.NewStudyReminders(conn)

	check := func(id int64, wantEnabled bool, wantRetries, wantDays int) {
		t.Helper()

		var (
			enabled       bool
			days, retries int
		)

		err := conn.QueryRowContext(ctx, `SELECT enabled, retry_count, next_on - (now() AT TIME ZONE 'UTC')::date
			FROM study_reminders WHERE learner_id=$1`, id).Scan(&enabled, &retries, &days)
		if err != nil || enabled != wantEnabled || retries != wantRetries || days != wantDays {
			t.Fatalf("learner %d: enabled=%t retries=%d days=%d, error=%v", id, enabled, retries, days, err)
		}
	}
	check(21, true, 0, 2)
	check(22, true, 0, 2)

	if err := queue.SetEnabled(ctx, 22, false); err != nil {
		t.Fatal(err)
	}

	exec("UPDATE study_reminders SET next_on=CURRENT_DATE - 1")

	var recipients []int64

	send := func(outcome ports.ReminderOutcome) func(int64) ports.ReminderOutcome {
		return func(id int64) ports.ReminderOutcome {
			recipients = append(recipients, id)
			return outcome
		}
	}

	if err := study.SendDueReminders(ctx, queue, send(ports.ReminderRetry)); err == nil {
		t.Fatal("expected a temporary send failure")
	}

	check(21, true, 0, 1)

	for i, days := range []int{3, 5, 8, 13} {
		exec("UPDATE study_reminders SET next_on=CURRENT_DATE - 1 WHERE learner_id=21")

		if err := study.SendDueReminders(ctx, queue, send(ports.ReminderSent)); err != nil {
			t.Fatal(err)
		}

		check(21, true, i+1, days)
	}

	if err := study.SendDueReminders(ctx, queue, send(ports.ReminderSent)); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(recipients, []int64{21, 21, 21, 21, 21}) {
		t.Fatalf("unexpected recipients %v", recipients)
	}

	exec("UPDATE users_questions SET total_correct=total_correct+1 WHERE user_id IN (21,22)")
	check(21, true, 0, 2)
	check(22, false, 0, 2)

	if err := queue.SetEnabled(ctx, 22, true); err != nil {
		t.Fatal(err)
	}

	check(22, true, 0, 2)

	exec("UPDATE study_reminders SET next_on=CURRENT_DATE - 1 WHERE learner_id=22")

	leased, found, err := queue.Claim(ctx)
	if err != nil || !found || leased.LearnerID != 22 {
		t.Fatalf("could not claim learner 22: %+v, %t, %v", leased, found, err)
	}

	if _, found, err := queue.Claim(ctx); found || err != nil {
		t.Fatalf("claimed an existing lease: %t, %v", found, err)
	}

	if err := queue.SetEnabled(ctx, 22, false); err != nil {
		t.Fatal(err)
	}

	if err := queue.Complete(ctx, leased, ports.ReminderSent); err != nil {
		t.Fatal(err)
	}

	check(22, false, 0, 2)
}
