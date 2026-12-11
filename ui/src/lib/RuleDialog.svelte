<script lang="ts">
	import { untrack } from 'svelte';
	import Dialog from './Dialog.svelte';
	import Icon from './Icon.svelte';
	import { store } from './store.svelte';
	import type { NodeInfo, Rule, RuleDef, Severity } from './types';

	let {
		open = $bindable(false),
		def,
		rule,
		nodes,
		onsaved
	}: { open?: boolean; def: RuleDef; rule: Rule; nodes: NodeInfo[]; onsaved: (r: Rule) => void } = $props();

	let warn = $state<number | null>(null);
	let crit = $state<number | null>(null);
	let severity = $state<Severity>('warning');
	let forMin = $state(0);
	let scope = $state<'all' | 'some'>('all');
	let picked = $state<string[]>([]);
	let ignore = $state('');
	let error = $state('');
	let busy = $state(false);

	function load(r: Rule) {
		warn = r.warn ?? null;
		crit = r.crit ?? null;
		severity = r.severity === 'critical' ? 'critical' : 'warning';
		forMin = r.for;
		scope = r.nodes?.length ? 'some' : 'all';
		picked = [...(r.nodes ?? [])];
		ignore = (r.ignore ?? []).join(', ');
		error = '';
	}

	$effect(() => {
		if (open) untrack(() => load(rule));
	});

	const forPresets = [0, 3, 5, 10, 15, 30, 60];
	const num = (v: number | null | string) => (v === null || v === '' || Number.isNaN(Number(v)) ? null : Number(v));

	function build(): Rule {
		return {
			id: def.id,
			enabled: rule.enabled,
			warn: def.kind === 'threshold' ? num(warn) : null,
			crit: def.kind === 'threshold' ? num(crit) : null,
			severity: def.kind === 'threshold' ? '' : severity,
			for: def.kind === 'event' ? 0 : Math.max(0, Math.round(Number(forMin) || 0)),
			nodes: scope === 'some' ? picked : [],
			ignore: ignore
				.split(/[,\n]/)
				.map((s) => s.trim())
				.filter(Boolean)
		};
	}

	async function save() {
		const r = build();
		if (scope === 'some' && !r.nodes?.length) {
			error = 'Pick at least one node, or choose all nodes.';
			return;
		}
		busy = true;
		error = '';
		try {
			onsaved(await store.host!.backend.put<Rule>(`/rules/${def.id}`, r));
			open = false;
		} catch (e) {
			error = (e as Error).message;
		} finally {
			busy = false;
		}
	}

	function reset() {
		load({ ...def.defaults, id: def.id, enabled: rule.enabled });
	}
</script>

<Dialog bind:open title={def.name}>
	<p class="lead">{def.description}</p>
	{#if def.needsExec}
		<div class="alert info small"><Icon name="info" size={14} /> Checked on nodes virtdock reaches over SSH or runs on. Demo nodes are skipped.</div>
	{/if}

	{#if def.kind === 'threshold'}
		<div class="levels">
			<label class="field">
				<span><span class="dot warning"></span> Warning at</span>
				<div class="unit"><input class="input" type="number" min="1" max="1000" step="1" bind:value={warn} placeholder="off" /><span>{def.unit}</span></div>
			</label>
			<label class="field">
				<span><span class="dot critical"></span> Critical at</span>
				<div class="unit"><input class="input" type="number" min="1" max="1000" step="1" bind:value={crit} placeholder="off" /><span>{def.unit}</span></div>
			</label>
		</div>
		<p class="hint">Leave a level empty to not use it.</p>
	{:else}
		<div class="field">
			<span>Severity</span>
			<div class="seg">
				<button class:on={severity === 'warning'} onclick={() => (severity = 'warning')}><span class="dot warning"></span> Warning</button>
				<button class:on={severity === 'critical'} onclick={() => (severity = 'critical')}><span class="dot critical"></span> Critical</button>
			</div>
			<small>Channels can be set to get critical alerts only.</small>
		</div>
	{/if}

	{#if def.kind !== 'event'}
		<div class="field">
			<span>Alert when it lasts</span>
			<div class="seg wrap">
				{#each forPresets as m (m)}
					<button class:on={Number(forMin) === m} onclick={() => (forMin = m)}>{m === 0 ? 'Right away' : m < 60 ? `${m} min` : '1 h'}</button>
				{/each}
			</div>
			<div class="unit narrow"><input class="input" type="number" min="0" max="1440" bind:value={forMin} aria-label="Minutes" /><span>minutes</span></div>
			<small>Problems that go away sooner are ignored, so short spikes don't wake you up.</small>
		</div>
	{/if}

	<div class="field">
		<span>Nodes</span>
		<label class="check"><input type="radio" bind:group={scope} value="all" /> All nodes, including ones added later</label>
		<label class="check"><input type="radio" bind:group={scope} value="some" /> Only these:</label>
		{#if scope === 'some'}
			<div class="nodes">
				{#each nodes as n (n.id)}
					<label class="check"><input type="checkbox" bind:group={picked} value={n.id} /> {n.name}</label>
				{/each}
			</div>
		{/if}
	</div>

	{#if def.ignoreHint}
		<label class="field">
			<span>Leave these alone <small>(optional)</small></span>
			<input class="input" bind:value={ignore} placeholder="e.g. test-*, scratch" />
			<small>{def.ignoreHint}. Separate with commas; * matches anything.</small>
		</label>
	{/if}

	{#if error}<div class="alert"><Icon name="alert" size={14} /> {error}</div>{/if}

	{#snippet footer()}
		<button class="btn ghost" onclick={reset} title="Fill in the default settings"><Icon name="reset" size={14} /> Defaults</button>
		<span class="grow"></span>
		<button class="btn ghost" onclick={() => (open = false)}>Cancel</button>
		<button class="btn primary" disabled={busy} onclick={save}>Save</button>
	{/snippet}
</Dialog>

<style>
	.lead {
		margin: 0 0 1rem;
		font-size: 0.875rem;
		color: var(--text-muted);
	}
	.small {
		font-size: 0.8125rem;
		margin-bottom: 1rem;
		align-items: center;
	}
	.levels {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 1rem;
	}
	.levels .field {
		margin-bottom: 0;
	}
	.field > span {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
	}
	.unit {
		display: flex;
		align-items: center;
		gap: 0.4rem;
	}
	.unit span {
		color: var(--text-muted);
		font-size: 0.8125rem;
	}
	.unit.narrow {
		margin-top: 0.4rem;
	}
	.unit.narrow .input {
		width: 6rem;
	}
	.dot {
		width: 0.55rem;
		height: 0.55rem;
		border-radius: 50%;
		display: inline-block;
	}
	.dot.warning {
		background: var(--warning);
	}
	.dot.critical {
		background: var(--critical);
	}
	.seg.wrap {
		flex-wrap: wrap;
	}
	.nodes {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(9rem, 1fr));
		padding-left: 1.5rem;
	}
	.check {
		margin-bottom: 0.35rem;
		font-size: 0.875rem;
		align-items: center;
	}
	.grow {
		flex: 1;
	}
</style>
