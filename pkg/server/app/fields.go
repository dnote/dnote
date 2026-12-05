/* Copyright 2026 Dnote Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package app

import (
	"fmt"
)

// FieldValues counts notes by field value: key, then value, then the number
// of notes with that value.
type FieldValues map[string]map[string]int

// GetFieldValues returns the field values in use in the user's notes, with
// how many notes have each, among the notes in books (all books if empty)
// matching where.
func (a *App) GetFieldValues(userID int, books []string, where []string) (FieldValues, error) {
	conds, err := parseWhere(where)
	if err != nil {
		return nil, err
	}

	conn := a.DB.Table("note_field_values AS v").
		Select("v.key, v.value, count(DISTINCT notes.id) AS count").
		Joins("INNER JOIN notes ON notes.id = v.note_id").
		Where("notes.user_id = ? AND notes.deleted = ?", userID, false)
	if len(books) > 0 {
		conn = conn.Joins("INNER JOIN books ON books.uuid = notes.book_uuid").
			Where("books.label IN (?) AND books.user_id = ?", books, userID)
	}
	conn = whereFields(conn, conds).Group("v.key, v.value")

	var rows []struct {
		Key   string
		Value string
		Count int
	}
	if err := conn.Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("counting field values: %w", err)
	}

	ret := FieldValues{}
	for _, r := range rows {
		if ret[r.Key] == nil {
			ret[r.Key] = map[string]int{}
		}
		ret[r.Key][r.Value] = r.Count
	}

	return ret, nil
}
