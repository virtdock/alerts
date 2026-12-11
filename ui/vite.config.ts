import { svelte } from '@sveltejs/vite-plugin-svelte';
import { defineConfig } from 'vite';

// One ES module that virtdock imports at runtime. Svelte is bundled in and
// component styles are injected by the components, so no stylesheet is needed.
// Their ids carry the plugin's name, so they never clash with another plugin's.
export default defineConfig({
	plugins: [
		svelte({
			compilerOptions: {
				css: 'injected',
				// Style ids are page-wide, and Svelte derives them from the file
				// name. Without a prefix this plugin's Page.svelte and another
				// plugin's get the same id, and whichever loads second has no
				// styles.
				cssHash: ({ hash, filename }) => `alerts-${hash(filename)}`
			}
		})
	],
	build: {
		outDir: 'dist',
		emptyOutDir: true,
		target: 'es2022',
		lib: { entry: 'src/main.svelte.ts', formats: ['es'], fileName: () => 'index.js' },
		rollupOptions: { output: { inlineDynamicImports: true } }
	}
});
