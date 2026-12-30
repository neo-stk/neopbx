<!--
  The faxes (decision P105): the list, and beside it the opened fax with
  one large page and the strip of its pages; the sender is a sheet over the
  page. Without room for both the opened fax takes the list's place.
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import type { Fax } from '#lib/api/fax.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Btn from './Btn.svelte';
	import FaxDetail from './FaxDetail.svelte';
	import FaxListHead from './FaxListHead.svelte';
	import FaxReader from '#lib/fax/FaxReader.svelte';
	import FaxRow from '#lib/fax/FaxRow.svelte';
	import FaxSendSheet from './FaxSendSheet.svelte';
	import { callerFax, callerPrintouts, waitingText } from './fax.svelte.ts';
	import { faxPictures } from '#lib/fax/pictures.svelte.ts';
	import ListState from './ListState.svelte';
	import PersonSide from './PersonSide.svelte';
	import Split from './Split.svelte';
	import StateScreen from './StateScreen.svelte';
	import { ui } from './ui.svelte.ts';
	import { viewport } from './viewport.svelte.ts';

	// A link names a box (the desktop app's printout notification: ?box=) or a fax (?fax=)
	let appliedSearch = '';
	$effect(() => {
		const search = page.url.search;
		if (callerFax.state !== 'ready' || search === appliedSearch) return;
		appliedSearch = search;
		const params = page.url.searchParams;
		const box = params.get('box') ?? '';
		const fax = params.get('fax') ?? '';
		untrack(() => {
			if (box && callerFax.boxes.some((b) => b.id === box)) callerFax.box = box;
			const f = fax ? callerFax.items.find((x) => x.id === fax) : undefined;
			if (f) {
				ui.selected = null;
				callerFax.open(f);
			}
		});
	});

	// Picking several faxes to delete them at once
	let picking = $state(false);
	let picked = $state<string[]>([]);
	const pickable = (f: Fax) => callerFax.allows(f, 'delete');
	function toggle(f: Fax) {
		if (!pickable(f)) return;
		picked = picked.includes(f.id) ? picked.filter((x) => x !== f.id) : [...picked, f.id];
	}
	function stopPicking() {
		picking = false;
		picked = [];
	}
	/** Discard on the waiting printouts: asked first, they cannot come back */
	async function discardPrintouts() {
		const n = callerPrintouts.waiting;
		const yes = await confirm({
			title: tn('caller.fax.printouts_discard_title_one', 'caller.fax.printouts_discard_title_other', n),
			message: t('caller.fax.printouts_discard_message'),
			confirmLabel: t('caller.fax.printouts_discard'),
			danger: true
		});
		if (yes) await callerPrintouts.discard();
	}

	async function deletePicked() {
		const n = picked.length;
		const yes = await confirm({
			title: tn('caller.fax.delete_many_title_one', 'caller.fax.delete_many_title_other', n),
			message: t('caller.fax.delete_message'),
			confirmLabel: t('caller.fax.delete'),
			danger: true
		});
		if (!yes) return;
		try {
			const gone = await callerFax.removeMany(picked);
			ui.say(tn('caller.fax.deleted_many_one', 'caller.fax.deleted_many_other', gone));
			stopPicking();
		} catch (err) {
			ui.say(ui.errorText(err));
		}
	}

	onMount(() => {
		void callerFax.load();
		// Leaving the tab lets go of the pictures
		return () => faxPictures.forget();
	});

	/** The list and the fax stand side by side */
	const roomy = $derived(viewport.panes);
	const person = $derived(ui.selected?.kind === 'party');
	const opened = $derived(callerFax.opened);
	const shown = $derived(callerFax.shown);

	// Another fax, or none: the pictures of the one before go
	$effect(() => {
		const id = callerFax.openId ?? '';
		untrack(() => faxPictures.forget(id));
	});
</script>

{#if callerFax.state === 'none'}
	<StateScreen glyph="fax" title={t('caller.fax.no_box_title')} text={t('caller.fax.no_box_text')} />
{:else if callerFax.state === 'loading'}
	<div class="pad"><ListState state="loading" /></div>
{:else if callerFax.state === 'error'}
	<div class="pad">
		<ListState state="error" message={callerFax.error} onretry={() => void callerFax.load()} />
	</div>
{:else}
	<Split label={t('caller.tabs.fax')} open={!!opened || person}>
		{#snippet list()}
			<FaxListHead>
				{#snippet more()}
					{#if !picking && shown.some(pickable)}
						<Btn variant="text" onclick={() => (picking = true)}>{t('caller.fax.select')}</Btn>
					{/if}
				{/snippet}
			</FaxListHead>
			{#if callerPrintouts.waiting && !callerPrintouts.held.length && !callerFax.draft}
				<p class="printouts">
					<span>{waitingText(callerPrintouts.waiting, callerPrintouts.since)}</span>
					<span class="printout-actions">
						<Btn variant="text" onclick={() => void discardPrintouts()}
							>{t('caller.fax.printouts_discard')}</Btn
						>
						<Btn onclick={() => void callerPrintouts.openWaiting()}>{t('caller.fax.printouts_open')}</Btn>
					</span>
				</p>
			{/if}
			{#if picking}
				<div class="pick-line">
					<span role="status">{tn('caller.fax.picked_one', 'caller.fax.picked_other', picked.length)}</span>
					<Btn variant="text" glyph="trash" disabled={!picked.length} onclick={() => void deletePicked()}
						>{t('caller.fax.delete_some')}</Btn
					>
					<Btn variant="text" onclick={stopPicking}>{t('caller.fax.done')}</Btn>
				</div>
			{/if}
			<div>
				{#each shown as f (f.id)}
					<FaxRow
						store={callerFax}
						fax={f}
						showBox={callerFax.boxes.length > 1 && !callerFax.box}
						selected={!picking && roomy && callerFax.openId === f.id}
						checked={picking && pickable(f) ? picked.includes(f.id) : undefined}
						onclick={() => {
							if (picking) toggle(f);
							else {
								ui.selected = null;
								callerFax.open(f);
							}
						}}
					/>
				{:else}
					<p class="quiet">{t(callerFax.query ? 'caller.fax.none_found' : 'caller.fax.none')}</p>
				{/each}
			</div>
		{/snippet}
		{#snippet side()}
			{#if person}<PersonSide back />{:else if opened}
				{#key opened.id}
					<FaxDetail fax={opened} side={roomy}
						><FaxReader fax={opened} store={callerFax} side={roomy} /></FaxDetail
					>
				{/key}
			{/if}
		{/snippet}
	</Split>
{/if}

<FaxSendSheet />

<style>
	.pick-line {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: var(--np-space-2);
		min-height: 40px;
		padding-inline: var(--np-space-3) 0;
		color: var(--np-ink-2);
	}
	.pick-line > span {
		margin-inline-end: auto;
	}
	.pad {
		padding: var(--np-space-4);
	}
	.printouts {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--np-space-2);
		margin: 0;
		padding: var(--np-space-2) var(--np-space-3);
	}
	.printout-actions {
		display: flex;
		gap: var(--np-space-2);
	}
	.quiet {
		margin: 0;
		padding: var(--np-space-4) var(--np-space-3);
		color: var(--np-ink-2);
	}
</style>
