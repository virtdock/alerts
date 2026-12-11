<script lang="ts">
	import AlertCard from './lib/AlertCard.svelte';
	import Icon from './lib/Icon.svelte';
	import { ago } from './lib/format';
	import { store } from './lib/store.svelte';

	let { page }: { page: string } = $props();

	const o = $derived(store.overview);
	const alerts = $derived(o?.alerts ?? []);
	const crit = $derived(alerts.filter((a) => a.severity === 'critical').length);
	const MAX = 4;
</script>

<div class="card w">
	<div class="card-header">
		<span class="card-title"><Icon name="bell" size={15} /> Alerts</span>
		{#if alerts.length}
			<span class="pill" class:crit={crit > 0}>{alerts.length}</span>
		{/if}
		<span class="grow"></span>
		<button class="btn ghost sm" onclick={() => store.host?.navigate(page)}>Open <Icon name="right" size={13} /></button>
	</div>
	{#if !o}
		<div class="card-body"><p class="muted"><Icon name="loader" spin size={14} /> Loading…</p></div>
	{:else if alerts.length === 0}
		<div class="card-body clear">
			<span class="ok"><Icon name="check-circle" size={22} /></span>
			<div>
				<strong>All clear</strong>
				<span class="muted small">
					{#if o.error}Can't check right now{:else}Checked {ago(o.lastEval)}{/if}{#if o.channels === 0} · no channels set up{/if}
				</span>
			</div>
		</div>
	{:else}
		<div class="list">
			{#each alerts.slice(0, MAX) as a (a.id)}<AlertCard alert={a} compact />{/each}
		</div>
		{#if alerts.length > MAX}
			<button class="more" onclick={() => store.host?.navigate(page)}>{alerts.length - MAX} more…</button>
		{/if}
	{/if}
</div>

<style>
	.w {
		height: 100%;
		display: flex;
		flex-direction: column;
		overflow: hidden;
	}
	.card-header {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	.card-title {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
	}
	.grow {
		flex: 1;
	}
	.pill {
		padding: 0 0.45rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 700;
		line-height: 1.15rem;
		color: #1a1300;
		background: var(--warning);
	}
	.pill.crit {
		color: #fff;
		background: var(--critical);
	}
	.muted {
		color: var(--text-muted);
	}
	p.muted {
		display: flex;
		gap: 0.4rem;
		align-items: center;
		margin: 0;
	}
	.small {
		font-size: 0.75rem;
	}
	.clear {
		display: flex;
		align-items: center;
		gap: 0.8rem;
	}
	.clear div {
		display: flex;
		flex-direction: column;
	}
	.ok {
		display: grid;
		place-items: center;
		width: 2.6rem;
		height: 2.6rem;
		border-radius: 50%;
		color: var(--good-text);
		background: color-mix(in oklab, var(--good) 14%, transparent);
	}
	.list > :global(* + *) {
		border-top: 1px solid var(--border);
	}
	.more {
		all: unset;
		cursor: pointer;
		padding: 0.5rem 1rem;
		font-size: 0.8125rem;
		color: var(--accent);
		border-top: 1px solid var(--border);
	}
	.more:hover {
		text-decoration: underline;
	}
</style>
