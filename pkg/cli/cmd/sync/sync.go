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

package sync

import (
	"database/sql"
	"errors"
	"fmt"
	"os"

	"github.com/dnote/dnote/pkg/cli/client"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/migrate"
	"github.com/dnote/dnote/pkg/cli/ui"
	"github.com/dnote/dnote/pkg/cli/upgrade"
	"github.com/dnote/dnote/pkg/fields"
	"github.com/dnote/dnote/pkg/types"
	"github.com/spf13/cobra"
)

const (
	modeInsert = iota
	modeUpdate
)

var example = `
  dnote sync

  * Sync without asking for confirmation
  dnote sync -y`

var isFullSync bool
var apiEndpointFlag string
var yesFlag bool

// NewCmd returns a new sync command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "sync",
		Aliases: []string{"s"},
		Short:   "Sync data with the server",
		Example: example,
		RunE:    newRun(ctx),
	}

	f := cmd.Flags()
	f.BoolVarP(&isFullSync, "full", "f", false, "perform a full sync instead of incrementally syncing only the changed data.")
	f.StringVar(&apiEndpointFlag, "apiEndpoint", "", "API endpoint to connect to (defaults to value in config)")
	f.BoolVarP(&yesFlag, "yes", "y", false, "assume yes to prompts and run without asking for confirmation")

	return cmd
}

func getLastSyncAt(tx *database.DB) (int, error) {
	var ret int

	if err := database.GetSystem(tx, consts.SystemLastSyncAt, &ret); err != nil {
		return ret, fmt.Errorf("querying last sync time: %w", err)
	}

	return ret, nil
}

func getLastMaxUSN(tx *database.DB) (int, error) {
	var ret int

	if err := database.GetSystem(tx, consts.SystemLastMaxUSN, &ret); err != nil {
		return ret, fmt.Errorf("querying last user max_usn: %w", err)
	}

	return ret, nil
}

// syncList is an aggregation of resources represented in the sync fragments
type syncList struct {
	Notes          map[string]types.SyncFragNote
	Books          map[string]types.SyncFragBook
	ExpungedNotes  map[string]bool
	ExpungedBooks  map[string]bool
	MaxUSN         int
	UserMaxUSN     int // Server's actual max USN (for distinguishing empty fragment vs empty server)
	MaxCurrentTime int64
}

func (l syncList) getLength() int {
	return len(l.Notes) + len(l.Books) + len(l.ExpungedNotes) + len(l.ExpungedBooks)
}

// processFragments categorizes items in sync fragments into a sync list.
func processFragments(fragments []types.SyncFragment) (syncList, error) {
	notes := map[string]types.SyncFragNote{}
	books := map[string]types.SyncFragBook{}
	expungedNotes := map[string]bool{}
	expungedBooks := map[string]bool{}
	var maxUSN int
	var userMaxUSN int
	var maxCurrentTime int64

	for _, fragment := range fragments {
		for _, note := range fragment.Notes {
			notes[note.UUID] = note
		}
		for _, book := range fragment.Books {
			books[book.UUID] = book
		}
		for _, uuid := range fragment.ExpungedBooks {
			expungedBooks[uuid] = true
		}
		for _, uuid := range fragment.ExpungedNotes {
			expungedNotes[uuid] = true
		}

		if fragment.FragMaxUSN > maxUSN {
			maxUSN = fragment.FragMaxUSN
		}
		if fragment.UserMaxUSN > userMaxUSN {
			userMaxUSN = fragment.UserMaxUSN
		}
		if fragment.CurrentTime > maxCurrentTime {
			maxCurrentTime = fragment.CurrentTime
		}
	}

	sl := syncList{
		Notes:          notes,
		Books:          books,
		ExpungedNotes:  expungedNotes,
		ExpungedBooks:  expungedBooks,
		MaxUSN:         maxUSN,
		UserMaxUSN:     userMaxUSN,
		MaxCurrentTime: maxCurrentTime,
	}

	return sl, nil
}

// getSyncList gets a list of all sync fragments after the specified usn
// and aggregates them into a syncList data structure
func getSyncList(ctx context.DnoteCtx, afterUSN int) (syncList, error) {
	fragments, err := getSyncFragments(ctx, afterUSN)
	if err != nil {
		return syncList{}, fmt.Errorf("getting sync fragments: %w", err)
	}

	ret, err := processFragments(fragments)
	if err != nil {
		return syncList{}, fmt.Errorf("making sync list: %w", err)
	}

	return ret, nil
}

// getSyncFragments repeatedly gets all sync fragments after the specified usn until there is no more new data
// remaining and returns the buffered list
func getSyncFragments(ctx context.DnoteCtx, afterUSN int) ([]types.SyncFragment, error) {
	var buf []types.SyncFragment

	nextAfterUSN := afterUSN

	for {
		resp, err := client.GetSyncFragment(ctx, nextAfterUSN)
		if err != nil {
			return buf, fmt.Errorf("getting sync fragment: %w", err)
		}

		frag := resp.Fragment
		buf = append(buf, frag)

		nextAfterUSN = frag.FragMaxUSN

		// if there is no more data, break
		if nextAfterUSN == 0 {
			break
		}
	}

	log.Debug("received sync fragments: %+v\n", redactSyncFragments(buf))

	return buf, nil
}

