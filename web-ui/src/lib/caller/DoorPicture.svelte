<!--
  The picture of the door's camera while it rings and during the call: a
  new one every second, each shown once it is loaded, so the picture never
  flickers. Without one (yet) the `children` stand there. The server hands
  it out for this call alone, so it stops by itself after the call.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { doorPicture } from '#lib/api/doors.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';

	let { call, name, children }: { call: string; name: string; children?: Snippet } = $props();

	const EVERY = 1000;
	/** After a picture that did not come */
	const AGAIN = 5000;

	let shown = $state<string | null>(null);

	$effect(() => {
		const url = doorPicture(call);
		const ctrl = new AbortController();
		let timer: ReturnType<typeof setTimeout> | undefined;
		let held: string | null = null;
		const show = (next: string | null) => {
			if (held) URL.revokeObjectURL(held);
			held = shown = next;
		};
		async function next() {
			let wait = EVERY;
			// Nobody looks at a hidden tab
			if (!document.hidden) {
				const asked = performance.now();
				try {
					const res = await fetch(url, {
						signal: ctrl.signal,
						credentials: 'same-origin',
						headers: { 'X-NeoPBX-Background': '1' }
					});
					if (res.status === 404) return show(null);
					if (res.ok) {
						const blob = await res.blob();
						if (ctrl.signal.aborted) return;
						show(URL.createObjectURL(blob));
						wait = Math.max(0, EVERY - (performance.now() - asked));
					} else {
						if (res.status !== 429) show(null);
						wait = AGAIN;
					}
				} catch {
					if (ctrl.signal.aborted) return;
					show(null);
					wait = AGAIN;
				}
			}
			timer = setTimeout(() => void next(), wait);
		}
		void next();
		return () => {
			ctrl.abort();
			clearTimeout(timer);
			show(null);
		};
	});
</script>

{#if shown}
	<img class="np-door-picture" src={shown} alt={t('caller.door.camera', { name })} />
{:else}
	{@render children?.()}
{/if}

<style>
	.np-door-picture {
		display: block;
		width: 100%;
		max-width: 480px;
		min-height: 0;
		max-height: 300px;
		margin: 0 auto var(--np-space-4);
		border-radius: var(--np-radius-m);
		background: var(--np-fill);
		object-fit: contain;
	}
</style>
