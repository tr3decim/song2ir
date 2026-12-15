//go:build !windows && !linux

package web

import (
	"errors"
	"os/exec"
	"syscall"
)

func OpenBrowser(url string) (string, error) {
	for _, name := range []string{"xdg-open", "open"} {
		p, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		cmd := exec.Command(p, url)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			continue
		}
		go cmd.Wait()
		return name + " (" + p + ")", nil
	}
	return "", errors.New("no browser found")
}
