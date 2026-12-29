# Pendientes de Marga

_Actualizado: 26 de diciembre de 2026. Complementa a [estado.md](estado.md)._

Orden sugerido: de arriba abajo. 

---

## 1. Orden del repositorio

- [x] Commits por tema y `fase-seguridad` en `main` (PR #2 y #3).
- [x] Los `.sql` y la guía de estudio, en `docs/bd/`; `bin/` está en `.gitignore`.
- [x] La corrección de SQL Server y la rama `sandbox`, en `main` (PR #4).

## 2. Sandbox: base virtual efímera

Crear, trabajar, decidir y destruir siempre. Lo que se sube es la migración, no la base.

- [x] `crear`, `probar`, `aceptar`, `descartar` y `limpiar`, en los tres motores.
- [x] Ctrl+C durante `crear` borra la base a medias.
- [x] `probar` y `aceptar` se detienen si el sandbox tiene cambios sin convertir en migración.
- [x] `aceptar` se detiene si dev tiene drift, y el sandbox sigue ahí.
- [ ] Clonar dev con datos (hoy se arma desde las migraciones; `--seeds` carga los de prueba).
- [ ] Contenedor Docker efímero, para fijar la versión exacta del motor.

## 3. Funcionalidad del núcleo

- [x] Renombres de tablas, columnas y valores de ENUM: `commit` los sugiere, pregunta o los toma de `--renombrar`.
- [x] Quitar o reordenar valores de un ENUM (recrea el tipo y convierte las columnas).
- [x] `commit --concurrente` para un índice por migración. (No es automático: dev no sabe qué tablas son grandes en prod.)
- [ ] Migraciones de datos largas por lotes.
- [x] Particiones, RLS, permisos, comentarios y dominios en `commit`, `drift` y `adoptar`.
- [x] SQL Server: `SECURITY POLICY` (RLS) y funciones de partición.
- [ ] `marga checkout` también en proyectos con git.

## 4. Motores

- [x] Bases por rama en MySQL y en SQL Server.
- [ ] Probar MariaDB.
- [x] Probar SQL Server 2017 y 2019 (workflow aparte).
- [ ] Probar Azure SQL (necesita una cuenta de Azure).
- [x] SQL Server: secuencias, sinónimos y tipos de tabla.
- [ ] SQL Server: tablas temporales (`SYSTEM_VERSIONING`).
- [ ] SQLite.
- [ ] MongoDB (al final: versionar validadores e índices).

## 5. Servidor y web

- [x] Que la web revise los objetos repetibles (`sql/`) y se apliquen en entornos con aprobación.
- [x] Pruebas e2e de la web en un navegador (`tests/web`).

## App de escritorio

- [x] `marga desktop`: bases, editor de SQL y cambios, en una ventana del navegador en modo app.
- [x] El mosaico: cada base, una hilera de color; cada migración, un cuadro. Modo oscuro y claro.
- [x] Los cambios dichos en palabras y un nombre sugerido para la migración.
- [x] Sandboxes, diagrama del esquema, `push`, `pull` y sesión del servidor.
- [x] Ventana propia en Windows (WebView2, sin compilador de C).
- [ ] Ventana propia en Linux y macOS (necesita un compilador de C; la de macOS, además, una Mac).
- [ ] Acceso directo en el menú Inicio y en el escritorio.

## 6. Calidad y CI

- [x] Pruebas unitarias en Windows en el CI (en macOS solo se compila).
- [ ] Pruebas de integración en Windows.
- [ ] `adoptar` y `verificar` para los motores que se agreguen después.

## 7. Publicación

- [ ] Crear los repos `scoop-marga` y `homebrew-tap`, el fork de `winget-pkgs` y el secreto `MARGA_PUBLICAR_TOKEN`.
- [x] Licencia Apache 2.0, con los avisos de terceros dentro de los paquetes y la imagen.
- [ ] Siguiente tag (ya existen `v0.1.0` y `v0.2.0`) y comprobar el workflow Release y la imagen Docker.

## 8. Opcional

- [ ] Editor estilo NeoVim dentro de `marga ui`.
