import { englishResources, russianResources } from '@backplane-labs/backplane-ui';
import i18next from 'i18next';
import { initReactI18next } from 'react-i18next';
import { consoleEnglish } from './console/locales';
import { consoleRussian } from './console/locales-ru';
import { loginEnglish } from './console/login-locales';
import { loginRussian } from './console/login-locales-ru';
import { hostEnglish, hostRussian } from './host-locales';
import { type Language, languages, preferredLanguage } from './preferred-language';

const key = 'backplane.language';

function stored(): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

export const i18n = i18next.createInstance();
i18n.on('languageChanged', (language) => {
  document.documentElement.lang = language;
});
await i18n.use(initReactI18next).init({
  lng: preferredLanguage(stored(), navigator.languages),
  fallbackLng: 'en',
  supportedLngs: languages,
  interpolation: { escapeValue: false },
  resources: {
    en: { 'backplane.ui': englishResources, console: consoleEnglish, login: loginEnglish, host: hostEnglish },
    ru: { 'backplane.ui': russianResources, console: consoleRussian, login: loginRussian, host: hostRussian },
  },
});

/** The operator's own choice: kept between visits, ahead of the browser's language. */
export function chooseLanguage(language: Language): void {
  try {
    localStorage.setItem(key, language);
  } catch {
    /* Optional preference. */
  }
  void i18n.changeLanguage(language);
}
