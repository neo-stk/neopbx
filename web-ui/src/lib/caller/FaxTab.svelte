<!--
  The Fax tab (decision P105): the list at the left as the Voicemail tab
  has it, the opened fax beside it with one large page and the strip of
  pages, the sender as a sheet over the page. On a phone, or beside a
  live call, the opened fax takes the list's place with Back.
-->
<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import type { Fax } from '#lib/api/fax.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import Btn from './Btn.svelte';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import FaxDetail from './FaxDetail.svelte';
	import FaxListHead from './FaxListHead.svelte';
	import FaxReader from '#lib/fax/FaxReader.svelte';
	import FaxRow from '#lib/fax/FaxRow.svelte';
	import FaxSendSheet from './FaxSendSheet.svelte';
	import { callerFax, callerPrintouts, isLive, waitingText } from './fax.svelte.ts';
	import { faxPictures } from '#lib/fax/pictures.svelte.ts';
	import ListState from './ListState.svelte';
	import StateScreen from './StateScreen.svelte';
	import { ringingCalls, ui, upCalls } from './ui.svelte.ts';
	import { viewport } from './viewport.svelte.ts';

	// A link names a box (the desktop app's printout notification: ?box=) or a fax (?fax=)
	const asked = { box: page.url.searchParams.get('box') ?? '', fax: page.url.searchParams.get('fax') ?? '' };
	$effect(() => {
		if (callerFax.state !== 'ready') return;
		untrack(() => {
			if (asked.box && callerFax.boxes.some((b) => b.id === asked.box)) callerFax.box = asked.box;
			const f = asked.fax ? callerFax.items.find((x) => x.id === asked.fax) : undefined;
			if (f) callerFax.open(f);
			asked.box = asked.fax = '';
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

	const snap = $derived(caller.phone?.snapshot ?? null);
	/** The tab has the list and the side column: list and fax side by side */
	const roomy = $derived(viewport.layout === 'wide' && !upCalls(snap).length && !ringingCalls(snap).length);
	const opened = $derived(callerFax.opened);
	const shown = $derived(callerFax.shown);

	// Another fax, or none: the pictures of the one before go
	$effect(() => {
		const id = callerFax.openId ?? '';
		untrack(() => faxPictures.forget(id));
	});

	// Side by side, the newest fax that is not on its way is open from the start, unread still
	$effect(() => {
		if (!roomy || callerFax.openId || callerFax.state !== 'ready') return;
		const first = shown.find((f) => !isLive(f, callerFax.progressFor(f))) ?? shown[0];
		if (first) callerFax.open(first, false);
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
	<div class={['np-fax-tab', roomy && 'roomy']}>
		{#if roomy || !opened}
			<section class="list" aria-label={t('caller.tabs.fax')}>
				<FaxListHead />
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
				{:else if shown.some(pickable)}
					<div class="pick-line">
						<Btn variant="text" onclick={() => (picking = true)}>{t('caller.fax.select')}</Btn>
					</div>
				{/if}
				<div class="rows">
					{#each shown as f (f.id)}
						<FaxRow
							store={callerFax}
							fax={f}
							showBox={callerFax.boxes.length > 1 && !callerFax.box}
							selected={!picking && roomy && callerFax.openId === f.id}
							checked={picking && pickable(f) ? picked.includes(f.id) : undefined}
							onclick={() => (picking ? toggle(f) : callerFax.open(f))}
						/>
					{:else}
						<p class="quiet">{t(callerFax.query ? 'caller.fax.none_found' : 'caller.fax.none')}</p>
					{/each}
				</div>
			</section>
		{/if}
		{#if opened}
			<div class="reader">
				{#key opened.id}
					<FaxDetail fax={opened} side={roomy}
						><FaxReader fax={opened} store={callerFax} side={roomy} /></FaxDetail
					>
				{/key}
			</div>
		{/if}
	</div>
{/if}

<FaxSendSheet />

<style>
	.pick-line {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: var(--np-space-2);
		min-height: 40px;
		color: var(--np-ink-2);
	}
	.pick-line > span {
		margin-inline-end: auto;
	}
	.pad {
		padding: 0 var(--np-space-4);
	}
	.np-fax-tab.roomy {
		display: grid;
		grid-template-columns: minmax(320px, 400px) minmax(0, 1fr);
		height: 100%;
	}
	.list {
		padding: 0 var(--np-space-4) var(--np-space-5);
	}
	.roomy .list,
	.roomy .reader {
		min-height: 0;
		overflow: auto;
		scrollbar-width: thin;
	}
	.roomy .reader {
		border-inline-start: 1px solid var(--np-line);
	}
	.roomy .reader :global(.np-fax-detail) {
		max-width: 920px;
	}
	.rows {
		border-top: 1px solid var(--np-line);
	}
	.printouts {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--np-space-2);
		margin: 0;
		padding: var(--np-space-3) 0;
		border-top: 1px solid var(--np-line);
	}
	.printout-actions {
		display: flex;
		gap: var(--np-space-2);
	}
	.quiet {
		margin: 0;
		padding: var(--np-space-4) 0;
		color: var(--np-ink-2);
	}
</style>
