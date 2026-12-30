<!--
  The one field, "Name or number", above every page: it searches everybody
  (find.ts) and dials. Enter calls a number that was typed, or the Call of
  a hit chosen with the arrow keys; on a name it opens the person, and
  Ctrl+Enter calls them. Beside
  it the dial pad, which opens under its button, and Call; where there is a
  choice, the device and the number a call goes out with stand quietly after
  them. On a phone, where the keypad is a page of its own, only the field.
-->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import CallButton from './CallButton.svelte';
	import CallFrom from './CallFrom.svelte';
	import { enterDoes, type Chosen, type Hit } from './find.ts';
	import { Finder } from './finder.svelte.ts';
	import Glyph from './Glyph.svelte';
	import Hits from './Hits.svelte';
	import Keypad from './Keypad.svelte';
	import PadOffers from './PadOffers.svelte';
	import { ringingCalls, ui, upCalls } from './ui.svelte.ts';
	import { viewport } from './viewport.svelte.ts';

	let { element = $bindable(null) }: { element?: HTMLInputElement | null } = $props();

	const uid = $props.id();
	const listId = `${uid}-hits`;
	const padId = `${uid}-pad`;

	const phone = $derived(viewport.layout === 'phone');
	let open = $state(false);
	let chosen = $state.raw<Chosen | null>(null);
	let padOpen = $state(false);
	let padBox = $state<HTMLElement | null>(null);
	let padButton = $state<HTMLButtonElement | null>(null);

	const finder = new Finder(() => open || padOpen);
	const hits = $derived(finder.hits);
	const snap = $derived(caller.phone?.snapshot ?? null);
	const ringing = $derived(ringingCalls(snap).length > 0 && upCalls(snap).length === 0);
	/** Whom Call calls: the typed number, the chosen or first hit, or nobody yet */
	const target = $derived.by((): { number: string; name: string } | null => {
		if (chosen) {
			const h = hits[chosen.index];
			return h?.number ? { number: h.number, name: h.name } : null;
		}
		if (finder.number) return { number: finder.number, name: finder.named?.name ?? '' };
		const best = ui.number.trim() ? hits[0] : undefined;
		return best?.number ? { number: best.number, name: best.name } : null;
	});
	const callLabel = $derived(
		target
			? t('caller.dial.call_name', { name: target.name || formatPhone(target.number) })
			: t('caller.dial.call')
	);
	const active = $derived.by(() => {
		if (!open || !hits.length) return undefined;
		if (chosen) return `${listId}-${chosen.index}${chosen.call ? '-call' : ''}`;
		return ui.number.trim() && !finder.number ? `${listId}-0` : undefined;
	});

	function close() {
		open = false;
		chosen = null;
	}

	function dial(number: string) {
		close();
		padOpen = false;
		element?.blur();
		void ui.dial(number);
	}

	function openHit(h: Hit) {
		close();
		ui.number = '';
		element?.blur();
		if (h.party) {
			ui.open(h.party);
			const list = h.colleague ? '/phone/team' : h.key.startsWith('r') ? '/phone/recent' : '/phone/contacts';
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link(list));
		} else if (h.contact) window.open(h.contact.open_url, '_blank', 'noopener,noreferrer');
	}

	/** Enter, in the field or anywhere else on the page */
	export function enter() {
		const does = enterDoes(ui.number, finder.number, hits, chosen);
		if (does.do === 'call') dial(does.number);
		else if (does.do === 'open') openHit(does.hit);
	}

	function onkeydown(e: KeyboardEvent) {
		const rtl = document.documentElement.dir === 'rtl';
		const forward = rtl ? 'ArrowLeft' : 'ArrowRight';
		const back = rtl ? 'ArrowRight' : 'ArrowLeft';
		if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
			e.preventDefault();
			open = true;
			if (!hits.length) return;
			const step = e.key === 'ArrowDown' ? 1 : -1;
			const from = chosen?.index ?? (step > 0 ? -1 : hits.length);
			const index = (from + step + hits.length) % hits.length;
			chosen = { index, call: (chosen?.call ?? false) && !!hits[index]?.number };
		} else if (chosen && e.key === forward && !chosen.call && hits[chosen.index]?.number) {
			e.preventDefault();
			chosen = { ...chosen, call: true };
		} else if (chosen?.call && e.key === back) {
			e.preventDefault();
			chosen = { ...chosen, call: false };
		} else if (e.key === 'Enter') {
			e.preventDefault();
			// Ctrl+Enter calls the hit that Enter opens
			const hit = hits[chosen?.index ?? 0];
			if ((e.ctrlKey || e.metaKey) && !finder.number && hit?.number) dial(hit.number);
			else enter();
		} else if (e.key === 'Escape' && (open || ui.number)) {
			e.preventDefault();
			e.stopPropagation();
			close();
			ui.number = '';
			element?.blur();
		}
	}

	/** The pad closes with Escape and with a press anywhere else; the field belongs to it */
	$effect(() => {
		if (!padOpen) return;
		const down = (e: PointerEvent) => {
			const at = e.target as Node;
			if (!padBox?.contains(at) && !padButton?.contains(at) && at !== element) padOpen = false;
		};
		const key = (e: KeyboardEvent) => {
			if (e.key !== 'Escape') return;
			e.preventDefault();
			e.stopPropagation();
			padOpen = false;
			padButton?.focus();
		};
		document.addEventListener('pointerdown', down);
		document.addEventListener('keydown', key, true);
		return () => {
			document.removeEventListener('pointerdown', down);
			document.removeEventListener('keydown', key, true);
		};
	});
