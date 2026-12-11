<script lang="ts">
	import AlertCard from './lib/AlertCard.svelte';
	import ChannelsTab from './lib/ChannelsTab.svelte';
	import HistoryList from './lib/HistoryList.svelte';
	import Icon from './lib/Icon.svelte';
	import RulesTab from './lib/RulesTab.svelte';
	import SilenceDialog from './lib/SilenceDialog.svelte';
	import { ago, plural, when } from './lib/format';
	import { store } from './lib/store.svelte';
	import type { Alert } from './lib/types';

	type Tab = 'open' | 'history' | 'rules' | 'channels';
	let { tab: initial = 'open' }: { tab?: string } = $props();

	const admin = $derived(store.can('admin'));
	const operator = $derived(store.can('operator'));
	let tab = $state<Tab>('open');
	$effect(() => {
		const t = initial as Tab;
		if (['open', 'history', 'rules', 'channels'].includes(t)) tab = t;
	});

	function go(t: Tab) {
		tab = t;
		const u = new URL(location.href);
		if (t === 'open') u.searchParams.delete('tab');
		else u.searchParams.set('tab', t);
		history.replaceState(history.state, '', u);
	}

	const o = $derived(store.overview);
	const alerts = $derived(o?.alerts ?? []);
	const crit = $derived(alerts.filter((a) => a.severity === 'critical').length);
	const warn = $derived(alerts.length - crit);
	const loud = $derived(alerts.filter((a) => !a.muted));
	const quiet = $derived(alerts.filter((a) => a.muted));

	let snoozing = $state<Alert | null>(null);
	let muting = $state(false);
	let addChannel = $state(false);

	function setup() {
		go('channels');
		addChannel = true;
	}
</script>

