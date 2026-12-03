//go:build windows

package main

import (
	"os/exec"
	"syscall"

	"github.com/egoist/mygo"
)

// platformShellOpenExternal opens link with ShellExecute.
func platformShellOpenExternal(link string) error { return mygo.Shell.OpenExternal(link) }

// platformProtocolOpenURL hands link to the handler registered for its
// scheme, without ShellExecute's URL length limit. rundll32 takes the link
// as one argument, as a browser's command line would.
func platformProtocolOpenURL(link string) error {
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", link)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return cmd.Start()
}
