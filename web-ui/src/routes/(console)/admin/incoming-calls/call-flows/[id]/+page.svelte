<!--
  The call flow editor (/admin/incoming-calls/call-flows/<id>,
  callflow.view; changes need callflow.edit), docs/flow-designer.md. It
  fills the window (Shell gives it the frame's focus mode): one bar, then
  the flow as a map (FlowMap) or, first on a phone, as a list (FlowList).
  Both work on one Designer, which holds the draft and every edit. The
  settings of the selected step are docked at the end, the try-out at the
  start; both only while they are used.

  The server checks the draft as it changes. Save draft keeps it, Publish
  makes it the version calls run; the one filled button is what comes next.
  Everything about the flow as a whole is under More.
-->
<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import { page } from '$app/state';
	import { beforeNavigate, goto } from '$app/navigation';
	import { keepPage } from '#lib/state/keep-page.ts';
	import { ApiError } from '#lib/api/client.ts';
	import {
		callMe,
		checkDocument,
		deleteFlow,
		getCatalogue,
		getFigures,
		getFlow,
		getVersion,
		publishFlow,
		saveDraft,
		type CallFlowDetail,
		type FlowDocument
	} from '#lib/api/callflows.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { allExtensions } from '#lib/api/extensions.ts';
	import { allSchedules } from '#lib/api/schedules.ts';
	import { listDestinations } from '#lib/api/trunks.ts';
	import BlankStart from '#lib/callflows/BlankStart.svelte';
	import DetailsSheet from '#lib/callflows/DetailsSheet.svelte';
	import { Designer } from '#lib/callflows/designer.svelte.ts';
	import Dock from '#lib/callflows/Dock.svelte';
	import DocumentSheet from '#lib/callflows/DocumentSheet.svelte';
	import { changes } from '#lib/callflows/edits.ts';
	import FindBar from '#lib/callflows/FindBar.svelte';
	import FlowList from '#lib/callflows/FlowList.svelte';
	import FlowMap from '#lib/callflows/FlowMap.svelte';
	import KeysDialog from '#lib/callflows/KeysDialog.svelte';
	import { exportName, exportText, parseImport } from '#lib/callflows/model.ts';
	import { loadPrompts } from '#lib/callflows/names.ts';
	import { missing, refusal, refusedChange, restrictedIn } from '#lib/callflows/restricted.ts';
	import SecretsSheet from '#lib/callflows/SecretsSheet.svelte';
	import { sentence } from '#lib/callflows/sentence.ts';
	import StepMenu, { type MenuAt } from '#lib/callflows/StepMenu.svelte';
	import StepPanel from '#lib/callflows/StepPanel.svelte';
	import StepSidebar from '#lib/callflows/StepSidebar.svelte';
	import StepPicker from '#lib/callflows/StepPicker.svelte';
	import { TryCall } from '#lib/callflows/try.svelte.ts';
	import TryPanel from '#lib/callflows/TryPanel.svelte';
	import VersionsSheet from '#lib/callflows/VersionsSheet.svelte';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { i18n, t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuGroup from '#lib/ui/MenuGroup.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import States from '#lib/ui/States.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { openLayers } from '#lib/ui/layers.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { readStored, writeStored } from '#lib/callflows/stored.ts';

	const allowed = can('callflow.view');
	const canEdit = canWrite('callflow.edit');
	const id = $derived(page.params.id ?? '');
	const LIST = '/admin/incoming-calls/call-flows';

	const d = new Designer(!canEdit);
	const editor = d.editor;
	const flow = $derived(d.flow);
	const unsavable = $derived(refusedChange(d.restricted, editor.saved, editor.doc));
	const publishReason = $derived(
		refusal(
			d.restricted,
			editor.doc.nodes.find((node) => restrictedIn(d.restricted, node)),
			true
		)
	);
	const blockedReason = $derived(missing(flow ?? {}));
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	let departments = $state.raw<Department[]>([]);
	let destinationsFailed = $state(false);
	let publishedDoc = $state.raw<FlowDocument | null>(null);
	let saving = $state(false);
	let sheet = $state<'' | 'versions' | 'secrets' | 'document' | 'details' | 'keys'>('');
	let publishing = $state(false);
	let finding = $state(false);
	let note = $state('');
	let importInput = $state<HTMLInputElement | null>(null);
	let map = $state<ReturnType<typeof FlowMap> | null>(null);
	let findBar = $state<ReturnType<typeof FindBar> | null>(null);
	let menu = $state.raw<MenuAt | null>(null);

	/** The steps to drag from, beside the flow; the try-out takes their place while it is open */
	let sidebar = $state(readStored('sidebar') !== 'hidden');
	function toggleSidebar() {
		sidebar = !sidebar;
		writeStored('sidebar', sidebar ? '' : 'hidden');
	}

	const PHONE = '(max-width: 767px)';
	let phone = $state(matchMedia(PHONE).matches);
	$effect(() => {
		const q = matchMedia(PHONE);
		const on = () => (phone = q.matches);
		q.addEventListener('change', on);
		return () => q.removeEventListener('change', on);
	});
	/** What a person chose, for phones and for larger screens apart */
	let chosen = $state<Record<string, string>>({ phone: '', wide: readStored('view') });
	const view = $derived((phone ? chosen.phone : chosen.wide) || (phone ? 'list' : 'map'));
	function show(v: 'list' | 'map') {
		const at = editor.selected;
		if (phone) chosen.phone = v;
		else {
			chosen.wide = v;
			writeStored('view', v);
		}
		if (at) d.focus = { key: `step:${at}` };
	}

	$effect(() => {
		if (flow) setPageTitle(flow.name);
	});

	async function load() {
		try {
			const [f, cat] = await Promise.all([
				getFlow(id),
				d.catalogue ? Promise.resolve(d.catalogue) : getCatalogue()
			]);
			d.flow = f;
			d.catalogue = cat;
			d.editor.load(f.draft);
			d.findings = f.findings;
			loadError = null;
			void loadPublished(f);
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else
				loadError = err instanceof ApiError && err.status === 403 ? err.message : t('callflows.load_failed');
		}
	}

	async function loadPublished(f: CallFlowDetail) {
		if (!f.published_version) {
			publishedDoc = null;
			return;
		}
		try {
			publishedDoc = (await getVersion(f.id, f.published_version)).document;
		} catch {
			publishedDoc = null;
		}
	}

	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => void load());
	});

	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		if (can('department.view'))
			allDepartments(ctrl.signal).then(
				(list) => (departments = list),
				() => (departments = [])
			);
		if (can('extension.view'))
			allExtensions({}, ctrl.signal).then(
				(list) =>
					(d.extensions = list.map((x) => ({
						value: x.id,
						label: t('callflows.extension_option', { number: x.number, name: x.name })
					}))),
				() => (d.extensions = [])
			);
		if (can('prompt.view'))
			loadPrompts(i18n.lang || 'en', ctrl.signal).then(
				(list) => (d.prompts = list),
				() => (d.prompts = [])
			);
		listDestinations({}, ctrl.signal).then(
			(list) => {
				if (ctrl.signal.aborted) return;
				d.destinations = list;
				destinationsFailed = false;
			},
			() => {
				if (ctrl.signal.aborted) return;
				destinationsFailed = true;
				d.destinations = [];
			}
		);
		if (can('officehours.view'))
			allSchedules(ctrl.signal).then(
				(list) => (d.schedules = list),
				() => (d.schedules = [])
			);
		return () => ctrl.abort();
	});

	const departmentId = $derived(flow?.department_id ?? '');
	$effect(() => {
		if (!departmentId) return;
		const ctrl = new AbortController();
		listDestinations({ kind: 'discord_channel', for_department: departmentId }, ctrl.signal).then(
			(list) => (d.usableChannels = new Set(list.map((x) => x.id))),
			() => undefined
		);
		return () => ctrl.abort();
	});

	// The server checks the draft as it changes, half a second after the
	// last edit; a slow answer never overwrites a newer one.
	let checkTimer: ReturnType<typeof setTimeout> | undefined;
	let checkGen = 0;
	$effect(checkSoon);
	onDestroy(cancelCheck);

	function checkSoon() {
		const doc = d.editor.doc;
		if (!d.flow) return;
		cancelCheck();
		// Back at the saved draft, by undo or a save: the server has said what is wrong with it
		if (!d.editor.dirty) {
			const saved = d.flow.findings;
			untrack(() => (d.findings = saved));
			return;
		}
		const gen = checkGen;
		const flowId = d.flow.id;
		checkTimer = setTimeout(() => {
			checkDocument(doc, { flowId }).then(
				(fs) => {
					if (gen === checkGen) d.findings = fs;
				},
				(err) => {
					if (gen === checkGen)
						say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
				}
			);
		}, 500);
	}

	function cancelCheck() {
		clearTimeout(checkTimer);
		checkGen++;
	}

	const errors = $derived(d.findings.filter((f) => f.severity === 'error'));
	const blank = $derived(canEdit && editor.doc.nodes.length === 1 && editor.doc.nodes[0]?.type === 'start');
	const unpublished = $derived(publishedDoc ? changes(publishedDoc, editor.doc) : []);
	/** Calls would run what they run now: only where steps stand on the map has changed, if anything (#1018) */
	const nothingToPublish = $derived(
		!!flow && flow.published_version > 0 && !!publishedDoc && unpublished.length === 0
	);
	const CHANGE_KEY = {
		added: 'callflows.story.change.added',
		removed: 'callflows.story.change.removed',
		changed: 'callflows.story.change.changed',
		moved: 'callflows.story.change.moved',
		settings: 'callflows.story.change.settings'
	} as const;

	// The problems one after the other, from the one the keyboard is at
	let problemAt = -1;
	function nextProblem() {
		const list = d.inOrder;
		if (!list.length) return;
		problemAt = (problemAt + 1) % list.length;
		const f = list[problemAt];
		if (f) d.show(f);
	}

	const call = new TryCall(
		() => d.flow?.id ?? '',
		(source) => (source === 'published' && publishedDoc ? publishedDoc : editor.saved)
	);
	let trying = $state(false);
	async function tryIt() {
		if (editor.dirty && !(await save(true))) return;
		trying = true;
		if (phone) d.select(null);
		await call.start();
	}
	function stopTrying() {
		trying = false;
		call.stop();
	}

	// Calls a person's own phone with the draft: a real call through the
	// phone system before the draft is published (#954)
	async function ringMe() {
		if (
			!(await confirm({
				title: t('callflows.call_me'),
				message: t('callflows.call_me_warning'),
				confirmLabel: t('callflows.call_me')
			}))
		)
			return;
		if (!d.flow || (d.editor.dirty && !(await save()))) return;
		try {
			await callMe(d.flow.id);
			say(t('callflows.call_me_ringing'));
		} catch (err) {
			say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
		}
	}

	// The real calls of the last days at each step and way (#954)
	let figureDays = $state<0 | 7 | 30>(0);
	const figuresOf = $derived(flow?.id ?? '');
	$effect(() => {
		const days = figureDays;
		const id = figuresOf;
		d.figures = null;
		if (!days || !id) return;
		const ctl = new AbortController();
		getFigures(id, days, ctl.signal)
			.then((f) => (d.figures = f))
			.catch((err: unknown) => {
				if (!ctl.signal.aborted)
					say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
			});
		return () => ctl.abort();
	});

	const say = (message: string, ok = true) => void (ok ? toast.success(message) : toast.error(message));

	async function save(quiet = false): Promise<boolean> {
		if (!flow || unsavable) {
			if (unsavable) say(refusal(d.restricted, unsavable), false);
			return false;
		}
		saving = true;
		// A change made while the save is under way stays unsaved
		const sent = editor.doc;
		try {
			const detail = await saveDraft(flow.id, sent, flow.draft_updated_at);
			d.flow = detail;
			d.findings = detail.findings;
			editor.markSaved(sent);
			const bad = detail.findings.filter((f) => f.severity === 'error').length;
			if (!quiet)
				say(
					bad
						? tn('callflows.saved_with_problems_one', 'callflows.saved_with_problems_other', bad, {
								count: formatNumber(bad)
							})
						: t('callflows.saved_done')
				);
			return true;
		} catch (err) {
			say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
			return false;
		} finally {
			saving = false;
		}
	}

	async function publish() {
		if (!flow || publishReason) return;
		if (editor.dirty && !(await save(true))) return;
		if (nothingToPublish) {
			publishing = false;
			return;
		}
		try {
			const version = await publishFlow(flow.id, note.trim(), flow.draft_updated_at);
			publishing = false;
			note = '';
			const now = await getFlow(flow.id);
			d.flow = now;
			d.findings = now.findings;
			void loadPublished(now);
			say(t('callflows.published_done', { version: formatNumber(version) }));
		} catch (err) {
			publishing = false;
			say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
		}
	}

	function exportFile() {
		if (!d.flow) return;
		const blob = new Blob([exportText(d.editor.doc)], { type: 'application/json' });
		const url = URL.createObjectURL(blob);
		const a = document.createElement('a');
		a.href = url;
		a.download = exportName(d.flow.number, d.flow.name);
		a.click();
		setTimeout(() => URL.revokeObjectURL(url), 1000);
		say(t('callflows.exported_done'));
	}

	async function importFile(file: File | undefined) {
		if (!file || !d.flow) return;
		if (file.size > 512 * 1024) {
			say(t('callflows.import_too_large'), false);
			return;
		}
		const doc = parseImport(await file.text());
		if (!doc) {
			say(t('callflows.import_invalid'), false);
			return;
		}
		const refused = refusedChange(d.restricted, d.editor.saved, doc as FlowDocument);
		if (refused) {
			say(refusal(d.restricted, refused), false);
			return;
		}
		if (
			!(await confirm({
				title: t('callflows.import_title'),
				message: t('callflows.import_message'),
				confirmLabel: t('callflows.import_confirm')
			}))
		)
			return;
		try {
			d.findings = await checkDocument(doc, { flowId: d.flow.id });
		} catch (err) {
			say(err instanceof ApiError ? err.message : t('callflows.import_invalid'), false);
			return;
		}
		d.editor.apply(doc as FlowDocument);
		d.editor.selected = null;
		say(t('callflows.imported_done'));
	}

	async function removeFlow() {
		if (!d.flow) return;
		if (
			!(await confirm({
				title: t('callflows.delete_title', { name: d.flow.name }),
				message: t('callflows.delete_message', { number: d.flow.number }),
				confirmLabel: t('callflows.delete_confirm'),
				danger: true
			}))
		)
			return;
		// A check still waiting would ask about a d.flow that is gone
		cancelCheck();
		try {
			await deleteFlow(d.flow.id);
			d.editor.markSaved(d.editor.doc);
			toast.success(t('callflows.deleted_done', { name: d.flow.name }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			await goto(link('/admin/incoming-calls/call-flows'));
		} catch (err) {
			say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
			checkSoon();
		}
	}

	// Unsaved changes: the page never loads again by itself
	$effect(() => {
		if (d.editor.dirty) return keepPage();
	});

	beforeNavigate((nav) => {
		if (!d.editor.dirty || nav.type === 'leave') return;
		nav.cancel();
		void confirm({
			title: t('callflows.leave_title'),
			message: t('callflows.leave_message'),
			confirmLabel: t('callflows.leave_confirm'),
			danger: true
		}).then((ok) => {
			if (ok && nav.to) {
				d.editor.markSaved(d.editor.doc);
				// eslint-disable-next-line svelte/no-navigation-without-resolve
				void goto(nav.to.url);
			}
		});
	});

	$effect(() => {
		const warn = (e: BeforeUnloadEvent) => {
			if (d.editor.dirty) e.preventDefault();
		};
		window.addEventListener('beforeunload', warn);
		return () => window.removeEventListener('beforeunload', warn);
	});

	/** Keys for the whole editor; a text field keeps its own undo */
	function onkeydown(e: KeyboardEvent) {
		if (e.defaultPrevented || openLayers() > 0 || !flow) return;
		const el = e.target as HTMLElement;
		const typing = el.matches?.('input, textarea, select, [contenteditable]');
		if (e.key === 'Escape') {
			if (d.placing) {
				e.preventDefault();
				const p = d.placing;
				d.placing = null;
				if (p.kind === 'move') d.focus = { key: `step:${p.id}` };
			} else if (editor.selected) {
				e.preventDefault();
				d.close();
			}
			return;
		}
		if (!e.ctrlKey && !e.metaKey) return;
		const key = e.key.toLowerCase();
		const run = (f: () => void) => {
			e.preventDefault();
			f();
		};
		if (key === 's' && canEdit) run(() => void (editor.dirty && save()));
		else if (key === 'f')
			run(() => {
				if (finding) findBar?.focus();
				finding = true;
			});
		else if (key === '0' && view === 'map') run(() => map?.showAll());
		else if (typing || !canEdit) return;
		else if (key === 'z' && !e.shiftKey) run(() => d.undo());
		else if (key === 'y' || key === 'z') run(() => d.undo(true));
	}

	const openMenu = (stepId: string, anchor: HTMLElement, at: MenuAt['at']) =>
		(menu = { id: stepId, anchor, at });
</script>

<svelte:window {onkeydown} />

{#snippet acts()}
	<IconButton
		icon="undo"
		label={t('callflows.undo')}
		disabled={!editor.canUndo}
		title={editor.undoBlocked ? blockedReason : t('callflows.undo')}
		onclick={() => d.undo()}
	/>
	<IconButton
		icon="redo"
		label={t('callflows.redo')}
		disabled={!editor.canRedo}
		title={editor.redoBlocked ? blockedReason : t('callflows.redo')}
		onclick={() => d.undo(true)}
	/>
{/snippet}

{#snippet runs()}
	<Button
		class="test-run"
		icon={ICONS.start}
		aria-pressed={trying}
		onclick={() => (trying ? stopTrying() : void tryIt())}>{t('callflows.story.try')}</Button
	>
	<!-- One filled action: saving while there are changes, else publishing; none with nothing to publish -->
	<Button
		variant={editor.dirty ? 'primary' : 'secondary'}
		class="save-draft"
		busy={saving}
		disabled={!editor.dirty || !!unsavable}
		title={unsavable ? refusal(d.restricted, unsavable) : undefined}
		onclick={() => void save()}>{t('callflows.save_draft')}</Button
	>
	<Button
		class="publish"
		variant={editor.dirty || nothingToPublish || publishReason ? 'secondary' : 'primary'}
		disabled={nothingToPublish || !!publishReason}
		title={publishReason || undefined}
		onclick={() => (publishing = true)}>{t('callflows.publish')}</Button
	>
{/snippet}

{#if !allowed}
	<div class="alone"><NoAccess /></div>
{:else if notFound}
	<div class="alone">
		<h1>{t('callflows.not_found_title')}</h1>
		<p>{t('callflows.not_found')}</p>
		<Button href={link(LIST)}>{t('callflows.back_to_list')}</Button>
	</div>
{:else if loadError}
	<div class="alone">
		<States kind="error" message={loadError} onretry={() => void load()} />
		<Button href={link(LIST)}>{t('callflows.back_to_list')}</Button>
	</div>
{:else if !flow}
	<div class="alone"><States kind="loading" message={t('callflows.loading_one')} /></div>
{:else}
	<div class="editor">
		<header class="bar">
			<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
			<a
				class="back"
				href={link(LIST)}
				aria-label={t('callflows.back_to_list')}
				title={t('callflows.back_to_list')}><Icon name="arrow_back" /></a
			>
			{#if canEdit}
				<IconButton
					class="steps-toggle"
					icon="apps"
					label={t('callflows.steps_title')}
					aria-pressed={sidebar && !trying}
					disabled={trying}
					onclick={toggleSidebar}
				/>
			{/if}
			<h1 title={flow.description || undefined}>{flow.name} <span class="number">{flow.number}</span></h1>
			{#if canEdit && !phone}{@render acts()}{/if}
			{#if d.inOrder.length && !blank}
				<Button
					class={['problems', !errors.length && 'is-warning'].filter(Boolean).join(' ')}
					onclick={nextProblem}
					>{tn('callflows.story.problems_one', 'callflows.story.problems_other', d.inOrder.length, {
						count: formatNumber(d.inOrder.length)
					})}</Button
				>
			{/if}
			{#if canEdit && !phone}{@render runs()}{/if}
			<IconButton
				icon={view === 'map' ? 'list_alt' : 'account_tree'}
				label={view === 'map' ? t('callflows.show_list') : t('callflows.show_map')}
				onclick={() => show(view === 'map' ? 'list' : 'map')}
			/>
			<MenuButton label={t('callflows.more')} class="more-menu" kebab={phone} align="end">
				{#if canEdit}
					<MenuItem icon="call" onselect={() => void ringMe()}>{t('callflows.call_me')}</MenuItem>
				{/if}
				<MenuItem icon={ICONS.search} onselect={() => (finding = true)}
					>{t('callflows.story.search')}</MenuItem
				>
				{#if flow.published_version > 0}
					<MenuGroup label={t('callflows.figures_label')}>
						{#each [[0, 'callflows.figures_off'], [7, 'callflows.figures_7'], [30, 'callflows.figures_30']] as const as [days, key] (days)}
							<MenuItem type="radio" checked={figureDays === days} onselect={() => (figureDays = days)}
								>{t(key)}</MenuItem
							>
						{/each}
					</MenuGroup>
				{/if}
				<MenuGroup label={t('callflows.flow_group')}>
					<MenuItem icon={ICONS.settings} haspopup="dialog" onselect={() => (sheet = 'document')}
						>{t('callflows.document_title')}</MenuItem
					>
					{#if canEdit}
						<MenuItem icon={ICONS.edit} haspopup="dialog" onselect={() => (sheet = 'details')}
							>{t('callflows.details_title')}</MenuItem
						>
					{/if}
					<MenuItem icon={ICONS.history} haspopup="dialog" onselect={() => (sheet = 'versions')}
						>{t('callflows.versions_title')}</MenuItem
					>
					<MenuItem icon={ICONS.password} haspopup="dialog" onselect={() => (sheet = 'secrets')}
						>{t('callflows.secrets_title')}</MenuItem
					>
					{#if canEdit}
						<MenuItem icon={ICONS.import} onselect={() => importInput?.click()}
							>{t('callflows.import')}</MenuItem
						>
					{/if}
					<MenuItem icon={ICONS.export} onselect={exportFile}>{t('callflows.export')}</MenuItem>
					<MenuItem icon="keyboard" haspopup="dialog" onselect={() => (sheet = 'keys')}
						>{t('callflows.keys_title')}</MenuItem
					>
				</MenuGroup>
				{#if canEdit}
					<MenuGroup label={t('callflows.danger_group')}>
						<MenuItem icon={ICONS.delete} danger onselect={() => void removeFlow()}
							>{t('callflows.delete')}</MenuItem
						>
					</MenuGroup>
				{/if}
			</MenuButton>
		</header>
		<input
			bind:this={importInput}
			class="sr-only"
			type="file"
			accept="application/json,.json"
			tabindex="-1"
			aria-hidden="true"
			onchange={(e) => {
				void importFile(e.currentTarget.files?.[0]);
				e.currentTarget.value = '';
			}}
		/>
		{#if destinationsFailed}<p class="failed" role="alert">{t('callrules.dest_load_failed')}</p>{/if}

		<div class="work">
			{#if trying}
				<Dock side="start" name="try" label={t('callflows.panel_width')} half>
					<TryPanel {d} {call} published={!!publishedDoc} onstart={() => void tryIt()} onclose={stopTrying} />
				</Dock>
			{:else if canEdit && sidebar}
				<div class="sidebar"><StepSidebar {d} /></div>
			{/if}
			<div class="flow">
				{#if view === 'map'}<FlowMap bind:this={map} {d} onmenu={openMenu} />{:else}<FlowList
						{d}
						onmenu={openMenu}
					/>{/if}
				{#if finding}<FindBar bind:this={findBar} {d} onclose={() => (finding = false)} />{/if}
				{#if blank}<BlankStart {d} />{/if}
				{#if d.placing && !d.dragging}
					<p class="placing" role="status">
						{t('callflows.place_hint')}
						<Button size="sm" onclick={() => (d.placing = null)}>{t('common.cancel')}</Button>
					</p>
				{/if}
			</div>
			{#if d.selected}
				<Dock side="end" name="panel" label={t('callflows.panel_width')}>
					{#key d.selected.id}
						<StepPanel {d} node={d.selected} onmenu={openMenu} onflow={() => (sheet = 'document')} />
					{/key}
				</Dock>
			{/if}
		</div>
		{#if canEdit && phone && !d.selected}
			<footer class="bar foot">{@render acts()}<span class="gap"></span>{@render runs()}</footer>
		{/if}
	</div>

	{#if d.picking}{#key d.picking}<StepPicker {d} picking={d.picking} />{/key}{/if}
	<StepMenu {d} bind:menu />

	{#if publishing}
		<Dialog title={t('callflows.publish_title')} onclose={() => (publishing = false)}>
			<p>
				{errors.length
					? tn('callflows.publish_blocked_one', 'callflows.publish_blocked_other', errors.length, {
							count: formatNumber(errors.length)
						})
					: t('callflows.publish_message')}
			</p>
			{#if unpublished.length}
				<h3 class="changes-title">
					{t('callflows.story.unpublished', { count: formatNumber(unpublished.length) })}
				</h3>
				<ul class="changes">
					{#each unpublished as c, i (i)}
						<li>
							{c.node
								? t(CHANGE_KEY[c.kind], { step: c.node.label || sentence(c.node, d.names, t) })
								: t(CHANGE_KEY.settings)}
						</li>
					{/each}
				</ul>
			{/if}
			{#if !errors.length}
				<Field label={t('callflows.note')} hint={t('callflows.note_hint')}>
					{#snippet children(f)}<Input {...f} data-autofocus maxlength={200} bind:value={note} />{/snippet}
				</Field>
			{/if}
			{#snippet footer()}
				<Button onclick={() => (publishing = false)}>{t('common.cancel')}</Button>
				{#if errors.length}
					<Button
						variant="primary"
						onclick={() => {
							publishing = false;
							const first = d.inOrder.find((x) => x.finding.severity === 'error');
							if (first) d.show(first);
						}}>{t('callflows.show_problem')}</Button
					>
				{:else}
					<Button variant="primary" onclick={() => void publish()}>{t('callflows.publish_confirm')}</Button>
				{/if}
			{/snippet}
		</Dialog>
	{/if}
	{#if sheet === 'versions'}
		<VersionsSheet
			flowId={flow.id}
			current={flow.published_version}
			dirty={editor.dirty}
			{canEdit}
			onclose={() => (sheet = '')}
			onrestored={(x) => {
				d.flow = x;
				editor.load(x.draft);
				d.findings = x.findings;
			}}
			onpublished={() => void load()}
		/>
	{:else if sheet === 'secrets'}
		<SecretsSheet
			flowId={flow.id}
			{canEdit}
			onclose={() => (sheet = '')}
			onchanged={() =>
				checkDocument(editor.doc, { flowId: flow?.id }).then(
					(fs) => {
						d.findings = fs;
						if (d.flow && !editor.dirty) d.flow = { ...d.flow, findings: fs };
					},
					() => {}
				)}
		/>
	{:else if sheet === 'document'}
		<DocumentSheet
			doc={editor.doc}
			catalogue={d.catalogue}
			departmentId={flow.department_id}
			readonly={!canEdit}
			onclose={() => (sheet = '')}
			onapply={(x) => editor.apply(x)}
		/>
	{:else if sheet === 'details'}
		<DetailsSheet
			{flow}
			{departments}
			onclose={() => (sheet = '')}
			onsaved={(x) => {
				if (flow) d.flow = { ...x, draft: flow.draft };
			}}
		/>
	{:else if sheet === 'keys'}
		<KeysDialog onclose={() => (sheet = '')} />
	{/if}
{/if}

<style>
	.alone {
		padding: var(--space-6);
	}
	.editor {
		display: flex;
		flex: 1;
		flex-direction: column;
		min-block-size: 0;
	}
	.bar {
		display: flex;
		flex: none;
		align-items: center;
		gap: var(--space-1);
		min-block-size: 56px;
		padding-inline: var(--space-3);
		border-block-end: 1px solid var(--rule);
		background: var(--np-bg);
	}
	.back {
		display: grid;
		flex: none;
		place-items: center;
		inline-size: 36px;
		block-size: 36px;
		border-radius: var(--radius);
		color: var(--np-ink-2);
	}
	.back:hover {
		background: var(--np-hover);
		color: var(--np-ink);
	}
	.back:dir(rtl) :global(.material-icons) {
		transform: scaleX(-1);
	}
	h1 {
		flex: 1;
		min-inline-size: 0;
		margin: 0;
		overflow: hidden;
		font: 600 var(--text-md) / 1.4 var(--np-font-text);
		letter-spacing: 0;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.number {
		margin-inline-start: var(--space-1);
		color: var(--np-ink-2);
		font-weight: 400;
		font-variant-numeric: tabular-nums;
	}
	.bar :global(.problems) {
		color: var(--np-red-ink);
	}
	.bar :global(.problems.is-warning) {
		color: var(--np-amber);
	}
	.failed {
		flex: none;
		margin: 0;
		padding: var(--space-2) var(--space-4);
		color: var(--danger);
	}
	.work {
		position: relative;
		display: flex;
		flex: 1;
		min-block-size: 0;
	}
	.flow {
		position: relative;
		display: flex;
		flex: 1;
		min-inline-size: 0;
		min-block-size: 0;
	}
	.sidebar {
		display: flex;
		flex: none;
	}
	@media (max-width: 1023px) {
		.sidebar,
		.bar :global(.steps-toggle) {
			display: none;
		}
	}
	.placing {
		position: absolute;
		inset-block-start: var(--space-3);
		inset-inline: 0;
		display: flex;
		align-items: center;
		gap: var(--space-2);
		inline-size: fit-content;
		margin: 0 auto;
		padding-inline: var(--space-3);
		background: var(--np-bg);
		font-weight: 600;
	}
	.foot {
		border-block: 1px solid var(--rule) 0;
		padding-block-end: env(safe-area-inset-bottom, 0px);
	}
	.gap {
		flex: 1;
	}
	.changes-title {
		margin: var(--space-4) 0 var(--space-1);
		font-size: var(--text-base);
	}
	.changes {
		max-block-size: 30vh;
		margin: 0 0 var(--space-4);
		padding-inline-start: var(--space-5);
		overflow-y: auto;
	}
	@media (max-width: 767px) {
		.bar {
			gap: 0;
			padding-inline: var(--space-2);
		}
		.bar :global(.btn) {
			padding-inline: var(--space-2);
		}
	}
</style>
