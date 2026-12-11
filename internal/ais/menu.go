package ais

import (
	"ais/core"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func menuEnvHas(env []string, key string) bool {
	for _, item := range env {
		name, _, ok := strings.Cut(item, "=")
		if ok && name == key {
			return true
		}
	}
	return false
}

func (a *app) menuTerminal() (*os.File, bool) {
	input, inputOK := a.in.(*os.File)
	output, outputOK := a.errOut.(*os.File)
	if !inputOK || !outputOK || core.EnvValue(a.env, "TERM") == "" || core.EnvValue(a.env, "TERM") == "dumb" {
		return nil, false
	}
	info, err := output.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return nil, false
	}
	return input, true
}

func menuPaint(enabled bool, code, value string) string {
	if !enabled {
		return value
	}
	return "\x1b[" + code + "m" + value + "\x1b[0m"
}

type menuAction struct {
	key   byte
	label string
}

type menuOutcome struct {
	index     int
	hotkey    byte
	cancelled bool
}

func menuView(choices []core.Profile, active map[string]string, selected int, color bool, typed string) string {
	return accountMenuView(choices, nil, active, selected, color, typed, "")
}

func accountMenuView(choices []core.Profile, actions []menuAction, active map[string]string, selected int, color bool, typed string, hotkeyFooter string) string {
	return renderAccountMenu(choices, nil, actions, active, selected, color, typed, hotkeyFooter)
}

func accountColumnWidths(names, emails []string) (hasEmails bool, nameCol, emailCol int) {
	for _, e := range emails {
		if e != "" {
			hasEmails = true
			break
		}
	}
	if !hasEmails {
		return false, 20, 0
	}
	nameCol = 14
	for _, n := range names {
		if w := len([]rune(n)) + 2; w > nameCol {
			nameCol = w
		}
	}
	if nameCol > 24 {
		nameCol = 24
	}
	emailCol = 16
	for _, e := range emails {
		if e == "" {
			continue
		}
		if w := len([]rune(e)) + 2; w > emailCol {
			emailCol = w
		}
	}
	if emailCol > 36 {
		emailCol = 36
	}
	return true, nameCol, emailCol
}

func formatAccountColumns(name, email, status string, hasEmails bool, nameCol, emailCol int, dimEmail bool) string {
	if !hasEmails {
		if status == "" {
			return name
		}
		padding := 20 - len([]rune(name))
		if padding < 2 {
			padding = 2
		}
		return name + strings.Repeat(" ", padding) + status
	}
	if email == "" && status == "" {
		return name
	}
	namePad := nameCol - len([]rune(name))
	if namePad < 2 {
		namePad = 2
	}
	if status == "" {
		styledEmail := email
		if dimEmail {
			styledEmail = menuPaint(true, "2", email)
		}
		return name + strings.Repeat(" ", namePad) + styledEmail
	}
	if email == "" {
		return name + strings.Repeat(" ", namePad+emailCol) + status
	}
	emailPad := emailCol - len([]rune(email))
	if emailPad < 2 {
		emailPad = 2
	}
	styledEmail := email
	if dimEmail {
		styledEmail = menuPaint(true, "2", email)
	}
	return name + strings.Repeat(" ", namePad) + styledEmail + strings.Repeat(" ", emailPad) + status
}

