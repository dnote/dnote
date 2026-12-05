/* Copyright 2025 Dnote Authors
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

package controllers

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"

	"github.com/dnote/dnote/pkg/server/context"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/log"
	"github.com/dnote/dnote/pkg/server/middleware"
	"github.com/dnote/dnote/pkg/types"

	"github.com/dnote/dnote/pkg/server/app"
)

// NewSync creates a new Sync controller
func NewSync(app *app.App) *Sync {
	return &Sync{
		app: app,
	}
}

// Sync is a sync controller.
type Sync struct {
	app *app.App
}

// fullSyncBefore is the system-wide timestamp that represents the point in time
// before which clients must perform a full-sync rather than incremental sync.
const fullSyncBefore = 0

// NewFragNote presents the given note as a types.SyncFragNote
func NewFragNote(note database.Note) types.SyncFragNote {
	return types.SyncFragNote{
		UUID:      note.UUID,
		USN:       note.USN,
		CreatedAt: note.CreatedAt,
		UpdatedAt: note.UpdatedAt,
		AddedOn:   note.AddedOn,
		EditedOn:  note.EditedOn,
		Body:      note.Body,
		Deleted:   note.Deleted,
		BookUUID:  note.BookUUID,
	}
}

// NewFragBook presents the given book as a types.SyncFragBook
func NewFragBook(book database.Book) types.SyncFragBook {
	return types.SyncFragBook{
		UUID:      book.UUID,
		USN:       book.USN,
		CreatedAt: book.CreatedAt,
		UpdatedAt: book.UpdatedAt,
		AddedOn:   book.AddedOn,
		Label:     book.Label,
		Deleted:   book.Deleted,
	}
}

type usnItem struct {
	usn int
	val any
}

type queryParamError struct {
	key     string
	value   string
	message string
}

func (e *queryParamError) Error() string {
	return fmt.Sprintf("invalid query param %s=%s. %s", e.key, e.value, e.message)
}

func (s *Sync) newFragment(ws database.Workspace, afterUSN, limit int) (types.SyncFragment, error) {
	userMaxUSN := ws.MaxUSN

	var notes []database.Note
	bookUUIDs := s.app.DB.Model(&database.Book{}).Select("uuid").Where("workspace_id = ?", ws.ID)
	if err := s.app.DB.Where("user_id = ? AND book_uuid IN (?) AND usn > ? AND usn <= ?", ws.UserID, bookUUIDs, afterUSN, userMaxUSN).Order("usn ASC").Limit(limit).Find(&notes).Error; err != nil {
		return types.SyncFragment{}, fmt.Errorf("finding notes: %w", err)
	}
	var books []database.Book
	if err := s.app.DB.Where("workspace_id = ? AND usn > ? AND usn <= ?", ws.ID, afterUSN, userMaxUSN).Order("usn ASC").Limit(limit).Find(&books).Error; err != nil {
		return types.SyncFragment{}, fmt.Errorf("finding books: %w", err)
	}

	var items []usnItem
	for _, note := range notes {
		i := usnItem{
			usn: note.USN,
			val: note,
		}
		items = append(items, i)
	}
	for _, book := range books {
		i := usnItem{
			usn: book.USN,
			val: book,
		}
		items = append(items, i)
	}

	// order by usn in ascending order
	sort.Slice(items, func(i, j int) bool {
		return items[i].usn < items[j].usn
	})

	fragNotes := []types.SyncFragNote{}
	fragBooks := []types.SyncFragBook{}
	fragExpungedNotes := []string{}
	fragExpungedBooks := []string{}

	fragMaxUSN := 0
	for i := range limit {
		if i > len(items)-1 {
			break
		}

		item := items[i]

		fragMaxUSN = item.usn

		switch v := item.val.(type) {
		case database.Note:
			note := item.val.(database.Note)

			if note.Deleted {
				fragExpungedNotes = append(fragExpungedNotes, note.UUID)
			} else {
				fragNotes = append(fragNotes, NewFragNote(note))
			}
		case database.Book:
			book := item.val.(database.Book)

			if book.Deleted {
				fragExpungedBooks = append(fragExpungedBooks, book.UUID)
			} else {
				fragBooks = append(fragBooks, NewFragBook(book))
			}
		default:
			return types.SyncFragment{}, fmt.Errorf("unknown internal item type %s", v)
		}
	}

	ret := types.SyncFragment{
		FragMaxUSN:    fragMaxUSN,
		UserMaxUSN:    userMaxUSN,
		CurrentTime:   s.app.Clock.Now().Unix(),
		Notes:         fragNotes,
		Books:         fragBooks,
		ExpungedNotes: fragExpungedNotes,
		ExpungedBooks: fragExpungedBooks,
	}

	return ret, nil
}

func parseGetSyncFragmentQuery(q url.Values) (afterUSN, limit int, err error) {
	afterUSNStr := q.Get("after_usn")
	limitStr := q.Get("limit")

	if len(afterUSNStr) > 0 {
		afterUSN, err = strconv.Atoi(afterUSNStr)

		if err != nil {
			err = fmt.Errorf("invalid after_usn: %w", err)
			return
		}
	} else {
		afterUSN = 0
	}

	if len(limitStr) > 0 {
		l, e := strconv.Atoi(limitStr)

		if e != nil {
			err = fmt.Errorf("invalid limit: %w", e)
			return
		}

		if l > 100 {
			err = &queryParamError{
				key:     "limit",
				value:   limitStr,
				message: "maximum value is 100",
			}
			return
		}

		limit = l
	} else {
		limit = 100
	}

	return
}

// GetSyncFragment responds with a sync fragment
func (s *Sync) GetSyncFragment(w http.ResponseWriter, r *http.Request) {
	user := context.User(r.Context())
	if user == nil {
		middleware.DoError(w, "No authenticated user found", nil, http.StatusInternalServerError)
		return
	}

	afterUSN, limit, err := parseGetSyncFragmentQuery(r.URL.Query())
	if err != nil {
		middleware.DoError(w, "parsing query params", err, http.StatusInternalServerError)
		return
	}

	ws, err := s.app.ResolveWorkspace(*user, context.APIToken(r.Context()), r.URL.Query().Get("workspace"))
	if err != nil {
		handleJSONError(w, err, "finding the workspace")
		return
	}

	fragment, err := s.newFragment(ws, afterUSN, limit)
	if err != nil {
		middleware.DoError(w, "getting fragment", err, http.StatusInternalServerError)
		return
	}

	response := types.GetSyncFragmentResp{
		Fragment: fragment,
	}
	respondJSON(w, http.StatusOK, response)
}

// GetSyncState responds with a sync fragment
func (s *Sync) GetSyncState(w http.ResponseWriter, r *http.Request) {
	user := context.User(r.Context())
	if user == nil {
		middleware.DoError(w, "No authenticated user found", nil, http.StatusInternalServerError)
		return
	}

	ws, err := s.app.ResolveWorkspace(*user, context.APIToken(r.Context()), r.URL.Query().Get("workspace"))
	if err != nil {
		handleJSONError(w, err, "finding the workspace")
		return
	}

	response := types.GetSyncStateResp{
		FullSyncBefore: int(ws.FullSyncBefore),
		MaxUSN:         ws.MaxUSN,
		// TODO: exposing server time means we probably shouldn't seed random generator with time?
		CurrentTime: s.app.Clock.Now().Unix(),
		Features:    []string{types.FeatureWorkspaces},
	}

	log.WithFields(log.Fields{
		"user_id":      user.ID,
		"workspace_id": ws.ID,
		"resp":         response,
	}).Info("getting sync state")

	respondJSON(w, http.StatusOK, response)
}
