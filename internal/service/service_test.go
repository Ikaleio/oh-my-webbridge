package service

import (
	"strings"
	"testing"
)

func TestWindowsEntryQuotesPaths(t *testing.T) {
	t.Setenv("SystemRoot", `C:\Windows`)
	for _, tc := range []struct{ executable, dir, want string }{
		{
			`C:\Users\Ada Lovelace\AppData\Local\Programs\oh-my-webbridge\omw.exe`,
			`C:\Users\Ada Lovelace\AppData\Roaming\oh-my-webbridge`,
			`"C:\Windows\System32\conhost.exe" --headless "C:\Users\Ada Lovelace\AppData\Local\Programs\oh-my-webbridge\omw.exe" serve --home "C:\Users\Ada Lovelace\AppData\Roaming\oh-my-webbridge"`,
		},
		// A closing quote after backslashes needs them doubled to stay literal.
		{`D:\omw.exe`, `D:\`, `"C:\Windows\System32\conhost.exe" --headless "D:\omw.exe" serve --home "D:\\"`},
		// The value is REG_SZ: a percent sign in a path is not expanded.
		{`D:\%TEMP%\omw.exe`, `D:\%TEMP%`, `"C:\Windows\System32\conhost.exe" --headless "D:\%TEMP%\omw.exe" serve --home "D:\%TEMP%"`},
	} {
		got, err := Template("windows", tc.executable, tc.dir)
		if err != nil || got != tc.want {
			t.Errorf("Template(%q, %q) = %q, %v; want %q", tc.executable, tc.dir, got, err, tc.want)
		}
	}
	if _, err := Template("windows", `C:\omw.exe`, "C:\\a\"b"); err == nil {
		t.Error("accepted a double quote in a path")
	}
}

func TestEntriesRunServeWithTheConfigurationDirectory(t *testing.T) {
	for _, platform := range []string{"darwin", "linux"} {
		got, err := Template(platform, "/opt/omw/bin/omw", "/home/ada/.config/oh-my-webbridge")
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{"/opt/omw/bin/omw", "serve", "OMW_HOME", "/home/ada/.config/oh-my-webbridge"} {
			if !strings.Contains(got, part) {
				t.Errorf("%s entry lacks %q:\n%s", platform, part, got)
			}
		}
	}
	if _, err := Template("plan9", "omw", "dir"); err == nil {
		t.Error("accepted an unsupported platform")
	}
}
