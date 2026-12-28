// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package install

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
)

// RovoCLIExtension registers the server in Rovo CLI's personal MCP configuration.
func RovoCLIExtension(opts *Options) error {
	if opts == nil {
		return fmt.Errorf("opts cannot be nil")
	}

	dir := filepath.Join(opts.installDir, ".rovo")
	path := filepath.Join(dir, "mcp.json")
	config := make(map[string]json.RawMessage)
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		data, err := os.ReadFile(path) // #nosec G304 -- fixed path under the user home directory
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &config); err != nil || config == nil {
			return fmt.Errorf("expected a JSON object in %s", path)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	servers := make(map[string]json.RawMessage)
	if raw, ok := config["mcpServers"]; ok {
		if err := json.Unmarshal(raw, &servers); err != nil || servers == nil {
			return fmt.Errorf("expected mcpServers to be an object in %s", path)
		}
	}
	entry := map[string]string{"command": opts.exePath, "transport": "stdio"}
	if raw, ok := servers["gke-mcp"]; ok {
		var existing map[string]string
		if err := json.Unmarshal(raw, &existing); err != nil || !maps.Equal(existing, entry) {
			return fmt.Errorf("gke-mcp is already configured differently in %s", path)
		}
		return nil
	}

	var err error
	servers["gke-mcp"], err = json.Marshal(entry)
	if err != nil {
		return err
	}
	config["mcpServers"], err = json.Marshal(servers)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}

	// Only replace the user's configuration once the entire file is written.
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mcp-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
