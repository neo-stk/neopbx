<!-- A list's search field with the word in `address`, for searchword.test.ts -->
<script lang="ts">
	import { searchWord } from '../../../src/lib/util/searchword.svelte.ts';

	let { address, send }: { address: string; send: (word: string) => void } = $props();
	const typed = searchWord(
		() => address,
		(word) => send(word)
	);
</script>

<input aria-label="Search" bind:value={typed.text} />
