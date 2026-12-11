package core

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// CheckSettings refuses known config-sourced credentials before login and every
// managed launch. Explicit native CLI flags remain native behavior, never rewritten.
func (p Adapter) CheckSettings(root string) error {
	if p.ID == "agy" {
		path := filepath.Join(root, "settings.json")
		b, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(b) > 2<<20 {
			return fmt.Errorf("antigravity settings too large: %s", path)
		}
		var settings any
		if json.Unmarshal(b, &settings) != nil {
			return fmt.Errorf("invalid Antigravity settings: %s", path)
		}
		if HasCredentialSetting(settings) {
			return fmt.Errorf("antigravity settings in %s contain an authentication override; use native default or remove it", path)
		}
		return nil
	}
	if p.ID != "claude" {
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
			blocked := key == p.EnvKey
			for _, conflict := range p.Conflicts {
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

func HasCredentialSetting(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			key := strings.ToLower(k)
			for _, part := range []string{"auth", "token", "credential", "apikey", "api_key", "account"} {
				if strings.Contains(key, part) {
					return true
				}
			}
			if HasCredentialSetting(child) {
				return true
			}
		}
	case []any:
		for _, child := range v {
			if HasCredentialSetting(child) {
				return true
			}
		}
	}
	return false
}
