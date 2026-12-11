package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const ClaudeLinkFile = ".ais-claude-link.json"

type claudeLink struct {
	ClaudeConfigDir string `json:"claude_config_dir"`
}

func hasClaudeCredentialEvidence(dir string) bool {
	if PrivatePath(filepath.Join(dir, ".credentials.json"), false) == nil {
		return true
	}
	return ResolveDataDirIdentity("claude", dir) != ""
}

func ValidateExternalClaudeDir(target, aisRoot string) (string, error) {
	if !filepath.IsAbs(target) {
		return "", errors.New("claude link target must be an absolute path")
	}
	cleaned := CanonicalDir(target)
	if aisRoot != "" {
		profilesBase := CanonicalDir(filepath.Join(aisRoot, "profiles"))
		if cleaned == profilesBase || strings.HasPrefix(cleaned, profilesBase+string(filepath.Separator)) {
			return "", errors.New("claude link target cannot point inside AIS profiles")
		}
	}
	if _, ok := SafeExternalDir(cleaned, false); !ok {
		return "", errors.New("claude link target must be a safe non-symlink directory")
	}
	if !hasClaudeCredentialEvidence(cleaned) {
		return "", errors.New("claude link target requires a private .credentials.json or .claude.json with oauthAccount")
	}
	return cleaned, nil
}

func WriteClaudeLink(root, target, aisRoot string) error {
	cleaned, err := ValidateExternalClaudeDir(target, aisRoot)
	if err != nil {
		return err
	}
	b, err := json.Marshal(claudeLink{ClaudeConfigDir: cleaned})
	if err != nil {
		return err
	}
	return AtomicWrite(filepath.Join(root, ClaudeLinkFile), b)
}

func ClaudeDataRoot(root, aisRoot string) (string, bool, error) {
	path := filepath.Join(root, ClaudeLinkFile)
	if err := PrivatePath(path, false); os.IsNotExist(err) {
		return root, false, nil
	} else if err != nil {
		return "", false, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	if len(b) > 4096 {
		return "", false, errors.New("claude link metadata too large")
	}
	var link claudeLink
	if err := json.Unmarshal(b, &link); err != nil {
		return "", false, errors.New("invalid claude link metadata")
	}
	cleaned, err := ValidateExternalClaudeDir(link.ClaudeConfigDir, aisRoot)
	if err != nil {
		return "", false, err
	}
	return cleaned, true, nil
}
