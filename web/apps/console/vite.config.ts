import { defineConfig, type Plugin } from 'vite';
import { platformHostBuild } from '@backplane-labs/backplane-plugin-build/federation';
import tailwind from '@tailwindcss/vite';
import { consoleDevServer } from './dev-proxy';

// Of two sheets with one utility the later wins over the variants of the
// first (a checked radio looked unchecked): the page has one utilities build.
const oneUtilitiesSheet: Plugin = {
  name: 'one-utilities-sheet',
  enforce: 'post',
  generateBundle(_options, bundle) {
    const sheets = Object.values(bundle).filter(
      (file) => file.type === 'asset' && file.fileName.endsWith('.css') && /\.border-input[,{]/.test(String(file.source)),
    );
    if (sheets.length !== 1)
      this.error(`expected one stylesheet with the kit's utilities, got: ${sheets.map((file) => file.fileName).join(', ')}`);
  },
};

export default defineConfig(({ command }) => {
  const base = process.env.BACKPLANE_CONSOLE_BASE ?? '/backplane/';
  const config = platformHostBuild({ base });
  config.plugins!.push(tailwind(), oneUtilitiesSheet);
  if (command === 'serve') {
    config.server = consoleDevServer(base, process.env.BACKPLANE_DEV_TARGET);
    // These workspace-kit chunks are lazy and invisible to the initial scan.
    // Discovering them on navigation would reload the page and discard drafts.
    config.optimizeDeps = { include: [
      '@codemirror/state', '@codemirror/view', '@codemirror/language',
      '@codemirror/lang-json', '@codemirror/lang-yaml', '@codemirror/commands', '@codemirror/autocomplete',
      '@codemirror/lint', '@codemirror/merge', '@lezer/highlight',
      'uplot', '@grafana/schema',
      '@gopherex/schemapb', '@gopherex/ws-proto-transport',
      '@tanstack/react-table', '@tanstack/react-virtual',
      'class-variance-authority', 'clsx', 'cmdk', 'date-fns/locale',
      'embla-carousel-react', 'lossless-json', 'radix-ui', 'react-day-picker',
      'react-hook-form', 'react-resizable-panels', 'sonner', 'tailwind-merge',
    ] };
  }
  return config;
});
