package main

import (
	"os/exec"
	"strings"
)

type saved struct {
	Service, Kind, Server, Port string
	Enabled                     bool
}

func run(args ...string) (string, error) {
	out, err := exec.Command("/usr/sbin/networksetup", args...).CombinedOutput()
	return string(out), err
}

func snapshot() ([]saved, error) {
	list, err := run("-listallnetworkservices")
	if err != nil {
		return nil, err
	}
	var all []saved
	for i, s := range strings.Split(strings.TrimSpace(list), "\n") {
		if i == 0 || strings.HasPrefix(s, "*") {
			continue
		}
		for _, kind := range []string{"webproxy", "securewebproxy"} {
			out, err := run("-get"+kind, s)
			if err != nil {
				return nil, err
			}
			v := map[string]string{}
			for _, line := range strings.Split(out, "\n") {
				if k, val, ok := strings.Cut(line, ":"); ok {
					v[k] = strings.TrimSpace(val)
				}
			}
			all = append(all, saved{s, kind, v["Server"], v["Port"], v["Enabled"] == "Yes"})
		}
	}
	return all, nil
}

func apply(all []saved, port string) error {
	for _, s := range all {
		if _, err := run("-set"+s.Kind, s.Service, "127.0.0.1", port); err != nil {
			return err
		}
	}
	return nil
}

// restore leaves alone anything the user changed after we connected.
func restore(all []saved, port string) error {
	now, err := snapshot()
	if err != nil {
		return err
	}
	ours := map[string]bool{}
	for _, s := range now {
		ours[s.Service+s.Kind] = s.Server == "127.0.0.1" && s.Port == port
	}
	for _, s := range all {
		if !ours[s.Service+s.Kind] {
			continue
		}
		if s.Server != "" {
			if _, err := run("-set"+s.Kind, s.Service, s.Server, s.Port); err != nil {
				return err
			}
		}
		state := "off"
		if s.Enabled {
			state = "on"
		}
		if _, err := run("-set"+s.Kind+"state", s.Service, state); err != nil {
			return err
		}
	}
	return nil
}

func openBrowser(url string) { _ = exec.Command("open", url).Start() }
