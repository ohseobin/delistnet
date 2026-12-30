package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// saved is one GNOME proxy setting, in gsettings' own value syntax.
type saved struct{ Schema, Key, Value string }

const schema = "org.gnome.system.proxy"

var keys = [][2]string{
	{schema + ".http", "host"}, {schema + ".http", "port"},
	{schema + ".https", "host"}, {schema + ".https", "port"},
	{schema, "mode"},
}

func gsettings(args ...string) (string, error) {
	out, err := exec.Command("gsettings", args...).Output()
	if err != nil {
		return "", fmt.Errorf("automatic setup needs GNOME; set your HTTP and HTTPS proxy to 127.0.0.1:%s by hand (%w)", proxyPort, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func snapshot() ([]saved, error) {
	var all []saved
	for _, k := range keys {
		v, err := gsettings("get", k[0], k[1])
		if err != nil {
			return nil, err
		}
		all = append(all, saved{k[0], k[1], v})
	}
	return all, nil
}

func apply(_ []saved, port string) error {
	values := []string{"'127.0.0.1'", port, "'127.0.0.1'", port, "'manual'"}
	for i, k := range keys {
		if _, err := gsettings("set", k[0], k[1], values[i]); err != nil {
			return err
		}
	}
	return nil
}

// restore leaves alone anything the user changed after we connected.
func restore(all []saved, port string) error {
	var errs []error
	for _, s := range all {
		now, err := gsettings("get", s.Schema, s.Key)
		if err != nil {
			return err
		}
		ours := map[string]string{"host": "'127.0.0.1'", "port": port, "mode": "'manual'"}[s.Key]
		if now == ours {
			_, err = gsettings("set", s.Schema, s.Key, s.Value)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func openBrowser(url string) { _ = exec.Command("xdg-open", url).Start() }
