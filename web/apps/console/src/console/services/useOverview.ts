import { CatalogServiceClient, GetServiceRequestSchema, type ServiceSummary } from '@backplane-labs/backplane-api';
import { usePlatformQuery } from '@backplane-labs/backplane-platform-ui';
import { useClient } from '@backplane-labs/backplane-react';
import { create } from '@bufbuild/protobuf';
import { useMemo } from 'react';
import { overview, type ServiceOverview } from './model';

/**
 * Per-service manifests and instance state for the landing. The catalog
 * index keys the fetch, so a catalog change refreshes it; one failing
 * service does not hide the others.
 */
export function useServicesOverview(services: ServiceSummary[], index: bigint | undefined) {
  const catalog = useClient(CatalogServiceClient);
  const names = services.map((service) => service.name).join(',');
  // Kept while it refreshes, so the answers are matched by name: the list may have changed since.
  const details = usePlatformQuery(
    `overview:${index}:${names}`,
    async (signal) => {
      const requested = names ? names.split(',') : [];
      const results = await Promise.allSettled(
        requested.map((name) => catalog.getService(create(GetServiceRequestSchema, { name }), { signal })),
      );
      return new Map(results.map((result, position) => [requested[position], result]));
    },
    { keep: true },
  );
  const items = useMemo<ServiceOverview[]>(
    () =>
      services.map((summary) => {
        const result = details.value?.get(summary.name);
        return overview(
          summary,
          result?.status === 'fulfilled' ? result.value : undefined,
          result?.status === 'rejected',
        );
      }),
    [services, details.value],
  );
  return { items };
}
