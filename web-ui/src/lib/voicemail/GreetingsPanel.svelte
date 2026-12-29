<!--
  The greetings of a box: for each kind (not available, busy, temporary,
  name) whether one is recorded, a player, and for the owner (or
  voicemail.edit) upload, record by phone and delete. A box without its
  own greeting plays the default prompt.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		GREETING_KINDS,
		deleteGreeting,
		greetingAudioURL,
		listGreetings,
		recordGreeting,
		uploadGreeting,
		type Greeting,
		type GreetingKind,
		type MyBox
	} from '#lib/api/voicemail.ts';
	import { formatClock } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import RecordDialog from '#lib/media/RecordDialog.svelte';
	import Player from './Player.svelte';
	import { GREETING_HINT_KEY, GREETING_KEY } from './voicemail.ts';

	interface Props {
		box: MyBox;
		canChange: boolean;
		onchanged?: () => void;
	}

	let { box, canChange, onchanged }: Props = $props();

	interface Row {
		kind: GreetingKind;
		greeting: Greeting | null;
	}

	let greetings = $state.raw<Greeting[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);

	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const result = await listGreetings(box.id);
			if (gen !== generation) return;
			greetings = result;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError =
				err instanceof ApiError && err.status === 403 ? err.message : t('voicemail.greetings_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		void box.id;
		untrack(() => {
			greetings = [];
			void load();
		});
	});

	const rows = $derived<Row[]>(
		GREETING_KINDS.map((kind) => ({ kind, greeting: greetings.find((g) => g.kind === kind) ?? null }))
	);

	function changed() {
		void load();
		onchanged?.();
	}

	const SOURCE_KEY = {
		upload: 'voicemail.greeting_uploaded_state',
		microphone: 'voicemail.greeting_recorded_state',
		phone: 'voicemail.greeting_by_phone'
	};
	let listening = $state<GreetingKind | null>(null);
	let uploading = $state<GreetingKind | null>(null);
	let files = $state<FileList | null>(null);
	let speaking = $state<GreetingKind | null>(null);
	/** The longest greeting recorded here in seconds, as by phone */
	const RECORD_LIMIT = 120;
	let busy = $state(false);
	let uploadError = $state('');

	async function upload(e: SubmitEvent) {
		e.preventDefault();
		const file = files?.[0];
		if (!uploading || !file) {
			uploadError = t('api_errors.voicemail_upload_missing');
			return;
		}
		busy = true;
		uploadError = '';
		try {
			await uploadGreeting(box.id, uploading, file);
			toast.success(t('voicemail.greeting_uploaded', { greeting: t(GREETING_KEY[uploading]) }));
			uploading = null;
			files = null;
			changed();
		} catch (err) {
			uploadError = err instanceof Error && err.message ? err.message : t('voicemail.action_failed');
		} finally {
			busy = false;
		}
	}

	async function saveRecording(kind: GreetingKind, file: File) {
		await uploadGreeting(box.id, kind, file, true);
		toast.success(t('voicemail.greeting_uploaded', { greeting: t(GREETING_KEY[kind]) }));
		speaking = null;
		changed();
	}

	async function record(kind: GreetingKind) {
		try {
			await recordGreeting(box.id, kind);
			toast.success(t('voicemail.greeting_ringing'));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('voicemail.action_failed'));
		}
	}

	async function remove(kind: GreetingKind) {
		const ok = await confirm({
			title: t('voicemail.greeting_delete_title'),
			message: t('voicemail.greeting_delete_confirm', { greeting: t(GREETING_KEY[kind]) }),
			confirmLabel: t('voicemail.greeting_delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteGreeting(box.id, kind);
			toast.success(t('voicemail.greeting_deleted', { greeting: t(GREETING_KEY[kind]) }));
			changed();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('voicemail.action_failed'));
		}
	}

	const columns = $derived<Column<Row>[]>([
		{ id: 'kind', label: t('voicemail.col_greeting'), cell: kindCell, primary: true, minWidth: '14rem' },
		{ id: 'state', label: t('voicemail.col_state'), cell: stateCell },
		{ id: 'actions', label: t('voicemail.actions'), labelHidden: true, cell: actionsCell, align: 'actions' }
	]);
</script>

{#snippet kindCell(r: Row)}{t(GREETING_KEY[r.kind])}<span class="cell-sub"
		>{t(GREETING_HINT_KEY[r.kind])}</span
	>{/snippet}
{#snippet stateCell(r: Row)}{#if r.greeting}<Status
			tone="good"
			label={t(SOURCE_KEY[r.greeting.source])}
		/><span class="cell-sub">{formatClock(Math.round(r.greeting.duration_ms / 1000))}</span><span
			class="cell-sub"><Time value={r.greeting.created_at} relative /></span
		>{:else}<Status tone="neutral" label={t('voicemail.greeting_default')} />{/if}{/snippet}
{#snippet actionsCell(r: Row)}
	<MenuButton kebab label={t('voicemail.greeting_actions_for', { greeting: t(GREETING_KEY[r.kind]) })}>
		{#if r.greeting}
			<MenuItem class="act-listen" icon={ICONS.start} onselect={() => (listening = r.kind)}
				>{t('voicemail.listen')}</MenuItem
			>
		{/if}
		{#if canChange}
			<MenuItem class="act-upload" icon={ICONS.upload} onselect={() => (uploading = r.kind)}
				>{t('voicemail.greeting_upload')}</MenuItem
			>
			<MenuItem class="act-speak" icon="mic" onselect={() => (speaking = r.kind)}
				>{t('voicemail.greeting_record_browser')}</MenuItem
			>
			<MenuItem class="act-record" icon="radio_button_checked" onselect={() => void record(r.kind)}
				>{t('voicemail.greeting_record')}</MenuItem
			>
			{#if r.greeting}
				<MenuDivider />
				<MenuItem class="act-delete" icon={ICONS.delete} danger onselect={() => void remove(r.kind)}
					>{t('voicemail.greeting_delete_menu')}</MenuItem
				>
			{/if}
		{/if}
	</MenuButton>
{/snippet}

<section class="section greetings" aria-labelledby="greetings-title">
	<h2 id="greetings-title" class="sr-only">{t('voicemail.tab_greetings')}</h2>
	<p class="section-text">{t('voicemail.greetings_intro')}</p>
	<Table
		{rows}
		{columns}
		key={(r) => r.kind}
		label={t('voicemail.tab_greetings')}
		loading={loading && !greetings.length}
		loadingText={t('voicemail.loading_greetings')}
		error={loadError}
		onretry={() => void load()}
		emptyText={t('voicemail.greetings_failed')}
	/>
</section>

{#if listening}
	<Dialog title={t(GREETING_KEY[listening])} onclose={() => (listening = null)}>
		<Player src={greetingAudioURL(box.id, listening)} label={t(GREETING_KEY[listening])} />
		{#snippet footer()}
			<Button variant="primary" onclick={() => (listening = null)}>{t('common.close')}</Button>
		{/snippet}
	</Dialog>
{/if}

{#if speaking}
	{@const kind = speaking}
	<RecordDialog
		title={t('voicemail.greeting_record_title', { greeting: t(GREETING_KEY[kind]) })}
		limit={RECORD_LIMIT}
		onsave={(file) => saveRecording(kind, file)}
		onclose={() => (speaking = null)}
	/>
{/if}

{#if uploading}
	<Dialog
		title={t('voicemail.greeting_upload_title', { greeting: t(GREETING_KEY[uploading]) })}
		onclose={() => (uploading = null)}
	>
		<form id="greeting-upload" onsubmit={upload} novalidate>
			<Field label={t('voicemail.greeting_file')} hint={t('voicemail.greeting_file_hint')}>
				{#snippet children(f)}<FilePicker
						{...f}
						class="greeting-file"
						accept="audio/wav,audio/x-wav,audio/mpeg,.wav,.mp3"
						bind:files
					/>{/snippet}
			</Field>
			<FormStatus tone={uploadError ? 'error' : 'neutral'} message={uploadError} />
		</form>
		{#snippet footer()}
			<Button onclick={() => (uploading = null)}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form="greeting-upload" {busy} icon={ICONS.upload}
				>{t('voicemail.greeting_upload_button')}</Button
			>
		{/snippet}
	</Dialog>
{/if}

<style>
	.greetings :global(.cell-sub) {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.section-text {
		max-inline-size: var(--measure);
		color: var(--text-muted);
	}
</style>
