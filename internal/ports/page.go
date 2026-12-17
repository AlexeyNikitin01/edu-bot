package ports

type Page[T any] struct {
	Entries            []T
	Index, Size, Total int
}

func (p Page[T]) Pages() int {
	if p.Size <= 0 {
		return 1
	}

	return max(1, (p.Total+p.Size-1)/p.Size)
}

const PageSize = 2
const QuestionPageSize = 3
