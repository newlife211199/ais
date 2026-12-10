package ais

import (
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
	if !inputOK || !outputOK || envValue(a.env, "TERM") == "" || envValue(a.env, "TERM") == "dumb" {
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

func menuView(choices []profile, active map[string]string, selected int, color bool, typed string) string {
	var b strings.Builder
	b.WriteString(menuPaint(color, "1;36", "AIS  Select account"))
	b.WriteByte('\n')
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
			b.WriteString(menuPaint(color, code, providerTitle(choice.Provider)))
			b.WriteByte('\n')
			previous = choice.Provider
		}
		name := choice.Name
		if name == "default" {
			name = "Original CLI"
		}
		isActive := active[choice.Provider] == choice.Name || (choice.Name == "default" && active[choice.Provider] == "")
		prefix := "  "
		if i == selected {
			prefix = "> "
		}
		row := fmt.Sprintf("%s%2d  %s", prefix, i+1, accountLabel(name, isActive))
		if i == selected {
			row = menuPaint(color, "7", row)
		} else if isActive {
			row = menuPaint(color, "1;32", row)
		}
		b.WriteString(row)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	if selected >= 0 {
		fmt.Fprintf(&b, "↑/↓ move  Enter select  1-%d direct  q quit: %s", len(choices), typed)
	} else {
		fmt.Fprintf(&b, "Choose account [1-%d, q]: ", len(choices))
	}
	return b.String()
}

func (a *app) chooseAccount(ctx context.Context, choices []profile, active map[string]string) (int, bool, error) {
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
			return a.keyboardMenu(ctx, input, restore, len(choices), initial, !menuEnvHas(a.env, "NO_COLOR"), func(selected int, color bool, typed string) string {
				return menuView(choices, active, selected, color, typed)
			})
		}
	}
	if _, err := fmt.Fprint(a.errOut, menuView(choices, active, -1, false, "")); err != nil {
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
	if err != nil || n < 1 || n > len(choices) {
		return 0, false, errors.New("invalid selection; no account changed")
	}
	return n - 1, false, nil
}

func simpleMenuView(options []string, selected int, color bool, typed string) string {
	var b strings.Builder
	b.WriteString(menuPaint(color, "1;36", "AIS  Choose option"))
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
	if len(options) == 0 {
		return 0, false, errors.New("no profiles; run ais add")
	}
	if input, ok := a.menuTerminal(); ok {
		restore, err := beginMenuRaw(input)
		if err == nil {
			return a.keyboardMenu(ctx, input, restore, len(options), 0, !menuEnvHas(a.env, "NO_COLOR"), func(selected int, color bool, typed string) string {
				return simpleMenuView(options, selected, color, typed)
			})
		}
	}
	if _, err := fmt.Fprint(a.errOut, simpleMenuView(options, -1, false, "")); err != nil {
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

func (a *app) keyboardMenu(ctx context.Context, input *os.File, restore func() error, count, initial int, color bool, render func(int, bool, string) string) (index int, cancelled bool, resultErr error) {
	defer func() {
		if err := restore(); err != nil && resultErr == nil {
			resultErr = err
		}
	}()
	selected := initial
	typed := ""
	view := render(selected, color, typed)
	if _, err := fmt.Fprint(a.errOut, view); err != nil {
		return 0, false, err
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
			return 0, true, err
		}
		n, readErr := readMenuRaw(input, buffer)
		if readErr != nil {
			if errors.Is(readErr, syscall.EINTR) {
				continue
			}
			return 0, false, readErr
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
						return 0, false, err
					}
				case 'B':
					selected = (selected + 1) % count
					typed = ""
					if err := redraw(); err != nil {
						return 0, false, err
					}
				}
				continue
			}
			switch {
			case key == 27:
				escape = 1
			case key == 'q' || key == 'Q' || key == 3 || key == 4:
				_, err := fmt.Fprintln(a.errOut)
				return 0, true, err
			case key == '\r' || key == '\n':
				if typed != "" {
					n, err := strconv.Atoi(typed)
					if err != nil || n < 1 || n > count {
						_, _ = fmt.Fprintln(a.errOut)
						return 0, false, errors.New("invalid selection; no account changed")
					}
					selected = n - 1
				}
				if _, err := fmt.Fprintln(a.errOut); err != nil {
					return 0, false, err
				}
				return selected, false, nil
			case key == 127 || key == 8:
				if typed != "" {
					typed = typed[:len(typed)-1]
					if err := redraw(); err != nil {
						return 0, false, err
					}
				}
			case key >= '0' && key <= '9':
				if len(typed) < len(strconv.Itoa(count)) {
					typed += string(key)
					if n, err := strconv.Atoi(typed); err == nil && n >= 1 && n <= count {
						selected = n - 1
					}
					if err := redraw(); err != nil {
						return 0, false, err
					}
				}
			}
		}
	}
}
