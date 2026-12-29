package cli

import (
	"runtime"

	webview2 "github.com/jchv/go-webview2"
)

// ventanaPropia abre la app en una ventana de Windows (con WebView2, que viene con Windows 11 y
// con Edge) y espera a que se cierre. false: no hay WebView2 y hay que usar un navegador.
func ventanaPropia(url, datos string, abierta func()) bool {
	// Las ventanas de Windows solo responden en el hilo que las creó.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:      datos,
		AutoFocus:     true,
		WindowOptions: webview2.WindowOptions{Title: "Marga", Width: 1360, Height: 880, Center: true},
	})
	if w == nil {
		return false
	}
	defer w.Destroy()
	w.SetSize(900, 600, webview2.HintMin)
	w.Navigate(url)
	abierta()
	w.Run()
	return true
}
