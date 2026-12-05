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

package database

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/dnote/dnote/pkg/server/database/migrations"
	"gorm.io/gorm"
)

// noteBeforeFields is the Note model before fields were added.
type noteBeforeFields struct {
	Model
	UUID     string `gorm:"index;type:text"`
	UserID   int    `gorm:"index"`
	BookUUID string `gorm:"index;type:text"`
	Body     string
	AddedOn  int64
	EditedOn int64
	USN      int    `gorm:"index"`
	Deleted  bool   `gorm:"default:false"`
	Client   string `gorm:"index"`
}

func (noteBeforeFields) TableName() string { return "notes" }

// migrationsBefore returns the SQL migrations up to and including version.
func migrationsBefore(t *testing.T, version string) fs.FS {
	t.Helper()

	ret := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() > version+"~" {
			continue
		}
		b, err := fs.ReadFile(migrations.Files, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		ret[e.Name()] = &fstest.MapFile{Data: b}
	}

	return ret
}

// TestUpgradeToFields opens a database made by the server before fields,
// with a note in it, and upgrades it like a server start does.
func TestUpgradeToFields(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "server.db")

	// the server before fields
	old := Open(dbPath)
	if err := old.AutoMigrate(&User{}, &Book{}, &noteBeforeFields{}, &Token{}, &Session{}, &APIToken{}); err != nil {
		t.Fatal(err)
	}
	if err := migrate(old, migrationsBefore(t, "102")); err != nil {
		t.Fatal(err)
	}
	mustExec(t, old, "INSERT INTO users (uuid, max_usn) VALUES ('u1', 2)")
	mustExec(t, old, "INSERT INTO books (uuid, user_id, label, usn) VALUES ('b1', 1, 'js', 1)")
	mustExec(t, old, "INSERT INTO notes (uuid, user_id, book_uuid, body, usn) VALUES ('n1', 1, 'b1', 'closures capture variables', 2)")
	sqlDB, err := old.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.Close()

	// the server with fields starts on it
	db := Open(dbPath)
	InitSchema(db)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}

	var n Note
	if err := db.Where("uuid = ?", "n1").First(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n.Body != "closures capture variables" || n.USN != 2 || n.BookUUID != "b1" {
		t.Errorf("the existing note changed: %+v", n)
	}
	if n.Fields != "{}" {
		t.Errorf("existing note fields = %q, want {}", n.Fields)
	}

	var version int
	if err := db.Raw("SELECT MAX(version) FROM schema_migrations").Scan(&version).Error; err != nil {
		t.Fatal(err)
	}
	if version != 103 {
		t.Errorf("schema version = %d, want 103", version)
	}

	// search still works
	var matches int
	if err := db.Raw("SELECT count(*) FROM notes_fts WHERE notes_fts MATCH 'closures'").Scan(&matches).Error; err != nil {
		t.Fatal(err)
	}
	if matches != 1 {
		t.Errorf("full-text matches = %d, want 1", matches)
	}

	// and new fields are indexed
	if err := db.Model(&n).Update("fields", `{"tags":["go"]}`).Error; err != nil {
		t.Fatal(err)
	}
	var values []string
	if err := db.Raw("SELECT key || '=' || value FROM note_field_values WHERE note_id = ?", n.ID).Scan(&values).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Join(values, ",") != "tags=go" {
		t.Errorf("note_field_values = %v, want [tags=go]", values)
	}
}

func mustExec(t *testing.T, db *gorm.DB, sql string) {
	t.Helper()
	if err := db.Exec(sql).Error; err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
