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

package migrate

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/dnote/actions"
	"github.com/dnote/dnote/pkg/cli/client"
	"github.com/dnote/dnote/pkg/cli/config"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/log"
	"gopkg.in/yaml.v2"
)

type migration struct {
	name string
	run  func(ctx context.DnoteCtx, tx *database.DB) error
}

var lm1 = migration{
	name: "upgrade-edit-note-from-v1-to-v3",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		rows, err := tx.Query("SELECT uuid, data FROM actions WHERE type = ? AND schema = ?", "edit_note", 1)
		if err != nil {
			return fmt.Errorf("querying rows: %w", err)
		}
		defer rows.Close()

		f := false

		for rows.Next() {
			var uuid, dat string

			err = rows.Scan(&uuid, &dat)
			if err != nil {
				return fmt.Errorf("scanning a row: %w", err)
			}

			var oldData actions.EditNoteDataV1
			err = json.Unmarshal([]byte(dat), &oldData)
			if err != nil {
				return fmt.Errorf("unmarshalling existing data: %w", err)
			}

			newData := actions.EditNoteDataV3{
				NoteUUID: oldData.NoteUUID,
				Content:  &oldData.Content,
				// With edit_note v1, CLI did not support changing books or public
				BookName: nil,
				Public:   &f,
			}

			b, err := json.Marshal(newData)
			if err != nil {
				return fmt.Errorf("marshalling new data: %w", err)
			}

			_, err = tx.Exec("UPDATE actions SET data = ?, schema = ? WHERE uuid = ?", string(b), 3, uuid)
			if err != nil {
				return fmt.Errorf("updating a row: %w", err)
			}
		}

		return nil
	},
}

var lm2 = migration{
	name: "upgrade-edit-note-from-v2-to-v3",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		rows, err := tx.Query("SELECT uuid, data FROM actions WHERE type = ? AND schema = ?", "edit_note", 2)
		if err != nil {
			return fmt.Errorf("querying rows: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var uuid, dat string

			err = rows.Scan(&uuid, &dat)
			if err != nil {
				return fmt.Errorf("scanning a row: %w", err)
			}

			var oldData actions.EditNoteDataV2
			err = json.Unmarshal([]byte(dat), &oldData)
			if err != nil {
				return fmt.Errorf("unmarshalling existing data: %w", err)
			}

			newData := actions.EditNoteDataV3{
				NoteUUID: oldData.NoteUUID,
				BookName: oldData.ToBook,
				Content:  oldData.Content,
				Public:   oldData.Public,
			}

			b, err := json.Marshal(newData)
			if err != nil {
				return fmt.Errorf("marshalling new data: %w", err)
			}

			_, err = tx.Exec("UPDATE actions SET data = ?, schema = ? WHERE uuid = ?", string(b), 3, uuid)
			if err != nil {
				return fmt.Errorf("updating a row: %w", err)
			}
		}

		return nil
	},
}

var lm3 = migration{
	name: "upgrade-remove-note-from-v1-to-v2",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		rows, err := tx.Query("SELECT uuid, data FROM actions WHERE type = ? AND schema = ?", "remove_note", 1)
		if err != nil {
			return fmt.Errorf("querying rows: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var uuid, dat string

			err = rows.Scan(&uuid, &dat)
			if err != nil {
				return fmt.Errorf("scanning a row: %w", err)
			}

			var oldData actions.RemoveNoteDataV1
			err = json.Unmarshal([]byte(dat), &oldData)
			if err != nil {
				return fmt.Errorf("unmarshalling existing data: %w", err)
			}

			newData := actions.RemoveNoteDataV2{
				NoteUUID: oldData.NoteUUID,
			}

			b, err := json.Marshal(newData)
			if err != nil {
				return fmt.Errorf("marshalling new data: %w", err)
			}

			_, err = tx.Exec("UPDATE actions SET data = ?, schema = ? WHERE uuid = ?", string(b), 2, uuid)
			if err != nil {
				return fmt.Errorf("updating a row: %w", err)
			}
		}

		return nil
	},
}

