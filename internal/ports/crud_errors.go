package ports

import "errors"

var (
	ErrCRUDNotFound          = errors.New("запись недоступна")
	ErrCRUDAmbiguous         = errors.New("фильтр соответствует нескольким записям")
	ErrCRUDInvalid           = errors.New("недопустимые аргументы операции CRUD")
	ErrCRUDConflict          = errors.New("конфликт записи CRUD")
	ErrCRUDUnsupportedOption = errors.New("настройка операции CRUD не поддерживается")
)
