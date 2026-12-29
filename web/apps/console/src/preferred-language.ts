export const languages = ['en', 'ru'] as const;
export type Language = (typeof languages)[number];
/** Each language in its own words: readable to whoever looks for it. */
export const languageNames: Record<Language, string> = { en: 'English', ru: 'Русский' };

export const isLanguage = (value: string | null | undefined): value is Language =>
  languages.some((language) => language === value);

/** The operator's stored choice, else the first of the browser's languages the console has, else English. */
export function preferredLanguage(stored: string | null, browser: readonly string[]): Language {
  if (isLanguage(stored)) return stored;
  return browser.map((tag) => tag.split('-')[0]?.toLowerCase()).find(isLanguage) ?? 'en';
}