// redactSyncFragments returns a deep copy of sync fragments with sensitive fields (note body, book label) removed for safe logging
func redactSyncFragments(fragments []types.SyncFragment) []types.SyncFragment {
	redacted := make([]types.SyncFragment, len(fragments))
	for i, frag := range fragments {
		// Create new notes with redacted bodies
		notes := make([]types.SyncFragNote, len(frag.Notes))
		for j, note := range frag.Notes {
			notes[j] = types.SyncFragNote{
				UUID:      note.UUID,
				BookUUID:  note.BookUUID,
				USN:       note.USN,
				CreatedAt: note.CreatedAt,
				UpdatedAt: note.UpdatedAt,
				AddedOn:   note.AddedOn,
				EditedOn:  note.EditedOn,
				Body: func() string {
					if note.Body != "" {
						return "<redacted>"
					}
					return ""
				}(),
				Deleted: note.Deleted,
			}
		}

		// Create new books with redacted labels
		books := make([]types.SyncFragBook, len(frag.Books))
		for j, book := range frag.Books {
			books[j] = types.SyncFragBook{
				UUID:      book.UUID,
				USN:       book.USN,
				CreatedAt: book.CreatedAt,
				UpdatedAt: book.UpdatedAt,
				AddedOn:   book.AddedOn,
				Label: func() string {
					if book.Label != "" {
						return "<redacted>"
					}
					return ""
				}(),
				Deleted: book.Deleted,
			}
		}

		redacted[i] = types.SyncFragment{
			FragMaxUSN:    frag.FragMaxUSN,
			UserMaxUSN:    frag.UserMaxUSN,
			CurrentTime:   frag.CurrentTime,
			Notes:         notes,
			Books:         books,
			ExpungedNotes: frag.ExpungedNotes,
			ExpungedBooks: frag.ExpungedBooks,
		}
	}
	return redacted
}

// resolveLabel resolves a book label conflict by repeatedly appending an increasing integer
// to the label until it finds a unique label. It returns the first non-conflicting label.
func resolveLabel(tx *database.DB, label string) (string, error) {
	var ret string

	for i := 2; ; i++ {
		ret = fmt.Sprintf("%s_%d", label, i)

		var cnt int
		if err := tx.QueryRow("SELECT count(*) FROM books WHERE label = ?", ret).Scan(&cnt); err != nil {
			return "", fmt.Errorf("checking availability of label %s: %w", ret, err)
		}

		if cnt == 0 {
			break
		}
	}

	return ret, nil
}

// mergeBook inserts or updates the given book in the local database.
// If a book with a duplicate label exists locally, it renames the duplicate by appending a number.
func mergeBook(tx *database.DB, b types.SyncFragBook, mode int) error {
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM books WHERE label = ?", b.Label).Scan(&count); err != nil {
		return fmt.Errorf("checking for books with a duplicate label %s: %w", b.Label, err)
	}

	// if duplicate exists locally, rename it and mark it dirty
	if count > 0 {
		newLabel, err := resolveLabel(tx, b.Label)
		if err != nil {
			return fmt.Errorf("getting a new book label for conflict resolution: %w", err)
		}

		if _, err := tx.Exec("UPDATE books SET label = ?, dirty = ? WHERE label = ? AND uuid != ?", newLabel, true, b.Label, b.UUID); err != nil {
			return fmt.Errorf("resolving duplicate book label: %w", err)
		}
	}

	if mode == modeInsert {
		book := database.NewBook(b.UUID, b.Label, b.USN, false, false)
		if err := book.Insert(tx); err != nil {
			return fmt.Errorf("inserting note with uuid %s: %w", b.UUID, err)
		}
	} else if mode == modeUpdate {
		// The state from the server overwrites the local state. In other words, the server change always wins.
		if _, err := tx.Exec("UPDATE books SET usn = ?, uuid = ?, label = ?, deleted = ? WHERE uuid = ?",
			b.USN, b.UUID, b.Label, b.Deleted, b.UUID); err != nil {
			return fmt.Errorf("updating local book %s: %w", b.UUID, err)
		}
	}

	return nil
}

func stepSyncBook(tx *database.DB, b types.SyncFragBook) error {
	var localUSN int
	var dirty bool
	err := tx.QueryRow("SELECT usn, dirty FROM books WHERE uuid = ?", b.UUID).Scan(&localUSN, &dirty)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("getting local book %s: %w", b.UUID, err)
	}

	// if book exists in the server and does not exist in the client
	if err == sql.ErrNoRows {
		if e := mergeBook(tx, b, modeInsert); e != nil {
			return fmt.Errorf("resolving book: %w", e)
		}

		return nil
	}

	if e := mergeBook(tx, b, modeUpdate); e != nil {
		return fmt.Errorf("resolving book: %w", e)
	}

	return nil
}

func mergeNote(tx *database.DB, serverNote types.SyncFragNote, localNote database.Note) error {
	var bookDeleted bool
	err := tx.QueryRow("SELECT deleted FROM books WHERE uuid = ?", localNote.BookUUID).Scan(&bookDeleted)
	if err != nil {
		return fmt.Errorf("checking if local book %s is deleted: %w", localNote.BookUUID, err)
	}

	// if the book is deleted, noop
	if bookDeleted {
		return nil
	}

	// if the local copy is deleted, and it was edited on the server, override with server values and mark it not dirty.
	if localNote.Deleted {
		f := orEmptyFields(localNote.Fields)
		synced := orEmptyFields(localNote.SyncedFields)
		if serverNote.Fields != nil {
			f = serverNote.Fields.String()
			synced = f
		}

		if _, err := tx.Exec("UPDATE notes SET usn = ?, book_uuid = ?, body = ?, edited_on = ?, deleted = ?, dirty = ?, fields = ?, synced_fields = ? WHERE uuid = ?",
			serverNote.USN, serverNote.BookUUID, serverNote.Body, serverNote.EditedOn, serverNote.Deleted, false, f, synced, serverNote.UUID); err != nil {
			return fmt.Errorf("updating local note %s: %w", serverNote.UUID, err)
		}

		return nil
	}

	mr, err := mergeNoteFields(tx, localNote, serverNote)
	if err != nil {
		return fmt.Errorf("reporting note conflict for note %s: %w", localNote.UUID, err)
	}

	fm, err := mergeServerFields(localNote, serverNote.Fields)
	if err != nil {
		return fmt.Errorf("merging the fields of note %s: %w", localNote.UUID, err)
	}

	body := mr.body
	dirty := localNote.Dirty
	if len(fm.conflicts) > 0 {
		// The report changes the body, which must then be sent.
		body = reportFieldsConflict(body, fm.conflicts)
		dirty = true
	}

	if _, err := tx.Exec("UPDATE notes SET usn = ?, book_uuid = ?, body = ?, edited_on = ?, deleted = ?, dirty = ?, fields = ?, synced_fields = ? WHERE uuid = ?",
		serverNote.USN, mr.bookUUID, body, mr.editedOn, serverNote.Deleted, dirty, fm.fields, fm.synced, serverNote.UUID); err != nil {
		return fmt.Errorf("updating local note %s: %w", serverNote.UUID, err)
	}

	return nil
}

