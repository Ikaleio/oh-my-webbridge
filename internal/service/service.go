package service

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const label = "app.oh-my-webbridge"

func escapeXML(s string) string {
	var out bytes.Buffer
	_ = xml.EscapeText(&out, []byte(s))
	return out.String()
}
func systemdQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, "\n", `\n`, "\r", `\r`).Replace(s) + `"`
}

// windowsQuote quotes one argument of a Windows command line. Backslashes
// before the closing quote are doubled so they stay literal; a path cannot
// contain a double quote.
func windowsQuote(s string) (string, error) {
	if strings.ContainsAny(s, "\"\r\n") {
		return "", fmt.Errorf("unsupported character in %q", s)
	}
	trailing := len(s) - len(strings.TrimRight(s, `\`))
	return `"` + s + strings.Repeat(`\`, trailing) + `"`, nil
}

// windowsDir is the Windows directory, which holds the console host.
func windowsDir() string {
	if dir := os.Getenv("SystemRoot"); dir != "" {
		return dir
	}
	return `C:\Windows`
}

// Template returns the login entry for platform: a launchd property list, a
// systemd user unit, or the command of the Windows Run key value. On Windows
// the daemon runs under a headless console host, so no window opens at login,
// and --home passes the configuration directory that the Run key cannot set
// as an environment variable. The command holds resolved paths and is stored
// as REG_SZ, so a % in a path stays literal.
func Template(platform, executable, dir string) (string, error) {
	switch platform {
	case "darwin":
		return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>`+label+`</string>
<key>ProgramArguments</key><array><string>%s</string><string>serve</string></array>
<key>EnvironmentVariables</key><dict><key>OMW_HOME</key><string>%s</string></dict>
<key>RunAtLoad</key><true/><key>KeepAlive</key><true/>
<key>ThrottleInterval</key><integer>5</integer>
<key>ProcessType</key><string>Background</string>
<key>StandardErrorPath</key><string>/dev/null</string>
<key>StandardOutPath</key><string>/dev/null</string>
</dict></plist>
`, escapeXML(executable), escapeXML(dir)), nil
	case "linux":
		return fmt.Sprintf(`[Unit]
Description=oh-my-webbridge local browser bridge
After=network.target
StartLimitIntervalSec=60
StartLimitBurst=5

[Service]
ExecStart=%s serve
Environment=%s
Restart=on-failure
RestartSec=3
UMask=0077
NoNewPrivileges=true

[Install]
WantedBy=default.target
`, systemdQuote(executable), systemdQuote("OMW_HOME="+dir)), nil
	case "windows":
		exe, err := windowsQuote(executable)
		if err != nil {
			return "", err
		}
		home, err := windowsQuote(dir)
		if err != nil {
			return "", err
		}
		conhost, err := windowsQuote(windowsDir() + `\System32\conhost.exe`)
		if err != nil {
			return "", err
		}
		return conhost + ` --headless ` + exe + ` serve --home ` + home, nil
	default:
		return "", fmt.Errorf("login services are supported on macOS, Linux and Windows, not %s", platform)
	}
}

// entry is the file of the launchd or systemd login entry.
func entry(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "LaunchAgents", label+".plist")
	}
	return filepath.Join(home, ".config", "systemd", "user", "oh-my-webbridge.service")
}

// Install registers the daemon to start at login. launchd and systemd also
// start it now; installing again replaces the entry.
func Install(dir string) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return err
	}
	content, err := Template(runtime.GOOS, executable, dir)
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return setRunValue(content)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := entry(home)
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(path, []byte(content), 0600); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		domain := "gui/" + strconv.Itoa(os.Getuid())
		// A loaded entry must be unloaded before launchd reads the new file.
		_ = exec.Command("launchctl", "bootout", domain+"/"+label).Run()
		return run("launchctl", "bootstrap", domain, path)
	}
	if err = run("systemctl", "--user", "daemon-reload"); err != nil {
		return err
	}
	return run("systemctl", "--user", "enable", "--now", "oh-my-webbridge.service")
}

// Uninstall removes the login entry. launchd and systemd stop the daemon they
// started; on Windows the caller stops a running daemon.
func Uninstall() error {
	if runtime.GOOS == "windows" {
		return deleteRunValue()
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return fmt.Errorf("login services are supported on macOS, Linux and Windows, not %s", runtime.GOOS)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := entry(home)
	if _, err = os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no login service is installed at %s", path)
	} else if err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		_ = exec.Command("launchctl", "bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+label).Run()
		return os.Remove(path)
	}
	if err = run("systemctl", "--user", "disable", "--now", "oh-my-webbridge.service"); err != nil {
		return err
	}
	if err = os.Remove(path); err != nil {
		return err
	}
	return run("systemctl", "--user", "daemon-reload")
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
