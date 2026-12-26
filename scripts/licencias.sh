#!/usr/bin/env bash
# Regenera LICENCIAS-TERCEROS.txt con las licencias de lo que va dentro de los
# ejecutables. Córrelo desde la raíz cuando cambien las dependencias de go.mod.
set -euo pipefail
salida=LICENCIAS-TERCEROS.txt
modulos=$(for so in linux windows darwin; do
  GOOS=$so go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/...
done | LC_ALL=C sort -u)
separador=$(printf '=%.0s' {1..78})
{
  echo "Marga incluye el siguiente software de terceros, cada uno con su propia licencia."
  echo "El código fuente de cada módulo está en la dirección que se indica (en su versión)."
  echo
  echo "Generado por scripts/licencias.sh: no lo edites a mano."
  printf '\n%s\nGo (biblioteca estándar) · https://go.dev\n%s\n\n' "$separador" "$separador"
  cat "$(go env GOROOT)/LICENSE"
  while IFS='|' read -r modulo version dir; do
    printf '\n%s\n%s %s · https://pkg.go.dev/%s\n%s\n' "$separador" "$modulo" "$version" "$modulo" "$separador"
    hay=0
    # scripts/licencias/: las de módulos cuya versión no la trae (la agregaron después en su repo).
    for f in "$dir"/LICEN[CS]E* "$dir"/COPYING* "$dir"/NOTICE* "scripts/licencias/${modulo//\//_}.txt"; do
      [ -f "$f" ] || continue
      hay=1
      echo
      tr -d '\r' < "$f"
      echo
    done
    if [ "$hay" = 0 ]; then echo "falta la licencia de $modulo" >&2; exit 1; fi
  done <<< "$modulos"
  printf '\n%s\nTailwind CSS (estilos de la web) · https://tailwindcss.com\n%s\n\n' "$separador" "$separador"
  cat <<'MIT'
MIT License

Copyright (c) Tailwind Labs, Inc.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
MIT
  printf '\n%s\nCodeMirror, Lezer, style-mod, crelt y w3c-keyname (editor de marga desktop) · https://codemirror.net\n%s\n\n' "$separador" "$separador"
  cat scripts/licencias/codemirror.txt
  printf '\n%s\nBesley, Archivo y Commit Mono (tipografías de marga desktop) · https://fontsource.org\n%s\n\n' "$separador" "$separador"
  cat scripts/licencias/letras.txt
  printf '\n%s\nMicrosoft WebView2Loader (ventana de marga desktop en Windows) · https://aka.ms/webview2\n%s\n\n' "$separador" "$separador"
  tr -d '\r' < "$(go list -m -f '{{.Dir}}' github.com/jchv/go-webview2)/webviewloader/sdk/LICENSE.txt"
} > "$salida"
echo "$salida: $(wc -l <<< "$modulos") módulos"
