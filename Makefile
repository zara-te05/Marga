# Atajos para Linux/macOS (en Windows usa los comandos de go directamente).
.PHONY: compilar probar probar-integracion probar-e2e probar-web probar-todo css servidor bd

BD_PRUEBAS ?= postgres://marga:marga@localhost:5432/marga?sslmode=disable
MYSQL_PRUEBAS ?= mysql://root:marga@127.0.0.1:3306/mysql
SQLSERVER_PRUEBAS ?= sqlserver://sa:Marga_Clave123@127.0.0.1:1433?database=master&encrypt=disable

compilar:            ## compila marga y marga-server en bin/
	go build -o bin/ ./cmd/...

probar:              ## pruebas unitarias: tests/unit (sin base de datos)
	go test ./tests/unit/...

probar-integracion:  ## tests/integracion: necesita PostgreSQL, MySQL y SQL Server (make bd)
	MARGA_TEST_DB_URL=$${MARGA_TEST_DB_URL:-$(BD_PRUEBAS)} MARGA_TEST_MYSQL_URL=$${MARGA_TEST_MYSQL_URL:-$(MYSQL_PRUEBAS)} MARGA_TEST_SQLSERVER_URL="$${MARGA_TEST_SQLSERVER_URL:-$(SQLSERVER_PRUEBAS)}" go test -count=1 ./tests/integracion/...

probar-e2e:          ## tests/e2e: la CLI completa contra un servidor real; necesita PostgreSQL
	MARGA_TEST_DB_URL=$${MARGA_TEST_DB_URL:-$(BD_PRUEBAS)} go test -count=1 ./tests/e2e/...

probar-web:          ## tests/web: la web en un navegador (Playwright); necesita PostgreSQL y Node
	cd tests/web && npm ci --no-audit --no-fund && npx playwright install chromium && MARGA_TEST_DB_URL=$${MARGA_TEST_DB_URL:-$(BD_PRUEBAS)} npx playwright test

probar-todo:         ## todas las de Go (las de la web van aparte: probar-web)
	MARGA_TEST_DB_URL=$${MARGA_TEST_DB_URL:-$(BD_PRUEBAS)} MARGA_TEST_MYSQL_URL=$${MARGA_TEST_MYSQL_URL:-$(MYSQL_PRUEBAS)} MARGA_TEST_SQLSERVER_URL="$${MARGA_TEST_SQLSERVER_URL:-$(SQLSERVER_PRUEBAS)}" go test -count=1 ./...

css:                 ## regenera internal/vistas/web/assets/css/marga.css
	cd internal/vistas/web && npm install --no-audit --no-fund && npm run css

servidor:            ## servidor con datos demo y el front leído de disco
	MARGA_WEB_DIR=./internal/vistas/web go run ./cmd/marga-server -seed

bd:                  ## PostgreSQL, MySQL y SQL Server de desarrollo en Docker
	docker compose -f docker-compose.dev.yml up -d
