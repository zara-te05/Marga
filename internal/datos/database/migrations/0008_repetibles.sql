-- =====================================================================
--  Objetos repetibles (la carpeta sql/ del proyecto): `marga push` los envía
--  para que otra persona los apruebe antes de aplicarlos en un entorno protegido.
--
--  `repetible` guarda cada versión de cada archivo. Su identidad es el contenido
--  (checksum): se aprueba una versión, así que cualquier cambio en el archivo
--  pide una aprobación nueva, y una ya aprobada vale en todas las ramas.
-- =====================================================================
CREATE TABLE repetible (
    repetible_id   BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    repositorio_id BIGINT       NOT NULL REFERENCES repositorio (repositorio_id) ON DELETE CASCADE,
    archivo        VARCHAR(500) NOT NULL,              -- dentro de sql/: vistas/ventas.sql
    checksum       CHAR(64)     NOT NULL,              -- el mismo cálculo que hace la CLI
    contenido      TEXT         NOT NULL,
    autor_id       BIGINT       REFERENCES usuario (usuario_id) ON DELETE SET NULL,
    creado_en      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    CONSTRAINT repetible_uq UNIQUE (repositorio_id, archivo, checksum)
);

-- Qué versión de cada archivo tiene hoy cada rama.
CREATE TABLE repetible_rama (
    branch_id      BIGINT       NOT NULL REFERENCES branch (branch_id) ON DELETE CASCADE,
    archivo        VARCHAR(500) NOT NULL,
    repetible_id   BIGINT       NOT NULL REFERENCES repetible (repetible_id) ON DELETE CASCADE,
    actualizado_en TIMESTAMPTZ  NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, archivo)
);
CREATE INDEX repetible_rama_version_idx ON repetible_rama (repetible_id);

CREATE TABLE revision_repetible (
    repetible_id BIGINT      NOT NULL REFERENCES repetible (repetible_id) ON DELETE CASCADE,
    usuario_id   BIGINT      NOT NULL REFERENCES usuario (usuario_id) ON DELETE CASCADE,
    estado       VARCHAR(12) NOT NULL CHECK (estado IN ('aprobado', 'cambios')),
    comentario   TEXT        NOT NULL DEFAULT '',
    fecha        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (repetible_id, usuario_id)
);
