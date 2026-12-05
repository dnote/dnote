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

package edit

import (
	"fmt"
	"os"
	"strings"

	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/output"
	"github.com/dnote/dnote/pkg/cli/ui"
	"github.com/dnote/dnote/pkg/cli/validate"
)

func validateRunBookFlags() error {
	if contentFlag != "" {
		return infra.Usagef("--content is invalid for editing a book")
	}
	if bookFlag != "" {
		return infra.Usagef("--book is invalid for editing a book")
	}
	if appendFlag {
		return infra.Usagef("--append is invalid for editing a book")
	}
	if !patchFlags().IsEmpty() {
		return infra.Usagef("--set, --unset, --add and --remove are invalid for editing a book")
	}

	return nil
}

func waitEditorBookName(ctx context.DnoteCtx) (string, error) {
	fpath, err := ui.GetTmpContentPath(ctx)
	if err != nil {
		return "", fmt.Errorf("getting temporarily content file path: %w", err)
	}

	c, err := ui.GetEditorInput(ctx, fpath)
	if err != nil {
		return "", fmt.Errorf("getting editor input: %w", err)
	}

	// remove the newline at the end because files end with linebreaks in POSIX
	c = strings.TrimSuffix(c, "\n")
	c = strings.TrimSuffix(c, "\r\n")

	return c, nil
}

func getName(ctx context.DnoteCtx) (string, error) {
	if nameFlag != "" {
		return nameFlag, nil
	}

	// Without a terminal, nobody can use an editor, so read the piped name
	if !ui.IsInteractive() {
		c, err := ui.ReadPipedInput(`pass the new name with -n or pipe it in`)
		if err != nil {
			return "", err
		}

		return strings.TrimSpace(c), nil
	}

	c, err := waitEditorBookName(ctx)
	if err != nil {
		return "", fmt.Errorf("Failed to get editor input: %w", err)
	}

	return c, nil
}

func runBook(ctx context.DnoteCtx, bookName string) error {
	err := validateRunBookFlags()
	if err != nil {
		return fmt.Errorf("validating flags.: %w", err)
	}

	db := ctx.DB
	uuid, err := database.GetBookUUID(db, bookName)
	if err != nil {
		return fmt.Errorf("getting book uuid: %w", err)
	}

	name, err := getName(ctx)
	if err != nil {
		return fmt.Errorf("getting name: %w", err)
	}

	err = validate.BookName(name)
	if err != nil {
		return fmt.Errorf("validating book name: %w", err)
	}

	tx, err := ctx.DB.Begin()
	if err != nil {
		return fmt.Errorf("beginning a transaction: %w", err)
	}

	err = database.UpdateBookName(tx, uuid, name)
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("updating the book name: %w", err)
	}

	bookInfo, err := database.GetBookInfo(tx, uuid)
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("getting book info: %w", err)
	}
	noteCount, err := database.CountBookNotes(tx, uuid)
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("counting notes: %w", err)
	}

	err = tx.Commit()
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("committing a transaction: %w", err)
	}

	log.Success("edited the book\n")
	if jsonOutput {
		return output.JSON(os.Stdout, output.BookJSON{UUID: bookInfo.UUID, Label: bookInfo.Name, NoteCount: noteCount})
	}
	output.BookInfo(os.Stdout, bookInfo)

	return nil
}
