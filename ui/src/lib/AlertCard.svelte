<script lang="ts">
	import Icon from './Icon.svelte';
	import { muteText, openFor, when } from './format';
	import { store } from './store.svelte';
	import type { Alert } from './types';

	let {
		alert: a,
		compact = false,
		hideNode = false,
		onsnooze
	}: { alert: Alert; compact?: boolean; hideNode?: boolean; onsnooze?: (a: Alert) => void } = $props();

	const operator = $derived(store.can('operator'));
	const subjectIcon: Record<string, string> = {
		'node-offline': 'server',
		'node-cpu': 'server',
		'node-memory': 'server',
		'node-overcommit': 'server',
		'host-disk': 'disk',
		'pool-space': 'disk',
		'pool-inactive': 'disk',
		'vm-paused': 'vm',
		'vm-autostart': 'vm',
		'task-failed': 'task',
		'virtdock-notifications': 'alert'
	};
	let busy = $state(false);

	async function run(fn: () => Promise<unknown>) {
		busy = true;
		await fn();
		busy = false;
	}
</script>

<article class="al {a.severity}" class:compact class:muted={!!a.muted}>
	<span class="sev" title={a.severity === 'critical' ? 'Critical' : 'Warning'}>
		<Icon name={a.severity === 'critical' ? 'critical' : 'alert'} size={compact ? 16 : 18} />
	</span>
	<div class="main">
		<div class="title">{a.title}</div>
		{#if a.detail && !compact}<div class="detail">{a.detail}</div>{/if}
		<div class="meta">
			{#if !hideNode && a.nodeName}
				<button class="link" onclick={() => store.host?.navigate(`/nodes/${encodeURIComponent(a.node ?? '')}`)}>
					<Icon name={subjectIcon[a.rule] ?? 'server'} size={12} />{a.nodes && a.nodes.length > 1 ? `${a.nodes.length} nodes` : a.nodeName}
				</button>
			{/if}
			<span title={`Started ${when(a.started)}`}><Icon name="clock" size={12} />{a.event ? when(a.fired) : `for ${openFor(a)}`}</span>
			{#if !compact}<span class="rule">{a.ruleName}</span>{/if}
			{#if a.acked}
				<span class="badge info" title={`Acknowledged ${when(a.acked.at)}`}><Icon name="user" size={11} /> {a.acked.by} is on it</span>
			{/if}
			{#if a.muted}
				<span class="badge" title={a.muted.comment ?? ''}><Icon name="bell-off" size={11} /> {muteText(a)}</span>
			{/if}
		</div>
	</div>
	{#if operator && !compact}
		<div class="acts">
			{#if a.event}
				<button class="btn sm" disabled={busy} onclick={() => run(() => store.dismiss(a))}><Icon name="check" size={13} /> Dismiss</button>
			{:else if a.acked}
				<button class="btn sm ghost" disabled={busy} onclick={() => run(() => store.ack(a, false))} title="Remind me again">Undo</button>
			{:else}
				<button class="btn sm" disabled={busy} onclick={() => run(() => store.ack(a))} title="Tell others you're handling it. No reminders are sent for it.">
					<Icon name="check" size={13} /> I'm on it
				</button>
			{/if}
			{#if !a.event && onsnooze}
				<button class="btn sm ghost" disabled={busy} onclick={() => onsnooze(a)} title="Stop notifications about this for a while">
					<Icon name="bell-off" size={13} /> Snooze
				</button>
			{/if}
		</div>
	{/if}
</article>

<style>
	.al {
		--c: var(--warning);
		display: flex;
		gap: 0.8rem;
		align-items: flex-start;
		padding: 0.85rem 1rem;
		border-left: 3px solid var(--c);
	}
	.al.critical {
		--c: var(--critical);
	}
	.al.compact {
		padding: 0.55rem 0.75rem;
		gap: 0.6rem;
	}
	.al.muted {
		--c: var(--border);
	}
	.al.muted .sev {
		opacity: 0.6;
	}
	.sev {
		display: grid;
		place-items: center;
		width: 2rem;
		height: 2rem;
		border-radius: 50%;
		flex-shrink: 0;
		color: var(--c);
		background: color-mix(in oklab, var(--c) 14%, transparent);
	}
	.al.critical .sev {
		color: var(--critical-text);
	}
	.compact .sev {
		width: 1.6rem;
		height: 1.6rem;
	}
	.main {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}
	.title {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.compact .title {
		font-size: 0.8125rem;
		font-weight: 550;
	}
	.detail {
		font-size: 0.8125rem;
		color: var(--text-muted);
		overflow-wrap: anywhere;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.35rem 0.8rem;
		font-size: 0.75rem;
		color: var(--text-muted);
	}
	.meta > span:not(.badge),
	.link {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
	}
	.link {
		all: unset;
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
		cursor: pointer;
		color: var(--text);
		font-weight: 500;
	}
	.link:hover {
		color: var(--accent);
		text-decoration: underline;
	}
	.rule {
		opacity: 0.85;
	}
	.acts {
		display: flex;
		gap: 0.4rem;
		flex-shrink: 0;
		flex-wrap: wrap;
		justify-content: flex-end;
	}
	@media (max-width: 640px) {
		.al:not(.compact) {
			flex-wrap: wrap;
		}
		.acts {
			width: 100%;
			justify-content: flex-start;
			padding-left: 2.8rem;
		}
	}
</style>
