import { chartsRussian } from '@backplane-labs/backplane-charts';
import { editorsRussian } from '@backplane-labs/backplane-editors';
import { observabilityRussian } from '@backplane-labs/backplane-observability-ui';
import { platformRussian } from '@backplane-labs/backplane-platform-ui';
import { i18n } from '../language';

// The packages carry their English texts as defaults; loaded with the console, not with the login page.
i18n.addResourceBundle('ru', 'backplane.platform', platformRussian);
i18n.addResourceBundle('ru', 'backplane.charts', chartsRussian);
i18n.addResourceBundle('ru', 'backplane.editors', editorsRussian);
i18n.addResourceBundle('ru', 'backplane.observability', observabilityRussian);
