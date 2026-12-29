import { ConfigSource, InstancePhase, NodeKind } from '@backplane-labs/backplane-api/backplanepb/v1/instance_pb';
import { prettyJson } from '@backplane-labs/backplane-ui';
import { type Timestamp, timestampDate } from '@bufbuild/protobuf/wkt';
import type { PlatformKey } from './locales.js';

/** Texts of the contract's enums. */
export const phaseLabel: Record<InstancePhase, PlatformKey> = {
  [InstancePhase.UNSPECIFIED]: 'unspecified',
  [InstancePhase.STARTING]: 'phase_starting',
  [InstancePhase.SERVING]: 'phase_serving',
  [InstancePhase.STOPPING]: 'phase_stopping',
};
export const sourceLabel: Record<ConfigSource, PlatformKey> = {
  [ConfigSource.UNSPECIFIED]: 'unspecified',
  [ConfigSource.DEFAULT]: 'source_default',
  [ConfigSource.FILE]: 'source_file',
  [ConfigSource.ENV]: 'source_env',
  [ConfigSource.KV]: 'source_kv',
};
export const nodeKindLabel: Record<NodeKind, PlatformKey> = {
  [NodeKind.UNSPECIFIED]: 'unspecified',
  [NodeKind.COMPONENT]: 'node_component',
  [NodeKind.DEPENDENCY]: 'node_dependency',
  [NodeKind.SINGLETON]: 'node_singleton',
};
export function date(value?: Timestamp): Date | undefined {
  return value ? timestampDate(value) : undefined;
}
export function jsonText(bytes: Uint8Array): string {
  const text = new TextDecoder().decode(bytes);
  return prettyJson(text) ?? text;
}