var lm4 = migration{
	name: "add-dirty-usn-deleted-to-notes-and-books",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		_, err := tx.Exec("ALTER TABLE books ADD COLUMN dirty bool DEFAULT false")
		if err != nil {
			return fmt.Errorf("adding dirty column to books: %w", err)
		}

		_, err = tx.Exec("ALTER TABLE books ADD COLUMN usn int DEFAULT 0 NOT NULL")
		if err != nil {
			return fmt.Errorf("adding usn column to books: %w", err)
		}

		_, err = tx.Exec("ALTER TABLE books ADD COLUMN deleted bool DEFAULT false")
		if err != nil {
			return fmt.Errorf("adding deleted column to books: %w", err)
		}

		_, err = tx.Exec("ALTER TABLE notes ADD COLUMN dirty bool DEFAULT false")
		if err != nil {
			return fmt.Errorf("adding dirty column to notes: %w", err)
		}

		_, err = tx.Exec("ALTER TABLE notes ADD COLUMN usn int DEFAULT 0 NOT NULL")
		if err != nil {
			return fmt.Errorf("adding usn column to notes: %w", err)
		}

		_, err = tx.Exec("ALTER TABLE notes ADD COLUMN deleted bool DEFAULT false")
		if err != nil {
			return fmt.Errorf("adding deleted column to notes: %w", err)
		}

		return nil
	},
}

var lm5 = migration{
	name: "mark-action-targets-dirty",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		rows, err := tx.Query("SELECT uuid, data, type FROM actions")
		if err != nil {
			return fmt.Errorf("querying rows: %w", err)
		}
		defer rows.Close()

		for rows.Next() {
			var uuid, dat, actionType string

			err = rows.Scan(&uuid, &dat, &actionType)
			if err != nil {
				return fmt.Errorf("scanning a row: %w", err)
			}

			// removed notes and removed books cannot be reliably derived retrospectively
			// because books did not use to have uuid. Users will find locally deleted
			// notes and books coming back to existence if they have not synced the change.
			// But there will be no data loss.
			switch actionType {
			case "add_note":
				var data actions.AddNoteDataV2
				err = json.Unmarshal([]byte(dat), &data)
				if err != nil {
					return fmt.Errorf("unmarshalling existing data: %w", err)
				}

				_, err := tx.Exec("UPDATE notes SET dirty = true WHERE uuid = ?", data.NoteUUID)
				if err != nil {
					return fmt.Errorf("markig note dirty '%s': %w", data.NoteUUID, err)
				}
			case "edit_note":
				var data actions.EditNoteDataV3
				err = json.Unmarshal([]byte(dat), &data)
				if err != nil {
					return fmt.Errorf("unmarshalling existing data: %w", err)
				}

				_, err := tx.Exec("UPDATE notes SET dirty = true WHERE uuid = ?", data.NoteUUID)
				if err != nil {
					return fmt.Errorf("markig note dirty '%s': %w", data.NoteUUID, err)
				}
			case "add_book":
				var data actions.AddBookDataV1
				err = json.Unmarshal([]byte(dat), &data)
				if err != nil {
					return fmt.Errorf("unmarshalling existing data: %w", err)
				}

				_, err := tx.Exec("UPDATE books SET dirty = true WHERE label = ?", data.BookName)
				if err != nil {
					return fmt.Errorf("markig note dirty '%s': %w", data.BookName, err)
				}
			}
		}

		return nil
	},
}

var lm6 = migration{
	name: "drop-actions",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		_, err := tx.Exec("DROP TABLE actions;")
		if err != nil {
			return fmt.Errorf("dropping the actions table: %w", err)
		}

		return nil
	},
}

var lm7 = migration{
	name: "resolve-conflicts-with-reserved-book-names",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		migrateBook := func(name string) error {
			var uuid string

			err := tx.QueryRow("SELECT uuid FROM books WHERE label = ?", name).Scan(&uuid)
			if err == sql.ErrNoRows {
				// if not found, noop
				return nil
			} else if err != nil {
				return fmt.Errorf("finding trash book: %w", err)
			}

			for i := 2; ; i++ {
				candidate := fmt.Sprintf("%s (%d)", name, i)

				var count int
				err := tx.QueryRow("SELECT count(*) FROM books WHERE label = ?", candidate).Scan(&count)
				if err != nil {
					return fmt.Errorf("counting candidate: %w", err)
				}

				if count == 0 {
					_, err := tx.Exec("UPDATE books SET label = ?, dirty = ? WHERE uuid = ?", candidate, true, uuid)
					if err != nil {
						return fmt.Errorf("updating book '%s': %w", name, err)
					}

					break
				}
			}

			return nil
		}

		if err := migrateBook("trash"); err != nil {
			return fmt.Errorf("migrating trash book: %w", err)
		}
		if err := migrateBook("conflicts"); err != nil {
			return fmt.Errorf("migrating conflicts book: %w", err)
		}

		return nil
	},
}

