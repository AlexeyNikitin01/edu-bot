package telemetry

const (
	ReviewQuestion Operation = RedisDraft + 1 + iota
	DispatchQuestions
	SendQuestion
	ReviewPostgres
	ReviewRedis
)

const (
	PracticeTask Operation = PostgresCatalog + 1 + iota
	PracticePostgres
)
