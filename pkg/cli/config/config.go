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

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/utils"

	"gopkg.in/yaml.v2"
	yamlv3 "gopkg.in/yaml.v3"
)

// Config holds dnote configuration
type Config struct {
	Editor             string `yaml:"editor"`
	APIEndpoint        string `yaml:"apiEndpoint"`
	EnableUpgradeCheck bool   `yaml:"enableUpgradeCheck"`
	// Workspace is the workspace that commands use when neither --workspace
	// nor DNOTE_WORKSPACE is given. Only the global config file has it.
	Workspace string `yaml:"workspace,omitempty"`
}

func checkLegacyPath(ctx context.DnoteCtx) (string, bool) {
	legacyPath := fmt.Sprintf("%s/%s", ctx.Paths.LegacyDnote, consts.ConfigFilename)

	ok, err := utils.FileExists(legacyPath)
	if err != nil {
		log.Error(fmt.Errorf("checking legacy dnote directory at %s: %w", legacyPath, err).Error())
	}
	if ok {
		return legacyPath, true
	}

	return "", false
}

// GetPath returns the path to the dnote config file
func GetPath(ctx context.DnoteCtx) string {
	legacyPath, ok := checkLegacyPath(ctx)
	if ok {
		return legacyPath
	}

	return fmt.Sprintf("%s/%s/%s", ctx.Paths.Config, consts.DnoteDirName, consts.ConfigFilename)
}

// ReadGlobal reads the global config file
func ReadGlobal(ctx context.DnoteCtx) (Config, error) {
	var ret Config

	configPath := GetPath(ctx)
	b, err := os.ReadFile(configPath)
	if err != nil {
		return ret, fmt.Errorf("reading config file: %w", err)
	}

	err = yaml.Unmarshal(b, &ret)
	if err != nil {
		return ret, fmt.Errorf("unmarshalling config: %w", err)
	}

	return ret, nil
}

// WorkspacePath returns the settings file of ctx.Workspace, or "" for the
// default workspace, which uses only the global config file.
func WorkspacePath(ctx context.DnoteCtx) string {
	if ctx.InDefaultWorkspace() {
		return ""
	}

	return context.WorkspaceConfigPath(ctx.Paths, ctx.Workspace)
}

// Read reads the global config file, with the settings of ctx.Workspace
// on top of it.
func Read(ctx context.DnoteCtx) (Config, error) {
	ret, err := ReadGlobal(ctx)
	if err != nil {
		return ret, err
	}

	path := WorkspacePath(ctx)
	if path == "" {
		return ret, nil
	}

	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ret, nil
	} else if err != nil {
		return ret, fmt.Errorf("reading workspace config file: %w", err)
	}

	workspace := ret.Workspace
	if err := yaml.Unmarshal(b, &ret); err != nil {
		return ret, fmt.Errorf("unmarshalling workspace config: %w", err)
	}
	ret.Workspace = workspace

	return ret, nil
}

// Write writes the config to the config file
func Write(ctx context.DnoteCtx, cf Config) error {
	path := GetPath(ctx)

	b, err := yaml.Marshal(cf)
	if err != nil {
		return fmt.Errorf("marshalling config into YAML: %w", err)
	}

	err = os.WriteFile(path, b, 0644)
	if err != nil {
		return fmt.Errorf("writing the config file: %w", err)
	}

	return nil
}

// SetValue changes one top-level setting in the global config file. It keeps
// the other keys, their order, and comments, and replaces the file atomically.
func SetValue(ctx context.DnoteCtx, key string, value any) error {
	return SetValueAt(GetPath(ctx), key, value)
}

// SetValueAt changes one top-level setting in the config file at path, like
// SetValue. It creates the file if it doesn't exist.
func SetValueAt(path, key string, value any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return fmt.Errorf("creating config directory: %w", err)
		}
	} else if err != nil {
		return fmt.Errorf("reading config file: %w", err)
	}

	var doc yamlv3.Node
	if err := yamlv3.Unmarshal(b, &doc); err != nil {
		return fmt.Errorf("parsing config file: %w", err)
	}
	if doc.Kind == 0 {
		doc = yamlv3.Node{Kind: yamlv3.DocumentNode, Content: []*yamlv3.Node{{Kind: yamlv3.MappingNode, Tag: "!!map"}}}
	}
	if doc.Kind != yamlv3.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yamlv3.MappingNode {
		return fmt.Errorf("config file %s is not a YAML mapping", path)
	}
	mapping := doc.Content[0]

	var valueNode yamlv3.Node
	if err := valueNode.Encode(value); err != nil {
		return fmt.Errorf("encoding value: %w", err)
	}

	replaced := false
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value != key {
			continue
		}

		old := mapping.Content[i+1]
		valueNode.HeadComment = old.HeadComment
		valueNode.LineComment = old.LineComment
		valueNode.FootComment = old.FootComment
		mapping.Content[i+1] = &valueNode
		replaced = true
		break
	}
	if !replaced {
		keyNode := &yamlv3.Node{Kind: yamlv3.ScalarNode, Tag: "!!str", Value: key}
		mapping.Content = append(mapping.Content, keyNode, &valueNode)
	}

	var buf bytes.Buffer
	enc := yamlv3.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return fmt.Errorf("encoding config: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("encoding config: %w", err)
	}

	return writeFileAtomic(path, buf.Bytes())
}

// writeFileAtomic replaces the file at path with data, keeping its permissions.
func writeFileAtomic(path string, data []byte) error {
	perm := os.FileMode(0644)
	info, err := os.Stat(path)
	if err == nil {
		perm = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("reading config file info: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("creating temporary config file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("writing temporary config file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("syncing temporary config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing temporary config file: %w", err)
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		return fmt.Errorf("setting config file permissions: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replacing config file: %w", err)
	}

	return nil
}