// getLocalNote returns the local copy of a note, with the columns that sync
// merges.
func getLocalNote(tx *database.DB, uuid string) (database.Note, error) {
	localNote := database.Note{UUID: uuid}
	err := tx.QueryRow("SELECT body, usn, book_uuid, dirty, deleted, fields, synced_fields FROM notes WHERE uuid = ?", uuid).
		Scan(&localNote.Body, &localNote.USN, &localNote.BookUUID, &localNote.Dirty, &localNote.Deleted, &localNote.Fields, &localNote.SyncedFields)

	return localNote, err
}

// newNoteFromServer returns a local copy of a note that only the server has.
func newNoteFromServer(n types.SyncFragNote) database.Note {
	note := database.NewNote(n.UUID, n.BookUUID, n.Body, n.AddedOn, n.EditedOn, n.USN, n.Deleted, false)
	if n.Fields != nil {
		note.Fields = n.Fields.String()
		note.SyncedFields = note.Fields
	}

	return note
}

func stepSyncNote(tx *database.DB, n types.SyncFragNote) error {
	localNote, err := getLocalNote(tx, n.UUID)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("getting local note %s: %w", n.UUID, err)
	}

	// if note exists in the server and does not exist in the client, insert the note.
	if err == sql.ErrNoRows {
		note := newNoteFromServer(n)

		if err := note.Insert(tx); err != nil {
			return fmt.Errorf("inserting note with uuid %s: %w", n.UUID, err)
		}
	} else {
		if err := mergeNote(tx, n, localNote); err != nil {
			return fmt.Errorf("merging local note: %w", err)
		}
	}

	return nil
}

func fullSyncNote(tx *database.DB, n types.SyncFragNote) error {
	localNote, err := getLocalNote(tx, n.UUID)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("getting local note %s: %w", n.UUID, err)
	}

	// if note exists in the server and does not exist in the client, insert the note.
	if err == sql.ErrNoRows {
		note := newNoteFromServer(n)

		if err := note.Insert(tx); err != nil {
			return fmt.Errorf("inserting note with uuid %s: %w", n.UUID, err)
		}
	} else if n.USN > localNote.USN {
		if err := mergeNote(tx, n, localNote); err != nil {
			return fmt.Errorf("merging local note: %w", err)
		}
	}

	return nil
}

func syncDeleteNote(tx *database.DB, noteUUID string) error {
	var localUSN int
	var dirty bool
	// A note with field changes the server doesn't have counts as dirty, so
	// that they are kept like unsent body changes.
	err := tx.QueryRow("SELECT usn, dirty OR fields != synced_fields FROM notes WHERE uuid = ?", noteUUID).Scan(&localUSN, &dirty)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("getting local note %s: %w", noteUUID, err)
	}

	// if note does not exist on client, noop
	if err == sql.ErrNoRows {
		return nil
	}

	// if local copy is not dirty, delete
	if !dirty {
		_, err = tx.Exec("DELETE FROM notes WHERE uuid = ?", noteUUID)
		if err != nil {
			return fmt.Errorf("deleting local note %s: %w", noteUUID, err)
		}
	}

	return nil
}

// checkNotesPristine checks that none of the notes in the given book are dirty
func checkNotesPristine(tx *database.DB, bookUUID string) (bool, error) {
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM notes WHERE book_uuid = ? AND dirty = ?", bookUUID, true).Scan(&count); err != nil {
		return false, fmt.Errorf("counting notes that are dirty in book %s: %w", bookUUID, err)
	}

	if count > 0 {
		return false, nil
	}

	return true, nil
}

func syncDeleteBook(tx *database.DB, bookUUID string) error {
	var localUSN int
	var dirty bool
	err := tx.QueryRow("SELECT usn, dirty FROM books WHERE uuid = ?", bookUUID).Scan(&localUSN, &dirty)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("getting local book %s: %w", bookUUID, err)
	}

	// if book does not exist on client, noop
	if err == sql.ErrNoRows {
		return nil
	}

	// if local copy is dirty, noop. it will be uploaded to the server later
	if dirty {
		return nil
	}

	ok, err := checkNotesPristine(tx, bookUUID)
	if err != nil {
		return fmt.Errorf("checking if any notes are dirty in book: %w", err)
	}
	// if the local book is not pristine, do not delete but mark it as dirty
	// so that it can be uploaded to the server later and become un-deleted
	if !ok {
		_, err = tx.Exec("UPDATE books SET dirty = ? WHERE uuid = ?", true, bookUUID)
		if err != nil {
			return fmt.Errorf("marking a book dirty with uuid %s: %w", bookUUID, err)
		}

		return nil
	}

	_, err = tx.Exec("DELETE FROM notes WHERE book_uuid = ?", bookUUID)
	if err != nil {
		return fmt.Errorf("deleting local notes of the book %s: %w", bookUUID, err)
	}

	_, err = tx.Exec("DELETE FROM books WHERE uuid = ?", bookUUID)
	if err != nil {
		return fmt.Errorf("deleting local book %s: %w", bookUUID, err)
	}

	return nil
}

