<!--
  A group of rows, and optionally its small label above ("Today",
  "Favourites"). `role` radiogroup for the choices of a sheet, which have a
  hairline on top.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';

	interface Props {
		label?: string;
		/** Name the group for screen readers without showing the label */
		name?: string;
		role?: 'radiogroup' | 'group' | 'list';
		children: Snippet;
	}

	let { label = '', name, role, children }: Props = $props();
</script>

{#if label}<h3 class="np-group-label">{label}</h3>{/if}
<div
	class={['np-rows', role === 'radiogroup' && 'choices']}
	{role}
	aria-label={role ? (name ?? label) : undefined}
>
	{@render children()}
</div>

<style>
	.np-group-label {
		margin: 0;
		padding: 18px var(--np-space-3) var(--np-space-2);
		color: var(--np-ink-2);
		font-size: 13px;
		font-weight: 400;
		line-height: 18px;
	}
	.choices {
		border-top: 1px solid var(--np-line);
	}
</style>
