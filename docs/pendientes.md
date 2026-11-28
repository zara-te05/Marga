# Pendientes de Marga

_Creado: 28 de noviembre de 2026. Complementa a [estado.md](estado.md)._

Orden sugerido: de arriba abajo. Lo marcado con **(nuevo)** no estaba en `estado.md`.

---

## 1. Orden del repositorio

- [ ] Commitear el trabajo sin commit (27 archivos: `adoptar`, `init`, `migrar`, `generar`, `verificar`, motor, riesgo, docs) en commits por tema. **(nuevo)**
- [ ] Mezclar `fase-seguridad` y `fase-ramas` a `main` y limpiar ramas. **(nuevo)**
- [ ] Unificar los `.sql` de la raíz (`Marga_BD`, `Marga_Completo`, `Marga_Pruebas`) y `Claude outputs/` en una sola carpeta (`docs/bd/`). **(nuevo)**
- [ ] Decidir qué se versiona del PDF de la guía de estudio y confirmar que `bin/` está en `.gitignore`. **(nuevo)**
- [ ] Correr `make probar-todo` y confirmar que todo pasa tras los cambios. **(nuevo)**

## 2. Sandbox: base virtual efímera (nuevo)

Crear, trabajar, decidir y destruir siempre. Lo que se sube es la migración, no la base.

- [ ] `marga sandbox`: crea una base efímera clonada de dev (prefijo `marga_sbx_`, con caducidad).
- [ ] `marga sandbox probar`: aplica up, down y up otra vez, análisis de riesgo, seeds y pruebas.
- [ ] `marga sandbox aceptar`: sube la migración (`push`) y destruye el sandbox.
- [ ] `marga sandbox descartar`: destruye el sandbox sin dejar rastro.
- [ ] `marga sandbox limpiar`: borra sandboxes huérfanos.
- [ ] Destrucción garantizada (`defer`, Ctrl+C, cierre inesperado).
- [ ] Clonar solo el esquema por defecto; datos solo con confirmación explícita, nunca de `prod` sin pedirla.
- [ ] Detectar drift de dev al momento de aceptar.
- [ ] Backend 1: base temporal en el mismo servidor (Postgres con `TEMPLATE` o `pg_dump --schema-only`).
- [ ] Backend 2: contenedor Docker efímero (MySQL y SQL Server, y versiones específicas del motor).

## 3. Funcionalidad del núcleo

- [ ] Detectar renombres de columnas y tablas (hoy `commit` los ve como borrar y crear).
- [ ] Quitar o renombrar valores de un ENUM (hoy solo agrega).
- [ ] `CREATE INDEX CONCURRENTLY` automático en tablas grandes.
- [ ] Migraciones de datos largas por lotes.
- [ ] Particiones, RLS, `GRANT`, `COMMENT ON` y `CREATE DOMAIN` en `commit`, `drift` y `adoptar`.
- [ ] `marga checkout` también en proyectos con git.

## 4. Motores

- [ ] Bases por rama en MySQL (dump y restore) y en SQL Server.
- [ ] Probar MariaDB.
- [ ] Probar SQL Server 2017, 2019 y Azure SQL (las pruebas usan 2022).
- [ ] SQL Server: secuencias, sinónimos, tipos de tabla y tablas temporales.
- [ ] SQLite.
- [ ] MongoDB (al final: versionar validadores e índices).

## 5. Servidor y web

- [ ] Que la web revise los objetos repetibles (`sql/`); hoy no se aplican en entornos con aprobación.
- [ ] Pruebas e2e de la web (hoy solo hay e2e de la CLI).

## 6. Calidad y CI

- [ ] Correr las pruebas en Windows y macOS en el CI (hoy solo compila).
- [ ] `adoptar` y `verificar` para los motores que se agreguen después.

## 7. Publicación

- [ ] Crear los repos `scoop-marga` y `homebrew-tap`, el fork de `winget-pkgs` y el secreto `MARGA_PUBLICAR_TOKEN`.
- [ ] Elegir licencia (hoy `Proprietary`).
- [ ] Primer tag (`v0.4.0`) y comprobar el workflow Release e imagen Docker.

## 8. Opcional

- [ ] Editor estilo NeoVim dentro de `marga ui`.
