//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func startDetached(p string, args ...string) error {
	cmd := exec.Command(p, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func openBrowser(url string) (string, error) {
	names := []string{"firefox", "chrome", "google-chrome", "msedge", "yandex-browser"}
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil {
			if err := startDetached(p, url); err == nil {
				return name + " (" + p + ")", nil
			}
		}
	}
	programFiles := os.Getenv("ProgramFiles")
	if programFiles == "" {
		programFiles = `C:\Program Files`
	}
	programFilesX86 := os.Getenv("ProgramFiles(x86)")
	if programFilesX86 == "" {
		programFilesX86 = `C:\Program Files (x86)`
	}
	localAppData := os.Getenv("LOCALAPPDATA")
	known := []string{
		filepath.Join(programFiles, "Mozilla Firefox", "firefox.exe"),
		filepath.Join(programFiles, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(programFilesX86, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(programFiles, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(programFilesX86, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(programFiles, "Yandex", "YandexBrowser", "Application", "browser.exe"),
	}
	if localAppData != "" {
		known = append(known, filepath.Join(localAppData, "Yandex", "YandexBrowser", "Application", "browser.exe"))
	}
	for _, p := range known {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if err := startDetached(p, url); err == nil {
			return filepath.Base(p) + " (" + p + ")", nil
		}
	}
	if err := startDetached("rundll32", "url.dll,FileProtocolHandler", url); err == nil {
		return "rundll32 url.dll,FileProtocolHandler", nil
	}
	if err := startDetached("cmd", "/c", "start", "", url); err == nil {
		return "cmd /c start", nil
	}
	return "", errors.New("no browser found")
}
