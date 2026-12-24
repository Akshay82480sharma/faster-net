//go:build !windows

package hotspot

import "errors"

func GetStatus(forceRefresh bool) (*Status, error) {
	return &Status{Supported: false, Error: "Mobile hotspot sharing only supported on Windows"}, nil
}

func Start() (*Status, error) {
	return nil, errors.New("mobile hotspot sharing only supported on Windows")
}

func Stop() (*Status, error) {
	return nil, errors.New("mobile hotspot sharing only supported on Windows")
}

func Configure(ssid, password string) (*Status, error) {
	return nil, errors.New("mobile hotspot sharing only supported on Windows")
}

func Bond() (*Status, error) {
	return nil, errors.New("mobile hotspot sharing only supported on Windows")
}
