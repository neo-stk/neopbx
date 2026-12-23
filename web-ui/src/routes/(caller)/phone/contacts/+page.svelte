<!--
  Phonebook (/phone/contacts) in the caller's Quiet design: three books
  in the address (?tab=colleagues|personal|company), Quiet search and rows,
  the lookup providers' contacts under each book for people who may search
  them (docs/lookup.md), Call or Pick up, Quiet add/edit sheet, actions menu sheet, delete
  confirmation sheet, and CSV/vCard import & export.
-->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { ApiError } from '#lib/api/client.ts';
	import {
		deletePhonebookEntry,
		exportAddress,
		importPhonebook,
		listPhonebook,
		type PhonebookEntry,
		type PhonebookScope
	} from '#lib/api/phonebook.ts';
	import type { PresenceEntry } from '#lib/api/presence.ts';
	import Avatar from '#lib/caller/Avatar.svelte';
	import Btn from '#lib/caller/Btn.svelte';
	import Chips from '#lib/caller/Chips.svelte';
	import ContactSheet from '#lib/caller/ContactSheet.svelte';
	import { callerFax } from '#lib/caller/fax.svelte.ts';
	import Glyph from '#lib/caller/Glyph.svelte';
	import ListState from '#lib/caller/ListState.svelte';
	import { presenceOf } from '#lib/caller/people.ts';
	import PresenceMark from '#lib/caller/PresenceMark.svelte';
	import SearchField from '#lib/caller/SearchField.svelte';
	import Sheet from '#lib/caller/Sheet.svelte';
	import { ui } from '#lib/caller/ui.svelte.ts';
	import { viewport } from '#lib/caller/viewport.svelte.ts';
	import { formatNumber, formatPhone } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import { ERROR_KEY } from '#lib/softphone/labels.ts';
	import { SoftphoneError } from '#lib/softphone/types.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import { caller } from '#lib/webcaller/caller.svelte.ts';
	import { firstNumber, KIND_KEY } from '#lib/webcaller/contacts.ts';
	import { LookupSearch, lookupProviders } from '#lib/webcaller/lookupsearch.svelte.ts';

	type Tab = 'colleagues' | 'personal' | 'company';
	const tab = $derived<Tab>(
		((v) => (v === 'personal' || v === 'company' ? v : 'colleagues'))(page.url.searchParams.get('tab'))
	);
	const ready = $derived(caller.phone?.snapshot.registration === 'registered');

	const tabOptions = $derived<{ value: Tab; label: string }[]>([
		{ value: 'colleagues', label: t('webcaller.contacts.colleagues') },
		{ value: 'personal', label: t('webcaller.contacts.personal') },
		{ value: 'company', label: t('webcaller.contacts.company') }
	]);

	function setTab(id: Tab) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link('/phone/contacts' + (id === 'colleagues' ? '' : '?tab=' + id)), {
			replace: true,
			reset: false
		});
	}

	let search = $state('');

	/* The lookup providers */
	const found = new LookupSearch();
	$effect(() => {
		lookupProviders.load();
		found.set(search);
		return () => found.stop();
	});
	/** Nothing in the book, and nothing from a provider either */
	const nothing = $derived(!found.busy && !found.results.length && !found.notices.length);

	/** Calls from the device of Call from and goes to the phone; ui.dial says why when it cannot */
	async function dial(number: string) {
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		if (await ui.dial(number)) void goto(link('/phone'));
	}

	/* Colleagues */
	const colleagues = $derived.by(() => {
		const q = search.trim().toLowerCase();
		const all = caller.colleagues.filter((c) => c.extension_id !== caller.profile?.extension?.id);
		return q ? all.filter((c) => c.name.toLowerCase().includes(q) || c.number.startsWith(q)) : all;
	});

	async function toggleFav(c: PresenceEntry) {
		try {
			const now = await caller.toggleFavourite(c);
			ui.say(
				now
					? t('webcaller.favourites.added', { name: c.name })
					: t('webcaller.favourites.removed', { name: c.name })
			);
		} catch (err) {
			ui.say(err instanceof ApiError && err.message ? err.message : t('webcaller.favourites.failed'));
		}
	}

	async function pickup(c: PresenceEntry) {
		try {
			await caller.pickup(c.number);
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/phone'));
		} catch (err) {
			ui.say(err instanceof SoftphoneError ? t(ERROR_KEY[err.code]) : t('webcaller.call_failed'));
		}
	}

	/* Phonebooks */
	let entries = $state.raw<PhonebookEntry[]>([]);
	let total = $state(0);
	let bookState = $state<'loading' | 'ready' | 'error'>('loading');
	let bookError = $state('');
	let gen = 0;
	const scope = $derived<PhonebookScope>(tab === 'company' ? 'company' : 'personal');
	const canWriteBook = $derived(scope === 'personal' || can('phonebook.edit'));

	async function loadBook() {
		if (tab === 'colleagues') return;
		const my = ++gen;
		bookState = 'loading';
		try {
			const res = await listPhonebook({ scope, search: search.trim() || undefined, limit: 200 });
			if (my !== gen) return;
			entries = res.items;
			total = res.total;
			bookState = 'ready';
		} catch (err) {
			if (my !== gen) return;
			bookError = err instanceof ApiError ? err.message : t('webcaller.contacts.load_failed');
			bookState = 'error';
		}
	}

	$effect(() => {
		void [tab, search];
		const timer = setTimeout(() => void loadBook(), search ? 250 : 0);
		return () => clearTimeout(timer);
	});

	/* Add / edit contact */
	let sheetOpen = $state(false);
	let editing = $state.raw<PhonebookEntry | null>(null);
	let sheetAnchor = $state<HTMLElement | null>(null);

	function add(anchor: HTMLElement | null) {
		editing = null;
		sheetAnchor = anchor;
		sheetOpen = true;
	}

	function edit(e: PhonebookEntry, anchor: HTMLElement | null) {
		editing = e;
		sheetAnchor = anchor;
		sheetOpen = true;
	}

	function saved(e: PhonebookEntry, created: boolean) {
		ui.say(
			created
				? t('webcaller.contacts.added', { name: e.display_name })
				: t('webcaller.contacts.saved', { name: e.display_name })
		);
		void loadBook();
	}

	/* Per-row actions sheet & delete confirmation */
	let menuEntry = $state.raw<PhonebookEntry | null>(null);
	let menuAnchor = $state<HTMLElement | null>(null);
	let deleting = $state.raw<PhonebookEntry | null>(null);
	let deleteBusy = $state(false);

	async function confirmDelete() {
		const e = deleting;
		if (!e || deleteBusy) return;
		deleteBusy = true;
		try {
			await deletePhonebookEntry(e.id);
			deleting = null;
			ui.say(t('webcaller.contacts.deleted', { name: e.display_name }));
			void loadBook();
		} catch (err) {
			ui.say(err instanceof ApiError ? err.message : t('webcaller.contacts.delete_failed'));
		} finally {
			deleteBusy = false;
		}
	}

	/* More (import / export) sheet */
	let moreOpen = $state(false);
	let moreAnchor = $state<HTMLElement | null>(null);
	let importOpen = $state(false);
	let importFile = $state<File | null>(null);
	let importing = $state(false);
	let importError = $state('');

	async function runImport() {
		if (!importFile) {
			importError = t('webcaller.contacts.import_choose');
			return;
		}
		importing = true;
		importError = '';
		try {
			const res = await importPhonebook(scope, importFile);
			importOpen = false;
			importFile = null;
			const first = res.skipped[0];
			const text =
				tn('webcaller.contacts.imported_one', 'webcaller.contacts.imported_other', res.created, {
					count: formatNumber(res.created)
				}) +
				(first
					? ' ' +
						tn('webcaller.contacts.skipped_one', 'webcaller.contacts.skipped_other', res.skipped.length, {
							count: formatNumber(res.skipped.length),
							line: first.line,
							reason: first.message
						})
					: '');
			ui.say(text);
			void loadBook();
		} catch (err) {
			importError = err instanceof ApiError ? err.message : t('webcaller.contacts.import_failed');
		} finally {
			importing = false;
		}
	}
	function onMenuKeydown(e: KeyboardEvent) {
		if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return;
		const root = e.currentTarget;
		if (!(root instanceof HTMLElement)) return;
		const items = [...root.querySelectorAll<HTMLElement>('[role="menuitem"]:not(:disabled)')];
		if (items.length === 0) return;
		e.preventDefault();
		const cur = items.indexOf(document.activeElement as HTMLElement);
		const next =
			e.key === 'Home'
				? 0
				: e.key === 'End'
					? items.length - 1
					: e.key === 'ArrowDown'
						? (cur + 1) % items.length
						: (cur - 1 + items.length) % items.length;
		items[next]?.focus();
	}

	function contactLine(e: PhonebookEntry): string {
		const parts: string[] = [];
		if (e.company && e.company !== e.display_name) parts.push(e.company);
		for (const x of e.numbers) parts.push(`${t(KIND_KEY[x.kind])} ${formatPhone(x.number)}`);
		return joinParts(parts);
	}