<div class="page">
	<header class="ph">
		<div>
			<h1><Icon name="bell" size={22} /> Alerts</h1>
			<p class="status">
				{#if !o}
					Loading…
				{:else if alerts.length === 0}
					<span class="pill good"><Icon name="check" size={12} /> All clear</span>
				{:else}
					{#if crit}<span class="pill crit">{crit} critical</span>{/if}
					{#if warn}<span class="pill warn">{plural(warn, 'warning')}</span>{/if}
				{/if}
				{#if o}
					<span class="muted">
						{plural(o.nodes.length, 'node')} watched by {plural(o.rules, 'rule')} · checked {ago(o.lastEval)}
					</span>
				{/if}
			</p>
		</div>
		{#if operator && o}
			<div class="actions">
				<button class="btn" onclick={() => (muting = true)} disabled={!o.nodes.length}><Icon name="bell-off" size={14} /> Mute a node</button>
			</div>
		{/if}
	</header>

	<div class="tabs" role="tablist">
		<button role="tab" aria-selected={tab === 'open'} class:on={tab === 'open'} onclick={() => go('open')}>
			Open {#if alerts.length}<span class="count" class:crit={crit > 0}>{alerts.length}</span>{/if}
		</button>
		<button role="tab" aria-selected={tab === 'history'} class:on={tab === 'history'} onclick={() => go('history')}>History</button>
		<button role="tab" aria-selected={tab === 'rules'} class:on={tab === 'rules'} onclick={() => go('rules')}>Rules</button>
		{#if admin}
			<button role="tab" aria-selected={tab === 'channels'} class:on={tab === 'channels'} onclick={() => go('channels')}>
				Notifications {#if o && o.channels === 0}<span class="count warn" title="No channels yet">!</span>{/if}
			</button>
		{/if}
	</div>

	{#if store.error}
		<div class="alert"><Icon name="alert" size={14} /> {store.error}</div>
	{:else if o?.error}
		<div class="alert"><Icon name="alert" size={14} /> {o.error}</div>
	{/if}

	{#if tab === 'open'}
		{#if o && o.channels === 0 && admin}
			<div class="setup card">
				<span class="big"><Icon name="phone" size={22} /></span>
				<div>
					<strong>Get alerts where you are</strong>
					<p class="muted">Alerts show up here already. Add ntfy, email, Slack, Discord, Telegram or a webhook to be told when something goes wrong.</p>
				</div>
				<button class="btn primary" onclick={setup}><Icon name="plus" size={14} /> Add a channel</button>
			</div>
		{/if}

		{#if o?.silences.length}
			<div class="card">
				<div class="card-header"><span class="card-title"><Icon name="bell-off" size={15} /> Muted</span></div>
				{#each o.silences as s (s.id)}
					<div class="sil">
						<div class="what">
							<strong>{s.node ? s.nodeName : s.title}</strong>
							<span class="muted small">
								until {when(s.until)} · by {s.by}{#if s.comment} · “{s.comment}”{/if}
							</span>
						</div>
						{#if operator}<button class="btn sm ghost" onclick={() => store.unsilence(s.id)}>Unmute</button>{/if}
					</div>
				{/each}
			</div>
		{/if}

		{#if !o && !store.error}
			<p class="muted loading"><Icon name="loader" spin size={14} /> Loading…</p>
		{:else if o && alerts.length === 0}
			<div class="card clear">
				<span class="big good"><Icon name="check-circle" size={30} /></span>
				<strong>All clear</strong>
				<p class="muted">Nothing needs your attention. virtdock checks every {o.interval} seconds.</p>
				<button class="btn ghost sm" onclick={() => go('rules')}>What's watched? <Icon name="right" size={13} /></button>
			</div>
		{:else}
			{#if loud.length}
				<div class="card list">
					{#each loud as a (a.id)}<AlertCard alert={a} onsnooze={(x) => (snoozing = x)} />{/each}
				</div>
			{/if}
			{#if quiet.length}
				<h3 class="section-title">Muted ({quiet.length})</h3>
				<div class="card list">
					{#each quiet as a (a.id)}<AlertCard alert={a} onsnooze={(x) => (snoozing = x)} />{/each}
				</div>
			{/if}
		{/if}
	{:else if tab === 'history'}
		<HistoryList nodes={o?.nodes ?? []} />
	{:else if tab === 'rules'}
		<RulesTab nodes={o?.nodes ?? []} />
	{:else if tab === 'channels' && admin}
		<ChannelsTab bind:addNow={addChannel} />
	{/if}
</div>

<SilenceDialog bind:open={() => !!snoozing, (v) => { if (!v) snoozing = null; }} alert={snoozing ?? undefined} />
<SilenceDialog bind:open={muting} nodes={o?.nodes ?? []} />

<style>
	.page {
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}
	.ph {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1rem;
		flex-wrap: wrap;
	}
	h1 {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin: 0;
		font-size: 1.375rem;
	}
	.status {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.5rem;
		margin: 0.45rem 0 0;
		font-size: 0.875rem;
	}
	.muted {
		color: var(--text-muted);
	}
	.small {
		font-size: 0.75rem;
	}
	.pill {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		padding: 0.1rem 0.6rem;
		border-radius: 999px;
		font-size: 0.8125rem;
		font-weight: 600;
	}
	.pill.good {
		color: var(--good-text);
		background: color-mix(in oklab, var(--good) 14%, transparent);
	}
	.pill.crit {
		color: #fff;
		background: var(--critical);
	}
	.pill.warn {
		color: #1a1300;
		background: var(--warning);
	}
	.tabs {
		display: flex;
		gap: 0.25rem;
		border-bottom: 1px solid var(--border);
		overflow-x: auto;
	}
	.tabs button {
		all: unset;
		cursor: pointer;
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		padding: 0.55rem 0.85rem;
		font-size: 0.875rem;
		font-weight: 500;
		color: var(--text-muted);
		border-bottom: 2px solid transparent;
		margin-bottom: -1px;
		white-space: nowrap;
	}
	.tabs button:hover {
		color: var(--text);
	}
	.tabs button.on {
		color: var(--text);
		border-bottom-color: var(--accent);
	}
	.tabs button:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.count {
		min-width: 1.1rem;
		padding: 0 0.35rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 700;
		line-height: 1.1rem;
		text-align: center;
		color: #1a1300;
		background: var(--warning);
	}
	.count.crit {
		color: #fff;
		background: var(--critical);
	}
	.loading {
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}
	.setup {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 1rem 1.1rem;
		border-color: color-mix(in oklab, var(--accent) 45%, var(--border));
		flex-wrap: wrap;
	}
	.setup > div {
		flex: 1;
		min-width: 14rem;
	}
	.setup p {
		margin: 0.2rem 0 0;
		font-size: 0.8125rem;
	}
	.big {
		display: grid;
		place-items: center;
		width: 2.8rem;
		height: 2.8rem;
		border-radius: 12px;
		color: var(--accent);
		background: var(--accent-soft);
		flex-shrink: 0;
	}
	.big.good {
		width: 3.6rem;
		height: 3.6rem;
		border-radius: 50%;
		color: var(--good-text);
		background: color-mix(in oklab, var(--good) 14%, transparent);
	}
	.clear {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.5rem;
		padding: 2.5rem 1rem;
		text-align: center;
	}
	.clear strong {
		font-size: 1.125rem;
	}
	.clear p {
		margin: 0;
		font-size: 0.875rem;
	}
	.list {
		overflow: hidden;
	}
	.list > :global(* + *) {
		border-top: 1px solid var(--border);
	}
	.sil {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.6rem 1rem;
		border-top: 1px solid var(--border);
	}
	.sil .what {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}
	.card-header {
		display: flex;
		align-items: center;
	}
	.card-title {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
	}
	.section-title {
		margin: 0.5rem 0 -0.25rem;
	}
</style>
