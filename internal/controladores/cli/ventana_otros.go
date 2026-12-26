//go:build !windows

package cli

// ventanaPropia: en Linux y macOS haría falta un compilador de C; ahí se usa un navegador en modo app.
func ventanaPropia(string, string, func()) bool { return false }
