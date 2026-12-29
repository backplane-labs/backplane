import type { editorsEnglish } from './locales.js';

/** `backplane.editors` in Russian. */
export const editorsRussian: Record<keyof typeof editorsEnglish, string> = {
  loading: 'Загружаем редактор…',
  language: 'Язык запроса',
  run: 'Выполнить запрос',
  download: 'Скачать',
  before: 'Было',
  after: 'Стало',
  invalidJSON: 'Неверный JSON',
  diagnostics: 'Замечания редактора',
  completionFailed: 'Подсказки недоступны.',
  validationFailed: 'Проверка недоступна.',
  escapeTab: 'Чтобы выйти из редактора, нажмите Escape, затем Tab.',
  format: 'Форматировать',
  formatHint: 'Отформатировать JSON (Shift+Alt+F)',
};
