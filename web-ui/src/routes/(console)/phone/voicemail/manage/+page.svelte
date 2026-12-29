<!--
  Voicemail (/voicemail, every signed-in person): the person's own box and
  the shared boxes their extension listens to. Three tabs: the messages
  with a player, the greetings, and the box's settings. ?box= opens another
  box the person reaches (an admin with voicemail.view comes here from the
  list of boxes), ?tab= the tab, ?message= one message (the link of the
  mail about it). The server decides what each box allows; the page hides
  what would fail and still says why a request was refused.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { getBox, listMyBoxes, type Box, type MyBox } from '#lib/api/voicemail.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { can, session } from '#lib/state/session.svelte.ts';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import States from '#lib/ui/States.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';
	import BoxSettings from '#lib/voicemail/BoxSettings.svelte';
	import GreetingsPanel from '#lib/voicemail/GreetingsPanel.svelte';
	import MessagesPanel from '#lib/voicemail/MessagesPanel.svelte';
	import { boxLabel, pickBox } from '#lib/voicemail/voicemail.ts';

	const wantedBox = $derived(page.url.searchParams.get('box'));
	const tab = $derived(page.url.searchParams.get('tab') ?? 'messages');
	const wantedMessage = $derived(page.url.searchParams.get('message'));

	let boxes = $state.raw<MyBox[]>([]);
	/** The boxes the person has as owner or member, not only through a permission */
	let mineIds = $state.raw<Set<string>>(new Set());
	let loading = $state(true);
	let error = $state<string | null>(null);

	async function load() {
		loading = true;
		try {
			const mine = (await listMyBoxes()).items;
			mineIds = new Set(mine.map((b) => b.id));
			const want = untrack(() => wantedBox);
			if (want && !mine.some((b) => b.id === want)) {
				// A box the person reaches through voicemail.view or voicemail.edit
				try {
					const other: Box = await getBox(want);
					mine.push({ ...other, own: false });
				} catch {
					/* not reachable: the page opens the person's own box */
				}
			}
			boxes = mine;
			error = null;
		} catch (err) {
			error = err instanceof ApiError && err.message ? err.message : t('voicemail.load_failed');
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		void wantedBox;
		untrack(() => void load());
	});

	const box = $derived(pickBox(boxes, wantedBox));
	const member = $derived(!!box && mineIds.has(box.id));
	const canChange = $derived(!!box && (box.own || can('voicemail.edit')));
	const canDelete = $derived(!!box && (member || can('voicemail.edit')));

	const first = $derived(session.impersonation ? 'greetings' : 'messages');
	const tabs = $derived([
		// The messages are closed while an admin is signed in as the person
		...(session.impersonation ? [] : [{ id: 'messages', label: t('voicemail.tab_messages') }]),
		{ id: 'greetings', label: t('voicemail.tab_greetings') },
		...(canChange ? [{ id: 'settings', label: t('voicemail.tab_settings') }] : [])
	]);

	function show(params: Record<string, string | null>) {
		// eslint-disable-next-line svelte/prefer-svelte-reactivity -- built once for the next address, never kept
		const q = new URLSearchParams(page.url.searchParams.toString());
		for (const [k, v] of Object.entries(params)) {
			if (v === null || v === '') q.delete(k);
			else q.set(k, v);
		}
		const qs = q.toString();
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(qs ? `/phone/voicemail/manage?${qs}` : '/phone/voicemail/manage'), {
			replace: true,
			reset: false
		});
	}

	function changed(b?: Box) {
		if (!b) {
			void load();
			return;
		}
		boxes = boxes.map((x) => (x.id === b.id ? { ...b, own: x.own } : x));
	}
</script>

<div class="page page-wide voicemail-page">
	<div class="page-head">
		<h1>{t('server.nav.my_voicemail')}</h1>
	</div>

	{#if loading && !boxes.length}
		<States kind="loading" message={t('voicemail.loading')} />
	{:else if error}
		<States kind="error" message={error} onretry={() => void load()} />
	{:else if !box}
		<States kind="empty" message={t('voicemail.no_box')} />
	{:else}
		{#if boxes.length > 1}
			<SegmentedFilter
				class="box-picker"
				label={t('voicemail.box_picker')}
				options={boxes.map((b) => ({ value: b.id, label: boxLabel(b) }))}
				value={box.id}
				onchange={(id) => show({ box: id, message: null })}
			/>
		{/if}
		<Tabs
			{tabs}
			value={tabs.some((x) => x.id === tab) ? tab : first}
			label={boxLabel(box)}
			onchange={(id) => show({ tab: id === first ? null : id })}
		>
			{#snippet children(id)}
				{#if id === 'greetings'}
					<GreetingsPanel {box} {canChange} onchanged={() => changed()} />
				{:else if id === 'settings' && canChange}
					<BoxSettings {box} admin={can('voicemail.edit')} onsaved={changed} />
				{:else}
					<!-- Another box begins at its first page -->
					{#key box.id}
						<MessagesPanel
							{box}
							{canDelete}
							open={wantedMessage}
							onopened={() => show({ message: null })}
							onchanged={() => changed()}
						/>
					{/key}
				{/if}
			{/snippet}
		</Tabs>
	{/if}
</div>

<style>
	.voicemail-page :global(.box-picker) {
		margin-block-end: var(--space-3);
	}
</style>