var lm8 = migration{
	name: "drop-note-id-and-rename-content-to-body",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		_, err := tx.Exec(`CREATE TABLE notes_tmp
		(
			uuid text NOT NULL,
			book_uuid text NOT NULL,
			body text NOT NULL,
			added_on integer NOT NULL,
			edited_on integer DEFAULT 0,
			public bool DEFAULT false,
			dirty bool DEFAULT false,
			usn int DEFAULT 0 NOT NULL,
			deleted bool DEFAULT false
		);`)
		if err != nil {
			return fmt.Errorf("creating temporary notes table for migration: %w", err)
		}

		_, err = tx.Exec(`INSERT INTO notes_tmp
			SELECT uuid, book_uuid, content, added_on, edited_on, public, dirty, usn, deleted FROM notes;`)
		if err != nil {
			return fmt.Errorf("copying data to new table: %w", err)
		}

		_, err = tx.Exec(`DROP TABLE notes;`)
		if err != nil {
			return fmt.Errorf("dropping the notes table: %w", err)
		}

		_, err = tx.Exec(`ALTER TABLE notes_tmp RENAME to notes;`)
		if err != nil {
			return fmt.Errorf("renaming the temporary notes table: %w", err)
		}

		return nil
	},
}

var lm9 = migration{
	name: "create-fts-index",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		_, err := tx.Exec(`CREATE VIRTUAL TABLE IF NOT EXISTS note_fts USING fts5(content=notes, body, tokenize="porter unicode61 categories 'L* N* Co Ps Pe'");`)
		if err != nil {
			return fmt.Errorf("creating note_fts: %w", err)
		}

		// Create triggers to keep the indices in note_fts in sync with notes
		_, err = tx.Exec(`
			CREATE TRIGGER notes_after_insert AFTER INSERT ON notes BEGIN
				INSERT INTO note_fts(rowid, body) VALUES (new.rowid, new.body);
			END;
			CREATE TRIGGER notes_after_delete AFTER DELETE ON notes BEGIN
				INSERT INTO note_fts(note_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
			END;
			CREATE TRIGGER notes_after_update AFTER UPDATE ON notes BEGIN
				INSERT INTO note_fts(note_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
				INSERT INTO note_fts(rowid, body) VALUES (new.rowid, new.body);
			END;
		`)
		if err != nil {
			return fmt.Errorf("creating triggers for note_fts: %w", err)
		}

		// populate fts indices
		_, err = tx.Exec(`INSERT INTO note_fts (rowid, body)
			SELECT rowid, body FROM notes;`)
		if err != nil {
			return fmt.Errorf("populating note_fts: %w", err)
		}

		return nil
	},
}

var lm10 = migration{
	name: "rename-number-only-book",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		migrateBook := func(label string) error {
			var uuid string

			err := tx.QueryRow("SELECT uuid FROM books WHERE label = ?", label).Scan(&uuid)
			if err != nil {
				return fmt.Errorf("finding uuid: %w", err)
			}

			for i := 1; ; i++ {
				candidate := fmt.Sprintf("%s (%d)", label, i)

				var count int
				err := tx.QueryRow("SELECT count(*) FROM books WHERE label = ?", candidate).Scan(&count)
				if err != nil {
					return fmt.Errorf("counting candidate: %w", err)
				}

				if count == 0 {
					_, err := tx.Exec("UPDATE books SET label = ?, dirty = ? WHERE uuid = ?", candidate, true, uuid)
					if err != nil {
						return fmt.Errorf("updating book '%s': %w", label, err)
					}

					break
				}
			}

			return nil
		}

		rows, err := tx.Query("SELECT label FROM books")
		defer rows.Close()
		if err != nil {
			return fmt.Errorf("getting labels: %w", err)
		}

		var regexNumber = regexp.MustCompile(`^\d+$`)

		for rows.Next() {
			var label string
			err := rows.Scan(&label)
			if err != nil {
				return fmt.Errorf("scannign row: %w", err)
			}

			if regexNumber.MatchString(label) {
				err = migrateBook(label)
				if err != nil {
					return fmt.Errorf("migrating book %s: %w", label, err)
				}
			}
		}

		return nil
	},
}