func fullSyncBook(tx *database.DB, b types.SyncFragBook) error {
	var localUSN int
	var dirty bool
	err := tx.QueryRow("SELECT usn, dirty FROM books WHERE uuid = ?", b.UUID).Scan(&localUSN, &dirty)
	if err != nil && err != sql.ErrNoRows {
		return fmt.Errorf("getting local book %s: %w", b.UUID, err)
	}

	// if book exists in the server and does not exist in the client
	if err == sql.ErrNoRows {
		if e := mergeBook(tx, b, modeInsert); e != nil {
			return fmt.Errorf("resolving book: %w", e)
		}
	} else if b.USN > localUSN {
		if e := mergeBook(tx, b, modeUpdate); e != nil {
			return fmt.Errorf("resolving book: %w", e)
		}
	}

	return nil
}

// checkNoteInList checks if the given syncList contains the note with the given uuid
func checkNoteInList(uuid string, list *syncList) bool {
	if _, ok := list.Notes[uuid]; ok {
		return true
	}

	if _, ok := list.ExpungedNotes[uuid]; ok {
		return true
	}

	return false
}

// checkBookInList checks if the given syncList contains the book with the given uuid
func checkBookInList(uuid string, list *syncList) bool {
	if _, ok := list.Books[uuid]; ok {
		return true
	}

	if _, ok := list.ExpungedBooks[uuid]; ok {
		return true
	}

	return false
}

