import { defineConfig } from 'vite'
import { viteSingleFile } from 'vite-plugin-singlefile'

export default defineConfig({
  base: './',
  plugins: [viteSingleFile({ useRecommendedBuildConfig: false })],
  build: {
    outDir: '../internal/mcpapp/assets',
    emptyOutDir: false,
    assetsInlineLimit: 100000000,
    cssCodeSplit: false,
    modulePreload: false,
    rollupOptions: {
      input: 'pane.html',
      output: { codeSplitting: false },
    },
  },
})