</script>

<div class={['np-top', phone && 'phone']} role="search">
	<div class="field">
		<Glyph name="search" size={22} />
		<input
			bind:this={element}
			bind:value={ui.number}
			type="text"
			role="combobox"
			aria-autocomplete="list"
			aria-haspopup="grid"
			aria-expanded={open}
			aria-controls={listId}
			aria-activedescendant={active}
			aria-keyshortcuts="Control+K"
			aria-label={t('caller.search.label')}
			placeholder={t('caller.search.label')}
			autocomplete="off"
			autocapitalize="off"
			spellcheck="false"
			maxlength="60"
			onfocus={() => (open = true)}
			onblur={close}
			oninput={() => {
				open = true;
				chosen = null;
				ui.failure = '';
			}}
			{onkeydown}
		/>
		{#if ui.number}
			<button
				type="button"
				class="clear"
				aria-label={t('mobile.desktop.clear_search')}
				onclick={() => {
					ui.number = '';
					element?.focus();
				}}><Glyph name="close" size={20} /></button
			>
		{/if}
		{#if open && !padOpen}
			<Hits
				id={listId}
				{hits}
				{chosen}
				first={!!ui.number.trim() && !finder.number}
				nothing={!!ui.number.trim() && !finder.number && !finder.found.busy && !finder.found.notices.length}
				results={finder.found.results}
				notices={finder.found.notices}
				onopen={openHit}
				oncall={(h) => dial(h.number)}
			/>
		{/if}
	</div>
	{#if !phone}
		<div class="pad-place">
			<button
				bind:this={padButton}
				type="button"
				class="pad-button"
				aria-label={t('caller.dial.title')}
				aria-expanded={padOpen}
				aria-controls={padOpen ? padId : undefined}
				onclick={() => (padOpen = !padOpen)}><Glyph name="dialpad" /></button
			>
			{#if padOpen}
				<div bind:this={padBox} id={padId} class="pad" role="group" aria-label={t('caller.dial.title')}>
					<Keypad
						label={t('caller.dial.keys')}
						small
						pressed={ui.pressed}
						onkey={(k) => ui.type(k)}
						edit={{
							plus: !ui.number,
							erase: !!ui.number,
							onplus: () => ui.type('+'),
							onerase: () => ui.erase()
						}}
					/>
					<PadOffers redial={finder.redial} onused={() => (padOpen = false)} />
				</div>
			{/if}
		</div>
		<CallButton
			text={t('caller.dial.call')}
			label={callLabel}
			inline
			disabled={!finder.ready || ringing || !target}
			onclick={() => target && dial(target.number)}
		/>
		<CallFrom to={target?.number ?? ''} />
	{/if}
	{#if finder.emergencyDown}
		<p class="line" role="alert">{t('softphone.error.emergency_unavailable')}</p>
	{:else if ui.failure && !ui.number}
		<p class="line" role="status">{ui.failure}</p>
	{/if}
</div>

<style>
	.np-top {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--np-space-3);
		min-width: 0;
		min-height: 76px;
		padding: var(--np-space-3) 28px;
		border-bottom: 1px solid var(--np-line);
	}
	.np-top.phone {
		min-height: 0;
		padding: var(--np-space-3) var(--np-space-4);
	}
	.field {
		position: relative;
		display: flex;
		flex: 0 1 var(--np-field, 480px);
		align-items: center;
		gap: var(--np-space-3);
		min-width: 0;
		height: 48px;
		padding: 0 var(--np-space-1) 0 var(--np-space-4);
		border: 1px solid var(--np-line-strong);
		border-radius: 10px;
		color: var(--np-ink-2);
	}
	.phone .field {
		flex: 1 1 100%;
	}
	.field:focus-within {
		outline: 2px solid var(--np-focus);
		outline-offset: 1px;
	}
	input {
		flex: 1;
		min-width: 0;
		height: 100%;
		border: 0;
		background: none;
		color: var(--np-ink);
		font: inherit;
		font-size: var(--np-size-3);
		font-variant-numeric: var(--np-numbers);
		text-overflow: ellipsis;
		outline: none;
	}
	input::placeholder {
		color: var(--np-ink-2);
		opacity: 1;
	}
	.clear,
	.pad-button {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		padding: 0;
		border: 0;
		border-radius: var(--np-radius-m);
		background: none;
		color: var(--np-ink-2);
		cursor: pointer;
	}
	.pad-button {
		width: 48px;
		height: 48px;
	}
	.pad-button[aria-expanded='true'] {
		background: var(--np-hover);
		color: var(--np-ink);
	}
	.clear:focus-visible,
	.pad-button:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.pad-place {
		position: relative;
		flex: none;
	}
	.pad {
		position: absolute;
		inset-inline-end: 0;
		top: calc(100% + 8px);
		z-index: var(--layer-menu, 50);
		display: grid;
		gap: var(--np-space-3);
		width: 320px;
		padding: var(--np-space-4);
		border: 1px solid var(--np-line);
		border-radius: var(--np-radius-l);
		background: var(--np-raised);
		box-shadow: var(--np-shadow);
	}
	/* Why the last call failed, or that an emergency call can't leave: under the field, the full width */
	.line {
		flex: 1 0 100%;
		margin: 0;
		font-weight: 500;
	}
	@media (max-width: 1099px) {
		.np-top:not(.phone) {
			padding-inline: var(--np-space-4);
		}
	}
	@media (hover: hover) {
		.clear:hover,
		.pad-button:hover {
			background: var(--np-hover);
			color: var(--np-ink);
		}
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) {
		min-height: 60px;
		height: 60px;
		padding: 0 20px;
		background: var(--topbar-bg, var(--np-bg));
		border-bottom: 1px solid
			var(
				--theme-topbar-line,
				color-mix(in srgb, var(--topbar-bg, var(--np-bg)) 86%, var(--theme-topbar-text, var(--np-ink)))
			);
		color: var(--theme-topbar-text, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) .field {
		height: 38px;
		border-radius: var(--np-radius-s, 5px);
		background: var(--search-bg, var(--np-fill));
		border-color: var(--search-line, var(--np-line-strong));
		color: var(--search-ink, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) input {
		color: var(--search-ink, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) input::placeholder {
		color: var(--search-ink, var(--np-ink-2));
		opacity: 1;
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) .clear {
		color: var(--search-ink, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-top.phone .field {
		min-height: 44px;
		border-radius: var(--np-radius-s, 5px);
		background: var(--search-bg, var(--np-fill));
		border-color: var(--search-line, var(--np-line-strong));
		color: var(--search-ink, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) .pad-button {
		width: 38px;
		height: 38px;
		border-radius: var(--np-radius-s, 5px);
		background: var(--search-bg, var(--np-fill));
		color: var(--search-ink, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) .pad-button[aria-expanded='true'] {
		background: var(--rail-current-bg, var(--np-pressed));
		color: var(--rail-current-ink, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) .line {
		color: var(--theme-topbar-text, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) .field:focus-within {
		outline-color: var(--theme-topbar-text, var(--np-ink));
	}
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) .clear:focus-visible,
	:global(:root[data-caller-layout='operator']) .np-top:not(.phone) .pad-button:focus-visible {
		outline-color: var(--search-ink, var(--theme-topbar-text, var(--np-ink)));
	}
	@media (hover: hover) {
		:global(:root[data-caller-layout='operator'])
			.np-top:not(.phone)
			.pad-button:hover:not([aria-expanded='true']) {
			background: var(--search-hover-bg, var(--np-hover));
			color: var(--search-ink, var(--np-ink));
		}
		:global(:root[data-caller-layout='operator']) .np-top:not(.phone) .clear:hover {
			background: var(--search-hover-bg, var(--np-hover));
			color: var(--search-ink, var(--np-ink));
		}
	}
</style>
