package learner

import "testing"

func TestRestore(t *testing.T) {
	for _, tt := range []struct {
		name           string
		id             ID
		blocked, valid bool
	}{
		{"учащийся", 21, false, true},
		{"заблокированный учащийся", 21, true, true},
		{"нет идентификатора", 0, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			person, err := Restore(tt.id, tt.blocked)
			if (err == nil) != tt.valid {
				t.Fatalf("ошибка: %v", err)
			}

			if tt.valid && (person.ID() != tt.id || person.Blocked() != tt.blocked) {
				t.Fatal("неверное состояние учащегося")
			}
		})
	}
}
