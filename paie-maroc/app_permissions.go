package main

import (
	"net"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/osperm"
)

func (app *App) permissionOptions() osperm.Options {
	options := osperm.Options{OS: goruntime.GOOS}
	if app.printingConfigPath != "" {
		options.DataDir = filepath.Dir(app.printingConfigPath)
	}
	if executable, err := os.Executable(); err == nil {
		options.Executable = executable
	}
	if app.pointerManager != nil {
		config := app.pointerManager.CurrentConfig()
		if config.Hook.Enabled {
			options.CollectorPort = config.Hook.Port
		}
	}
	if app.store != nil {
		if devices, err := app.store.ListAttendanceDevices(app.ctx); err == nil {
			for _, device := range devices {
				if device.Transport != "wireguard" && device.Host != "" && device.Port > 0 {
					options.DeviceHosts = append(options.DeviceHosts, net.JoinHostPort(device.Host, strconv.Itoa(device.Port)))
				}
			}
		}
	}
	return options
}

// GetSystemPermissions lists the OS permissions the application relies on and their state.
func (app *App) GetSystemPermissions() ([]osperm.Check, error) {
	if _, err := app.requireAuthenticated(); err != nil {
		return nil, err
	}
	return osperm.New().Checks(app.ctx, app.permissionOptions()), nil
}

// RequestSystemPermission opens the OS prompt (UAC, System Settings) for one permission.
func (app *App) RequestSystemPermission(id string) (osperm.Check, error) {
	if _, err := app.requireAdmin(); err != nil {
		return osperm.Check{}, err
	}
	return osperm.New().Request(app.ctx, id, app.permissionOptions())
}