// cleanLocalNotes deletes from the local database any notes that are in invalid state
// judging by the full list of resources in the server. Concretely, the only acceptable
// situation in which a local note is not present in the server is if it is new and has not been
// uploaded (i.e. dirty and usn is 0). Otherwise, it is a result of some kind of error and should be cleaned.
func cleanLocalNotes(tx *database.DB, fullList *syncList) error {
	rows, err := tx.Query("SELECT uuid, usn, dirty FROM notes")
	if err != nil {
		return fmt.Errorf("getting local notes: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var note database.Note
		if err := rows.Scan(&note.UUID, &note.USN, &note.Dirty); err != nil {
			return fmt.Errorf("scanning a row for local note: %w", err)
		}

		ok := checkNoteInList(note.UUID, fullList)
		if !ok && (!note.Dirty || note.USN != 0) {
			err = note.Expunge(tx)
			if err != nil {
				return fmt.Errorf("expunging a note: %w", err)
			}
		}
	}

	return nil
}

// cleanLocalBooks deletes from the local database any books that are in invalid state
func cleanLocalBooks(tx *database.DB, fullList *syncList) error {
	rows, err := tx.Query("SELECT uuid, usn, dirty FROM books")
	if err != nil {
		return fmt.Errorf("getting local books: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var book database.Book
		if err := rows.Scan(&book.UUID, &book.USN, &book.Dirty); err != nil {
			return fmt.Errorf("scanning a row for local book: %w", err)
		}

		ok := checkBookInList(book.UUID, fullList)
		if !ok && (!book.Dirty || book.USN != 0) {
			err = book.Expunge(tx)
			if err != nil {
				return fmt.Errorf("expunging a book: %w", err)
			}
		}
	}

	return nil
}

func fullSync(ctx context.DnoteCtx, tx *database.DB) error {
	log.Debug("performing a full sync\n")
	log.Info("resolving delta.")

	log.DebugNewline()

	list, err := getSyncList(ctx, 0)
	if err != nil {
		return fmt.Errorf("getting sync list: %w", err)
	}

	fmt.Fprintf(os.Stderr, " (total %d).", list.getLength())

	log.DebugNewline()

	// clean resources that are in erroneous states
	if err := cleanLocalNotes(tx, &list); err != nil {
		return fmt.Errorf("cleaning up local notes: %w", err)
	}
	if err := cleanLocalBooks(tx, &list); err != nil {
		return fmt.Errorf("cleaning up local books: %w", err)
	}

	for _, note := range list.Notes {
		if err := fullSyncNote(tx, note); err != nil {
			return fmt.Errorf("merging note: %w", err)
		}
	}
	for _, book := range list.Books {
		if err := fullSyncBook(tx, book); err != nil {
			return fmt.Errorf("merging book: %w", err)
		}
	}

	for noteUUID := range list.ExpungedNotes {
		if err := syncDeleteNote(tx, noteUUID); err != nil {
			return fmt.Errorf("deleting note: %w", err)
		}
	}
	for bookUUID := range list.ExpungedBooks {
		if err := syncDeleteBook(tx, bookUUID); err != nil {
			return fmt.Errorf("deleting book: %w", err)
		}
	}

	err = saveSyncState(tx, list.MaxCurrentTime, list.MaxUSN, list.UserMaxUSN)
	if err != nil {
		return fmt.Errorf("saving sync state: %w", err)
	}

	fmt.Fprintln(os.Stderr, " done.")

	return nil
}

func stepSync(ctx context.DnoteCtx, tx *database.DB, afterUSN int) error {
	log.Debug("performing a step sync\n")

	log.Info("resolving delta.")

	log.DebugNewline()

	list, err := getSyncList(ctx, afterUSN)
	if err != nil {
		return fmt.Errorf("getting sync list: %w", err)
	}

	fmt.Fprintf(os.Stderr, " (total %d).", list.getLength())

	for _, note := range list.Notes {
		if err := stepSyncNote(tx, note); err != nil {
			return fmt.Errorf("merging note: %w", err)
		}
	}
	for _, book := range list.Books {
		if err := stepSyncBook(tx, book); err != nil {
			return fmt.Errorf("merging book: %w", err)
		}
	}

	for noteUUID := range list.ExpungedNotes {
		if err := syncDeleteNote(tx, noteUUID); err != nil {
			return fmt.Errorf("deleting note: %w", err)
		}
	}
	for bookUUID := range list.ExpungedBooks {
		if err := syncDeleteBook(tx, bookUUID); err != nil {
			return fmt.Errorf("deleting book: %w", err)
		}
	}

	err = saveSyncState(tx, list.MaxCurrentTime, list.MaxUSN, list.UserMaxUSN)
	if err != nil {
		return fmt.Errorf("saving sync state: %w", err)
	}

	fmt.Fprintln(os.Stderr, " done.")

	return nil
}

// isConflictError checks if an error is a 409 Conflict error from the server
func isConflictError(err error) bool {
	if err == nil {
		return false
	}

	if httpErr, ok := errors.AsType[*client.HTTPError](err); ok {
		return httpErr.IsConflict()
	}

	return false
}

func sendBooks(ctx context.DnoteCtx, tx *database.DB) (bool, error) {
	isBehind := false

	rows, err := tx.Query("SELECT uuid, label, usn, deleted FROM books WHERE dirty")
	if err != nil {
		return isBehind, fmt.Errorf("getting syncable books: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var book database.Book

		if err = rows.Scan(&book.UUID, &book.Label, &book.USN, &book.Deleted); err != nil {
			return isBehind, fmt.Errorf("scanning a syncable book: %w", err)
		}

		log.Debug("sending book %s\n", book.UUID)

		var respUSN int

		// if new, create it in the server, or else, update.
		if book.USN == 0 {
			if book.Deleted {
				err = book.Expunge(tx)
				if err != nil {
					return isBehind, fmt.Errorf("expunging a book locally: %w", err)
				}

				continue
			} else {
				resp, err := client.CreateBook(ctx, book.Label)
				if err != nil {
					log.Debug("error creating book (will retry after stepSync): %v\n", err)
					isBehind = true
					continue
				}

				_, err = tx.Exec("UPDATE notes SET book_uuid = ? WHERE book_uuid = ?", resp.Book.UUID, book.UUID)
				if err != nil {
					return isBehind, fmt.Errorf("updating book_uuids of notes: %w", err)
				}

				book.Dirty = false
				book.USN = resp.Book.USN
				err = book.Update(tx)
				if err != nil {
					return isBehind, fmt.Errorf("marking book dirty: %w", err)
				}

				err = book.UpdateUUID(tx, resp.Book.UUID)
				if err != nil {
					return isBehind, fmt.Errorf("updating book uuid: %w", err)
				}

				respUSN = resp.Book.USN
			}
		} else {
			if book.Deleted {
				resp, err := client.DeleteBook(ctx, book.UUID)
				if err != nil {
					return isBehind, fmt.Errorf("deleting a book: %w", err)
				}

				err = book.Expunge(tx)
				if err != nil {
					return isBehind, fmt.Errorf("expunging a book locally: %w", err)
				}

				respUSN = resp.Book.USN
			} else {
				resp, err := client.UpdateBook(ctx, book.Label, book.UUID)
				if err != nil {
					return isBehind, fmt.Errorf("updating a book: %w", err)
				}

				book.Dirty = false
				book.USN = resp.Book.USN
				err = book.Update(tx)
				if err != nil {
					return isBehind, fmt.Errorf("marking book dirty: %w", err)
				}

				respUSN = resp.Book.USN
			}
		}

		lastMaxUSN, err := getLastMaxUSN(tx)
		if err != nil {
			return isBehind, fmt.Errorf("getting last max usn: %w", err)
		}

		log.Debug("sent book %s. response USN %d. last max usn: %d\n", book.UUID, respUSN, lastMaxUSN)

		if respUSN == lastMaxUSN+1 {
			err = updateLastMaxUSN(tx, lastMaxUSN+1)
			if err != nil {
				return isBehind, fmt.Errorf("updating last max usn: %w", err)
			}
		} else {
			isBehind = true
		}
	}

	return isBehind, nil
}

type orphanedNote struct {
	rowID              int
	noteUUID, bookUUID string
}

// findOrphanedNotes returns a list of all orphaned notes
func findOrphanedNotes(db *database.DB) (int, []orphanedNote, error) {
	var orphanCount int
	err := db.QueryRow(`
		SELECT COUNT(*) FROM notes n
		WHERE NOT EXISTS (
			SELECT 1 FROM books b
			WHERE b.uuid = n.book_uuid
			AND NOT b.deleted
		)
	`).Scan(&orphanCount)
	if err != nil {
		return 0, nil, err
	}

	if orphanCount == 0 {
		return 0, nil, nil
	}

	rows, err := db.Query(`
		SELECT n.rowid, n.uuid, n.book_uuid
		FROM notes n
		WHERE NOT EXISTS (
			SELECT 1 FROM books b
			WHERE b.uuid = n.book_uuid
			AND NOT b.deleted
		)
	`)
	if err != nil {
		return orphanCount, nil, err
	}
	defer rows.Close()

	var orphans []orphanedNote
	for rows.Next() {
		var o orphanedNote
		if err := rows.Scan(&o.rowID, &o.noteUUID, &o.bookUUID); err != nil {
			continue
		}
		orphans = append(orphans, o)
	}

	return orphanCount, orphans, nil
}

func warnOrphanedNotes(tx *database.DB) {
	count, orphans, err := findOrphanedNotes(tx)
	if err != nil {
		log.Debug("error checking orphaned notes: %v\n", err)
		return
	}

	if count == 0 {
		return
	}

	log.Debug("Found %d orphaned notes (book doesn't exist locally):\n", count)
	for _, o := range orphans {
		log.Debug("note %s (book %s)\n", o.noteUUID, o.bookUUID)
	}
}

// unsentChangesError returns the error for changes that are still dirty after a sync, or nil
// when everything was sent. Orphaned notes are reported on their own, because the server
// rejects them on every retry until they are moved to a book.
func unsentChangesError(unsent, orphaned int) error {
	if orphaned > 0 {
		msg := fmt.Sprintf("%d of the notes could not be sent because their book does not exist; move them to a book with 'dnote edit <id> -b <book>'", orphaned)
		if other := unsent - orphaned; other > 0 {
			msg += fmt.Sprintf(". Other unsent changes will be retried on the next sync: %d", other)
		}
		return errors.New(msg)
	}
	if unsent > 0 {
		return fmt.Errorf("%d of the changes could not be sent and will be retried on the next sync; run with DNOTE_DEBUG=1 to see why", unsent)
	}
	return nil
}

// checkPostSyncIntegrity checks for data integrity issues after sync and warns the user
func checkPostSyncIntegrity(db *database.DB) {
	count, orphans, err := findOrphanedNotes(db)
	if err != nil {
		log.Debug("error checking orphaned notes: %v\n", err)
		return
	}

	if count == 0 {
		return
	}

	log.Warnf("Found %d orphaned notes (referencing non-existent or deleted books):\n", count)
	for _, o := range orphans {
		log.Plainf("  - note %d, %s (missing book: %s)\n", o.rowID, o.noteUUID, o.bookUUID)
	}
}

// sendNotes sends the notes that have changes the server doesn't have.
// hasFields is whether the server supports note fields: without it, fields
// are not sent and notes with only field changes are skipped.
func sendNotes(ctx context.DnoteCtx, tx *database.DB, hasFields bool) (bool, error) {
	isBehind := false

	warnOrphanedNotes(tx)

	rows, err := tx.Query("SELECT uuid, book_uuid, body, deleted, usn, added_on, dirty, fields, synced_fields FROM notes WHERE dirty OR (? AND fields != synced_fields)", hasFields)
	if err != nil {
		return isBehind, fmt.Errorf("getting syncable notes: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var note database.Note

		if err = rows.Scan(&note.UUID, &note.BookUUID, &note.Body, &note.Deleted, &note.USN, &note.AddedOn, &note.Dirty, &note.Fields, &note.SyncedFields); err != nil {
			return isBehind, fmt.Errorf("scanning a syncable note: %w", err)
		}

		var sendFields fields.Fields
		var patch fields.Patch
		if hasFields {
			sendFields, patch, err = fieldsToSend(note)
			if err != nil {
				return isBehind, err
			}
		}

		log.Debug("sending note %s (book: %s)\n", note.UUID, note.BookUUID)

		var respUSN int

		// if new, create it in the server, or else, update.
		if note.USN == 0 {
			if note.Deleted {
				// if a note was added and deleted locally, simply expunge
				err = note.Expunge(tx)
				if err != nil {
					return isBehind, fmt.Errorf("expunging a note locally: %w", err)
				}

				continue
			} else {
				resp, err := client.CreateNote(ctx, note.BookUUID, note.Body, sendFields)
				if err != nil {
					log.Debug("failed to create note %s (book: %s): %v\n", note.UUID, note.BookUUID, err)
					isBehind = true
					continue
				}

				note.Dirty = false
				note.USN = resp.Result.USN
				err = note.Update(tx)
				if err != nil {
					return isBehind, fmt.Errorf("marking note dirty: %w", err)
				}

				err = note.UpdateUUID(tx, resp.Result.UUID)
				if err != nil {
					return isBehind, fmt.Errorf("updating note uuid: %w", err)
				}

				if hasFields {
					if err := saveSentFields(tx, note.UUID, sendFields, resp.Result.Fields); err != nil {
						return isBehind, err
					}
				}

				respUSN = resp.Result.USN
			}
		} else {
			if note.Deleted {
				resp, err := client.DeleteNote(ctx, note.UUID)
				if err != nil {
					return isBehind, fmt.Errorf("deleting a note: %w", err)
				}

				err = note.Expunge(tx)
				if err != nil {
					return isBehind, fmt.Errorf("expunging a note locally: %w", err)
				}

				respUSN = resp.Result.USN
			} else if note.Dirty {
				resp, err := client.UpdateNote(ctx, note.UUID, &note.BookUUID, &note.Body, patch)
				if err != nil {
					return isBehind, fmt.Errorf("updating a note: %w", err)
				}

				note.Dirty = false
				note.USN = resp.Result.USN
				err = note.Update(tx)
				if err != nil {
					return isBehind, fmt.Errorf("marking note dirty: %w", err)
				}

				if hasFields {
					if err := saveSentFields(tx, note.UUID, sendFields, resp.Result.Fields); err != nil {
						return isBehind, err
					}
				}

				respUSN = resp.Result.USN
			} else if patch.IsEmpty() {
				// The fields differ from the synced ones only in how they
				// are written: nothing to send.
				if err := saveSentFields(tx, note.UUID, sendFields, nil); err != nil {
					return isBehind, err
				}

				continue
			} else {
				// Only the fields changed: send only them, so that the body
				// and book on the server are left alone.
				resp, err := client.UpdateNote(ctx, note.UUID, nil, nil, patch)
				if err != nil {
					return isBehind, fmt.Errorf("updating the fields of a note: %w", err)
				}

				if _, err := tx.Exec("UPDATE notes SET usn = ? WHERE uuid = ?", resp.Result.USN, note.UUID); err != nil {
					return isBehind, fmt.Errorf("updating the usn of note %s: %w", note.UUID, err)
				}

				if err := saveSentFields(tx, note.UUID, sendFields, resp.Result.Fields); err != nil {
					return isBehind, err
				}

				respUSN = resp.Result.USN
			}
		}

		lastMaxUSN, err := getLastMaxUSN(tx)
		if err != nil {
			return isBehind, fmt.Errorf("getting last max usn: %w", err)
		}

		log.Debug("sent note %s. response USN %d. last max usn: %d\n", note.UUID, respUSN, lastMaxUSN)

		if respUSN == lastMaxUSN+1 {
			err = updateLastMaxUSN(tx, lastMaxUSN+1)
			if err != nil {
				return isBehind, fmt.Errorf("updating last max usn: %w", err)
			}
		} else {
			isBehind = true
		}
	}

	return isBehind, nil
}

// sendChanges sends local changes to the server. hasFields is whether the
// server supports note fields.
func sendChanges(ctx context.DnoteCtx, tx *database.DB, hasFields bool) (bool, error) {
	log.Info("sending changes.")

	var delta int
	err := tx.QueryRow("SELECT (SELECT count(*) FROM notes WHERE dirty) + (SELECT count(*) FROM books WHERE dirty)").Scan(&delta)

	fmt.Fprintf(os.Stderr, " (total %d).", delta)

	log.DebugNewline()

	behind1, err := sendBooks(ctx, tx)
	if err != nil {
		return behind1, fmt.Errorf("sending books: %w", err)
	}

	behind2, err := sendNotes(ctx, tx, hasFields)
	if err != nil {
		return behind2, fmt.Errorf("sending notes: %w", err)
	}

	fmt.Fprintln(os.Stderr, " done.")

	isBehind := behind1 || behind2

	return isBehind, nil
}

func updateLastMaxUSN(tx *database.DB, val int) error {
	if err := database.UpdateSystem(tx, consts.SystemLastMaxUSN, val); err != nil {
		return fmt.Errorf("updating %s: %w", consts.SystemLastMaxUSN, err)
	}

	return nil
}

func updateLastSyncAt(tx *database.DB, val int64) error {
	if err := database.UpdateSystem(tx, consts.SystemLastSyncAt, val); err != nil {
		return fmt.Errorf("updating %s: %w", consts.SystemLastSyncAt, err)
	}

	return nil
}

func saveSyncState(tx *database.DB, serverTime int64, serverMaxUSN int, userMaxUSN int) error {
	// Handle last_max_usn update based on server state:
	// - If serverMaxUSN > 0: we got data, update to serverMaxUSN
	// - If serverMaxUSN == 0 && userMaxUSN > 0: empty fragment (caught up), preserve existing
	// - If serverMaxUSN == 0 && userMaxUSN == 0: empty server, reset to 0
	if serverMaxUSN > 0 {
		if err := updateLastMaxUSN(tx, serverMaxUSN); err != nil {
			return fmt.Errorf("updating last max usn: %w", err)
		}
	} else if userMaxUSN == 0 {
		// Server is empty, reset to 0
		if err := updateLastMaxUSN(tx, 0); err != nil {
			return fmt.Errorf("updating last max usn: %w", err)
		}
	}
	// else: empty fragment but server has data, preserve existing last_max_usn

	// Always update last_sync_at (we did communicate with server)
	if err := updateLastSyncAt(tx, serverTime); err != nil {
		return fmt.Errorf("updating last sync at: %w", err)
	}

	return nil
}

// prepareEmptyServerSync marks all local books and notes as dirty when syncing to an empty server.
// This is typically used when switching to a new empty server but wanting to upload existing local data.
// Returns true if preparation was done, false otherwise.
func prepareEmptyServerSync(tx *database.DB) error {
	// Mark all books and notes as dirty and reset USN to 0
	if _, err := tx.Exec("UPDATE books SET usn = 0, dirty = 1 WHERE deleted = 0"); err != nil {
		return fmt.Errorf("marking books as dirty: %w", err)
	}
	if _, err := tx.Exec("UPDATE notes SET usn = 0, dirty = 1 WHERE deleted = 0"); err != nil {
		return fmt.Errorf("marking notes as dirty: %w", err)
	}

	// Reset lastMaxUSN to 0 to match the server
	if err := updateLastMaxUSN(tx, 0); err != nil {
		return fmt.Errorf("resetting last max usn: %w", err)
	}

	return nil
}

func newRun(ctx context.DnoteCtx) infra.RunEFunc {
	return func(cmd *cobra.Command, args []string) error {
		// Override APIEndpoint if flag was provided
		if apiEndpointFlag != "" {
			ctx.APIEndpoint = apiEndpointFlag
		}

		if ctx.SessionKey == "" {
			return errors.New("not logged in")
		}

		if err := migrate.Run(ctx, migrate.RemoteSequence, migrate.RemoteMode); err != nil {
			return fmt.Errorf("running remote migrations: %w", err)
		}

		tx, err := ctx.DB.Begin()
		if err != nil {
			return fmt.Errorf("beginning a transaction: %w", err)
		}

		syncState, err := client.GetSyncState(ctx)
		if err != nil {
			return fmt.Errorf("getting the sync state from the server: %w", err)
		}
		lastSyncAt, err := getLastSyncAt(tx)
		if err != nil {
			return fmt.Errorf("getting the last sync time: %w", err)
		}
		lastMaxUSN, err := getLastMaxUSN(tx)
		if err != nil {
			return fmt.Errorf("getting the last max_usn: %w", err)
		}

		log.Debug("lastSyncAt: %d, lastMaxUSN: %d, syncState: %+v\n", lastSyncAt, lastMaxUSN, syncState)

		// Handle a case where server has MaxUSN=0 but local has data (server switch)
		var bookCount, noteCount int
		if err := tx.QueryRow("SELECT count(*) FROM books WHERE deleted = 0").Scan(&bookCount); err != nil {
			return fmt.Errorf("counting local books: %w", err)
		}
		if err := tx.QueryRow("SELECT count(*) FROM notes WHERE deleted = 0").Scan(&noteCount); err != nil {
			return fmt.Errorf("counting local notes: %w", err)
		}

		// If a client has previously synced (lastMaxUSN > 0) but the server was never synced to (MaxUSN = 0),
		// and the client has undeleted books or notes, allow to upload all data to the server.
		// The client might have switched servers or the server might need to be restored for any reasons.
		if syncState.MaxUSN == 0 && lastMaxUSN > 0 && (bookCount > 0 || noteCount > 0) {
			log.Debug("empty server detected: server.MaxUSN=%d, local.MaxUSN=%d, books=%d, notes=%d\n",
				syncState.MaxUSN, lastMaxUSN, bookCount, noteCount)

			log.Warnf("The server is empty but you have local data. Maybe you switched servers?\n")
			log.Debug("server state: MaxUSN = 0 (empty)\n")
			log.Debug("local state: %d books, %d notes (MaxUSN = %d)\n", bookCount, noteCount, lastMaxUSN)

			if !yesFlag {
				confirmed, err := ui.Confirm(fmt.Sprintf("Upload %d books and %d notes to the server?", bookCount, noteCount), false)
				if err == ui.ErrNoAnswer {
					tx.Rollback()
					return errors.New("no answer to the confirmation prompt; pass -y to sync without confirming")
				}
				if err != nil {
					tx.Rollback()
					return fmt.Errorf("getting user confirmation: %w", err)
				}

				if !confirmed {
					tx.Rollback()
					return errors.New("sync cancelled by user")
				}

				fmt.Fprintln(os.Stderr) // Add newline after confirmation.
			}

			if err := prepareEmptyServerSync(tx); err != nil {
				return fmt.Errorf("preparing for empty server sync: %w", err)
			}

			// Re-fetch lastMaxUSN after prepareEmptyServerSync
			lastMaxUSN, err = getLastMaxUSN(tx)
			if err != nil {
				return fmt.Errorf("getting the last max_usn after prepare: %w", err)
			}

			log.Debug("prepared empty server sync: marked %d books and %d notes as dirty\n", bookCount, noteCount)
		}

		// If full sync will be triggered by FullSyncBefore (not manual --full flag),
		// and client has more data than server, prepare local data for upload to avoid orphaning notes.
		// The lastMaxUSN > syncState.MaxUSN check prevents duplicate uploads when switching
		// back to a server that already has our data.
		if !isFullSync && lastSyncAt < syncState.FullSyncBefore && lastMaxUSN > syncState.MaxUSN {
			log.Debug("full sync triggered by FullSyncBefore: preparing local data for upload\n")
			log.Debug("server.FullSyncBefore=%d, local.lastSyncAt=%d, local.MaxUSN=%d, server.MaxUSN=%d, books=%d, notes=%d\n",
				syncState.FullSyncBefore, lastSyncAt, lastMaxUSN, syncState.MaxUSN, bookCount, noteCount)

			if err := prepareEmptyServerSync(tx); err != nil {
				return fmt.Errorf("preparing local data for full sync: %w", err)
			}

			// Re-fetch lastMaxUSN after prepareEmptyServerSync
			lastMaxUSN, err = getLastMaxUSN(tx)
			if err != nil {
				return fmt.Errorf("getting the last max_usn after prepare: %w", err)
			}

			log.Debug("prepared for full sync: marked %d books and %d notes as dirty\n", bookCount, noteCount)
		}

		var syncErr error
		if isFullSync || lastSyncAt < syncState.FullSyncBefore {
			syncErr = fullSync(ctx, tx)
		} else if lastMaxUSN != syncState.MaxUSN {
			syncErr = stepSync(ctx, tx, lastMaxUSN)
		} else {
			// if no need to sync from the server, simply update the last sync timestamp and proceed to send changes
			err = updateLastSyncAt(tx, syncState.CurrentTime)
			if err != nil {
				return fmt.Errorf("updating last sync at: %w", err)
			}
		}
		if syncErr != nil {
			tx.Rollback()
			return fmt.Errorf("syncing changes from the server: %w", syncErr)
		}

		hasFields := syncState.HasFeature(types.FeatureFields)

		isBehind, err := sendChanges(ctx, tx, hasFields)
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("sending changes: %w", err)
		}

		// if server state gets ahead of that of client during the sync, do an additional step sync
		if isBehind {
			log.Debug("performing another step sync because client is behind\n")

			updatedLastMaxUSN, err := getLastMaxUSN(tx)
			if err != nil {
				tx.Rollback()
				return fmt.Errorf("getting the new last max_usn: %w", err)
			}

			err = stepSync(ctx, tx, updatedLastMaxUSN)
			if err != nil {
				tx.Rollback()
				return fmt.Errorf("performing the follow-up step sync: %w", err)
			}

			// After syncing server changes (which resolves conflicts), send local changes again
			// This uploads books/notes that were skipped due to 409 conflicts
			_, err = sendChanges(ctx, tx, hasFields)
			if err != nil {
				tx.Rollback()
				return fmt.Errorf("sending changes after conflict resolution: %w", err)
			}
		}

		// Changes that failed to upload stay dirty and are retried on the next sync.
		// Count them inside the transaction, so that changes made by another command
		// after the commit are not reported as unsent.
		var unsent, orphaned int
		if err := tx.QueryRow("SELECT (SELECT count(*) FROM notes WHERE dirty) + (SELECT count(*) FROM books WHERE dirty)").Scan(&unsent); err != nil {
			tx.Rollback()
			return fmt.Errorf("counting unsent changes: %w", err)
		}
		// Field changes count as unsent only for a server that supports them.
		// For other servers they wait, with a warning, and the sync succeeds.
		unsentFields, err := countUnsentFields(tx)
		if err != nil {
			tx.Rollback()
			return err
		}
		if hasFields {
			var notDirty int
			if err := tx.QueryRow("SELECT count(*) FROM notes WHERE NOT dirty AND NOT deleted AND fields != synced_fields").Scan(&notDirty); err != nil {
				tx.Rollback()
				return fmt.Errorf("counting unsent field changes: %w", err)
			}
			unsent += notDirty
		} else if unsentFields > 0 {
			log.Warnf("The server does not support note fields. %d notes have field changes that were not sent. Upgrade the server to sync them.\n", unsentFields)
		}

		if err := tx.QueryRow(`
			SELECT count(*) FROM notes n
			WHERE n.dirty AND NOT n.deleted AND NOT EXISTS (
				SELECT 1 FROM books b WHERE b.uuid = n.book_uuid AND NOT b.deleted
			)`).Scan(&orphaned); err != nil {
			tx.Rollback()
			return fmt.Errorf("counting unsent orphaned notes: %w", err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("committing transaction: %w", err)
		}

		// Keep what was sent, but fail so that scripts can tell a partial sync apart.
		if err := unsentChangesError(unsent, orphaned); err != nil {
			checkPostSyncIntegrity(ctx.DB)
			return err
		}

		log.Success("success\n")

		checkPostSyncIntegrity(ctx.DB)

		if err := upgrade.Check(ctx); err != nil {
			log.Error(fmt.Errorf("automatically checking updates: %w", err).Error())
		}

		return nil
	}
}
