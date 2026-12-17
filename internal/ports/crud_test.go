package ports

import (
	"context"
	"reflect"
	"testing"

	"bot/internal/domain/tag"
)

func TestCRUDMethodInputs(t *testing.T) {
	ctx := reflect.TypeFor[context.Context]()
	filter := reflect.TypeFor[Filter[TagCriteria]]()
	opts := reflect.TypeFor[Opts[TagOpts]]()
	entity := reflect.TypeFor[tag.TopicState]()
	item := reflect.TypeFor[[]CRUDItem[tag.TopicState, TagCriteria, TagOpts]]()
	contract := reflect.TypeFor[TagCRUD]()
	read := []reflect.Type{ctx, filter, opts}
	write := []reflect.Type{ctx, filter, entity, opts}
	batch := []reflect.Type{ctx, item}

	for _, check := range []struct {
		name  string
		input []reflect.Type
	}{
		{"Get", read}, {"All", read}, {"Create", write}, {"Update", write}, {"Put", write}, {"Delete", write}, {"UpdateMany", batch}, {"PutMany", batch},
	} {
		t.Run(check.name, func(t *testing.T) {
			method, ok := contract.MethodByName(check.name)
			if !ok || method.Type.NumIn() != len(check.input) {
				t.Fatalf("сигнатура %s: %v", check.name, method.Type)
			}

			for i, want := range check.input {
				if actual := method.Type.In(i); actual != want {
					t.Errorf("аргумент %d: %s, ожидалось %s", i, actual, want)
				}
			}
		})
	}
}
