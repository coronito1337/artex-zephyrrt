package db

import (
	"errors"
	"strings"
)

// Task tool packs. A pack is a task-scoped filter over the tools already bound
// to the worker: it can remove a known built-in tool, never add one. "auto" is
// the compatibility default and keeps the complete bound list.
const (
	ToolPackAuto    = "auto"
	ToolPackWeb     = "web"
	ToolPackNetwork = "network"
	ToolPackMobile  = "mobile"
	ToolPackCode    = "code"
)

var ErrToolPackInvalid = errors.New("invalid tool_pack: must be auto, web, network, mobile or code")

// NormalizeToolPack validates and canonicalizes a task tool pack. An empty
// value is the historical behavior and becomes "auto".
func NormalizeToolPack(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", ToolPackAuto:
		return ToolPackAuto, nil
	case ToolPackWeb:
		return ToolPackWeb, nil
	case ToolPackNetwork:
		return ToolPackNetwork, nil
	case ToolPackMobile:
		return ToolPackMobile, nil
	case ToolPackCode:
		return ToolPackCode, nil
	default:
		return "", ErrToolPackInvalid
	}
}
