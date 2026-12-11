package main

import (
	"ais/core"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const macLaunchAgentLabel = "dev.ais.desktop"

func resolveAutostartArgs(goos, exePath string) []string {
	clean := filepath.Clean(exePath)
	if goos == "darwin" {
		const marker = ".app/Contents/MacOS/"
		if idx := strings.Index(clean, marker); idx > 0 {
			bundlePath := clean[:idx+len(".app")]
			return []string{"/usr/bin/open", "-a", bundlePath}
		}
	}
	return []string{clean}
}

func escapeXML(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func buildLaunchAgentPlist(programArgs []string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	b.WriteString(`<dict>` + "\n")
	b.WriteString(`  <key>Label</key>` + "\n")
	b.WriteString(`  <string>` + macLaunchAgentLabel + `</string>` + "\n")
	b.WriteString(`  <key>ProgramArguments</key>` + "\n")
	b.WriteString(`  <array>` + "\n")
	for _, arg := range programArgs {
		b.WriteString(`    <string>` + escapeXML(arg) + `</string>` + "\n")
	}
	b.WriteString(`  </array>` + "\n")
	b.WriteString(`  <key>RunAtLoad</key>` + "\n")
	b.WriteString(`  <true/>` + "\n")
	b.WriteString(`  <key>KeepAlive</key>` + "\n")
	b.WriteString(`  <false/>` + "\n")
	b.WriteString(`</dict>` + "\n")
	b.WriteString(`</plist>` + "\n")
	return b.String()
}

func buildLinuxAutostartDesktop(exePath string) string {
	return fmt.Sprintf("[Desktop Entry]\nType=Application\nVersion=1.0\nName=AIS Desktop\nComment=Ultra lightweight AI account manager\nExec=%q\nTerminal=false\nX-GNOME-Autostart-enabled=true\n", filepath.Clean(exePath))
}

func syncAutostartAt(goos, home, exePath string, enabled bool) error {
	if home == "" || !filepath.IsAbs(home) {
		return errors.New("absolute home directory required for autostart")
	}
	switch goos {
	case "darwin":
		agentsDir := filepath.Join(home, "Library", "LaunchAgents")
		plistPath := filepath.Join(agentsDir, macLaunchAgentLabel+".plist")
		if !enabled {
			if err := os.Remove(plistPath); err != nil && !os.IsNotExist(err) {
				return err
			}
			return nil
		}
		if err := os.MkdirAll(agentsDir, 0755); err != nil {
			return err
		}
		plist := buildLaunchAgentPlist(resolveAutostartArgs(goos, exePath))
		return core.AtomicWrite(plistPath, []byte(plist))
	case "linux":
		autostartDir := filepath.Join(home, ".config", "autostart")
		entryPath := filepath.Join(autostartDir, "ais-desktop.desktop")
		if !enabled {
			if err := os.Remove(entryPath); err != nil && !os.IsNotExist(err) {
				return err
			}
			return nil
		}
		if err := os.MkdirAll(autostartDir, 0755); err != nil {
			return err
		}
		return core.AtomicWrite(entryPath, []byte(buildLinuxAutostartDesktop(exePath)))
	case "windows":
		const regKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
		if !enabled {
			_ = exec.Command("reg", "delete", regKey, "/v", "AISDesktop", "/f").Run()
			return nil
		}
		return exec.Command("reg", "add", regKey, "/v", "AISDesktop", "/t", "REG_SZ", "/d", fmt.Sprintf(`"%s"`, filepath.Clean(exePath)), "/f").Run()
	default:
		return nil
	}
}

func syncAutostart(home string, enabled bool) error {
	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	return syncAutostartAt(runtime.GOOS, home, exePath, enabled)
}
