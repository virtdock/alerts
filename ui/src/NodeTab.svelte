<script lang="ts">
	import AlertCard from './lib/AlertCard.svelte';
	import HistoryList from './lib/HistoryList.svelte';
	import Icon from './lib/Icon.svelte';
	import SilenceDialog from './lib/SilenceDialog.svelte';
	import { when } from './lib/format';
	import { store } from './lib/store.svelte';
	import type { Alert } from './lib/types';

	let { nodeId, page }: { nodeId: string; page: string } = $props();

	const o = $derived(store.overview);
	const n = $derived(o?.nodes.find((x) => x.id === nodeId));
	const alerts = $derived((o?.alerts ?? []).filter((a) => a.node === nodeId || a.nodes?.includes(nodeId)));
	const operator = $derived(store.can('operator'));

	let snoozing = $state<Alert | null>(null);
	let muting = $state(false);
</script>

<div class="tab">
	<div class="card">
		<div class="card-body head" class:bad={alerts.length > 0}>
			<span class="ic"><Icon name={alerts.length ? 'alert' : 'check-circle'} size={22} /></span>
			<div class="what">
				<strong>{alerts.length ? `${alerts.length} open ${alerts.length === 1 ? 'alert' : 'alerts'}` : 'No open alerts'}</strong>
				<span class="muted">
					{#if n?.maintenance}Being updated by the maintenance plugin; alerts are muted meanwhile.
					{:else if n?.silence}Muted until {when(n.silence.until)} by {n.silence.by}{n.silence.comment ? `: ${n.silence.comment}` : ''}
					{:else}Notifications for this node are on.{/if}
				</span>
			</div>
			<div class="btns">
				{#if operator && n}
					{#if n.silence}
						<button class="btn" onclick={() => store.unsilence(n.silence!.id)}><Icon name="bell" size={14} /> Unmute</button>
					{:else}
						<button class="btn" onclick={() => (muting = true)}><Icon name="bell-off" size={14} /> Mute…</button>
					{/if}
				{/if}
				<button class="btn ghost" onclick={() => store.host?.navigate(page)}>All alerts <Icon name="right" size={13} /></button>
			</div>
		</div>
		{#if alerts.length}
			<div class="list">
				{#each alerts as a (a.id)}<AlertCard alert={a} hideNode onsnooze={(x) => (snoozing = x)} />{/each}
			</div>
		{/if}
	</div>

	<h3 class="section-title">Recent</h3>
	<HistoryList node={nodeId} limit={20} />
</div>

{#if n}<SilenceDialog bind:open={muting} node={n} />{/if}
<SilenceDialog bind:open={() => !!snoozing, (v) => { if (!v) snoozing = null; }} alert={snoozing ?? undefined} />

<style>
	.tab {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}
	.head {
		--c: var(--good);
		display: flex;
		align-items: center;
		gap: 0.9rem;
		flex-wrap: wrap;
	}
	.head.bad {
		--c: var(--warning);
	}
	.ic {
		display: grid;
		place-items: center;
		width: 2.6rem;
		height: 2.6rem;
		border-radius: 50%;
		color: var(--c);
		background: color-mix(in oklab, var(--c) 14%, transparent);
	}
	.what {
		flex: 1;
		min-width: 12rem;
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
	}
	.muted {
		color: var(--text-muted);
		font-size: 0.8125rem;
	}
	.btns {
		display: flex;
		gap: 0.5rem;
		flex-wrap: wrap;
	}
	.list > :global(*) {
		border-top: 1px solid var(--border);
	}
	.section-title {
		margin: 0.5rem 0 0;
	}
</style>
