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

package credentials

import (
	"os"
	"testing"

	"github.com/dnote/dnote/pkg/assert"
	"github.com/dnote/dnote/pkg/cli/context"
)

func TestCredentials(t *testing.T) {
	paths := context.Paths{Data: t.TempDir()}

	_, ok, err := Read(paths)
	assert.Equal(t, err, nil, "reading missing credentials")
	assert.Equal(t, ok, false, "missing credentials")

	c := Credentials{SessionKey: "key", SessionKeyExpiry: 123}
	assert.Equal(t, Write(paths, c), nil, "writing credentials")

	got, ok, err := Read(paths)
	assert.Equal(t, err, nil, "reading credentials")
	assert.Equal(t, ok, true, "credentials exist")
	assert.Equal(t, got, c, "credentials")

	info, err := os.Stat(context.CredentialsPath(paths))
	assert.Equal(t, err, nil, "stat credentials")
	assert.Equal(t, info.Mode().Perm(), os.FileMode(0600), "credentials permissions")

	assert.Equal(t, Remove(paths), nil, "removing credentials")
	assert.Equal(t, Remove(paths), nil, "removing missing credentials")
	_, ok, err = Read(paths)
	assert.Equal(t, err, nil, "reading removed credentials")
	assert.Equal(t, ok, false, "removed credentials")
}
