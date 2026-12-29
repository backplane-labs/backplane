import { globSync, readFileSync } from 'node:fs';
import { t as grafanaText } from '@grafana/i18n';
import { createInstance } from 'i18next';
import { describe, expect, it } from 'vitest';
import { consoleEnglish } from '../apps/console/src/console/locales';
import { consoleRussian } from '../apps/console/src/console/locales-ru';
import { loginEnglish } from '../apps/console/src/console/login-locales';
import { loginRussian } from '../apps/console/src/console/login-locales-ru';
import { hostEnglish, hostRussian } from '../apps/console/src/host-locales';
import { preferredLanguage } from '../apps/console/src/preferred-language';
import { chartsEnglish } from '../packages/charts/src/locales';
import { chartsRussian } from '../packages/charts/src/locales-ru';
import { editorsEnglish } from '../packages/editors/src/locales';
import { editorsRussian } from '../packages/editors/src/locales-ru';
import { observabilityEnglish } from '../packages/observability-ui/src/locales';
import { observabilityRussian } from '../packages/observability-ui/src/locales-ru';
import { rangeText } from '../packages/platform-ui/src/explore-query';
import { platformEnglish } from '../packages/platform-ui/src/locales';
import { platformRussian } from '../packages/platform-ui/src/locales-ru';
import { installPluginTranslations } from '../packages/plugin-sdk/src/index';
import { schemaFormsLocale } from '../packages/schema-forms/src/locales';
import { grafanaTexts } from '../packages/ui/src/components/grafana-texts';
import { formatDuration } from '../packages/ui/src/components/time';
import { englishResources } from '../packages/ui/src/locales/en';
import { grafanaRussian } from '../packages/ui/src/locales/grafana-ru';
import { russianResources } from '../packages/ui/src/locales/ru';

type Tree = { readonly [key: string]: string | Tree };
const flat = (tree: Tree, prefix = ''): [string, string][] =>
  Object.entries(tree).flatMap(([key, value]) =>
    typeof value === 'string' ? [[prefix + key, value]] : flat(value, `${prefix}${key}.`),
  );
const plural = /_(one|few|many|other)$/;
const base = (key: string) => key.replace(plural, '');
const names = (text: string) => [...text.matchAll(/\{\{(\w+)\}\}/g)].map((match) => match[1]).sort();

const dictionaries: [string, Tree, Tree][] = [
  ['ui', englishResources, russianResources],
  ['platform', platformEnglish, platformRussian],
  ['charts', chartsEnglish, chartsRussian],
  ['editors', editorsEnglish, editorsRussian],
  ['observability', observabilityEnglish, observabilityRussian],
  ['schema forms', schemaFormsLocale('en').messages, schemaFormsLocale('ru').messages],
  ['console', consoleEnglish, consoleRussian],
  ['login', loginEnglish, loginRussian],
  ['host', hostEnglish, hostRussian],
];
describe.each(dictionaries)('Russian of %s', (_name, english, russian) => {
  const source = flat(english),
    translated = new Map(flat(russian));

  it('has the same texts', () => {
    expect([...new Set([...translated.keys()].map(base))].sort()).toEqual(
      [...new Set(source.map(([key]) => base(key)))].sort(),
    );
  });
  it('takes the same values', () => {
    for (const [key, text] of source) {
      for (const [other, translation] of translated) {
        if (base(other) === base(key)) expect(names(translation), other).toEqual(names(text));
      }
    }
  });
  it('has every plural form of a counted text', () => {
    const counted = new Set([...translated.keys()].filter((key) => plural.test(key)).map(base));
    for (const key of counted) {
      for (const form of ['one', 'few', 'many', 'other']) expect(translated.has(`${key}_${form}`), key).toBe(true);
    }
  });
});

it.each([
  ['ru', ['en-US'], 'ru'],
  ['en', ['ru-RU'], 'en'],
  [null, ['ru-RU', 'en-US'], 'ru'],
  [null, ['de-DE', 'RU'], 'ru'],
  [null, ['en-GB', 'ru'], 'en'],
  [null, ['de'], 'en'],
  [null, [], 'en'],
  ['xx', ['ru'], 'ru'],
] as const)('stored %s and browser %j run the console in %s', (stored, browser, expected) => {
  expect(preferredLanguage(stored, browser)).toBe(expected);
});

it('installs the Russian texts of a module, English where one is missing', async () => {
  const i18n = createInstance();
  await i18n.init({ lng: 'ru', fallbackLng: 'en', resources: {} });
  const ns = installPluginTranslations(i18n, {
    service: 'hello',
    english: { title: 'Hello', only: 'Only English' },
    russian: { title: 'Привет' },
  });
  expect(i18n.t('title', { ns })).toBe('Привет');
  expect(i18n.t('only', { ns })).toBe('Only English');
});

describe('time in the language', () => {
  it('writes units', () => {
    expect(formatDuration(3 * 86400e3 + 4 * 3600e3)).toBe('3d 4h');
    expect(formatDuration(850)).toBe('850ms');
    expect(formatDuration(0)).toBe('0s');
    expect(formatDuration(5 * 3600e3 + 20 * 60e3, 'ru')).toBe('5 ч 20 мин');
    expect(rangeText('24h', 'en')).toBe('24h');
    expect(rangeText('15m', 'ru')).toBe('15 мин');
  });
  it('translates every text of the Grafana time range picker', () => {
    const pickers = 'node_modules/@grafana/ui/dist/esm/components/DateTimePickers',
      files = [
        ...globSync(`${pickers}/{TimeRangePicker,TimeZonePicker}/*.mjs`),
        ...['TimeRangePicker', 'TimeZonePicker', 'WeekStartPicker', 'options'].map((name) => `${pickers}/${name}.mjs`),
        'node_modules/@grafana/data/dist/esm/datetime/rangeutil.mjs',
      ];
    const ids = files.flatMap((file) =>
      [...readFileSync(file, 'utf8').matchAll(/(?:\bt\(\s*|i18nKey: )"([^"]+)"/g)].map((match) => match[1]),
    );
    expect(ids.length).toBeGreaterThan(80);
    expect([...new Set(ids)].filter((id) => !flat(grafanaRussian).some(([key]) => base(key) === id))).toEqual([]);
  });
  it('switches Grafana with the host', () => {
    const today = () => grafanaText('grafana-ui.date-time-pickers.quick-options.today', 'Today');
    grafanaTexts('ru');
    expect(today()).toBe('Сегодня');
    grafanaTexts('en');
    expect(today()).toBe('Today');
  });
});
