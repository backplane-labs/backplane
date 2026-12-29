import { createInstance } from 'i18next';
import { expect, test } from 'vitest';
import {
  assertRelativePath,
  definePlugin,
  installPluginTranslations,
  modulePath,
} from '../packages/plugin-sdk/src/index';

test.each(['/admin', '../other', 'nested/../../other', '%2Fadmin', '%2e%2e/escape', 'foo\\bar', 'foo?x=1', 'foo#bar'])(
  'rejects route escape %s',
  (path) => {
    expect(() => assertRelativePath(path)).toThrow();
  },
);
test('keeps a query and a fragment of a module path', () => {
  expect(modulePath('/s/hello/', 'users?next=/a/../b#top')).toBe('/s/hello/users?next=/a/../b#top');
  expect(modulePath('/s/hello', '?tab=all')).toBe('/s/hello/?tab=all');
});
test.each(['../other?x=1', '/admin#x', '%2e%2e/escape?x'])('rejects route escape %s before a query', (path) => {
  expect(() => modulePath('/s/hello', path)).toThrow('relative');
});
test('allows module-owned nested routes and rejects duplicate navigation targets', () => {
  const valid = {
    service: 'hello',
    english: {},
    nav: [{ path: '', labelKey: 'overview' }],
    routes: [{ path: 'traces/:traceId', children: [{ path: 'spans/:spanId' }] }],
  };
  expect(definePlugin(valid)).toBe(valid);
  expect(() => definePlugin({ ...valid, nav: [...valid.nav, ...valid.nav] })).toThrow('unique paths');
});
test('installs nested translation trees under the module namespace', async () => {
  const i18n = createInstance();
  await i18n.init({ lng: 'en', resources: {} });
  const namespace = installPluginTranslations(i18n, {
    service: 'hello',
    english: { title: 'Hello', sections: { greeter: { name: 'Greeter' } } },
  });
  expect(i18n.t('sections.greeter.name', { ns: namespace })).toBe('Greeter');
  expect(i18n.t('title', { ns: namespace })).toBe('Hello');
});

test('accepts one level of optional navigation groups', () => {
  const definition = {
    service: 'hello',
    english: { more: 'More' },
    routes: [],
    nav: [
      { path: '', labelKey: 'overview' },
      { path: 'settings', labelKey: 'settings', groupLabelKey: 'more' },
      { path: 'reports', labelKey: 'reports', groupLabelKey: 'more' },
    ],
  };
  expect(definePlugin(definition)).toBe(definition);
});

test.each(['', '   ', 0, null])('rejects an invalid navigation group key %s', (groupLabelKey) => {
  const definition = {
    service: 'hello',
    english: {},
    routes: [],
    nav: [{ path: 'settings', labelKey: 'settings', groupLabelKey }],
  };
  const raw = JSON.stringify(definition);
  expect(() => definePlugin(JSON.parse(raw))).toThrow('group');
});
