import type { chartsEnglish } from './locales.js';

/** `backplane.charts` in Russian. */
export const chartsRussian: Record<keyof typeof chartsEnglish, string> = {
  loading: 'Загружаем график…',
  empty: 'Нет данных',
  partial: 'Показаны не все данные',
  sampled: 'Показана ограниченная выборка данных.',
  series: 'Ряд',
  value: 'Значение',
  samples: 'Точки',
  last: 'Последнее значение',
  showData: 'Показать данные',
  hideData: 'Скрыть данные',
  unit: 'Единица',
  stats: 'Статистика',
  color: 'Цвет ряда',
  thresholds: 'Пороги',
  addThreshold: 'Добавить порог',
  removeThreshold: 'Убрать порог',
  thresholdValue: 'Значение порога',
  thresholdColor: 'Цвет порога',
  rangeStart: 'Начало промежутка',
  rangeEnd: 'Конец промежутка',
  applyRange: 'Применить промежуток',
  invalidRange: 'Введите конечный промежуток: начало меньше конца.',
  approximate: 'Точки на графике приблизительны; в данных сохранена исходная точность.',
  invalidData: 'Часть точек не показана: их значения не являются конечными числами.',
};
