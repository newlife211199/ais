package ais

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Refuse known Claude config-sourced credentials before login and every managed
// launch. Explicit native CLI flags remain native behavior, never rewritten.
func (p adapter) checkSettings(root string) error {
	if p.id != "claude" {
		return nil
	}
	paths := []string{filepath.Join(root, "settings.json"), filepath.Join(root, "settings.local.json")}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	for dir := cwd; ; dir = filepath.Dir(dir) {
		paths = append(paths, filepath.Join(dir, ".claude", "settings.json"), filepath.Join(dir, ".claude", "settings.local.json"))
		if filepath.Dir(dir) == dir {
			break
		}
	}
	for _, path := range paths {
		f, err := os.Open(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		b, readErr := io.ReadAll(io.LimitReader(f, 2<<20))
		closeErr := f.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		var config map[string]json.RawMessage
		if json.Unmarshal(b, &config) != nil {
			return fmt.Errorf("cannot validate Claude settings: %s", path)
		}
		if raw, ok := config["apiKeyHelper"]; ok && string(raw) != "null" && string(raw) != `""` {
			return fmt.Errorf("apiKeyHelper in %s overrides subscription OAuth; use native default or remove the override", path)
		}
		var env map[string]string
		if raw, ok := config["env"]; ok {
			if json.Unmarshal(raw, &env) != nil {
				return fmt.Errorf("invalid env in Claude settings: %s", path)
			}
		}
		for key, value := range env {
			if value == "" {
				continue
			}
			blocked := key == p.envKey
			for _, conflict := range p.conflicts {
				if key == conflict {
					blocked = true
				}
			}
			if blocked {
				return fmt.Errorf("%s in %s overrides isolated authentication; use native default or remove the override", key, path)
			}
		}
	}
	return nil
}
