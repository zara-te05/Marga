import { defineConfig, devices } from '@playwright/test';

const puerto = process.env.MARGA_WEB_PUERTO || '8097';
const url = `http://127.0.0.1:${puerto}`;

export default defineConfig({
  testDir: './pruebas',
  outputDir: '.salida/resultados',
  fullyParallel: true,
  workers: process.env.CI ? 2 : undefined,
  forbidOnly: !!process.env.CI,
  // Sin reintentos: una prueba que a veces falla es un error por arreglar.
  retries: 0,
  reporter: process.env.CI ? [['list'], ['html', { outputFolder: '.salida/informe', open: 'never' }]] : 'list',
  use: {
    ...devices['Desktop Chrome'],
    baseURL: url,
    locale: 'es-MX',
    timezoneId: 'America/Mexico_City',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  // Levanta Marga con una base nueva; la borra al terminar (y al empezar, si quedó una).
  webServer: {
    command: 'go run ./servidor',
    url: url + '/api/health',
    env: { MARGA_WEB_PUERTO: puerto },
    timeout: 180_000,
    stdout: 'ignore',
    stderr: 'pipe',
    gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
  },
});