</script>

<section class="np-book" aria-label={t('webcaller.nav.contacts')}>
	<header class="head">
		<a class="back" href={link('/phone/team')} aria-label={t('caller.team.back')}>
			<Glyph name="back" size={18} />
			<span>{t('caller.tabs.team')}</span>
		</a>
		<h1 tabindex="-1">{t('webcaller.nav.contacts')}</h1>
		{#if tab !== 'colleagues' && canWriteBook}
			<div class="head-actions">
				<Btn
					variant="primary"
					onclick={(e) => add(e.currentTarget instanceof HTMLElement ? e.currentTarget : null)}
					>{t('webcaller.contacts.add')}</Btn
				>
				<button
					type="button"
					class="round-btn"
					aria-label={t('webcaller.contacts.more')}
					aria-haspopup="dialog"
					onclick={(e) => {
						moreAnchor = e.currentTarget;
						moreOpen = true;
					}}
				>
					<Glyph name="more" size={20} />
				</button>
			</div>
		{/if}
	</header>

	<div class="controls">
		<Chips label={t('webcaller.nav.contacts')} options={tabOptions} value={tab} onchange={setTab} />
		<SearchField
			bind:value={search}
			label={t('webcaller.contacts.search')}
			placeholder={t('webcaller.contacts.search')}
		/>
	</div>

	{#if tab === 'colleagues'}
		{#if caller.colleaguesState === 'loading'}
			<ListState state="loading" />
		{:else if caller.colleaguesState === 'error'}
			<ListState
				state="error"
				message={t('webcaller.contacts.colleagues_failed')}
				onretry={() => void caller.loadColleagues()}
			/>
		{:else if colleagues.length === 0}
			{#if !search || nothing}
				<p class="quiet">
					{search ? t('webcaller.contacts.no_match') : t('webcaller.contacts.no_colleagues')}
				</p>
			{/if}
		{:else}
			<ul class="rows" aria-label={t('webcaller.contacts.colleagues')}>
				{#each colleagues as c (c.extension_id)}
					{@const p = presenceOf(c)}
					{@const fav = caller.isFavourite(c.extension_id)}
					<li class="row">
						<Avatar name={c.name} number={c.number} />
						<div class="copy">
							<strong>{c.name}</strong>
							<span class="sub">
								<span class="num">{c.number}</span>
								<PresenceMark mark={p.mark} />
								<span>{t(p.key)}</span>
							</span>
						</div>
						<div class="row-actions">
							{#if c.ringing}
								<button
									type="button"
									class="round-btn"
									disabled={!ready}
									aria-label={t('webcaller.favourites.pickup_name', { name: c.name })}
									onclick={() => void pickup(c)}
								>
									<Glyph name="call" size={20} />
								</button>
							{:else}
								<button
									type="button"
									class="round-btn"
									disabled={!ready}
									aria-label={t('webcaller.favourites.call_name', { name: c.name })}
									onclick={() => void dial(c.number)}
								>
									<Glyph name="call" size={20} />
								</button>
							{/if}
							{#if caller.favouritesReady}
								<button
									type="button"
									class={['icon-btn', fav && 'fav']}
									aria-pressed={fav}
									aria-label={fav ? t('webcaller.favourites.remove') : t('webcaller.favourites.add')}
									onclick={() => void toggleFav(c)}
								>
									<Glyph name="star" size={20} />
								</button>
							{/if}
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	{:else if bookState === 'loading'}
		<ListState state="loading" />
	{:else if bookState === 'error'}
		<ListState state="error" message={bookError} onretry={() => void loadBook()} />
	{:else if entries.length === 0}
		{#if !search || nothing}
			<p class="quiet">
				{search
					? t('webcaller.contacts.no_match')
					: scope === 'company'
						? t('webcaller.contacts.empty_company')
						: t('webcaller.contacts.empty_personal')}
			</p>
		{/if}
	{:else}
		<ul
			class="rows"
			aria-label={scope === 'company' ? t('webcaller.contacts.company') : t('webcaller.contacts.personal')}
		>
			{#each entries as e (e.id)}
				{@const n = firstNumber(e)}
				<li class="row">
					<Avatar name={e.display_name} />
					<div class="copy">
						<strong>{e.display_name}</strong>
						<span class="sub num">{contactLine(e)}</span>
					</div>
					<div class="row-actions">
						{#if n}
							<button
								type="button"
								class="round-btn"
								disabled={!ready}
								aria-label={t('webcaller.favourites.call_name', { name: e.display_name })}
								onclick={() => void dial(n)}
							>
								<Glyph name="call" size={20} />
							</button>
						{/if}
						<button
							type="button"
							class="icon-btn"
							aria-label={t('webcaller.contacts.actions_for', { name: e.display_name })}
							aria-haspopup="menu"
							onclick={(ev) => {
								menuEntry = e;
								menuAnchor = ev.currentTarget;
							}}
						>
							<Glyph name="more" size={20} />
						</button>
					</div>
				</li>
			{/each}
		</ul>
		{#if total > entries.length}
			<p class="quiet">
				{t('webcaller.contacts.more_than_shown', { count: formatNumber(entries.length) })}
			</p>
		{/if}
	{/if}

	{#each found.notices as notice (notice)}<p class="quiet">{notice}</p>{/each}
	{#each found.results as r (r.provider.id)}
		<section aria-labelledby="np-found-{r.provider.id}">
			<h2 class="group" id="np-found-{r.provider.id}">{r.provider.name}</h2>
			{#if r.failed}
				<p class="quiet">{t('webcaller.contacts.provider_failed', { provider: r.provider.name })}</p>
			{/if}
			{#if r.contacts.length}
				<ul class="rows found" aria-label={r.provider.name}>
					{#each r.contacts as c (c.id)}
						{@const name = c.name || c.company}
						{@const n = c.numbers[0]}
						<li class="row">
							<Avatar {name} />
							<div class="copy">
								<strong>{name}</strong>
								<span class="sub num"
									>{joinParts([
										...(c.company && c.company !== name ? [c.company] : []),
										...c.numbers.map((x) => formatPhone(x))
									])}</span
								>
							</div>
							<div class="row-actions">
								{#if n}
									<button
										type="button"
										class="round-btn"
										disabled={!ready}
										aria-label={t('webcaller.favourites.call_name', { name })}
										onclick={() => void dial(n)}
									>
										<Glyph name="call" size={20} />
									</button>
								{/if}
								{#if c.open_url}
									<a
										class="icon-btn"
										href={c.open_url}
										target="_blank"
										rel="noopener noreferrer"
										aria-label={t('webcaller.contact.open', { provider: c.provider_name })}
										><Icon name="open_in_new" /></a
									>
								{/if}
							</div>
						</li>
					{/each}
				</ul>
			{/if}
		</section>
	{/each}
</section>

<ContactSheet bind:open={sheetOpen} {scope} entry={editing} anchor={sheetAnchor} onsaved={saved} />

<Sheet
	open={menuEntry !== null}
	title={menuEntry ? menuEntry.display_name : ''}
	kind="contact-menu"
	mode={viewport.sheetMode}
	anchor={menuAnchor}
	onclose={() => (menuEntry = null)}
>
	{#if menuEntry}
		{@const entry = menuEntry}
		{@const first = firstNumber(entry)}
		<div
			class="menu-list"
			role="menu"
			tabindex="-1"
			aria-label={t('webcaller.contacts.actions_for', { name: entry.display_name })}
			onkeydown={onMenuKeydown}
		>
			{#each entry.numbers.filter((x) => x.kind !== 'fax' && x.number !== first) as x (x.kind)}
				<button
					type="button"
					class="menu-item"
					role="menuitem"
					disabled={!ready}
					onclick={() => {
						menuEntry = null;
						void dial(x.number);
					}}
				>
					<Glyph name="call" size={20} />
					<span>{t('webcaller.contacts.call_kind', { kind: t(KIND_KEY[x.kind]) })}</span>
				</button>
			{/each}
			{#if callerFax.available && callerFax.canSend}
				{#each entry.numbers.filter((x) => x.kind === 'fax') as x (x.number)}
					<button
						type="button"
						class="menu-item"
						role="menuitem"
						onclick={() => {
							// Read before the menu closes: closing clears the entry
							const to = { number: x.number, name: entry.display_name };
							menuEntry = null;
							callerFax.compose(to);
							// eslint-disable-next-line svelte/no-navigation-without-resolve
							void goto(link('/phone/fax'));
						}}
					>
						<Glyph name="fax" size={20} />
						<span>{t('caller.fax.send')}</span>
					</button>
				{/each}
			{/if}
			{#if entry.can_edit}
				<button
					type="button"
					class="menu-item"
					role="menuitem"
					onclick={() => {
						const target = menuEntry;
						const anchor = menuAnchor;
						menuEntry = null;
						if (target) edit(target, anchor);
					}}
				>
					<Glyph name="edit" size={20} />
					<span>{t('webcaller.contacts.edit')}</span>
				</button>
				<button
					type="button"
					class="menu-item"
					role="menuitem"
					onclick={() => {
						const target = menuEntry;
						menuEntry = null;
						deleting = target;
					}}
				>
					<Glyph name="trash" size={20} />
					<span>{t('webcaller.contacts.delete_ask')}</span>
				</button>
			{/if}
		</div>
	{/if}
</Sheet>

{#snippet deleteFoot()}
	<Btn onclick={() => (deleting = null)}>{t('actions.cancel')}</Btn>
	<Btn variant="primary" disabled={deleteBusy} onclick={() => void confirmDelete()}>
		{t('webcaller.contacts.delete')}
	</Btn>
{/snippet}

<Sheet
	open={deleting !== null}
	title={deleting ? t('webcaller.contacts.delete_title', { name: deleting.display_name }) : ''}
	kind="contact-delete"
	mode={viewport.sheetMode}
	onclose={() => (deleting = null)}
	foot={deleteFoot}
>
	<p class="sheet-copy">{t('webcaller.contacts.delete_message')}</p>
</Sheet>

<Sheet
	open={moreOpen}
	title={t('webcaller.contacts.more')}
	kind="contacts-more"
	mode={viewport.sheetMode}
	anchor={moreAnchor}
	onclose={() => (moreOpen = false)}
>
	<div
		class="menu-list"
		role="menu"
		tabindex="-1"
		aria-label={t('webcaller.contacts.more')}
		onkeydown={onMenuKeydown}
	>
		<button
			type="button"
			class="menu-item"
			role="menuitem"
			onclick={() => {
				moreOpen = false;
				importFile = null;
				importError = '';
				importOpen = true;
			}}
		>
			<Glyph name="upload" size={20} />
			<span>{t('webcaller.contacts.import')}</span>
		</button>
		<a
			class="menu-item"
			role="menuitem"
			href={exportAddress(scope, 'csv')}
			download
			onclick={() => (moreOpen = false)}
		>
			<Glyph name="download" size={20} />
			<span>{t('webcaller.contacts.export_csv')}</span>
		</a>
		<a
			class="menu-item"
			role="menuitem"
			href={exportAddress(scope, 'vcard')}
			download
			onclick={() => (moreOpen = false)}
		>
			<Glyph name="download" size={20} />
			<span>{t('webcaller.contacts.export_vcard')}</span>
		</a>
	</div>
</Sheet>

{#snippet importFoot()}
	<Btn onclick={() => (importOpen = false)}>{t('actions.cancel')}</Btn>
	<Btn variant="primary" disabled={importing} onclick={() => void runImport()}>
		{t('webcaller.contacts.import_run')}
	</Btn>
{/snippet}

<Sheet
	open={importOpen}
	title={scope === 'company'
		? t('webcaller.contacts.import_company')
		: t('webcaller.contacts.import_personal')}
	kind="contacts-import"
	mode={viewport.sheetMode}
	onclose={() => (importOpen = false)}
	foot={importFoot}
>
	<p class="sheet-copy">{t('webcaller.contacts.import_hint')}</p>
	<label class="file-pick">
		<input
			type="file"
			accept=".csv,.vcf,text/csv,text/vcard"
			aria-label={t('webcaller.contacts.import_file')}
			onchange={(e) => {
				importFile = e.currentTarget.files?.[0] ?? null;
				importError = '';
			}}
		/>
	</label>
	{#if importError}<p class="err" role="alert">{importError}</p>{/if}
</Sheet>

<style>
	.np-book {
		padding: var(--np-space-3) var(--np-space-4) var(--np-space-5);
	}
	.head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--np-space-2) var(--np-space-3);
	}
	.back {
		display: inline-flex;
		align-items: center;
		gap: var(--np-space-1);
		min-height: var(--np-touch);
		color: var(--np-ink-2);
		font-size: var(--np-size-2);
		text-decoration: none;
	}
	.back:hover {
		color: var(--np-ink);
	}
	.back:focus-visible {
		border-radius: var(--np-radius-s);
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	h1 {
		flex: 1;
		margin: 0;
		font: 500 var(--np-size-4) / var(--np-line-4) var(--np-font-display);
		letter-spacing: -0.02em;
	}
	.head-actions {
		display: flex;
		align-items: center;
		gap: var(--np-space-2);
	}
	.controls {
		display: flex;
		flex-direction: column;
		gap: var(--np-space-3);
		margin-top: var(--np-space-3);
	}
	.rows {
		margin: var(--np-space-3) 0 0;
		padding: 0;
		list-style: none;
	}
	.group {
		margin: var(--np-space-5) 0 0;
		color: var(--np-ink-2);
		font-size: var(--np-size-1);
		font-weight: 500;
		line-height: var(--np-line-1);
	}
	.found {
		margin-top: 0;
	}
	.row {
		display: grid;
		grid-template-columns: var(--np-avatar-row) minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--np-space-3);
		min-height: var(--np-row);
		padding: var(--np-space-2) 0;
		border-bottom: 1px solid var(--np-line);
	}
	.copy {
		display: grid;
		min-width: 0;
	}
	.copy strong {
		overflow: hidden;
		font-size: var(--np-size-3);
		font-weight: 500;
		line-height: var(--np-line-3);
		text-overflow: ellipsis;
		white-space: nowrap;
		unicode-bidi: plaintext;
	}
	.sub {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 2px var(--np-space-3);
		color: var(--np-ink-2);
		font-size: var(--np-size-2);
		line-height: var(--np-line-2);
	}
	.num {
		font-variant-numeric: var(--np-numbers);
	}
	.row-actions {
		display: flex;
		flex: none;
		align-items: center;
		gap: var(--np-space-1);
	}
	.round-btn {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		padding: 0;
		border: 0;
		border-radius: var(--np-radius-round);
		background: none;
		color: var(--np-ink);
		cursor: pointer;
	}
	.round-btn:hover:not(:disabled) {
		background: var(--np-hover);
	}
	.round-btn:disabled {
		opacity: 0.4;
		cursor: default;
	}
	.icon-btn {
		display: inline-grid;
		flex: none;
		place-items: center;
		width: var(--np-touch);
		height: var(--np-touch);
		padding: 0;
		border: 0;
		border-radius: var(--np-radius-round);
		background: none;
		color: var(--np-ink-2);
		cursor: pointer;
	}
	.icon-btn:hover {
		background: var(--np-hover);
		color: var(--np-ink);
	}
	.icon-btn.fav {
		color: var(--np-ink);
	}
	.round-btn:focus-visible,
	.icon-btn:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
	}
	.menu-list {
		display: flex;
		flex-direction: column;
	}
	.menu-item {
		display: flex;
		align-items: center;
		gap: var(--np-space-3);
		width: 100%;
		min-height: var(--np-touch);
		padding: var(--np-space-2) var(--np-space-1);
		border: 0;
		border-bottom: 1px solid var(--np-line);
		background: none;
		color: var(--np-ink);
		font: inherit;
		text-align: start;
		text-decoration: none;
		cursor: pointer;
	}
	.menu-item:last-child {
		border-bottom: 0;
	}
	.menu-item:hover:not(:disabled) {
		background: var(--np-hover);
	}
	.menu-item:disabled {
		opacity: 0.4;
		cursor: default;
	}
	.menu-item:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.sheet-copy {
		margin: 0 0 var(--np-space-3);
		color: var(--np-ink-2);
	}
	.file-pick {
		display: block;
		padding: 4px;
	}
	.file-pick input {
		width: 100%;
		color: var(--np-ink);
		font: inherit;
	}
	.err {
		margin: var(--np-space-2) 0 0;
		color: var(--np-red);
		font-size: var(--np-size-2);
	}
	.quiet {
		margin: var(--np-space-5) 0;
		color: var(--np-ink-2);
	}
</style>