var lm11 = migration{
	name: "rename-book-labels-with-space",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		processLabel := func(label string) (string, error) {
			sanitized := strings.Replace(label, " ", "_", -1)

			var cnt int
			err := tx.QueryRow("SELECT count(*) FROM books WHERE label = ?", sanitized).Scan(&cnt)
			if err != nil {
				return "", fmt.Errorf("counting ret: %w", err)
			}
			if cnt == 0 {
				return sanitized, nil
			}

			// if there is a collision, resolve by appending number
			var ret string
			for i := 2; ; i++ {
				ret = fmt.Sprintf("%s_%d", sanitized, i)

				var count int
				err := tx.QueryRow("SELECT count(*) FROM books WHERE label = ?", ret).Scan(&count)
				if err != nil {
					return "", fmt.Errorf("counting ret: %w", err)
				}

				if count == 0 {
					break
				}
			}

			return ret, nil
		}

		rows, err := tx.Query("SELECT uuid, label FROM books")
		defer rows.Close()
		if err != nil {
			return fmt.Errorf("getting labels: %w", err)
		}

		for rows.Next() {
			var uuid, label string
			err := rows.Scan(&uuid, &label)
			if err != nil {
				return fmt.Errorf("scanning row: %w", err)
			}

			if strings.Contains(label, " ") {
				processed, err := processLabel(label)
				if err != nil {
					return fmt.Errorf("resolving book name for %s: %w", label, err)
				}

				_, err = tx.Exec("UPDATE books SET label = ?, dirty = ? WHERE uuid = ?", processed, true, uuid)
				if err != nil {
					return fmt.Errorf("updating book '%s': %w", label, err)
				}
			}
		}

		return nil
	},
}

var lm12 = migration{
	name: "add apiEndpoint to the configuration file",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		cf, err := config.Read(ctx)
		if err != nil {
			return fmt.Errorf("reading config: %w", err)
		}

		// The config file is shared by all databases, so leave a configured value alone
		if cf.APIEndpoint != "" {
			return nil
		}
		cf.APIEndpoint = "https://api.getdnote.com"

		err = config.Write(ctx, cf)
		if err != nil {
			return fmt.Errorf("writing config: %w", err)
		}

		return nil
	},
}

var lm13 = migration{
	name: "add enableUpgradeCheck to the configuration file",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		// This runs once per database, but the config file is shared: keep a
		// value that is already there, including false.
		raw, err := os.ReadFile(config.GetPath(ctx))
		if err != nil {
			return fmt.Errorf("reading config file: %w", err)
		}
		var keys map[string]any
		if err := yaml.Unmarshal(raw, &keys); err != nil {
			return fmt.Errorf("unmarshalling config: %w", err)
		}
		if _, ok := keys["enableUpgradeCheck"]; ok {
			return nil
		}

		cf, err := config.Read(ctx)
		if err != nil {
			return fmt.Errorf("reading config: %w", err)
		}

		cf.EnableUpgradeCheck = true

		err = config.Write(ctx, cf)
		if err != nil {
			return fmt.Errorf("writing config: %w", err)
		}

		return nil
	},
}

var lm14 = migration{
	name: "drop-public-from-notes",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		_, err := tx.Exec(`ALTER TABLE notes DROP COLUMN public;`)
		if err != nil {
			return fmt.Errorf("dropping public column from notes: %w", err)
		}

		return nil
	},
}

