package telegram

import "testing"

func TestCatalogCallbacks(t *testing.T) {
	for _, tt := range []struct {
		name, input  string
		open, action bool
		want         catalogRoute
	}{
		{"старое открытие с подчёркиванием", "go_basics_page_2", true, false, catalogRoute{tag: "go_basics", tagPage: 1}},
		{"старая пагинация с подчёркиванием", "1_go_basics_2", false, false, catalogRoute{tag: "go_basics", page: 1, tagPage: 1}},
		{"старое удаление", "7_1_go_basics", false, true, catalogRoute{tag: "go_basics", page: 1, question: 7}},
		{"новый переход", "id:101:2:1", false, false, catalogRoute{tagID: 101, page: 2, tagPage: 1}},
		{"новое удаление", "id:7:101:2:1", false, true, catalogRoute{tagID: 101, page: 2, tagPage: 1, question: 7}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCatalogRoute(tt.input, tt.open, tt.action)
			if err != nil || got != tt.want {
				t.Fatalf("маршрут %+v, ошибка %v", got, err)
			}
		})
	}
}
