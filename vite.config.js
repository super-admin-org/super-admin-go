import { defineConfig } from 'vite';
import { resolve } from 'path';
import { copyFileSync, readdirSync } from 'fs';

const fontDir = resolve(__dirname, 'resources/assets/fontawesome/webfonts');

const wrapped = ['super-admin-tree', 'super-admin-icon-picker', 'super-admin-form'];

function copyFonts() {
  return {
    name: 'copy-fonts',
    writeBundle() {
      for (const file of readdirSync(fontDir)) {
        copyFileSync(resolve(fontDir, file), resolve(__dirname, 'dist', file));
      }
    },
  };
}

export default defineConfig({
  base: '/vendor/admin/',
  publicDir: false,
  plugins: [copyFonts()],
  css: {
    preprocessorOptions: {
      scss: { silenceDeprecations: ['import', 'global-builtin'] },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    assetsInlineLimit: 0,
    cssCodeSplit: true,
    commonjsOptions: { include: [/node_modules/, /sortablejs/] },
    rollupOptions: {
      input: {
        'super-admin': resolve(__dirname, 'resources/assets/tailwind-light/css/app.css'),
        'super-admin-js': resolve(__dirname, 'resources/assets/tailwind-light/js/app.js'),
        'super-admin-tree': resolve(__dirname, 'resources/assets/tailwind-light/js/tree.js'),
        'super-admin-icon-picker': resolve(__dirname, 'resources/assets/tailwind-light/js/icon-picker.js'),
        'super-admin-form': resolve(__dirname, 'resources/assets/tailwind-light/js/form.js'),
      },
      output: {
        entryFileNames: '[name].js',
        // Pages load these beside super-admin-js.js as plain scripts, where two
        // files may not declare the same name.
        intro: (chunk) => (wrapped.includes(chunk.name) ? '(() => {' : ''),
        outro: (chunk) => (wrapped.includes(chunk.name) ? '})();' : ''),
        chunkFileNames: '[name].js',
        assetFileNames: '[name].[ext]',
      },
    },
  },
});
