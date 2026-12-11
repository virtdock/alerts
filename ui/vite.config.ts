import { svelte } from '@sveltejs/vite-plugin-svelte';
import { defineConfig } from 'vite';

// One ES module that virtdock imports at runtime. Svelte is bundled in and
// component styles are injected by the components, so no stylesheet is needed.
export default defineConfig({
	plugins: [svelte({ compilerOptions: { css: 'injected' } })],
	build: {
		outDir: 'dist',
		emptyOutDir: true,
		target: 'es2022',
		lib: { entry: 'src/main.svelte.ts', formats: ['es'], fileName: () => 'index.js' },
		rollupOptions: { output: { inlineDynamicImports: true } }
	}
});
