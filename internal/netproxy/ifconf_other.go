//go:build !linux

package netproxy

import "errors"

func ifconfIfaces() ([]LANInterface, error) { return nil, errors.ErrUnsupported }
