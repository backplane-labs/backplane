import {
  CatalogServiceClient,
  ListPluginsRequestSchema,
  type Plugin,
  WatchCatalogRequestSchema,
} from '@backplane-labs/backplane-api';
import type { BackplaneClient, ClientRuntime } from '@backplane-labs/backplane-client';
import { usePlatformQuery } from '@backplane-labs/backplane-platform-ui';
import { installPluginTranslations } from '@backplane-labs/backplane-plugin-sdk';
import { type LoadedPlugin, loadPlugin } from '@backplane-labs/backplane-plugin-sdk/host';
import { useClient, useSnapshotWatch } from '@backplane-labs/backplane-react';
import { create } from '@bufbuild/protobuf';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

type HostedPlugin = LoadedPlugin & { client: ClientRuntime };
type LoadedEntry = { plugin?: HostedPlugin; error?: string };
export type ModuleEntry = LoadedEntry & {
  /** An instance serves the bundle now. Without one a loaded module keeps its open page, but is not offered in navigation. */
  available: boolean;
};

/** A module's identity: the same bundle whether or not an instance serves it at the moment. */
const bundleKey = ({ service, hash, sdkMajor, path }: Plugin) => JSON.stringify([service, hash, sdkMajor, path]);

export function useRegistry(runtime: BackplaneClient) {
  const client = useClient(CatalogServiceClient),
    { i18n } = useTranslation();
  const catalog = useSnapshotWatch(
    useCallback((signal: AbortSignal) => client.watchCatalog(create(WatchCatalogRequestSchema), { signal }), [client]),
  );
  // Kept while it refreshes: any service's event re-reads the list, and an open module must not unmount for it.
  const descriptors = usePlatformQuery(
    `plugins:${catalog.value?.index}`,
    (signal) => client.listPlugins(create(ListPluginsRequestSchema), { signal }),
    { keep: true },
  );
  const cache = useRef(new Map<string, HostedPlugin>());
  const [entries, setEntries] = useState<Record<string, LoadedEntry>>({});
  const [attempt, setAttempt] = useState(0);
  const plugins = descriptors.value?.plugins ?? [];
  const signature = JSON.stringify(plugins);
  useEffect(() => {
    // Retry bumps attempt so plugins reload even when the descriptor signature is unchanged.
    void attempt;
    const controller = new AbortController();
    const descriptors: typeof plugins = JSON.parse(signature);
    setEntries(
      Object.fromEntries(
        descriptors.map((descriptor) => [bundleKey(descriptor), { plugin: cache.current.get(bundleKey(descriptor)) }]),
      ),
    );
    for (const descriptor of descriptors) {
      const key = bundleKey(descriptor);
      if (!descriptor.available || cache.current.has(key)) continue;
      void loadPlugin(descriptor, {
        consoleURL: new URL(import.meta.env.BASE_URL, location.origin).href,
        signal: controller.signal,
      }).then(
        (plugin) => {
          if (controller.signal.aborted) return;
          installPluginTranslations(i18n, plugin.navigation);
          const hosted = { ...plugin, client: runtime.forBundle(descriptor.service, descriptor.hash) };
          cache.current.set(key, hosted);
          setEntries((old) => ({ ...old, [key]: { plugin: hosted } }));
        },
        (reason) => {
          if (!controller.signal.aborted)
            setEntries((old) => ({
              ...old,
              [key]: { error: reason instanceof Error ? reason.message : String(reason) },
            }));
        },
      );
    }
    return () => controller.abort();
  }, [signature, i18n, attempt, runtime]);
  // Derived synchronously: a replaced or removed bundle cannot render for an extra effect cycle.
  const modules: Record<string, ModuleEntry> = Object.fromEntries(
    plugins.map((descriptor) => [
      descriptor.service,
      { ...entries[bundleKey(descriptor)], available: descriptor.available },
    ]),
  );
  return {
    catalog,
    descriptors,
    modules,
    retry: () => {
      descriptors.refresh();
      setAttempt((value) => value + 1);
    },
  };
}