func renderAccountMenu(choices []core.Profile, identities map[string]string, actions []menuAction, active map[string]string, selected int, color bool, typed string, hotkeyFooter string) string {
	var b strings.Builder
	b.WriteString(menuPaint(color, "1;36", "AIS  Select account"))
	b.WriteByte('\n')
	if len(choices) == 0 {
		b.WriteString("\n  No accounts yet.\n")
	}
	names := make([]string, len(choices))
	emails := make([]string, len(choices))
	for i, choice := range choices {
		name := choice.Name
		if name == "default" {
			name = "Original CLI"
		}
		names[i] = name
		emails[i] = identities[choice.Provider+"\x00"+choice.Name]
	}
	hasEmails, nameCol, emailCol := accountColumnWidths(names, emails)
	previous := ""
	for i, choice := range choices {
		if choice.Provider != previous {
			code := "1;34"
			switch choice.Provider {
			case "agy":
				code = "1;35"
			case "codex":
				code = "1;36"
			}
			b.WriteByte('\n')
			b.WriteString(menuPaint(color, code, core.ProviderTitle(choice.Provider)))
			b.WriteByte('\n')
			previous = choice.Provider
		}
		isActive := active[choice.Provider] == choice.Name || (choice.Name == "default" && active[choice.Provider] == "")
		prefix := "  "
		if i == selected {
			prefix = "> "
		}
		status := ""
		if isActive {
			status = "active"
		}
		dimEmail := color && i != selected && !isActive
		label := formatAccountColumns(names[i], emails[i], status, hasEmails, nameCol, emailCol, dimEmail)
		row := fmt.Sprintf("%s%2d  %s", prefix, i+1, label)
		if i == selected {
			row = menuPaint(color, "7", row)
		} else if isActive {
			row = menuPaint(color, "1;32", row)
		}
		b.WriteString(row)
		b.WriteByte('\n')
	}
	if len(actions) > 0 {
		b.WriteByte('\n')
		b.WriteString(menuPaint(color, "1;33", "ACTIONS"))
		b.WriteByte('\n')
		for i, action := range actions {
			idx := len(choices) + i
			prefix := "  "
			if idx == selected {
				prefix = "> "
			}
			padding := 20 - len(action.label)
			if padding < 2 {
				padding = 2
			}
			if idx == selected {
				row := fmt.Sprintf("%s%2d  %s%s[%c]", prefix, idx+1, action.label, strings.Repeat(" ", padding), action.key)
				b.WriteString(menuPaint(color, "7", row))
			} else {
				hint := fmt.Sprintf("[%c]", action.key)
				if color {
					hint = menuPaint(true, "2", hint)
				}
				fmt.Fprintf(&b, "%s%2d  %s%s%s", prefix, idx+1, action.label, strings.Repeat(" ", padding), hint)
			}
			b.WriteByte('\n')
		}
	}
	total := len(choices) + len(actions)
	b.WriteByte('\n')
	if selected >= 0 {
		if hotkeyFooter != "" {
			fmt.Fprintf(&b, "↑/↓ move  Enter select  1-%d direct  %s  q quit: %s", total, hotkeyFooter, typed)
		} else {
			fmt.Fprintf(&b, "↑/↓ move  Enter select  1-%d direct  q quit: %s", total, typed)
		}
	} else {
		if len(actions) > 0 {
			keys := make([]string, 0, len(actions))
			for _, action := range actions {
				keys = append(keys, string(action.key))
			}
			fmt.Fprintf(&b, "Choose account [1-%d, %s, q]: ", total, strings.Join(keys, "/"))
		} else {
			fmt.Fprintf(&b, "Choose account [1-%d, q]: ", total)
		}
	}
	return b.String()
}

func (a *app) chooseAccountOrAction(ctx context.Context, choices []core.Profile, identities map[string]string, actions []menuAction, active map[string]string, hotkeys []byte, hotkeyFooter string) (menuOutcome, error) {
	total := len(choices) + len(actions)
	if total == 0 {
		return menuOutcome{}, errors.New("no profiles; run ais add")
	}
	initial := 0
	for i, choice := range choices {
		if active[choice.Provider] == choice.Name || (choice.Name == "default" && active[choice.Provider] == "") {
			initial = i
			break
		}
	}
	if input, ok := a.menuTerminal(); ok {
		restore, err := beginMenuRaw(input)
		if err == nil {
			return a.keyboardMenuWithHotkeys(ctx, input, restore, total, initial, !menuEnvHas(a.env, "NO_COLOR"), hotkeys, func(selected int, color bool, typed string) string {
				return renderAccountMenu(choices, identities, actions, active, selected, color, typed, hotkeyFooter)
			})
		}
	}
	if _, err := fmt.Fprint(a.errOut, renderAccountMenu(choices, identities, actions, active, -1, false, "", hotkeyFooter)); err != nil {
		return menuOutcome{}, err
	}
	answer, err := a.line("")
	if err != nil {
		return menuOutcome{}, err
	}
	if answer == "q" || answer == "Q" {
		_, err := fmt.Fprintln(a.errOut)
		return menuOutcome{cancelled: true}, err
	}
	if len(answer) == 1 {
		ch := answer[0]
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		for _, hk := range hotkeys {
			if ch == hk {
				return menuOutcome{hotkey: ch}, nil
			}
		}
	}
	n, err := strconv.Atoi(answer)
	if err != nil || n < 1 || n > total {
		return menuOutcome{}, errors.New("invalid selection; no account changed")
	}
	return menuOutcome{index: n - 1}, nil
}