var lm15 = migration{
	name: "rebuild-fts-with-trigram-index",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		// Recreate note_fts without the Ps/Pe categories, so that brackets
		// separate words instead of being part of them: "(draft)" is indexed
		// as "draft". Also add note_trigram, a trigram index used to match
		// part of a word, such as "book" in "notebook".
		_, err := tx.Exec(`
			DROP TRIGGER IF EXISTS notes_after_insert;
			DROP TRIGGER IF EXISTS notes_after_delete;
			DROP TRIGGER IF EXISTS notes_after_update;
			DROP TABLE IF EXISTS note_fts;
		`)
		if err != nil {
			return fmt.Errorf("dropping note_fts and its triggers: %w", err)
		}

		_, err = tx.Exec(`
			CREATE VIRTUAL TABLE note_fts USING fts5(content=notes, body, tokenize="porter unicode61");
			CREATE VIRTUAL TABLE note_trigram USING fts5(content=notes, body, tokenize="trigram");
		`)
		if err != nil {
			return fmt.Errorf("creating note_fts and note_trigram: %w", err)
		}

		_, err = tx.Exec(`
			CREATE TRIGGER notes_after_insert AFTER INSERT ON notes BEGIN
				INSERT INTO note_fts(rowid, body) VALUES (new.rowid, new.body);
				INSERT INTO note_trigram(rowid, body) VALUES (new.rowid, new.body);
			END;
			CREATE TRIGGER notes_after_delete AFTER DELETE ON notes BEGIN
				INSERT INTO note_fts(note_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
				INSERT INTO note_trigram(note_trigram, rowid, body) VALUES ('delete', old.rowid, old.body);
			END;
			CREATE TRIGGER notes_after_update AFTER UPDATE ON notes BEGIN
				INSERT INTO note_fts(note_fts, rowid, body) VALUES ('delete', old.rowid, old.body);
				INSERT INTO note_trigram(note_trigram, rowid, body) VALUES ('delete', old.rowid, old.body);
				INSERT INTO note_fts(rowid, body) VALUES (new.rowid, new.body);
				INSERT INTO note_trigram(rowid, body) VALUES (new.rowid, new.body);
			END;
		`)
		if err != nil {
			return fmt.Errorf("creating triggers for note_fts and note_trigram: %w", err)
		}

		_, err = tx.Exec(`
			INSERT INTO note_fts(note_fts) VALUES ('rebuild');
			INSERT INTO note_trigram(note_trigram) VALUES ('rebuild');
		`)
		if err != nil {
			return fmt.Errorf("populating note_fts and note_trigram: %w", err)
		}

		return nil
	},
}

var lm16 = migration{
	name: "rename-uuid-book",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		regexUUID := regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

		rows, err := tx.Query("SELECT uuid, label FROM books WHERE deleted = false")
		if err != nil {
			return fmt.Errorf("getting labels: %w", err)
		}

		renames := map[string]string{}
		for rows.Next() {
			var uuid, label string
			if err := rows.Scan(&uuid, &label); err != nil {
				rows.Close()
				return fmt.Errorf("scanning row: %w", err)
			}
			if regexUUID.MatchString(label) {
				renames[uuid] = label
			}
		}
		if err := rows.Close(); err != nil {
			return fmt.Errorf("closing rows: %w", err)
		}

		for uuid, label := range renames {
			for i := 1; ; i++ {
				candidate := fmt.Sprintf("%s_%d", label, i)

				var count int
				if err := tx.QueryRow("SELECT count(*) FROM books WHERE label = ?", candidate).Scan(&count); err != nil {
					return fmt.Errorf("counting candidate: %w", err)
				}
				if count > 0 {
					continue
				}

				if _, err := tx.Exec("UPDATE books SET label = ?, dirty = ? WHERE uuid = ?", candidate, true, uuid); err != nil {
					return fmt.Errorf("updating book '%s': %w", label, err)
				}

				break
			}
		}

		return nil
	},
}

// fieldValuesInsert indexes the fields of the note new into note_field_values.
// Invalid JSON in notes.fields indexes nothing rather than failing the write.
const fieldValuesInsert = `
				INSERT INTO note_field_values(note_rowid, key, value)
					SELECT new.rowid, f.key, f.value
					FROM json_each(CASE WHEN json_valid(new.fields) THEN new.fields ELSE '{}' END) AS f
					WHERE f.type = 'text';
				INSERT INTO note_field_values(note_rowid, key, value)
					SELECT new.rowid, f.key, i.value
					FROM json_each(CASE WHEN json_valid(new.fields) THEN new.fields ELSE '{}' END) AS f, json_each(f.value) AS i
					WHERE f.type = 'array';`

