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

// Package output provides functions to print informations on the terminal
// in a consistent manner
package output

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/fields"
)

// NoteInfo prints a note information
func NoteInfo(w io.Writer, info database.NoteInfo) {
	field(w, "book name: %s\n", info.BookLabel)
	field(w, "created at: %s\n", time.Unix(0, info.AddedOn).Format("Jan 2, 2006 3:04pm (MST)"))
	if info.EditedOn != 0 {
		field(w, "updated at: %s\n", time.Unix(0, info.EditedOn).Format("Jan 2, 2006 3:04pm (MST)"))
	}
	field(w, "note id: %d\n", info.RowID)
	field(w, "note uuid: %s\n", info.UUID)
	if f := noteFields(info.Fields); len(f) > 0 {
		var parts []string
		for _, k := range f.Keys() {
			v := f[k]
			parts = append(parts, fields.Format(k, &v))
		}
		field(w, "fields: %s\n", strings.Join(parts, " · "))
	}

	fmt.Fprintf(w, "\n------------------------content------------------------\n")
	fmt.Fprintf(w, "%s", info.Content)
	fmt.Fprintf(w, "\n-------------------------------------------------------\n")
}

func NoteContent(w io.Writer, info database.NoteInfo) {
	fmt.Fprintf(w, "%s", info.Content)
}

// BookInfo prints a book information
func BookInfo(w io.Writer, info database.BookInfo) {
	field(w, "book name: %s\n", info.Name)
	field(w, "book id: %d\n", info.RowID)
	field(w, "book uuid: %s\n", info.UUID)
}

// field prints one line of note or book details to w, formatted like log.Infof.
func field(w io.Writer, msg string, v ...any) {
	fmt.Fprintf(w, "  %s %s", log.ColorBlue.Sprint("•"), fmt.Sprintf(msg, v...))
}
