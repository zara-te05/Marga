// Package escritorio tiene la app de `marga desktop` (HTML, CSS y JS), embebida en la CLI.
// editor.js se genera desde fuente/ (ver fuente/package.json); lo demás se escribe a mano.
package escritorio

import "embed"

//go:embed index.html app.css app.js editor.js icono.svg
var FS embed.FS
