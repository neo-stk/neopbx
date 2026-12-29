<!-- The line above a list: its one action at the start, quiet icons at the end. -->
<script lang="ts">
	import type { Snippet } from 'svelte';

	let { children, end }: { children?: Snippet; end?: Snippet } = $props();
</script>

<div class="np-list-head">
	<div class="start">{@render children?.()}</div>
	<div class="end">{@render end?.()}</div>
</div>

<style>
	.np-list-head,
	.start,
	.end {
		display: flex;
		align-items: center;
	}
	.np-list-head {
		justify-content: space-between;
		gap: var(--np-space-2);
		min-height: 48px;
		padding-inline-start: var(--np-space-3);
	}
	.end {
		flex: none;
	}
</style>
