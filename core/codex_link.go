package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const CodexLinkFile = ".ais-codex-link.json"

type codexLink struct {
	CodexHome string `json:"codex_home"`
}

func ValidateExternalCodexDir(target, aisRoot string) (string, error) {
	if !filepath.IsAbs(target) {
		return "", errors.New("codex link target must be an absolute path")
	}
	cleaned := CanonicalDir(target)
	if aisRoot != "" {
		profilesBase := CanonicalDir(filepath.Join(aisRoot, "profiles"))
		if cleaned == profilesBase || strings.HasPrefix(cleaned, profilesBase+string(filepath.Separator)) {
			return "", errors.New("codex link target cannot point inside AIS profiles")
		}
	}
	if _, ok := SafeExternalDir(cleaned, false); !ok {
		return "", errors.New("codex link target must be a safe non-symlink directory")
	}
	if PrivatePath(filepath.Join(cleaned, "auth.json"), false) != nil {
		return "", errors.New("codex link target requires a private auth.json file")
	}
	return cleaned, nil
}

func WriteCodexLink(root, target, aisRoot string) error {
	cleaned, err := ValidateExternalCodexDir(target, aisRoot)
	if err != nil {
		return err
	}
	b, err := json.Marshal(codexLink{CodexHome: cleaned})
	if err != nil {
		return err
	}
	return AtomicWrite(filepath.Join(root, CodexLinkFile), b)
}

func CodexDataRoot(root, aisRoot string) (string, bool, error) {
	path := filepath.Join(root, CodexLinkFile)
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
		return "", false, errors.New("codex link metadata too large")
	}
	var link codexLink
	if err := json.Unmarshal(b, &link); err != nil {
		return "", false, errors.New("invalid codex link metadata")
	}
	cleaned, err := ValidateExternalCodexDir(link.CodexHome, aisRoot)
	if err != nil {
		return "", false, err
	}
	return cleaned, true, nil
}
