package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const AgyLinkFile = ".ais-agy-link.json"

type agyLink struct {
	AppDataDir string `json:"app_data_dir"`
}

func ValidAgyAppDataDir(rel string) bool {
	return rel != "" && rel != "." && rel != ".." && rel != "antigravity-cli" && filepath.Base(rel) == rel && !strings.ContainsAny(rel, `/\`)
}

func WriteAgyLinkDir(root, appDataDir string) error {
	if !ValidAgyAppDataDir(appDataDir) {
		return errors.New("invalid native agy app_data_dir")
	}
	b, err := json.Marshal(agyLink{AppDataDir: appDataDir})
	if err != nil {
		return err
	}
	return AtomicWrite(filepath.Join(root, AgyLinkFile), b)
}

func WriteAgyLink(root, slot string) error {
	if !AgySlotPattern.MatchString(slot) {
		return errors.New("invalid native agy slot")
	}
	return WriteAgyLinkDir(root, "antigravity-cli-"+strings.TrimPrefix(slot, "agy"))
}

func AgyDataRoot(root, home string) (string, string, error) {
	path := filepath.Join(root, AgyLinkFile)
	if err := PrivatePath(path, false); os.IsNotExist(err) {
		return root, "", nil
	} else if err != nil {
		return "", "", err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	if len(b) > 1024 {
		return "", "", errors.New("native agy link metadata too large")
	}
	var link agyLink
	if err := json.Unmarshal(b, &link); err != nil {
		return "", "", errors.New("invalid native agy link metadata")
	}
	if !ValidAgyAppDataDir(link.AppDataDir) {
		return "", "", errors.New("invalid native agy link target")
	}
	target := filepath.Join(home, ".gemini", link.AppDataDir)
	if err := PrivatePath(target, true); err != nil {
		return "", "", err
	}
	return target, link.AppDataDir, nil
}

func (p Adapter) CredentialPath(root string, env []string) (string, error) {
	if p.ID != "agy" {
		return "", errors.New("not an Antigravity provider")
	}
	data, _, err := AgyDataRoot(root, EnvValue(env, "HOME"))
	if err != nil {
		return "", err
	}
	return filepath.Join(data, "antigravity-oauth-token"), nil
}
