# Pruebas de la web

Abren Marga en Chromium con [Playwright](https://playwright.dev). Necesitan Go, Node 20 o más y un
PostgreSQL donde se puedan crear bases (el de `docker-compose.dev.yml` sirve).

```powershell
cd tests/web
npm ci
npx playwright install chromium   # solo la primera vez
$env:MARGA_TEST_DB_URL = "postgres://marga:marga@localhost:5432/marga?sslmode=disable"
npx playwright test               # todas
npx playwright test commits       # un archivo
npx playwright test --ui          # verlas paso a paso
```

Playwright levanta el servidor solo (`servidor/main.go`, puerto 8097; se cambia con `MARGA_WEB_PUERTO`)
sobre una base nueva `marga_web_8097`, y la borra al terminar.

- `apoyo.js`: `persona('Ana')` crea una cuenta; con ella se preparan proyectos, migraciones y entornos por
  la API, y `entrar(page)` abre su sesión. Cada prueba crea lo suyo, así que corren en paralelo.
- **Toda prueba falla si la página lanza un error de JavaScript** o el servidor responde 5xx.
- Si agregas una página, agrégala también a `demo.spec.js` (una prueba te lo recuerda) y a `seguridad.spec.js`.
- Si algo falla, en `.salida/` quedan la captura, la traza (`npx playwright show-trace …`) y `servidor.log`.