var lm17 = migration{
	name: "add-note-fields",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		// fields is the note's fields as a JSON object, the source of truth.
		// synced_fields is the fields as of the last sync, the base of the
		// three-way merge in sync. Notes whose fields differ from their
		// synced_fields have field changes to send.
		_, err := tx.Exec(`
			ALTER TABLE notes ADD COLUMN fields text NOT NULL DEFAULT '{}';
			ALTER TABLE notes ADD COLUMN synced_fields text NOT NULL DEFAULT '{}';
		`)
		if err != nil {
			return fmt.Errorf("adding fields columns: %w", err)
		}

		// note_field_values indexes fields for queries: one row per string
		// value or list item, derived from notes.fields by triggers like
		// note_fts.
		_, err = tx.Exec(`
			CREATE TABLE note_field_values
				(
					note_rowid integer NOT NULL,
					key text NOT NULL,
					value text NOT NULL
				);
			CREATE INDEX idx_note_field_values_key_value ON note_field_values(key, value);
			CREATE INDEX idx_note_field_values_note_rowid ON note_field_values(note_rowid);
		`)
		if err != nil {
			return fmt.Errorf("creating note_field_values: %w", err)
		}

		_, err = tx.Exec(`
			CREATE TRIGGER notes_fields_after_insert AFTER INSERT ON notes BEGIN` + fieldValuesInsert + `
			END;
			CREATE TRIGGER notes_fields_after_update AFTER UPDATE OF fields ON notes BEGIN
				DELETE FROM note_field_values WHERE note_rowid = old.rowid;` + fieldValuesInsert + `
			END;
			CREATE TRIGGER notes_fields_after_delete AFTER DELETE ON notes BEGIN
				DELETE FROM note_field_values WHERE note_rowid = old.rowid;
			END;
		`)
		if err != nil {
			return fmt.Errorf("creating triggers for note_field_values: %w", err)
		}

		return nil
	},
}

var rm1 = migration{
	name: "sync-book-uuids-from-server",
	run: func(ctx context.DnoteCtx, tx *database.DB) error {
		sessionKey := ctx.SessionKey
		if sessionKey == "" {
			return errors.New("not logged in")
		}

		resp, err := client.GetBooks(ctx, sessionKey)
		if err != nil {
			return fmt.Errorf("getting books from the server: %w", err)
		}
		log.Debug("book details from the server: %+v\n", resp)

		UUIDMap := map[string]string{}
		for _, book := range resp {
			// Build a map from uuid to label
			UUIDMap[book.Label] = book.UUID
		}

		for _, book := range resp {
			// update uuid in the books table
			log.Debug("Updating book %s\n", book.Label)

			//todo if does not exist, then continue loop
			var count int
			if err := tx.
				QueryRow("SELECT count(*) FROM books WHERE label = ?", book.Label).
				Scan(&count); err != nil {
				return fmt.Errorf("checking if book exists: %s: %w", book.Label, err)
			}

			if count == 0 {
				continue
			}

			var originalUUID string
			if err := tx.
				QueryRow("SELECT uuid FROM books WHERE label = ?", book.Label).
				Scan(&originalUUID); err != nil {
				return fmt.Errorf("scanning the orignal uuid of the book %s: %w", book.Label, err)
			}
			log.Debug("original uuid: %s. new_uuid %s\n", originalUUID, book.UUID)

			_, err := tx.Exec("UPDATE books SET uuid = ? WHERE label = ?", book.UUID, book.Label)
			if err != nil {
				return fmt.Errorf("updating book '%s': %w", book.Label, err)
			}

			_, err = tx.Exec("UPDATE notes SET book_uuid = ? WHERE book_uuid = ?", book.UUID, originalUUID)
			if err != nil {
				return fmt.Errorf("updating book_uuids of notes: %w", err)
			}
		}

		return nil
	},
}
