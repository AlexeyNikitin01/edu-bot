package telemetry

const (
	CreateQuestion Operation = PostgresLearner + 1 + iota
	ImportQuestions
	PostgresQuestion
	RedisDraft
)

const (
	ManageCatalog Operation = ReviewRedis + 1 + iota
	PostgresCatalog
)