func simpleMenuView(title string, options []string, selected int, color bool, typed string) string {
	var b strings.Builder
	b.WriteString(menuPaint(color, "1;36", title))
	b.WriteString("\n\n")
	for i, option := range options {
		prefix := "  "
		if i == selected {
			prefix = "> "
		}
		row := fmt.Sprintf("%s%2d  %s", prefix, i+1, option)
		if i == selected {
			row = menuPaint(color, "7", row)
		}
		b.WriteString(row)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	if selected >= 0 {
		fmt.Fprintf(&b, "↑/↓ move  Enter select  1-%d direct  q quit: %s", len(options), typed)
	} else {
		fmt.Fprintf(&b, "Choose option [1-%d, q]: ", len(options))
	}
	return b.String()
}

func (a *app) chooseSimple(ctx context.Context, options []string) (int, bool, error) {
	return a.chooseSimpleWithTitle(ctx, "AIS  Choose option", options)
}

func (a *app) chooseSimpleWithTitle(ctx context.Context, title string, options []string) (int, bool, error) {
	if len(options) == 0 {
		return 0, false, errors.New("no profiles; run ais add")
	}
	if input, ok := a.menuTerminal(); ok {
		restore, err := beginMenuRaw(input)
		if err == nil {
			return a.keyboardMenu(ctx, input, restore, len(options), 0, !menuEnvHas(a.env, "NO_COLOR"), func(selected int, color bool, typed string) string {
				return simpleMenuView(title, options, selected, color, typed)
			})
		}
	}
	if _, err := fmt.Fprint(a.errOut, simpleMenuView(title, options, -1, false, "")); err != nil {
		return 0, false, err
	}
	answer, err := a.line("")
	if err != nil {
		return 0, false, err
	}
	if answer == "q" || answer == "Q" {
		_, err := fmt.Fprintln(a.errOut)
		return 0, true, err
	}
	n, err := strconv.Atoi(answer)
	if err != nil || n < 1 || n > len(options) {
		return 0, false, errors.New("invalid selection; no account changed")
	}
	return n - 1, false, nil
}

func (a *app) keyboardMenu(ctx context.Context, input *os.File, restore func() error, count, initial int, color bool, render func(int, bool, string) string) (int, bool, error) {
	outcome, err := a.keyboardMenuWithHotkeys(ctx, input, restore, count, initial, color, nil, render)
	return outcome.index, outcome.cancelled, err
}

func (a *app) keyboardMenuWithHotkeys(ctx context.Context, input *os.File, restore func() error, count, initial int, color bool, hotkeys []byte, render func(int, bool, string) string) (outcome menuOutcome, resultErr error) {
	defer func() {
		if err := restore(); err != nil && resultErr == nil {
			resultErr = err
		}
	}()
	selected := initial
	typed := ""
	view := render(selected, color, typed)
	if _, err := fmt.Fprint(a.errOut, view); err != nil {
		return menuOutcome{}, err
	}
	redraw := func() error {
		next := render(selected, color, typed)
		_, err := fmt.Fprintf(a.errOut, "\r\x1b[%dA\x1b[0J%s", strings.Count(view, "\n"), next)
		view = next
		return err
	}
	escape := 0
	buffer := make([]byte, 32)
	for {
		if ctx.Err() != nil {
			_, err := fmt.Fprintln(a.errOut)
			return menuOutcome{cancelled: true}, err
		}
		n, readErr := readMenuRaw(input, buffer)
		if readErr != nil {
			if errors.Is(readErr, syscall.EINTR) {
				continue
			}
			return menuOutcome{}, readErr
		}
		for _, key := range buffer[:n] {
			if escape == 1 {
				escape = 0
				if key == '[' || key == 'O' {
					escape = 2
					continue
				}
			}
			if escape == 2 {
				escape = 0
				switch key {
				case 'A':
					selected = (selected + count - 1) % count
					typed = ""
					if err := redraw(); err != nil {
						return menuOutcome{}, err
					}
				case 'B':
					selected = (selected + 1) % count
					typed = ""
					if err := redraw(); err != nil {
						return menuOutcome{}, err
					}
				}
				continue
			}
			lower := key
			if lower >= 'A' && lower <= 'Z' {
				lower += 'a' - 'A'
			}
			matchedHotkey := false
			for _, hk := range hotkeys {
				if lower == hk {
					matchedHotkey = true
					break
				}
			}
			switch {
			case key == 27:
				escape = 1
			case key == 'q' || key == 'Q' || key == 3 || key == 4:
				_, err := fmt.Fprintln(a.errOut)
				return menuOutcome{cancelled: true}, err
			case matchedHotkey:
				if _, err := fmt.Fprintln(a.errOut); err != nil {
					return menuOutcome{}, err
				}
				return menuOutcome{hotkey: lower}, nil
			case key == '\r' || key == '\n':
				if typed != "" {
					n, err := strconv.Atoi(typed)
					if err != nil || n < 1 || n > count {
						_, _ = fmt.Fprintln(a.errOut)
						return menuOutcome{}, errors.New("invalid selection; no account changed")
					}
					selected = n - 1
				}
				if _, err := fmt.Fprintln(a.errOut); err != nil {
					return menuOutcome{}, err
				}
				return menuOutcome{index: selected}, nil
			case key == 127 || key == 8:
				if typed != "" {
					typed = typed[:len(typed)-1]
					if err := redraw(); err != nil {
						return menuOutcome{}, err
					}
				}
			case key >= '0' && key <= '9':
				if len(typed) < len(strconv.Itoa(count)) {
					typed += string(key)
					if n, err := strconv.Atoi(typed); err == nil && n >= 1 && n <= count {
						selected = n - 1
					}
					if err := redraw(); err != nil {
						return menuOutcome{}, err
					}
				}
			}
		}
	}
}

func (a *app) waitPostAction(ctx context.Context, allowRefresh bool) (action string, resultErr error) {
	if input, ok := a.menuTerminal(); ok {
		restore, err := beginMenuRaw(input)
		if err == nil {
			defer func() {
				if err := restore(); err != nil && resultErr == nil {
					resultErr = err
				}
			}()
			prompt := "\nEnter/b back  q quit: "
			if allowRefresh {
				prompt = "\nEnter/b back  r refresh  q quit: "
			}
			if _, err := fmt.Fprint(a.errOut, prompt); err != nil {
				return "", err
			}
			buffer := make([]byte, 32)
			for {
				if ctx.Err() != nil {
					_, err := fmt.Fprintln(a.errOut)
					return "quit", err
				}
				n, readErr := readMenuRaw(input, buffer)
				if readErr != nil {
					if errors.Is(readErr, syscall.EINTR) {
						continue
					}
					return "", readErr
				}
				if n == 0 {
					continue
				}
				if n == 1 && buffer[0] == 27 {
					_, err := fmt.Fprintln(a.errOut)
					return "back", err
				}
				for _, key := range buffer[:n] {
					switch key {
					case 'q', 'Q', 3, 4:
						_, err := fmt.Fprintln(a.errOut)
						return "quit", err
					case 'r', 'R':
						if allowRefresh {
							_, err := fmt.Fprintln(a.errOut)
							return "refresh", err
						}
					case 'b', 'B', '\r', '\n':
						_, err := fmt.Fprintln(a.errOut)
						return "back", err
					}
				}
			}
		}
	}
	prompt := "\nAction [b back, q quit]: "
	if allowRefresh {
		prompt = "\nAction [b back, r refresh, q quit]: "
	}
	for {
		answer, err := a.line(prompt)
		if err != nil {
			return "quit", nil
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "", "b":
			return "back", nil
		case "q":
			return "quit", nil
		case "r":
			if allowRefresh {
				return "refresh", nil
			}
		}
	}
}
