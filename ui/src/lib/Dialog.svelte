<script lang="ts">
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';

	let {
		open = $bindable(false),
		title,
		wide = false,
		children,
		footer
	}: { open?: boolean; title: string; wide?: boolean; children: Snippet; footer?: Snippet } = $props();

	let el: HTMLDialogElement | undefined = $state();

	$effect(() => {
		if (!el) return;
		if (open && !el.open) el.showModal();
		if (!open && el.open) el.close();
	});
</script>

<dialog bind:this={el} class:wide onclose={() => (open = false)}>
	{#if open}
		<header>
			<h2>{title}</h2>
			<button class="btn icon sm ghost" aria-label="Close" onclick={() => (open = false)}><Icon name="x" /></button>
		</header>
		<div class="body">{@render children()}</div>
		{#if footer}<footer>{@render footer()}</footer>{/if}
	{/if}
</dialog>

<style>
	dialog {
		width: min(34rem, calc(100vw - 2rem));
		max-height: calc(100dvh - 2rem);
		padding: 0;
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background: var(--surface);
		color: var(--text);
		box-shadow: 0 20px 50px rgba(0, 0, 0, 0.35);
		overflow: hidden;
	}
	dialog[open] {
		display: flex;
		flex-direction: column;
	}
	dialog.wide {
		width: min(52rem, calc(100vw - 2rem));
	}
	dialog::backdrop {
		background: rgba(5, 10, 20, 0.55);
		backdrop-filter: blur(2px);
	}
	header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding: 0.9rem 1.1rem;
		border-bottom: 1px solid var(--border);
	}
	h2 {
		margin: 0;
		font-size: 1rem;
		font-weight: 600;
	}
	.body {
		padding: 1.1rem;
		overflow-y: auto;
	}
	footer {
		display: flex;
		gap: 0.5rem;
		justify-content: flex-end;
		align-items: center;
		padding: 0.8rem 1.1rem;
		border-top: 1px solid var(--border);
		background: var(--surface-2);
	}
</style>
