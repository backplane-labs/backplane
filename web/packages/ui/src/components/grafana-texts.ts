import { t as grafanaText } from '@grafana/i18n';
import i18next, { type i18n } from 'i18next';
import { grafanaRussian } from '../locales/grafana-ru.js';

/**
 * Grafana's controls read the global i18next instance, not the host's: it
 * follows the host's language here. Grafana ships no translations in its
 * packages, so the kit supplies them.
 */
export function grafanaTexts(language: string): i18n {
  // The first text makes Grafana initialize the instance; initialized by
  // anyone else, Grafana would not bind its own functions to it.
  if (!i18next.isInitialized) grafanaText('', '');
  if (!i18next.hasResourceBundle('ru', 'translation'))
    i18next.addResourceBundle('ru', 'translation', grafanaRussian, true, true);
  if (i18next.language !== language) void i18next.changeLanguage(language);
  return i18next;
}
