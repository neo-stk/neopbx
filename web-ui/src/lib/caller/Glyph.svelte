<!--
  An icon of the caller. Most come from the console's Material Symbols
  font; the few the font subset lacks are small drawings in the same
  stroke. Decorative (aria-hidden): the text or the control's name next to
  it carries the meaning. `size` is the box in px (24 by default).
-->
<script module lang="ts">
	/** The drawings for glyphs the font subset does not have, as SVG path data on a 24 grid */
	const DRAWN = {
		voicemail:
			'M6.5 15.5a3.5 3.5 0 1 1 0-7 3.5 3.5 0 0 1 0 7Zm11 0a3.5 3.5 0 1 1 0-7 3.5 3.5 0 0 1 0 7ZM6.5 15.5h11',
		person_add:
			'M9 11.5a3.5 3.5 0 1 1 0-7 3.5 3.5 0 0 1 0 7ZM3 20v-1a5 5 0 0 1 5-5h2a5 5 0 0 1 5 5v1m4-12v6m-3-3h6',
		mobile: 'M8.5 2.5h7a2 2 0 0 1 2 2v15a2 2 0 0 1-2 2h-7a2 2 0 0 1-2-2v-15a2 2 0 0 1 2-2ZM11 18h2',
		deskphone:
			'M5 9h14a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-7a2 2 0 0 1 2-2Zm1 0V6a6 6 0 0 1 12 0v3M8 13h.01M12 13h.01M16 13h.01M8 16.5h.01M12 16.5h.01M16 16.5h.01',
		star_on: 'm12 3.6 2.6 5.3 5.8.8-4.2 4.1 1 5.8L12 16.9l-5.2 2.7 1-5.8-4.2-4.1 5.8-.8Z',
		help: 'M12 21a9 9 0 1 1 0-18 9 9 0 0 1 0 18ZM9.5 9.6a2.5 2.5 0 0 1 4.9.7c0 1.7-2.4 2-2.4 3.7M12 17h.01',
		noise: 'M4 10v4m4-7v10m4-14v18m4-14v10m4-7v4',
		mini: 'M3 5h18v14H3V5Zm9 6h7v6h-7v-6Z',
		fax: 'M7 9V3.5h7.5L17 6v3M4.5 9h15A1.5 1.5 0 0 1 21 10.5v7a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5v-7A1.5 1.5 0 0 1 4.5 9ZM7 13h6m-6 3h6m4-3h.01M17 16h.01',
		door: 'M4 21h16M6.5 21V4.5A1.5 1.5 0 0 1 8 3h8a1.5 1.5 0 0 1 1.5 1.5V21M14 12h.01',
		bell_off:
			'M10 19a2 2 0 0 0 4 0M17 16H5l1.5-2V10a5.5 5.5 0 0 1 .4-2.1M9.5 4.8A5.5 5.5 0 0 1 17.5 10v3.5M3 3l18 18'
	} as const;

	/** Glyphs drawn from the Material Symbols font: the caller's name and the font's */
	const FONT_ICONS = {
		dialpad: 'dialpad',
		history: 'history',
		group: 'group',
		chat: 'chat',
		settings: 'settings',
		down: 'expand_more',
		up: 'expand_less',
		tune: 'tune',
		person: 'person',
		sign_out: 'logout',
		system: 'dns',
		next: 'chevron_right',
		back: 'arrow_back',
		close: 'close',
		erase: 'backspace',
		plus: 'add',
		call: 'call',
		end: 'call_end',
		incoming: 'call_received',
		outgoing: 'call_made',
		missed: 'call_missed',
		redial: 'replay',
		search: 'search',
		star: 'star',
		mic: 'mic',
		mic_off: 'mic_off',
		camera: 'videocam',
		camera_off: 'videocam_off',
		pause: 'pause',
		play: 'play_arrow',
		audio: 'volume_up',
		transfer: 'phone_forwarded',
		/** Takes a call that rings at somebody else: Transfer's arrow, the other way */
		pickup: 'phone_callback',
		record: 'fiber_manual_record',
		move: 'devices',
		desktop: 'desktop_windows',
		check: 'check',
		bell: 'notifications',
		send: 'send',
		print: 'print',
		reply: 'quickreply',
		swap: 'swap_horiz',
		merge: 'call_merge',
		contacts: 'contacts',
		open: 'open_in_new',
		attach: 'attach_file',
		more: 'more_vert',
		edit: 'edit',
		trash: 'delete',
		upload: 'upload',
		download: 'download',
		description: 'description',
		paste: 'content_paste'
	} as const;

	export type GlyphName = keyof typeof DRAWN | keyof typeof FONT_ICONS;

	/** Every glyph name, for the component kit and the tests */
	export const GLYPH_NAMES = [...Object.keys(FONT_ICONS), ...Object.keys(DRAWN)] as GlyphName[];

	/** Glyphs that point along the line of text */
	const MIRRORED = new Set<string>(['back', 'next', 'send', 'erase']);

	/** Drawings that are filled, not only outlined */
	const FILLED = new Set<string>(['star_on']);

	export function isDrawn(name: GlyphName): name is keyof typeof DRAWN {
		return name in DRAWN;
	}
</script>

<script lang="ts">
	import Icon from '#lib/ui/Icon.svelte';

	let { name, size = 24 }: { name: GlyphName; size?: number } = $props();

	const drawn = $derived(isDrawn(name) ? DRAWN[name] : null);
	const font = $derived(isDrawn(name) ? '' : FONT_ICONS[name]);
</script>

<span class={['np-glyph', MIRRORED.has(name) && 'mirror']} style:--np-glyph={`${size}px`} aria-hidden="true">
	{#if drawn}
		<svg class={[FILLED.has(name) && 'filled']} viewBox="0 0 24 24" width={size - 2} height={size - 2}
			><path d={drawn} /></svg
		>
	{:else}
		<Icon name={font} />
	{/if}
</span>

<style>
	.np-glyph {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: var(--np-glyph);
		height: var(--np-glyph);
	}
	.np-glyph :global(.material-icons) {
		font-size: var(--np-glyph);
		line-height: 1;
	}
	svg {
		fill: none;
		stroke: currentColor;
		stroke-width: 1.6;
		stroke-linecap: round;
		stroke-linejoin: round;
	}
	.filled {
		fill: currentColor;
	}
	/* Arrows point the other way in right-to-left languages */
	:global([dir='rtl']) .mirror {
		transform: scaleX(-1);
	}
</style>
