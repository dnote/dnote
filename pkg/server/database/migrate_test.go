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

package database

import (
	"io/fs"
	"regexp"
	"testing"
	"testing/fstest"

	"github.com/dnote/dnote/pkg/server/database/migrations"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// unsortedFS wraps fstest.MapFS to return entries in reverse order
type unsortedFS struct {
	fstest.MapFS
}

func (u unsortedFS) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := u.MapFS.ReadDir(name)
	if err != nil {
		return nil, err
	}
	// Reverse the entries to ensure they're not in sorted order
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	return entries, nil
}

// errorFS returns an error on ReadDir
type errorFS struct{}

func (e errorFS) Open(name string) (fs.File, error) {
	return nil, fs.ErrNotExist
}

func (e errorFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return nil, fs.ErrPermission
}

func TestMigrate_createsSchemaTable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	migrationsFs := fstest.MapFS{}
	migrate(db, migrationsFs)

	// Verify schema_migrations table exists
	var count int64
	if err := db.Raw("SELECT COUNT(*) FROM schema_migrations").Scan(&count).Error; err != nil {
		t.Fatalf("schema_migrations table not found: %v", err)
	}
}

func TestMigrate_idempotency(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	// Set up table before migration
	if err := db.Exec("CREATE TABLE counter (value INTEGER)").Error; err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	// Create migration that inserts a row
	migrationsFs := fstest.MapFS{
		"001-insert-data.sql": &fstest.MapFile{
			Data: []byte("INSERT INTO counter (value) VALUES (100);"),
		},
	}

	// Run migration first time
	if err := migrate(db, migrationsFs); err != nil {
		t.Fatalf("first migration failed: %v", err)
	}
	var count int64
	if err := db.Raw("SELECT COUNT(*) FROM counter").Scan(&count).Error; err != nil {
		t.Fatalf("failed to count rows: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 row, got %d", count)
	}

	// Run migration second time - it should not run the SQL again
	if err := migrate(db, migrationsFs); err != nil {
		t.Fatalf("second migration failed: %v", err)
	}
	if err := db.Raw("SELECT COUNT(*) FROM counter").Scan(&count).Error; err != nil {
		t.Fatalf("failed to count rows: %v", err)
	}
	if count != 1 {
		t.Errorf("migration ran twice: expected 1 row, got %d", count)
	}
}

func TestMigrate_ordering(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	// Create table before migrations
	if err := db.Exec("CREATE TABLE log (value INTEGER)").Error; err != nil {
		t.Fatalf("failed to create table: %v", err)
	}

	// Create migrations with unsorted filesystem
	migrationsFs := unsortedFS{
		MapFS: fstest.MapFS{
			"010-tenth.sql": &fstest.MapFile{
				Data: []byte("INSERT INTO log (value) VALUES (3);"),
			},
			"001-first.sql": &fstest.MapFile{
				Data: []byte("INSERT INTO log (value) VALUES (1);"),
			},
			"002-second.sql": &fstest.MapFile{
				Data: []byte("INSERT INTO log (value) VALUES (2);"),
			},
		},
	}

	// Run migrations
	if err := migrate(db, migrationsFs); err != nil {
		t.Fatalf("migration failed: %v", err)
	}

	// Verify migrations ran in correct order (1, 2, 3)
	var values []int
	if err := db.Raw("SELECT value FROM log ORDER BY rowid").Scan(&values).Error; err != nil {
		t.Fatalf("failed to query log: %v", err)
	}

	expected := []int{1, 2, 3}
	if len(values) != len(expected) {
		t.Fatalf("expected %d rows, got %d", len(expected), len(values))
	}

	for i, v := range values {
		if v != expected[i] {
			t.Errorf("row %d: expected value %d, got %d", i, expected[i], v)
		}
	}
}

func TestMigrate_duplicateVersion(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	// Create migrations with duplicate version numbers
	migrationsFs := fstest.MapFS{
		"001-first.sql": &fstest.MapFile{
			Data: []byte("SELECT 1;"),
		},
		"001-second.sql": &fstest.MapFile{
			Data: []byte("SELECT 2;"),
		},
	}

	// Should return error for duplicate version
	err = migrate(db, migrationsFs)
	if err == nil {
		t.Fatal("expected error for duplicate version numbers, got nil")
	}
}

