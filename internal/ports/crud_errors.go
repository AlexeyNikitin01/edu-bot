package ports

import (
	"errors"
	"fmt"
)

var (
	ErrCRUDNotFound          = errors.New("запись недоступна")
	ErrCRUDAmbiguous         = errors.New("фильтр соответствует нескольким записям")
	ErrCRUDInvalid           = errors.New("недопустимые аргументы операции CRUD")
	ErrCRUDConflict          = errors.New("конфликт записи CRUD")
	ErrCRUDUnsupportedOption = errors.New("настройка операции CRUD не поддерживается")
)

type CRUDItemError struct {
	Index int
	Err   error
}

func (e *CRUDItemError) Error() string { return fmt.Sprintf("элемент %d: %v", e.Index, e.Err) }
func (e *CRUDItemError) Unwrap() error { return e.Err }
