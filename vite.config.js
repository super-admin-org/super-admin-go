import { defineConfig } from 'vite';
import { resolve } from 'path';
import { copyFileSync, readdirSync } from 'fs';

const fontDir = resolve(__dirname, 'resources/assets/fontawesome/webfonts');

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
    rollupOptions: {
      input: {
        'super-admin': resolve(__dirname, 'resources/assets/tailwind-light/css/app.css'),
        'super-admin-js': resolve(__dirname, 'resources/assets/tailwind-light/js/app.js'),
      },
      output: {
        entryFileNames: '[name].js',
        chunkFileNames: '[name].js',
        assetFileNames: '[name].[ext]',
      },
    },
  },
});
