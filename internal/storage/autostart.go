package storage

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	autoStartKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	autoStartValName = "DinoMusic"
)

func IsAutoStartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, autoStartKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(autoStartValName)
	return err == nil && strings.TrimSpace(val) != ""
}

func SetAutoStartEnabled(enabled bool) bool {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, autoStartKeyPath, registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	if enabled {
		exe, err := os.Executable()
		if err != nil || exe == "" {
			return false
		}
		return k.SetStringValue(autoStartValName, `"`+exe+`"`) == nil
	}
	err = k.DeleteValue(autoStartValName)
	return err == nil || err == registry.ErrNotExist
}
