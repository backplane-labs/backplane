export const hostEnglish = {
  development: 'Development acceptance',
  developmentDescription: 'Platform compositions against the live installation.',
  services: 'Services',
  configuration: 'Configuration',
  audit: 'Audit',
  explore: 'Explore',
} as const;

export const hostRussian: Record<keyof typeof hostEnglish, string> = {
  development: 'Проверка разработки',
  developmentDescription: 'Компоненты платформы на работающей установке.',
  services: 'Сервисы',
  configuration: 'Конфигурация',
  audit: 'Аудит',
  explore: 'Обзор',
};
