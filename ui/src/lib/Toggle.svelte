<script lang="ts">
	// An on/off switch.
	let {
		checked = false,
		disabled = false,
		label,
		onchange
	}: { checked?: boolean; disabled?: boolean; label: string; onchange?: (on: boolean) => void } = $props();
</script>

<button
	type="button"
	role="switch"
	aria-checked={checked}
	aria-label={label}
	title={label}
	class="sw"
	class:on={checked}
	{disabled}
	onclick={() => onchange?.(!checked)}
>
	<span></span>
</button>

<style>
	.sw {
		all: unset;
		position: relative;
		width: 2.25rem;
		height: 1.3rem;
		border-radius: 999px;
		background: var(--border);
		cursor: pointer;
		flex-shrink: 0;
		transition: background 0.15s;
	}
	.sw span {
		position: absolute;
		top: 0.15rem;
		left: 0.15rem;
		width: 1rem;
		height: 1rem;
		border-radius: 50%;
		background: #fff;
		box-shadow: 0 1px 2px rgba(0, 0, 0, 0.3);
		transition: transform 0.15s;
	}
	.sw.on {
		background: var(--accent);
	}
	.sw.on span {
		transform: translateX(0.95rem);
	}
	.sw:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.sw:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}
</style>
