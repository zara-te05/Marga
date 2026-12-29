import { readFile, writeFile, mkdir } from 'node:fs/promises';
import { pathToFileURL } from 'node:url';
import { resolve } from 'node:path';
import { test, expect } from '@playwright/test';

// El módulo es del navegador (.js sin "type"): se copia como .mjs para importarlo aquí.
let F;
test.beforeAll(async ({}, info) => {
  const copia = resolve('.salida', `frases-${info.workerIndex}.mjs`);
  await mkdir(resolve('.salida'), { recursive: true });
  await writeFile(copia, await readFile('../../internal/vistas/escritorio/frases.js'));
  F = await import(pathToFileURL(copia));
});

// Los cambios como los escribe internal/modelos/esquema. Si agregas uno allá, agrégalo aquí.
const CASOS = [
  ['+ tabla facturas (4 columnas)', 'Creaste la tabla facturas', 'crear tabla facturas'],
  ['- tabla cupones', 'Borraste la tabla cupones', 'borrar tabla cupones'],
  ['+ partición ventas_2026 de ventas (FOR VALUES FROM (1) TO (2))', 'Creaste la partición ventas_2026 de ventas'],
  ['+ columna clientes.telefono character varying(20)', 'Agregaste la columna telefono en clientes', 'agregar telefono en clientes'],
  ['+ columna dbo.clientes.telefono varchar(20)', 'Agregaste la columna telefono en dbo.clientes'],
  ['- columna clientes.fax', 'Borraste la columna fax de clientes', 'borrar fax de clientes'],
  ['~ columna pedidos.total: tipo integer → numeric(10,2)', 'Cambiaste el tipo de total en pedidos, de integer a numeric(10,2)', 'cambiar tipo de total en pedidos'],
  ['~ columna clientes.email: ahora acepta NULL', 'Permitiste que email quede sin valor en clientes'],
  ['~ columna clientes.email: ahora es NOT NULL', 'Volviste obligatoria la columna email en clientes'],
  ['~ columna clientes.id: identidad cambió', 'Cambiaste la numeración automática de id en clientes'],
  ['~ columna pedidos.estado: default "" → "nuevo"', 'Cambiaste el valor inicial de estado en pedidos'],
  ['~ columna pedidos.estado: default "nuevo" → ""', 'Quitaste el valor inicial de estado en pedidos'],
  ['~ llave primaria de t: (a) → (a, b)', 'Cambiaste la llave primaria de t'],
  ['+ llave foránea pedidos(cliente_id) → clientes', 'Agregaste la relación de pedidos con clientes', 'agregar relación de pedidos con clientes'],
  ['- llave foránea pedidos(cliente_id) → clientes', 'Quitaste la relación de pedidos con clientes'],
  ['+ UNIQUE (email) en clientes', 'Agregaste la regla de no repetir email en clientes'],
  ['+ índice idx_correo en clientes', 'Agregaste el índice idx_correo en clientes', 'agregar índice idx_correo'],
  ['~ índice idx_correo en clientes cambió', 'Cambiaste el índice idx_correo en clientes'],
  ['- índice idx_correo en clientes', 'Quitaste el índice idx_correo en clientes'],
  ['+ check total_ok en pedidos: total > 0', 'Agregaste la validación total_ok en pedidos'],
  ['~ check total_ok en pedidos: total > 0 → total >= 0', 'Cambiaste la validación total_ok en pedidos'],
  ['- check total_ok en pedidos', 'Quitaste la validación total_ok en pedidos'],
  ['+ comentario en tabla clientes: "los de siempre"', 'Agregaste el comentario de la tabla clientes'],
  ['- comentario en columna clientes.email', 'Quitaste el comentario de la columna clientes.email'],
  ['~ tabla v1: ahora es una partición de ventas (DEFAULT)', 'Convertiste v1 en una partición de ventas'],
  ['~ tabla v1: ya no es una partición de ventas', 'Separaste la partición v1 de ventas'],
  ['~ seguridad por filas de pedidos: activada', 'Activaste la seguridad por filas en pedidos'],
  ['~ seguridad por filas de pedidos: desactivada', 'Desactivaste la seguridad por filas en pedidos'],
  ['+ política propios en pedidos', 'Creaste la política propios en pedidos'],
  ['~ política propios en pedidos: cambió su definición', 'Cambiaste la política propios en pedidos'],
  ['+ dominio correo (text)', 'Creaste el dominio correo'],
  ['~ dominio correo: ahora es NOT NULL', 'Cambiaste el dominio correo'],
  ['+ tipo estado (ENUM: a, b)', 'Creaste el tipo estado', 'crear tipo estado'],
  ["~ tipo estado: + valor 'en camino'", 'Agregaste el valor en camino al tipo estado'],
  ["~ tipo estado: - valor 'b'", 'Quitaste el valor b del tipo estado'],
  ['~ tipo estado: cambió el orden de los valores', 'Cambiaste el tipo estado'],
  ['- tipo estado', 'Borraste el tipo estado'],
  ['+ función total(integer, text)', 'Creaste la función total(integer, text)', 'crear función total'],
  ['~ función total(integer): cambió su definición', 'Cambiaste la función total(integer)'],
  ['+ vista ventas', 'Creaste la vista ventas', 'crear vista ventas'],
  ['- vista materializada resumen', 'Borraste la vista materializada resumen'],
  ['+ trigger t1 en pedidos', 'Creaste el trigger t1 en pedidos'],
];

test('cada cambio se dice con una frase', () => {
  for (const [linea, frase, nombre] of CASOS) {
    expect.soft(F.enFrase(linea), linea).toBe(frase);
    if (nombre) expect.soft(F.sugerirNombre([linea]), linea).toBe(nombre);
  }
  expect(F.enFrase('- columna clientes.fax', 'alguien')).toBe('Se borró la columna fax de clientes');
});

test('lo que no se reconoce se enseña tal cual', () => {
  expect(F.enFrase('+ algo nunca visto')).toBe('Nuevo: algo nunca visto');
  expect(F.enFrase('~ columna con espacios.un nombre: raro')).toBe('Cambió: columna con espacios.un nombre: raro');
  expect(F.sugerirNombre(['+ algo nunca visto'])).toBe('');
});

test('un renombre es un solo cambio, y varios se nombran por lo que se crea', () => {
  const cambios = ['+ columna c.correo text', '- columna c.email', '- tabla a', '+ tabla b (2 columnas)', '+ columna c.correo2 text'];
  expect(F.conRenombres(cambios, ['columna c.email → correo', 'tabla a → b'])).toEqual(['columna c.email → correo', 'tabla a → b', '+ columna c.correo2 text']);
  expect(F.enFrase('tabla a → b')).toBe('Renombraste la tabla a a b');
  expect(F.sugerirNombre(['+ columna c.x int', '+ tabla facturas (2 columnas)', '- tabla z'])).toBe('crear tabla facturas y 2 cambios más');
});
