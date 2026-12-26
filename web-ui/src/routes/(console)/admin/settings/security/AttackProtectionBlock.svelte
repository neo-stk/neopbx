<!--
  Attack protection lists (blocked/allowed addresses, address check, feeds and
  security events) inside Settings > Sign-in and security (server.config).
  Automatic block thresholds live in the section's unified draft and are
  rendered via the `thresholds` snippet inside the More disclosure.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		EVENT_KINDS,
		SOURCES,
		checkSecurityAddress,
		deleteSecurityAddress,
		deleteSecurityFeed,
		fetchSecurityFeed,
		getSecurityStatus,
		listSecurityAddresses,
		listSecurityEvents,
		listSecurityFeeds,
		removeSecurityAddresses,
		updateSecurityAddress,
		type EventKind,
		type SecurityCheck,
		type SecurityEntry,
		type SecurityEvent,
		type SecurityFeed,
		type SecurityFeedAnswer,
		type SecurityStatus,
		type Source
	} from '#lib/api/security.ts';
	import { formatNumber, formatWords } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { pluralKey, t, tf, tn } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import AddressSheet from '#lib/security/AddressSheet.svelte';
	import FeedSheet from '#lib/security/FeedSheet.svelte';
	import {
		EVENT_KEY,
		EXPIRY_CHOICES,
		EXPIRY_KEY,
		SOURCE_KEY,
		automatic,
		entryStatus,
		eventTone,
		expiresAt,
		sipBlockKey,
		type ExpiryChoice
	} from '#lib/security/security.ts';
	import SelectionBar from '#lib/shell/SelectionBar.svelte';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Props {
		writable: boolean;
		thresholds: Snippet;
	}

	let { writable, thresholds }: Props = $props();

	const PAGE_SIZE = 50;

	/* ── Blocked and allowed addresses ── */
	let status = $state.raw<SecurityStatus | null>(null);
	let addrRows = $state.raw<SecurityEntry[]>([]);
	let addrTotal = $state(0);
	let addrLoading = $state(true);
	let addrError = $state<string | null>(null);
	let addrFilter = $state<'' | 'block' | 'allow'>('');
	let addrSource = $state<'' | Source>('');
	let addrSearch = $state('');
	let addrPicked = $state.raw(new Set<string>());
	let addrPage = $state(1);
	let addrGen = 0;

	async function loadAddresses() {
		const gen = ++addrGen;
		addrLoading = true;
		try {
			const [list, st] = await Promise.all([
				listSecurityAddresses({
					limit: PAGE_SIZE,
					offset: (addrPage - 1) * PAGE_SIZE,
					action: addrFilter,
					source: addrSource,
					q: addrSearch.trim()
				}),
				getSecurityStatus()
			]);
			if (gen !== addrGen) return;
			if (!list.items.length && list.total && addrPage > 1) {
				// The last entry of the last page is gone: the page before it loads
				addrPage = Math.ceil(list.total / PAGE_SIZE);
				return;
			}
			addrRows = list.items;
			addrPicked = new Set(list.items.map((e) => e.id).filter((id) => addrPicked.has(id)));
			addrTotal = list.total;
			status = st;
			addrError = null;
		} catch (err) {
			if (gen !== addrGen) return;
			addrError = err instanceof ApiError && err.status === 403 ? err.message : t('security.list_failed');
		} finally {
			if (gen === addrGen) addrLoading = false;
		}
	}

	$effect(() => {
		void addrFilter;
		void addrSource;
		void addrSearch;
		void addrPage;
		untrack(() => void loadAddresses());
	});

	let addingAddr = $state(false);
	let changingAddr = $state<SecurityEntry | null>(null);
	let changeExpiry = $state<ExpiryChoice>('never');
	let changeBusy = $state(false);
	let changeMessage = $state('');

	async function saveExpiry() {
		if (!changingAddr) return;
		changeBusy = true;
		changeMessage = '';
		try {
			const id = changingAddr.id;
			await withStepUp(() => updateSecurityAddress(id, { expires_at: expiresAt(changeExpiry) }));
			changingAddr = null;
			toast.success(t('security.expiry_saved'));
			void loadAddresses();
		} catch (err) {
			changeMessage = failureText(err, t('security.expiry_failed')) ?? '';
		} finally {
			changeBusy = false;
		}
	}

	async function removeAddress(e: SecurityEntry) {
		const ok = await confirm({
			title: t('security.remove_title'),
			message: t(e.action === 'block' ? 'security.remove_confirm_block' : 'security.remove_confirm_allow', {
				address: e.address
			}),
			confirmLabel: t('security.remove_go'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => deleteSecurityAddress(e.id));
			toast.success(t('security.removed'));
			void loadAddresses();
		} catch (err) {
			const message = failureText(err, t('security.remove_failed'));
			if (message) toast.error(message);
		}
	}

	/** Every entry of the chosen source can go at once, while nothing else narrows the list */
	const wholeSource = $derived(!addrFilter && !addrSearch.trim() && addrTotal > 0 ? addrSource : '');

	async function removeMany(what: { ids: string[] } | { source: Source }, count: number) {
		const ok = await confirm({
			title: t('security.remove_many_title'),
			message: t('security.remove_many_confirm', { count: formatNumber(count) }),
			confirmLabel: t('security.remove_go'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			const removed = await withStepUp(() => removeSecurityAddresses(what));
			addrPicked = new Set();
			addrPage = 1;
			toast.success(t('security.removed_many', { count: formatNumber(removed) }));
			void loadAddresses();
		} catch (err) {
			const message = failureText(err, t('security.remove_failed'));
			if (message) toast.error(message);
		}
	}

	function pick(id: string, on: boolean) {
		addrPicked = new Set(on ? [...addrPicked, id] : [...addrPicked].filter((x) => x !== id));
	}

	/* ── Check an address ── */
	let checkAddress = $state('');
	let checking = $state(false);
	let checkResult = $state<SecurityCheck | null>(null);
	let checkMessage = $state('');

	async function runCheck() {
		checkResult = null;
		checkMessage = '';
		if (!checkAddress.trim()) return;
		checking = true;
		try {
			checkResult = await checkSecurityAddress(checkAddress.trim());
		} catch (err) {
			checkMessage = err instanceof ApiError && err.message ? err.message : t('security.check_failed');
		} finally {
			checking = false;
		}
	}

	const checkLine = $derived.by(() => {
		if (!checkResult) return '';
		const key =
			checkResult.action === 'block'
				? 'security.check_blocked'
				: checkResult.action === 'allow'
					? 'security.check_allowed'
					: 'security.check_none';
		return t(key, { address: checkResult.address });
	});

	/* ── Feeds and events (loaded when the More disclosure opens) ── */
	let moreOpen = $state(false);
	let moreLoaded = $state(false);

	let feedRows = $state.raw<SecurityFeed[]>([]);
	let feedLoading = $state(true);
	let feedError = $state<string | null>(null);
	let editingFeed = $state<SecurityFeed | null>(null);
	let feedSheetOpen = $state(false);

	async function loadFeeds() {
		feedLoading = true;
		try {
			feedRows = (await listSecurityFeeds()).items;
			feedError = null;
		} catch (err) {
			feedError = err instanceof ApiError && err.status === 403 ? err.message : t('security.feeds_failed');
		} finally {
			feedLoading = false;
		}
	}

	function reportFeed(a: SecurityFeedAnswer) {
		if (a.fetch_error) toast.error(t('security.feed_fetch_failed', { error: a.fetch_error }));
		else if (a.fetch) toast.success(t('security.feed_fetched', { count: formatNumber(a.fetch.entries) }));
	}

	async function fetchFeedNow(f: SecurityFeed) {
		try {
			reportFeed(await fetchSecurityFeed(f.id));
			void loadFeeds();
		} catch (err) {
			toast.error(failureText(err, t('security.feed_fetch_error')) ?? t('security.feed_fetch_error'));
		}
	}

	async function removeFeed(f: SecurityFeed) {
		const ok = await confirm({
			title: t('security.feed_remove_title'),
			message: t('security.feed_remove_confirm', { name: f.name }),
			confirmLabel: t('security.remove_go'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => deleteSecurityFeed(f.id));
			toast.success(t('security.feed_removed'));
			void loadFeeds();
		} catch (err) {
			const message = failureText(err, t('security.feed_remove_failed'));
			if (message) toast.error(message);
		}
	}

	let eventRows = $state.raw<SecurityEvent[]>([]);
	let eventTotal = $state(0);
	let eventLoading = $state(true);
	let eventError = $state<string | null>(null);
	let eventKind = $state<EventKind | ''>('');
	let eventPage = $state(1);
	let eventGen = 0;

	async function loadEvents() {
		const gen = ++eventGen;
		eventLoading = true;
		try {
			const list = await listSecurityEvents({
				limit: PAGE_SIZE,
				offset: (eventPage - 1) * PAGE_SIZE,
				kind: eventKind
			});
			if (gen !== eventGen) return;
			eventRows = list.items;
			eventTotal = list.total;
			eventError = null;
		} catch (err) {
			if (gen !== eventGen) return;
			eventError = err instanceof ApiError && err.status === 403 ? err.message : t('security.events_failed');
		} finally {
			if (gen === eventGen) eventLoading = false;
		}
	}

	$effect(() => {
		if (!moreOpen) return;
		void eventKind;
		void eventPage;
		untrack(() => {
			if (!moreLoaded) {
				moreLoaded = true;
				void loadFeeds();
			}
			void loadEvents();
		});
	});

	/* ── Table column definitions ── */
	const filters = $derived([
		{ value: '' as const, label: t('security.filter_all') },
		{ value: 'block' as const, label: t('security.filter_blocked') },
		{ value: 'allow' as const, label: t('security.filter_allowed') }
	]);
	const sourceOptions = $derived([
		{ value: '' as const, label: t('security.source_all') },
		...SOURCES.map((s) => ({ value: s, label: t(SOURCE_KEY[s]) }))
	]);
	const expiryOptions = $derived(EXPIRY_CHOICES.map((c) => ({ value: c, label: t(EXPIRY_KEY[c]) })));
	const kindOptions = $derived([
		{ value: '' as const, label: t('security.filter_kind_all') },
		...EVENT_KINDS.map((k) => ({ value: k, label: t(EVENT_KEY[k]) }))
	]);

	function eventDetail(e: SecurityEvent): string {
		const parts: string[] = [];
		if (e.kind === 'blocked' || e.kind === 'spared' || e.kind === 'unproven') {
			const source = SOURCE_KEY[e.detail as keyof typeof SOURCE_KEY];
			if (source) parts.push(t(source));
			parts.push(tn('security.event_attempts_one', 'security.event_attempts_other', e.attempts));
			if (e.username) parts.push(t('security.event_user', { name: e.username }));
		} else if (e.kind === 'limited') {
			parts.push(t('security.event_left_out', { count: formatNumber(e.attempts) }));
			if (e.username) parts.push(t('security.event_user', { name: e.username }));
		} else if (e.kind === 'emergency_call') {
			parts.push(`${e.username} → ${e.detail}`);
		} else if (e.kind === 'feed_fetched') {
			parts.push(t('security.event_feed_entries', { count: formatNumber(e.attempts) }));
		} else if (e.kind === 'feed_failed') {
			parts.push(e.detail);
		}
		return joinParts(parts);
	}
</script>

{#snippet addrSub(e: SecurityEntry)}
	{#if e.reason}{e.reason}{:else}{t(SOURCE_KEY[e.source])}{/if},
	{#if automatic(e.source)}{t('security.added_automatically')}{:else if e.created_by_name}{t(
			'security.added_by',
			{
				name: e.created_by_name
			}
		)}{/if}
	<Time value={e.created_at} kind="dateTime" relative={false} />,
	{#if e.expires_at}{t('security.col_expires')}
		<Time value={e.expires_at} kind="dateTime" relative={false} />{:else}{t('security.ends_never')}{/if}
{/snippet}

<div id="attack-protection" class="attack-block">
	<h3 class="attack-title">{t('settings.attack_protection')}</h3>
	{#if status}
		<p class="sip-block">{t(sipBlockKey(status.sip_block))}</p>
		{#if status.sip_block.reload_held === 'no_answer'}
			<p class="sip-block">{t('security.sip_reload_held_no_answer')}</p>
		{:else if status.sip_block.reload_held === 'no_engine'}
			<p class="sip-block">{t('security.sip_reload_held_no_engine')}</p>
		{/if}
		{#if status.sip_block.left.length > 0}
			<Notice
				tone="warning"
				message={t('security.sip_block_left', { networks: formatWords(status.sip_block.left) })}
			/>
		{/if}
		{#if status.sip_events === 'disconnected'}
			<Notice tone="warning" message={t('security.sip_events_disconnected')} />
		{:else if status.sip_events === 'off'}
			<Notice tone="info" message={t('security.sip_events_off')} />
		{/if}
		{#if status.acl_left_out > 0}
			<Notice
				tone="warning"
				message={t(
					pluralKey('security.acl_left_out_one', 'security.acl_left_out_other', status.acl_left_out),
					{ count: formatNumber(status.acl_left_out) }
				)}
			/>
		{/if}
	{/if}

	<SettingsGroup id="addresses-list" title={t('security.addresses_title')} level={3}>
		{#snippet actions()}
			{#if writable}
				<Button class="add-address" size="sm" icon={ICONS.add} onclick={() => (addingAddr = true)}
					>{t('security.add')}</Button
				>
			{/if}
		{/snippet}
		<div class="group-body">
			{#if status}
				<p class="note your-address">
					{t('security.your_address', { address: status.your_address })}
					{#if status.your_address_known}{t('security.your_address_known')}{/if}
				</p>
			{/if}
			{#if addrRows.some((e) => e.action === 'block')}
				<p class="note">
					{status?.sip_block.mode === 'module'
						? t('security.blocked_phone_emergency')
						: t('security.blocked_phone_hint')}
				</p>
			{/if}
			<div class="toolbar">
				<SegmentedFilter
					label={t('security.filter_label')}
					options={filters}
					value={addrFilter}
					onchange={(v) => {
						addrFilter = v;
						addrPage = 1;
					}}
				/>
				<Select
					options={sourceOptions}
					value={addrSource}
					aria-label={t('security.source_filter')}
					width="medium"
					onchange={(e) => {
						addrSource = e.currentTarget.value as '' | Source;
						addrPage = 1;
					}}
				/>
				<SearchField
					label={t('security.search')}
					bind:value={
						() => addrSearch,
						(v) => {
							addrSearch = v;
							addrPage = 1;
						}
					}
					small
				/>
				{#if writable && wholeSource}
					{@const source = wholeSource}
					<Button
						class="remove-source"
						size="sm"
						icon={ICONS.delete}
						onclick={() => void removeMany({ source }, addrTotal)}
						>{t('security.remove_all', { count: formatNumber(addrTotal) })}</Button
					>
				{/if}
			</div>
			{#if addrPicked.size > 0}
				<SelectionBar
					text={t('security.selected')}
					count={addrPicked.size}
					onclear={() => (addrPicked = new Set())}
				>
					<Button
						class="remove-picked"
						size="sm"
						icon={ICONS.delete}
						onclick={() => void removeMany({ ids: [...addrPicked] }, addrPicked.size)}
						>{t('security.remove')}</Button
					>
				</SelectionBar>
			{/if}
			{#if !addrLoading && !addrError && addrTotal > 0 && addrTotal > PAGE_SIZE}
				<div class="list-count" aria-live="polite">
					<CountLine
						text={t(pluralKey('security.count_one', 'security.count_other', addrTotal))}
						values={{ count: addrTotal }}
					/>
				</div>
			{/if}
			{#if addrError}
				<States kind="error" message={addrError} onretry={() => void loadAddresses()} />
			{:else if addrLoading && !addrRows.length}
				<States kind="loading" message={t('security.loading')} />
			{:else}
				<RowList label={t('security.addresses_title')}>
					{#each addrRows as e (e.id)}
						{@const st = entryStatus(e)}
						<ListRow title={e.address}>
							{#snippet start()}
								{#if writable}
									<input
										type="checkbox"
										aria-label={t('security.select_row', { address: e.address })}
										checked={addrPicked.has(e.id)}
										onchange={(ev) => pick(e.id, ev.currentTarget.checked)}
									/>
								{/if}
							{/snippet}
							{#snippet sub()}{@render addrSub(e)}{/snippet}
							{#snippet end()}<Status tone={st.tone} label={t(st.key)} />{/snippet}
							{#snippet actions()}
								{#if writable}
									<MenuButton kebab label={t('security.actions_for', { address: e.address })}>
										<MenuItem
											icon={ICONS.edit}
											haspopup="dialog"
											onselect={() => {
												changingAddr = e;
												changeExpiry = 'never';
												changeMessage = '';
											}}>{t('security.change_expiry')}</MenuItem
										>
										<MenuItem
											class="act-delete"
											icon={ICONS.delete}
											danger
											onselect={() => void removeAddress(e)}>{t('security.remove')}</MenuItem
										>
									</MenuButton>
								{/if}
							{/snippet}
						</ListRow>
					{:else}
						<ListRow
							empty
							title={addrFilter || addrSource || addrSearch.trim()
								? t('security.empty_filtered')
								: t('security.empty')}
						/>
					{/each}
				</RowList>
			{/if}
			{#if addrTotal > PAGE_SIZE}
				<Pagination
					page={addrPage}
					pageCount={Math.ceil(addrTotal / PAGE_SIZE)}
					total={addrTotal}
					pageSize={PAGE_SIZE}
					onchange={(p) => (addrPage = p)}
				/>
			{/if}
		</div>
	</SettingsGroup>

	<Disclosure
		id="attack-protection-more"
		title={tf('settings.security.more_protection', 'More attack protection')}
		level={4}
		bind:open={moreOpen}
	>
		<div class="disclosure-body">
			<SettingsGroup id="address-check" title={t('security.check_title')} level={3}>
				<form
					class="group-body check-form"
					onsubmit={(e) => {
						e.preventDefault();
						void runCheck();
					}}
				>
					<div class="check-inline">
						<Field label={t('security.check_field')}>
							{#snippet children(f)}
								<Input
									id={f.id}
									describedby={f.describedby}
									bind:value={checkAddress}
									width="host"
									autocomplete="off"
								/>
							{/snippet}
						</Field>
						<Button type="submit" icon={ICONS.search} busy={checking}>{t('security.check_go')}</Button>
					</div>
					{#if checkResult}
						<p class="check-result" aria-live="polite">
							<Status
								tone={checkResult.action === 'block'
									? 'danger'
									: checkResult.action === 'allow'
										? 'good'
										: 'neutral'}
								label={checkLine}
							/>
							{#if checkResult.known}<span class="cell-sub">{t('security.check_known')}</span>{/if}
						</p>
					{/if}
					<FormStatus message={checkMessage} tone="error" />
				</form>
			</SettingsGroup>

			<div id="automatic-blocks" class="thresholds-slot">
				{@render thresholds()}
			</div>

			<SettingsGroup id="security-feeds" title={t('security.feeds_title')} level={3}>
				{#snippet actions()}
					{#if writable}
						<Button
							class="add-feed"
							size="sm"
							icon={ICONS.add}
							onclick={() => {
								editingFeed = null;
								feedSheetOpen = true;
							}}>{t('security.feed_add')}</Button
						>
					{/if}
				{/snippet}
				<div class="group-body">
					{#if feedError}
						<States kind="error" message={feedError} onretry={() => void loadFeeds()} />
					{:else if feedLoading && !feedRows.length}
						<States kind="loading" message={t('security.feeds_loading')} />
					{:else}
						<RowList label={t('security.feeds_title')}>
							{#each feedRows as f (f.id)}
								<ListRow title={f.name}>
									{#snippet sub()}<span class="url">{f.url}</span>,
										{t('security.event_feed_entries', { count: formatNumber(f.entry_count) })},
										{t('security.col_fetched')}
										{#if f.fetched_at}<Time value={f.fetched_at} kind="dateTime" />{:else}{t(
												'security.feed_never_fetched'
											)}{/if}{/snippet}
									{#snippet end()}
										{#if !f.enabled}<Status
												tone="neutral"
												label={t('security.feed_off')}
											/>{:else if f.last_error}<Status
												tone="danger"
												label={t('security.feed_failing')}
												title={f.last_error}
											/>{:else}<Status tone="good" label={t('security.feed_on')} />{/if}
									{/snippet}
									{#snippet actions()}
										{#if writable}
											<MenuButton kebab label={t('security.feed_actions_for', { name: f.name })}>
												<MenuItem icon={ICONS.refresh} onselect={() => void fetchFeedNow(f)}
													>{t('security.feed_fetch')}</MenuItem
												>
												<MenuItem
													icon={ICONS.edit}
													haspopup="dialog"
													onselect={() => {
														editingFeed = f;
														feedSheetOpen = true;
													}}>{t('security.feed_edit')}</MenuItem
												>
												<MenuItem
													class="act-delete"
													icon={ICONS.delete}
													danger
													onselect={() => void removeFeed(f)}>{t('security.remove')}</MenuItem
												>
											</MenuButton>
										{/if}
									{/snippet}
								</ListRow>
							{:else}
								<ListRow empty title={t('security.feeds_empty')} />
							{/each}
						</RowList>
					{/if}
				</div>
			</SettingsGroup>

			<SettingsGroup id="security-events" title={t('security.events_title')} level={3}>
				<div class="group-body">
					<div class="toolbar">
						<Select
							options={kindOptions}
							value={eventKind}
							aria-label={t('security.filter_kind')}
							width="medium"
							onchange={(e) => {
								eventKind = e.currentTarget.value as EventKind | '';
								eventPage = 1;
							}}
						/>
					</div>
					{#if eventError}
						<States kind="error" message={eventError} onretry={() => void loadEvents()} />
					{:else if eventLoading && !eventRows.length}
						<States kind="loading" message={t('security.events_loading')} />
					{:else}
						<RowList label={t('security.events_title')}>
							{#each eventRows as e (e.id)}
								{@const detail = eventDetail(e)}
								<ListRow title={e.address}>
									{#snippet sub()}<Time value={e.at} kind="dateTime" relative={false} />{#if detail},
											{detail}{/if}{/snippet}
									{#snippet end()}<Status tone={eventTone(e.kind)} label={t(EVENT_KEY[e.kind])} />{/snippet}
								</ListRow>
							{:else}
								<ListRow empty title={t('security.events_empty')} />
							{/each}
						</RowList>
					{/if}
					{#if eventTotal > PAGE_SIZE}
						<Pagination
							page={eventPage}
							pageCount={Math.ceil(eventTotal / PAGE_SIZE)}
							total={eventTotal}
							pageSize={PAGE_SIZE}
							onchange={(p) => (eventPage = p)}
						/>
					{/if}
				</div>
			</SettingsGroup>

			<p class="note escape">{t('security.escape_hint')}</p>
		</div>
	</Disclosure>
</div>

{#if addingAddr}
	<AddressSheet
		yourAddress={status?.your_address ?? ''}
		onclose={() => (addingAddr = false)}
		onadded={() => {
			addingAddr = false;
			toast.success(t('security.added'));
			void loadAddresses();
		}}
	/>
{/if}

<Dialog
	open={!!changingAddr}
	title={t('security.expiry_title')}
	onclose={() => (changingAddr = null)}
	beforeclose={() => !changeBusy}
>
	{#if changingAddr}
		<p class="note">{changingAddr.address}</p>
		<Field label={t('security.field_expiry')}>
			{#snippet children(f)}
				<Select
					id={f.id}
					describedby={f.describedby}
					options={expiryOptions}
					bind:value={changeExpiry}
					width="medium"
				/>
			{/snippet}
		</Field>
		<FormStatus message={changeMessage} tone="error" />
	{/if}
	{#snippet footer()}
		<Button onclick={() => (changingAddr = null)} disabled={changeBusy}>{t('common.cancel')}</Button>
		<Button variant="primary" busy={changeBusy} onclick={() => void saveExpiry()}>{t('security.save')}</Button
		>
	{/snippet}
</Dialog>

{#if feedSheetOpen}
	<FeedSheet
		feed={editingFeed}
		onclose={() => {
			feedSheetOpen = false;
			editingFeed = null;
		}}
		onsaved={(a) => {
			feedSheetOpen = false;
			editingFeed = null;
			toast.success(t('security.feed_saved'));
			reportFeed(a);
			void loadFeeds();
		}}
	/>
{/if}

<style>
	.attack-block {
		display: flex;
		flex-direction: column;
		gap: 16px;
		min-width: 0;
	}
	.thresholds-slot {
		display: flex;
		flex-direction: column;
		gap: 20px;
	}
	.toolbar {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2) var(--space-3);
		align-items: center;
		margin-block-end: var(--space-3);
	}
	.list-count {
		margin-block-end: var(--space-2);
	}
	.note {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
		color: var(--text-muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.escape {
		margin: 0;
	}
	.check-result .cell-sub {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.url {
		overflow-wrap: anywhere;
	}
	.check-form {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.check-inline {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-end;
		gap: var(--space-2);
	}
	.check-result {
		margin: 0;
	}
	.attack-title {
		margin: 0;
		font-size: 13px;
		font-weight: var(--strong);
		line-height: 1.35;
		color: var(--np-ink-2);
	}
	.sip-block {
		margin: 0;
		font-size: 13px;
		line-height: 1.45;
		color: var(--np-ink-2);
	}
</style>
