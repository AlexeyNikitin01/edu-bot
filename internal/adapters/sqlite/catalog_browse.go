package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"unicode"
	"unicode/utf8"

	"bot/internal/domain/learner"
	"bot/internal/ports"
)

const browseCards = `WITH owned AS (
	SELECT q.id, q.question, q.is_task, q.created_at, uq.is_edu, t.id AS tag_id, t.tag, t.is_pause AS tag_paused,
		t.created_at AS tag_created, uq.time_repeat,
		(NOT uq.is_edu OR uq.is_pause OR t.is_pause) AS paused
	FROM users_questions uq JOIN questions q ON q.id=uq.question_id JOIN tags t ON t.id=q.tag_id
	WHERE uq.user_id=?1 AND uq.deleted_at IS NULL AND q.deleted_at IS NULL AND t.deleted_at IS NULL
		AND (?2=0 OR t.id=?2)
)`

func (s CatalogStore) Browse(ctx context.Context, id learner.ID, filter ports.BrowseFilter, index int) (ports.Page[ports.BrowseRow], error) {
	page := ports.Page[ports.BrowseRow]{Index: index, Size: ports.PageSize}
	if filter.Kind == ports.BrowseQuestions {
		page.Size = ports.QuestionPageSize
	}
	query := browseCards + `SELECT id,question,tag,is_edu,created_at AS created FROM owned
		WHERE is_task=?3 AND (?4=0 OR created_at>=CAST(unixepoch('subsec')*1000000 AS INTEGER)-?4*86400000000)
		AND (?5=0 OR paused=(?5=2))
		AND (?6=0 OR (NOT paused AND (time_repeat<=CAST(unixepoch('subsec')*1000000 AS INTEGER))=(?6=1)))`
	if filter.Kind == ports.BrowseTags || filter.Kind == ports.BrowseTaskTags {
		query = browseCards + `SELECT DISTINCT tag_id AS id,tag,'' AS parent,NOT tag_paused,tag_created AS created FROM owned
			WHERE (NOT ?3 OR is_task) AND (?4=0 OR tag_created>=CAST(unixepoch('subsec')*1000000 AS INTEGER)-?4*86400000000)
			AND (?5=0 OR tag_paused=(?5=2))
			AND (?6=0 OR (NOT paused AND (time_repeat<=CAST(unixepoch('subsec')*1000000 AS INTEGER))=(?6=1)))`
	}

	args := []any{id, filter.TagID, filter.Kind == ports.BrowseTasks || filter.Kind == ports.BrowseTaskTags,
		filter.CreatedDays, filter.Pause, filter.Due}
	const order = "created DESC,id DESC"
	terms := searchWords(filter.Query)
	if len(terms) == 0 {
		return catalogPage(ctx, s.ReviewStore, index, page.Size, query, order, args, scanBrowseRow)
	}

	err := s.run(ctx, func(ctx context.Context) error {
		rows, err := s.db.QueryContext(ctx, query+" ORDER BY "+order, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanBrowseRow(rows)
			if err != nil {
				return err
			}
			if !matchesSearch(terms, item.Title+" "+item.Tag) {
				continue
			}
			if page.Total/page.Size == index {
				page.Entries = append(page.Entries, item)
			}
			page.Total++
		}
		return rows.Err()
	})
	return page, err
}

func scanBrowseRow(rows *sql.Rows) (item ports.BrowseRow, err error) {
	var created any
	err = rows.Scan(&item.ID, &item.Title, &item.Tag, &item.Active, &created)
	return item, err
}

func searchWords(text string) []string {
	text = strings.ReplaceAll(strings.ToLower(text), "ё", "е")
	return strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

func matchesSearch(terms []string, text string) bool {
	words := searchWords(text)
	for _, term := range terms {
		matched := false
		limit := 0
		size := utf8.RuneCountInString(term)
		switch {
		case size >= 8:
			limit = 2
		case size >= 4:
			limit = 1
		}
		for _, word := range words {
			delta := utf8.RuneCountInString(word) - size
			if strings.Contains(word, term) || limit > 0 && delta >= -limit && delta <= limit &&
				editDistance([]rune(term), []rune(word)) <= limit {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func editDistance(a, b []rune) int {
	older, previous, current := make([]int, len(b)+1), make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range previous {
		previous[j] = j
	}
	for i, left := range a {
		current[0] = i + 1
		for j, right := range b {
			cost := 0
			if left != right {
				cost = 1
			}
			current[j+1] = min(current[j]+1, previous[j+1]+1, previous[j]+cost)
			if i > 0 && j > 0 && left == b[j-1] && a[i-1] == right {
				current[j+1] = min(current[j+1], older[j-1]+1)
			}
		}
		older, previous, current = previous, current, older
	}
	return previous[len(b)]
}
