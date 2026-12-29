// Package escritorio tiene la app de `marga desktop` (HTML, CSS, JS y tipografías), embebida en la CLI.
// editor.js se genera desde fuente/ (ver fuente/package.json); lo demás se escribe a mano.
package escritorio

import "embed"

//go:embed index.html app.css *.js icono.svg letras
var FS embed.FS
