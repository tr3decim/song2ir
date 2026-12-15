//go:build linux

package main

import (
	"errors"
	"os/exec"
	"syscall"
)

func openBrowser(url string) (string, error) {
	candidates := []string{"firefox", "google-chrome-stable", "google-chrome", "chromium", "yandex-browser"}
	for _, name := range candidates {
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
	if p, err := exec.LookPath("xdg-open"); err == nil {
		cmd := exec.Command(p, url)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			return "", err
		}
		go cmd.Wait()
		return "xdg-open (" + p + ")", nil
	}
	return "", errors.New("no browser found")
}
