package core

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxCredentialIdentityBytes  int64 = 256 << 10
	maxClaudePrefsIdentityBytes int64 = 8 << 20
	maxIdentityRunes                  = 64
)

func CleanDisplayIdentity(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	count := 0
	for _, r := range trimmed {
		if r < 32 || r == 127 {
			continue
		}
		if count >= maxIdentityRunes-1 && len([]rune(trimmed)) > maxIdentityRunes {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String())
}

func JWTEmailClaim(token string) string {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 || parts[1] == "" {
		return ""
	}
	payload := strings.TrimRight(parts[1], "=")
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return ""
	}
	var claims struct {
		Email string `json:"email"`
	}
	if json.Unmarshal(raw, &claims) != nil {
		return ""
	}
	return CleanDisplayIdentity(claims.Email)
}

func readIdentityFile(path string, requirePrivate bool, maxBytes int64) ([]byte, bool) {
	if requirePrivate {
		if PrivatePath(path, false) != nil {
			return nil, false
		}
	} else {
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, false
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxBytes {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }() // read-only descriptor
	b, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return nil, false
	}
	return b, true
}

func firstIdentity(candidates ...string) string {
	for _, c := range candidates {
		if cleaned := CleanDisplayIdentity(c); cleaned != "" {
			return cleaned
		}
	}
	return ""
}

func ParseAgyIdentity(data []byte) string {
	var tok struct {
		IDTokenEmail string `json:"id_token_email"`
		Email        string `json:"email"`
		UserEmail    string `json:"user_email"`
		IDToken      string `json:"id_token"`
		Token        *struct {
			IDTokenEmail string `json:"id_token_email"`
			Email        string `json:"email"`
			UserEmail    string `json:"user_email"`
			IDToken      string `json:"id_token"`
		} `json:"token"`
	}
	if json.Unmarshal(data, &tok) != nil {
		return ""
	}
	if id := firstIdentity(tok.IDTokenEmail, tok.Email, tok.UserEmail, JWTEmailClaim(tok.IDToken)); id != "" {
		return id
	}
	if tok.Token != nil {
		return firstIdentity(tok.Token.IDTokenEmail, tok.Token.Email, tok.Token.UserEmail, JWTEmailClaim(tok.Token.IDToken))
	}
	return ""
}

func ParseCodexIdentity(data []byte) string {
	var auth struct {
		Email   string `json:"email"`
		IDToken string `json:"id_token"`
		Tokens  *struct {
			Email   string `json:"email"`
			IDToken string `json:"id_token"`
		} `json:"tokens"`
		Account *struct {
			Email string `json:"email"`
		} `json:"account"`
	}
	if json.Unmarshal(data, &auth) != nil {
		return ""
	}
	if auth.Tokens != nil {
		if id := firstIdentity(auth.Tokens.Email, JWTEmailClaim(auth.Tokens.IDToken)); id != "" {
			return id
		}
	}
	if id := firstIdentity(auth.Email, JWTEmailClaim(auth.IDToken)); id != "" {
		return id
	}
	if auth.Account != nil {
		return CleanDisplayIdentity(auth.Account.Email)
	}
	return ""
}

func ParseClaudeIdentity(data []byte) string {
	var prefs struct {
		Email        string `json:"email"`
		OAuthAccount *struct {
			EmailAddress string `json:"emailAddress"`
			Email        string `json:"email"`
		} `json:"oauthAccount"`
	}
	if json.Unmarshal(data, &prefs) != nil {
		return ""
	}
	if prefs.OAuthAccount != nil {
		if id := firstIdentity(prefs.OAuthAccount.EmailAddress, prefs.OAuthAccount.Email); id != "" {
			return id
		}
	}
	return CleanDisplayIdentity(prefs.Email)
}

func ResolveDataDirIdentity(provider, dataDir string) string {
	if dataDir == "" {
		return ""
	}
	switch provider {
	case "agy":
		b, ok := readIdentityFile(filepath.Join(dataDir, "antigravity-oauth-token"), true, maxCredentialIdentityBytes)
		if !ok {
			return ""
		}
		return ParseAgyIdentity(b)
	case "codex":
		b, ok := readIdentityFile(filepath.Join(dataDir, "auth.json"), true, maxCredentialIdentityBytes)
		if !ok {
			return ""
		}
		return ParseCodexIdentity(b)
	case "claude":
		b, ok := readIdentityFile(filepath.Join(dataDir, ".claude.json"), false, maxClaudePrefsIdentityBytes)
		if !ok {
			return ""
		}
		return ParseClaudeIdentity(b)
	default:
		return ""
	}
}

func ResolveAccountIdentity(env []string, home, provider, dataDir string, isDefault bool) string {
	if provider == "claude" && isDefault {
		if cfg := EnvValue(env, "CLAUDE_CONFIG_DIR"); cfg != "" {
			if id := ResolveDataDirIdentity("claude", cfg); id != "" {
				return id
			}
		}
		return ResolveDataDirIdentity("claude", home)
	}
	return ResolveDataDirIdentity(provider, dataDir)
}

func ProfileDataRoot(s *Store, home string, prof Profile) (string, bool) {
	root, err := s.ProfileRoot(prof)
	if err != nil {
		return "", false
	}
	switch prof.Provider {
	case "agy":
		resolved, _, err := AgyDataRoot(root, home)
		if err != nil {
			return "", false
		}
		return resolved, true
	case "codex":
		resolved, _, err := CodexDataRoot(root, s.Root)
		if err != nil {
			return "", false
		}
		return resolved, true
	case "claude":
		resolved, _, err := ClaudeDataRoot(root, s.Root)
		if err != nil {
			return "", false
		}
		return resolved, true
	case "opencode":
		cfgDir := filepath.Join(root, "xdg", "config", "opencode")
		if info, err := os.Stat(cfgDir); err == nil && info.IsDir() {
			return cfgDir, true
		}
		return root, true
	default:
		return root, true
	}
}
