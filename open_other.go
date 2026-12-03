//go:build !windows

package main

import "github.com/egoist/mygo"

// platformShellOpenExternal opens link with the system's handler.
func platformShellOpenExternal(link string) error { return mygo.Shell.OpenExternal(link) }

// platformProtocolOpenURL has no separate handler outside Windows.
func platformProtocolOpenURL(link string) error { return mygo.Shell.OpenExternal(link) }