func TestMigrate_initTableError(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	// Close the database connection to cause exec to fail
	sqlDB, _ := db.DB()
	sqlDB.Close()

	migrationsFs := fstest.MapFS{
		"001-init.sql": &fstest.MapFile{
			Data: []byte("SELECT 1;"),
		},
	}

	// Should return error for table initialization failure
	err = migrate(db, migrationsFs)
	if err == nil {
		t.Fatal("expected error for table initialization failure, got nil")
	}
}

func TestMigrate_readDirError(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	// Use filesystem that fails on ReadDir
	err = migrate(db, errorFS{})
	if err == nil {
		t.Fatal("expected error for ReadDir failure, got nil")
	}
}

func TestMigrate_sqlError(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	// Create migration with invalid SQL
	migrationsFs := fstest.MapFS{
		"001-bad-sql.sql": &fstest.MapFile{
			Data: []byte("INVALID SQL SYNTAX HERE;"),
		},
	}

	// Should return error for SQL execution failure
	err = migrate(db, migrationsFs)
	if err == nil {
		t.Fatal("expected error for invalid SQL, got nil")
	}
}

func TestMigrate_emptyFile(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	tests := []struct {
		name    string
		data    string
		wantErr bool
	}{
		{"completely empty", "", true},
		{"only whitespace", "   \n\t  ", true},
		{"only comments", "-- just a comment", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			migrationsFs := fstest.MapFS{
				"001-empty.sql": &fstest.MapFile{
					Data: []byte(tt.data),
				},
			}

			err = migrate(db, migrationsFs)
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestMigrate_invalidFilename(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}

	tests := []struct {
		name     string
		filename string
		wantErr  bool
	}{
		{"valid format", "001-init.sql", false},
		{"no leading zeros", "1-init.sql", true},
		{"two digits", "01-init.sql", true},
		{"no dash", "001init.sql", true},
		{"no description", "001-.sql", true},
		{"no extension", "001-init.", true},
		{"wrong extension", "001-init.txt", true},
		{"non-numeric version number", "0a1-init.sql", true},
		{"underscore separator", "001_init.sql", true},
		{"multiple dashes in description", "001-add-feature-v2.sql", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			migrationsFs := fstest.MapFS{
				tt.filename: &fstest.MapFile{
					Data: []byte("SELECT 1;"),
				},
			}

			err := migrate(db, migrationsFs)
			if (err != nil) != tt.wantErr {
				t.Errorf("error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestMigrate_renameUUIDBooks(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}
	InitSchema(db)

	user1 := User{MaxUSN: 5}
	user2 := User{MaxUSN: 9}
	if err := db.Create(&user1).Error; err != nil {
		t.Fatalf("creating user1: %v", err)
	}
	if err := db.Create(&user2).Error; err != nil {
		t.Fatalf("creating user2: %v", err)
	}

	label := "5ab7d8bd-11da-42ed-af75-cf1db8f46f8b"
	books := []*Book{
		{UUID: "b1", UserID: user1.ID, Label: label, USN: 1},
		{UUID: "b2", UserID: user1.ID, Label: "5AB7D8BD-11DA-42ED-AF75-CF1DB8F46F8C", USN: 2},
		{UUID: "b3", UserID: user1.ID, Label: "js", USN: 3},
		{UUID: "b4", UserID: user1.ID, Label: label + "x", USN: 4},
		{UUID: "b5", UserID: user2.ID, Label: label, USN: 5},
		{UUID: "b6", UserID: user2.ID, Label: label, USN: 6, Deleted: true},
	}
	for _, b := range books {
		if err := db.Create(b).Error; err != nil {
			t.Fatalf("creating book %s: %v", b.UUID, err)
		}
	}

	body, err := fs.ReadFile(migrations.Files, "102-rename-uuid-books.sql")
	if err != nil {
		t.Fatalf("reading migration: %v", err)
	}
	if err := migrate(db, fstest.MapFS{"102-rename-uuid-books.sql": {Data: body}}); err != nil {
		t.Fatalf("running migration: %v", err)
	}

	testCases := []struct {
		uuid  string
		label string
		usn   int
	}{
		{"b1", label + "_1", 6},
		{"b2", "5AB7D8BD-11DA-42ED-AF75-CF1DB8F46F8C_1", 7},
		{"b3", "js", 3},
		{"b4", label + "x", 4},
		{"b5", label + "_1", 10},
		{"b6", label, 6},
	}
	for _, tc := range testCases {
		var b Book
		if err := db.Where("uuid = ?", tc.uuid).First(&b).Error; err != nil {
			t.Fatalf("getting book %s: %v", tc.uuid, err)
		}
		if b.Label != tc.label || b.USN != tc.usn {
			t.Errorf("book %s: got label %q usn %d, want %q usn %d", tc.uuid, b.Label, b.USN, tc.label, tc.usn)
		}
	}

	for _, tc := range []struct {
		user   User
		maxUSN int
	}{{user1, 7}, {user2, 10}} {
		var u User
		if err := db.First(&u, tc.user.ID).Error; err != nil {
			t.Fatalf("getting user: %v", err)
		}
		if u.MaxUSN != tc.maxUSN {
			t.Errorf("user %d: got max_usn %d, want %d", u.ID, u.MaxUSN, tc.maxUSN)
		}
	}
}

func TestMigrate_addWorkspaces(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}
	InitSchema(db)

	user1 := User{MaxUSN: 5, FullSyncBefore: 1700000000}
	user2 := User{MaxUSN: 9}
	user3 := User{}
	for _, u := range []*User{&user1, &user2, &user3} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("creating user: %v", err)
		}
	}

	// Books from before workspaces have no workspace_id.
	for _, b := range []struct {
		uuid   string
		userID int
		usn    int
	}{{"b1", user1.ID, 1}, {"b2", user1.ID, 4}, {"b3", user2.ID, 9}} {
		if err := db.Exec("INSERT INTO books (uuid, user_id, label, usn) VALUES (?, ?, ?, ?)", b.uuid, b.userID, b.uuid, b.usn).Error; err != nil {
			t.Fatalf("creating book: %v", err)
		}
	}

	body, err := fs.ReadFile(migrations.Files, "103-add-workspaces.sql")
	if err != nil {
		t.Fatalf("reading migration: %v", err)
	}
	if err := migrate(db, fstest.MapFS{"103-add-workspaces.sql": {Data: body}}); err != nil {
		t.Fatalf("running migration: %v", err)
	}

	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	workspaceIDs := map[int]int{}
	seen := map[string]bool{}
	for _, tc := range []struct {
		user           User
		maxUSN         int
		fullSyncBefore int64
	}{{user1, 5, 1700000000}, {user2, 9, 0}, {user3, 0, 0}} {
		var ws []Workspace
		if err := db.Where("user_id = ?", tc.user.ID).Find(&ws).Error; err != nil {
			t.Fatalf("finding workspaces: %v", err)
		}
		if len(ws) != 1 {
			t.Fatalf("user %d: got %d workspaces, want 1", tc.user.ID, len(ws))
		}
		w := ws[0]
		if w.Name != DefaultWorkspaceName || w.MaxUSN != tc.maxUSN || w.FullSyncBefore != tc.fullSyncBefore {
			t.Errorf("user %d: got %+v, want default with max_usn %d full_sync_before %d", tc.user.ID, w, tc.maxUSN, tc.fullSyncBefore)
		}
		if !uuidRe.MatchString(w.UUID) || seen[w.UUID] {
			t.Errorf("user %d: bad or duplicate uuid %q", tc.user.ID, w.UUID)
		}
		seen[w.UUID] = true
		workspaceIDs[tc.user.ID] = w.ID
	}

	for _, tc := range []struct {
		uuid   string
		userID int
		usn    int
	}{{"b1", user1.ID, 1}, {"b2", user1.ID, 4}, {"b3", user2.ID, 9}} {
		var b Book
		if err := db.Where("uuid = ?", tc.uuid).First(&b).Error; err != nil {
			t.Fatalf("getting book %s: %v", tc.uuid, err)
		}
		if b.WorkspaceID != workspaceIDs[tc.userID] || b.USN != tc.usn {
			t.Errorf("book %s: got workspace %d usn %d, want %d usn %d", tc.uuid, b.WorkspaceID, b.USN, workspaceIDs[tc.userID], tc.usn)
		}
	}
}
