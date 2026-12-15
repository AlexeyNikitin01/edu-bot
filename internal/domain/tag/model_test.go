package tag

import "testing"

func TestTopicNames(t *testing.T) {
	for _, tt := range []struct {
		name, value string
		valid       bool
	}{
		{"непустое название", "  Go  ", true},
		{"пустое название", "  ", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			topic, err := NewTopic(tt.value)
			if (err == nil) != tt.valid {
				t.Fatalf("ошибка: %v", err)
			}

			if tt.valid && topic.State().Name != "Go" {
				t.Fatalf("название %q", topic.State().Name)
			}
		})
	}
}

func TestTopicLifecycle(t *testing.T) {
	topic, err := RestoreTopic(TopicState{ID: 4, Name: "Go", Paused: true})
	if err != nil {
		t.Fatal(err)
	}

	if err = topic.SetPaused(false); err != nil {
		t.Fatal(err)
	}

	if err = topic.Rename("Go 1.27"); err != nil {
		t.Fatal(err)
	}

	if got := topic.State(); got.ID != 4 || got.Paused || got.Name != "Go 1.27" {
		t.Fatalf("состояние: %+v", got)
	}

	topic.Delete()

	if err = topic.SetPaused(false); err == nil {
		t.Fatal("изменён удалённый тег")
	}
}
