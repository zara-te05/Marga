package escritorio

import (
	"os/exec"
	"syscall"
)

// aparte: Ctrl+C en la terminal cierra la app, pero no el comando que esté corriendo.
func aparte(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP, HideWindow: true}
}
