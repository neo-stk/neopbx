<!--
  The "More" of a Settings section: the settings few people change, closed
  until opened. A search hit or a #link inside it opens it (reveal.ts).
  `meta`: a short muted note in its head, such as which settings in it are
  not at their default, so they show without opening it.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';

	interface Props {
		id: string;
		title: string;
		meta?: string;
		wide?: boolean;
		children: Snippet;
	}

	let { id, title, meta, wide = false, children }: Props = $props();
</script>

<Disclosure {id} {title} {meta} level={4} class={wide ? 'is-wide-group' : ''}>
	<div class="disclosure-body">
		{@render children()}
	</div>
</Disclosure>
