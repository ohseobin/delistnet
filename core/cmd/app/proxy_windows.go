package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`

type saved struct {
	Name, Type, Value string
	Existed           bool
}

func reg(args ...string) (string, error) {
	c := exec.Command("reg.exe", args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := c.Output()
	return string(out), err
}

func read(name, typ string) saved {
	out, err := reg("query", key, "/v", name)
	if err == nil {
		for _, line := range strings.Split(out, "\n") {
			if _, v, ok := strings.Cut(line, typ); ok {
				return saved{name, typ, strings.TrimSpace(v), true}
			}
		}
	}
	return saved{Name: name, Type: typ}
}

func snapshot() ([]saved, error) {
	return []saved{read("ProxyEnable", "REG_DWORD"), read("ProxyServer", "REG_SZ"), read("ProxyOverride", "REG_SZ")}, nil
}

func set(name, typ, value string) error {
	_, err := reg("add", key, "/v", name, "/t", typ, "/d", value, "/f")
	return err
}

func notify() {
	p := syscall.NewLazyDLL("wininet.dll").NewProc("InternetSetOptionW")
	p.Call(0, 39, 0, 0)
	p.Call(0, 37, 0, 0)
}

func apply(_ []saved, port string) error {
	defer notify()
	if err := set("ProxyServer", "REG_SZ", "127.0.0.1:"+port); err != nil {
		return err
	}
	if err := set("ProxyOverride", "REG_SZ", "<local>"); err != nil {
		return err
	}
	return set("ProxyEnable", "REG_DWORD", "1")
}

func restore(all []saved, port string) error {
	if read("ProxyServer", "REG_SZ").Value != "127.0.0.1:"+port {
		return nil // changed by the user since
	}
	defer notify()
	for _, s := range all {
		if !s.Existed {
			_, _ = reg("delete", key, "/v", s.Name, "/f")
		} else if err := set(s.Name, s.Type, s.Value); err != nil {
			return err
		}
	}
	return nil
}

// openBrowser shows the control screen in its own window (Edge app mode),
// falling back to the default browser.
func openBrowser(url string) {
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		edge := filepath.Join(os.Getenv(env), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(edge); err != nil || os.Getenv(env) == "" {
			continue
		}
		// A profile of its own, so the window size is honoured.
		profile := filepath.Join(filepath.Dir(backupPath()), "window")
		if exec.Command(edge, "--app="+url, "--user-data-dir="+profile, "--window-size=440,820",
			"--no-first-run", "--no-default-browser-check").Start() == nil {
			return
		}
	}
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}
