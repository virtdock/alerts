<script lang="ts">
	import { untrack } from 'svelte';
	import Dialog from './Dialog.svelte';
	import Icon from './Icon.svelte';
	import { silencePresets, untilTomorrow, when } from './format';
	import { store } from './store.svelte';
	import type { Alert, NodeInfo } from './types';

	// A node (mute all its alerts), one alert (snooze it), or neither: then
	// the user picks one of nodes.
	let {
		open = $bindable(false),
		node: given,
		alert,
		nodes = []
	}: { open?: boolean; node?: { id: string; name: string }; alert?: Alert; nodes?: NodeInfo[] } = $props();

	let pickedId = $state('');
	const node = $derived(given ?? (alert ? undefined : nodes.find((n) => n.id === pickedId)));
	const picking = $derived(!given && !alert);

	let choice = $state(60);
	let comment = $state('');
	let busy = $state(false);

	$effect(() => {
		if (!open) return;
		untrack(() => {
			choice = alert ? 60 : 240;
			comment = '';
			pickedId = nodes.find((n) => !n.silence)?.id ?? nodes[0]?.id ?? '';
		});
	});

	const mins = $derived(choice === -1 ? untilTomorrow() : choice);
	const endsAt = $derived(new Date(Date.now() + mins * 60000).toISOString());

	async function save() {
		busy = true;
		const ok = await store.silence(
			{ node: node?.id, alert: alert?.id, minutes: mins, comment },
			node ? `Alerts for ${node.name} are muted until ${when(endsAt)}` : `Snoozed until ${when(endsAt)}`
		);
		busy = false;
		if (ok) open = false;
	}
</script>

<Dialog bind:open title={picking ? 'Mute a node' : node ? `Mute alerts for ${node.name}` : 'Snooze alert'}>
	{#if picking}
		<label class="field">
			<span>Node</span>
			<select class="input" bind:value={pickedId}>
				{#each nodes as n (n.id)}<option value={n.id}>{n.name}{n.silence ? ' (muted)' : ''}</option>{/each}
			</select>
		</label>
	{/if}
	<p class="lead">
		{#if node}
			No notifications about <strong>{node.name}</strong> are sent until then, for example while you work on it. Its alerts still show here.
		{:else if alert}
			No notifications about <strong>{alert.title}</strong> are sent until then. If it's still open afterwards, you hear about it again.
		{/if}
	</p>
	<div class="presets" role="radiogroup" aria-label="For how long">
		{#each silencePresets as p (p.label)}
			<button role="radio" aria-checked={choice === p.minutes} class:on={choice === p.minutes} onclick={() => (choice = p.minutes)}>
				{p.label}
			</button>
		{/each}
	</div>
	<p class="hint"><Icon name="clock" size={12} /> Until {when(endsAt)}</p>
	<label class="field">
		<span>Note <small>(optional)</small></span>
		<input class="input" bind:value={comment} maxlength="500" placeholder={node ? 'Replacing a disk' : 'Known issue, fix on Monday'} />
	</label>

	{#snippet footer()}
		<button class="btn ghost" onclick={() => (open = false)}>Cancel</button>
		<button class="btn primary" disabled={busy || (!node && !alert)} onclick={save}>
			<Icon name="bell-off" size={14} />
			{node ? 'Mute' : 'Snooze'}
		</button>
	{/snippet}
</Dialog>

<style>
	.lead {
		margin: 0 0 1rem;
		font-size: 0.875rem;
		color: var(--text-muted);
	}
	.lead strong {
		color: var(--text);
	}
	.presets {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(7.5rem, 1fr));
		gap: 0.5rem;
	}
	.presets button {
		all: unset;
		cursor: pointer;
		text-align: center;
		padding: 0.6rem 0.5rem;
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
		background: var(--surface-2);
		font-size: 0.875rem;
	}
	.presets button:hover {
		border-color: var(--accent);
	}
	.presets button.on {
		border-color: var(--accent);
		background: var(--accent-soft);
		color: var(--accent);
		font-weight: 600;
	}
	.presets button:focus-visible {
		outline: 2px solid var(--accent);
	}
	.hint {
		display: flex;
		align-items: center;
		gap: 0.3rem;
		margin: 0.6rem 0 1rem;
	}
</style>
