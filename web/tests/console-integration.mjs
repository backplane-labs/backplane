import assert from 'node:assert/strict';
import { decodeFrame, Kind } from '@gopherex/ws-proto-transport';
import { chromium, expect } from '@playwright/test';

// The Go test owns this isolated server and its in-memory registry/session store.
// Never fall back to a running dev installation: that would test another backend.
const [origin, token, control] = process.argv.slice(2);
assert.ok(
  origin && token && control,
  'Usage: console-integration.mjs <test-server-origin> <operator-token> <catalog-control-origin>',
);
const base = new URL('/backplane/', origin).href;
const browser = await chromium.launch();
try {
  const context = await browser.newContext(),
    page = await context.newPage();
  const errors = [],
    sockets = [],
    bundles = [],
    calls = [];
  page.on('pageerror', (error) => errors.push(error.message));
  page.on('websocket', (socket) => {
    sockets.push(socket.url());
    socket.on('framesent', ({ payload }) => {
      const frame = decodeFrame(payload);
      if (frame.kind === Kind.KIND_OPEN) calls.push([frame.method, frame.headers['x-backplane-ui-bundle']]);
    });
  });
  page.on('request', (req) => {
    if (new URL(req.url()).pathname.includes('/plugins/')) bundles.push(req.url());
  });
  await page.goto(new URL('s/hello/settings', base).href);
  const input = page.getByLabel('Operator token', { exact: true });
  await input.fill('invalid-token');
  await page.getByRole('button', { name: 'Log in', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('This token was not accepted');
  await input.fill(token);
  await page.getByRole('button', { name: 'Log in', exact: true }).click();
  await expect(page.getByLabel('Display name')).toBeVisible();
  await expect(page).toHaveURL(new URL('s/hello/settings', base).href);
  const cookie = (await context.cookies()).find((item) => item.name === 'bp_session');
  assert.equal(cookie?.httpOnly, true);
  assert.equal(cookie?.sameSite, 'Strict');
  assert.equal(cookie?.path, '/backplane/');
  assert.ok(bundles.some((url) => url.endsWith('/remoteEntry.js')));
  assert.ok(bundles.every((url) => new URL(url).origin === origin));
  await page.getByRole('link', { name: 'Overview', exact: true }).click();
  await expect(page.getByTestId('greetings')).toHaveText('7');
  const statsCalls = calls.filter(([method]) => method === '/hello.console.v1.AdminService/GetStats');
  assert.ok(statsCalls.length > 0 && statsCalls.every(([, bundle]) => bundle === 'hello/fixture-v1'));
  assert.ok(calls.filter(([method]) => method.startsWith('/backplane.')).every(([, bundle]) => bundle === undefined));
  assert.deepEqual(sockets, [new URL('ws', base).href.replace(/^http/, 'ws')]);
  // The Go server enables public ingest keys. The console reports through
  // its authenticated log endpoint, without embedding a key in the bundle.
  const delivered = page.waitForResponse(
    (response) => response.url() === new URL('auth/telemetry/v1/logs', base).href,
    { timeout: 15_000 },
  );
  await page.evaluate(() =>
    window.dispatchEvent(
      new ErrorEvent('error', {
        message: 'console-ingest-regression',
        error: new Error('console-ingest-regression'),
      }),
    ),
  );
  assert.equal((await delivered).status(), 200);
  // This service only exists in the Go test's registry, proving the browser
  // consumed the real CatalogService stream rather than the dev installation.
  await page
    .getByRole('navigation', { name: 'Platform', exact: true })
    .getByRole('link', { name: 'Services', exact: true })
    .click();
  await expect(page.getByRole('main').getByRole('link', { name: 'browser-live-data', exact: true })).toBeVisible();
  await page
    .getByRole('navigation', { name: 'Platform', exact: true })
    .getByRole('link', { name: 'Infrastructure', exact: true })
    .click();
  await expect(page.getByRole('heading', { name: 'Infrastructure', exact: true })).toBeVisible();
  await expect(page.getByText('PostgreSQL', { exact: true })).toBeVisible();
  await expect(page.getByText('OK', { exact: true })).toBeVisible();
  await expect(page.getByText(/Workflows:/)).toHaveCount(0);
  await page.getByRole('button', { name: 'Light theme', exact: true }).click();
  await expect(page.getByText('OK', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Dark theme', exact: true }).click();
  await page.goto(new URL('services/hello/workflows', base).href);
  await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
  await page.goto(new URL('s/hello/settings', base).href);
  await expect(page.getByLabel('Display name')).toBeVisible();
  await expect(input).toHaveCount(0);
  // Unsaved input of an open module page survives every catalog event that leaves its bundle alone.
  const event = async (name) => assert.equal((await fetch(new URL(name, control), { method: 'POST' })).status, 200);
  const draft = page.getByLabel('Display name');
  await draft.fill('unsaved draft');
  await draft.evaluate((element) => {
    element.dataset.mounted = 'once';
  });
  const kept = async () => {
    await expect(draft).toHaveValue('unsaved draft');
    await expect(draft).toHaveAttribute('data-mounted', 'once');
  };
  const unavailable = page.getByRole('main').getByText('Module is unavailable', { exact: true });
  await event('other-service');
  await expect(page.getByRole('link', { name: 'late-arrival', exact: true })).toBeVisible();
  await page.waitForLoadState('networkidle');
  await kept();
  await event('module-stops');
  await expect(unavailable).toBeVisible();
  await kept();
  await event('module-returns');
  await expect(unavailable).toHaveCount(0);
  await kept();
  await page.getByRole('button', { name: 'Session', exact: true }).click();
  await page.getByRole('menuitem', { name: 'Log out', exact: true }).click();
  await expect(input).toHaveValue('');
  assert.equal(
    (await context.cookies()).some((item) => item.name === 'bp_session'),
    false,
  );
  await page.reload();
  await expect(input).toBeVisible();
  // A Russian browser gets the console in Russian; the operator's choice wins and is kept.
  const russian = await (
    await browser.newContext({ locale: 'ru-RU', viewport: { width: 1440, height: 950 } })
  ).newPage();
  russian.on('pageerror', (error) => errors.push(error.message));
  const root = russian.locator('html');
  await russian.goto(new URL('services', base).href);
  await expect(root).toHaveAttribute('lang', 'ru');
  await russian.getByRole('button', { name: 'English', exact: true }).click();
  await expect(russian.getByRole('button', { name: 'Log in', exact: true })).toBeVisible();
  await russian.getByRole('button', { name: 'Русский', exact: true }).click();
  await russian.getByLabel('Токен оператора', { exact: true }).fill(token);
  await russian.getByRole('button', { name: 'Войти', exact: true }).click();
  const platform = russian.getByRole('navigation', { name: 'Платформа', exact: true });
  await expect(russian.getByRole('heading', { name: 'Сервисы', exact: true })).toBeVisible();
  await platform.getByRole('link', { name: 'Аудит', exact: true }).click();
  await expect(russian.getByRole('heading', { name: 'Аудит', exact: true })).toBeVisible();
  await russian.goto(new URL('services/hello/configuration', base).href);
  await expect(russian.getByRole('link', { name: 'Конфигурация', exact: true })).toBeVisible();
  await russian.getByRole('button', { name: 'Сессия', exact: true }).click();
  await russian.getByRole('menuitemradio', { name: 'English', exact: true }).click();
  await expect(russian.getByRole('link', { name: 'Configuration', exact: true })).toBeVisible();
  await russian.reload();
  await expect(russian.getByRole('link', { name: 'Configuration', exact: true })).toBeVisible();
  await expect(root).toHaveAttribute('lang', 'en');
  assert.deepEqual(errors, []);
  process.stdout.write(
    'Go console integration passed: cookie login, catalog stream, bundle proxy, shared socket, deep-link session restore, logout and languages\n',
  );
} finally {
  await browser.close();
}
