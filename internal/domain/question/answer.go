package question

type Answer struct {
	ID         int64
	QuestionID int64
	Text       string
	Correct    bool
	Deleted    bool
}
