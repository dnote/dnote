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

// Package credentials reads and writes the login that all workspaces share.
package credentials

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/dnote/dnote/pkg/cli/context"
)

// Credentials is the session that all workspaces share.
type Credentials struct {
	SessionKey       string `json:"session_key"`
	SessionKeyExpiry int64  `json:"session_key_expiry"`
}

// Read returns the shared credentials, and false if there are none.
func Read(paths context.Paths) (Credentials, bool, error) {
	b, err := os.ReadFile(context.CredentialsPath(paths))
	if errors.Is(err, fs.ErrNotExist) {
		return Credentials{}, false, nil
	} else if err != nil {
		return Credentials{}, false, fmt.Errorf("reading credentials: %w", err)
	}

	var ret Credentials
	if err := json.Unmarshal(b, &ret); err != nil {
		return Credentials{}, false, fmt.Errorf("decoding credentials: %w", err)
	}

	return ret, ret.SessionKey != "", nil
}

// Write saves the shared credentials in a file that only the user can read.
func Write(paths context.Paths, c Credentials) error {
	path := context.CredentialsPath(paths)

	b, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("encoding credentials: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("creating the credentials directory: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("creating a temporary credentials file: %w", err)
	}
	defer os.Remove(tmp.Name())

	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return fmt.Errorf("setting credentials permissions: %w", err)
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("writing credentials: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing credentials: %w", err)
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("saving credentials: %w", err)
	}

	return nil
}

// Remove deletes the shared credentials.
func Remove(paths context.Paths) error {
	err := os.Remove(context.CredentialsPath(paths))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing credentials: %w", err)
	}

	return nil
}
