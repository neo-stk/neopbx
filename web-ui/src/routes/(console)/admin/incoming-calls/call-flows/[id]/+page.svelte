<!--
  The call flow designer (/admin/incoming-calls/call-flows/<id>,
  callflow.view; changes need callflow.edit), docs/flow-designer.md:

  - The story: the flow from top to bottom, one sentence per step, ways on
    as branches that fold, settings opened in place (StoryView). The map is
    the same flow as boxes and wires (Canvas with the properties panel).
  - The server checks the draft as it changes; problems show at the step.
  - Save draft (the one primary action), Publish (the draft becomes the
    version calls run), Try it (the debugger, its path marked in the story),
    and under More: the flow's settings, details, versions with rollback,
    secrets, import and export of the JSON, and Delete, apart.
  - What the draft changes against the published version, in words.
  - Undo and redo; leaving with unsaved changes asks first.
-->
<script lang="ts">
	import { departmentHours } from '#lib/callflows/officehours.ts';
	import { onDestroy, untrack } from 'svelte';
	import { page } from '$app/state';
	import { beforeNavigate, goto } from '$app/navigation';
	import { keepPage } from '#lib/state/keep-page.ts';
	import { ApiError } from '#lib/api/client.ts';
	import {
		callMe,
		checkDocument,
		deleteFlow,
		getFigures,
		getCatalogue,
		getFlow,
		getVersion,
		publishFlow,
		saveDraft,
		type CallFlowDetail,
		type Catalogue,
		type Figures,
		type Finding,
		type FlowDocument,
		type Run
	} from '#lib/api/callflows.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { allExtensions } from '#lib/api/extensions.ts';
	import { allSchedules } from '#lib/api/schedules.ts';
	import Canvas from '#lib/callflows/Canvas.svelte';
	import DetailsSheet from '#lib/callflows/DetailsSheet.svelte';
	import DocumentSheet from '#lib/callflows/DocumentSheet.svelte';
	import { FlowEditor } from '#lib/callflows/editor.svelte.ts';
	import NodePanel from '#lib/callflows/NodePanel.svelte';
	import { loadPrompts, makeNames, promptText, type Prompt } from '#lib/callflows/names.ts';
	import { sentence } from '#lib/callflows/sentence.ts';
	import { changes } from '#lib/callflows/story.ts';
	import StoryView from '#lib/callflows/story/StoryView.svelte';
	import { listDestinations, type DestinationOption } from '#lib/api/trunks.ts';
	import { i18n } from '#lib/i18n/i18n.svelte.ts';
	import SecretsSheet from '#lib/callflows/SecretsSheet.svelte';
	import TestSheet from '#lib/callflows/TestSheet.svelte';
	import VersionsSheet from '#lib/callflows/VersionsSheet.svelte';
	import { CATEGORY_KEY, textOf, typeName } from '#lib/callflows/labels.ts';
	import {
		addNode,
		CATEGORIES,
		exportName,
		exportText,
		parseImport,
		placeFor,
		removeNode
	} from '#lib/callflows/model.ts';
	import {
		missing,
		refusal,
		refusedChange,
		restrictedIn,
		stepReason,
		typeReason,
		type Restricted
	} from '#lib/callflows/restricted.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuGroup from '#lib/ui/MenuGroup.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import States from '#lib/ui/States.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';
	import { announce } from '#lib/ui/announce.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	const allowed = can('callflow.view');
	const canEdit = canWrite('callflow.edit');
	const id = $derived(page.params.id ?? '');

	let flow = $state.raw<CallFlowDetail | null>(null);
	const restricted = $derived<Restricted>(
		canEdit
			? { texts: flow?.sms_permission_required_in, recordings: flow?.recording_permission_required_in }
			: {}
	);
	const editor = new FlowEditor(() => restricted);
	const unsavable = $derived(refusedChange(restricted, editor.saved, editor.doc));
	const selectedNode = $derived(editor.doc.nodes.find((node) => node.id === editor.selected));
	const publishReason = $derived(
		refusal(
			restricted,
			editor.doc.nodes.find((node) => restrictedIn(restricted, node)),
			true
		)
	);
	const blockedReason = $derived(missing(flow ?? {}));
	let catalogue = $state.raw<Catalogue | null>(null);
	let findings = $state.raw<Finding[]>([]);
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	let departments = $state.raw<Department[]>([]);
	let extensions = $state.raw<{ value: string; label: string }[]>([]);
	let schedules = $state.raw<{ value: string; label: string }[]>([]);
	let scheduleList = $state.raw<{ id: string; department_id: string; department_hours: boolean }[]>([]);
	/** The office hours a new step checks: the department's main hours, else its only ones (#1014) */
	const defaultSchedule = $derived(flow ? departmentHours(scheduleList, flow.department_id) : '');
	let view = $state<'story' | 'map'>('story');
	let prompts = $state.raw<Prompt[]>([]);
	let destinations = $state.raw<DestinationOption[]>([]);
	let destinationsFailed = $state(false);
	let publishedDoc = $state.raw<FlowDocument | null>(null);
	let stepAt = $state('');
	let status = $state('');
	let tone = $state<'ok' | 'error'>('ok');
	let saving = $state(false);
	let lastRun = $state.raw<Run | null>(null);
	let canvas = $state<ReturnType<typeof Canvas> | null>(null);
	let sheet = $state<'' | 'test' | 'versions' | 'secrets' | 'document' | 'details'>('');
	let publishing = $state(false);
	let note = $state('');
	let importInput = $state<HTMLInputElement | null>(null);

	$effect(() => {
		if (flow) setPageTitle(flow.name);
	});

	async function load() {
		try {
			const [f, cat] = await Promise.all([
				getFlow(id),
				catalogue ? Promise.resolve(catalogue) : getCatalogue()
			]);
			flow = f;
			catalogue = cat;
			editor.load(f.draft);
			findings = f.findings;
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
				(d) => (departments = d),
				() => (departments = [])
			);
		if (can('extension.view'))
			allExtensions({}, ctrl.signal).then(
				(list) =>
					(extensions = list.map((x) => ({
						value: x.id,
						label: t('callflows.extension_option', { number: x.number, name: x.name })
					}))),
				() => (extensions = [])
			);
		if (can('prompt.view'))
			loadPrompts(i18n.lang || 'en', ctrl.signal).then(
				(list) => (prompts = list),
				() => (prompts = [])
			);
		listDestinations({}, ctrl.signal).then(
			(list) => {
				if (ctrl.signal.aborted) return;
				destinations = list;
				destinationsFailed = false;
			},
			() => {
				if (ctrl.signal.aborted) return;
				destinationsFailed = true;
				destinations = [];
			}
		);
		if (can('officehours.view'))
			allSchedules(ctrl.signal).then(
				(list) => {
					scheduleList = list;
					schedules = list.map((s) => ({ value: s.id, label: s.name }));
				},
				() => (schedules = [])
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
		const doc = editor.doc;
		if (!flow || !editor.dirty) return;
		clearTimeout(checkTimer);
		const gen = ++checkGen;
		const flowId = flow.id;
		checkTimer = setTimeout(() => {
			checkDocument(doc, { flowId }).then(
				(fs) => {
					if (gen === checkGen) findings = fs;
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

	const errors = $derived(findings.filter((f) => f.severity === 'error'));
	const names = $derived(makeNames({ prompts, destinations, schedules, extensions }));
	const promptOptions = $derived(prompts.map((p) => ({ value: p.key, label: promptText(p) })));
	const queueOptions = $derived(
		destinations
			.filter((d) => d.kind === 'queue')
			.map((d) => ({ value: d.id, label: d.name ? `${d.name} (${d.number})` : d.number }))
	);
	const flowOptions = $derived(
		destinations
			.filter((d) => d.kind === 'call_flow' && d.id !== flow?.id && d.department_id === flow?.department_id)
			.map((d) => ({ value: d.id, label: d.name ? `${d.name} (${d.number})` : d.number }))
	);
	const wholeFindings = $derived(findings.filter((f) => !f.node_id));
	const unpublished = $derived(publishedDoc ? changes(publishedDoc, editor.doc) : []);
	/** The saved draft is the published version: there is nothing to publish (#1018) */
	const nothingToPublish = $derived(
		!editor.dirty && !!flow && flow.published_version > 0 && !!publishedDoc && unpublished.length === 0
	);
	const fallbackText = $derived.by(() => {
		const fb = editor.doc.fallback;
		if (!fb) return t('callflows.fallback_none');
		return t('callflows.story.transfer', {
			name: names.destination(fb.kind, fb.id) ?? `${fb.kind} ${fb.id}`
		});
	});
	const CHANGE_KEY = {
		added: 'callflows.story.change.added',
		removed: 'callflows.story.change.removed',
		changed: 'callflows.story.change.changed',
		moved: 'callflows.story.change.moved',
		settings: 'callflows.story.change.settings'
	} as const;

	async function tryIt() {
		if (editor.dirty && !(await save())) return;
		sheet = 'test';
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
		if (!flow || (editor.dirty && !(await save()))) return;
		try {
			await callMe(flow.id);
			say(t('callflows.call_me_ringing'));
		} catch (err) {
			say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
		}
	}

	// The real calls of the last days at each step and way (#954)
	let figureDays = $state<0 | 7 | 30>(0);
	let figures = $state.raw<Figures | null>(null);
	const figuresOf = $derived(flow?.id ?? '');
	$effect(() => {
		const days = figureDays;
		const id = figuresOf;
		figures = null;
		if (!days || !id) return;
		const ctl = new AbortController();
		getFigures(id, days, ctl.signal)
			.then((f) => (figures = f))
			.catch((err: unknown) => {
				if (!ctl.signal.aborted)
					say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
			});
		return () => ctl.abort();
	});
	const errorCount = (fs: readonly Finding[]) => fs.filter((f) => f.severity === 'error').length;
	const nodeName = (nodeId: string) => {
		const n = editor.doc.nodes.find((x) => x.id === nodeId);
		return n ? n.label || sentence(n, names, t) : nodeId;
	};

	function say(message: string, ok = true) {
		tone = ok ? 'ok' : 'error';
		status = message;
	}

	async function save(): Promise<boolean> {
		if (!flow || unsavable) return false;
		saving = true;
		// A change made while the save is under way stays unsaved
		const sent = editor.doc;
		try {
			const detail = await saveDraft(flow.id, sent, flow.draft_updated_at);
			flow = detail;
			findings = detail.findings;
			editor.markSaved(sent);
			say(
				detail.findings.some((f) => f.severity === 'error')
					? tn(
							'callflows.saved_with_problems_one',
							'callflows.saved_with_problems_other',
							errorCount(detail.findings),
							{
								count: formatNumber(errorCount(detail.findings))
							}
						)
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
		if (editor.dirty && !(await save())) return;
		try {
			const version = await publishFlow(flow.id, note.trim(), flow.draft_updated_at);
			publishing = false;
			note = '';
			flow = await getFlow(flow.id);
			findings = flow.findings;
			void loadPublished(flow);
			say(t('callflows.published_done', { version: formatNumber(version) }));
			toast.success(t('callflows.published_done', { version: formatNumber(version) }));
		} catch (err) {
			publishing = false;
			say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
		}
	}

	function add(type: string) {
		const comp = catalogue?.components.find((c) => c.type === type);
		if (!comp) return;
		const { doc, id: newId } = addNode(editor.doc, comp, placeFor(editor.doc, editor.selected));
		editor.apply(doc);
		editor.selected = newId;
		announce(t('callflows.added_node', { name: typeName(type) }));
		canvas?.show(newId);
	}

	async function removeNodeAsk(nodeId: string) {
		const n = editor.doc.nodes.find((x) => x.id === nodeId);
		if (!n || n.type === 'start') return;
		if (
			!(await confirm({
				title: t('callflows.delete_node_title', { name: nodeName(nodeId) }),
				message: t('callflows.delete_node_message'),
				confirmLabel: t('callflows.delete_node_confirm'),
				danger: true
			}))
		)
			return;
		editor.apply(removeNode(editor.doc, nodeId));
		editor.selected = null;
		announce(t('callflows.deleted_node', { name: n.label || typeName(n.type) }));
	}

	function select(nodeId: string) {
		editor.selected = nodeId;
		if (view === 'map') canvas?.show(nodeId);
	}

	function openPanel(nodeId: string) {
		editor.selected = nodeId;
		requestAnimationFrame(() =>
			document.querySelector<HTMLInputElement>('.node-label input, input.node-label')?.focus()
		);
	}

	function exportFile() {
		if (!flow) return;
		const blob = new Blob([exportText(editor.doc)], { type: 'application/json' });
		const url = URL.createObjectURL(blob);
		const a = document.createElement('a');
		a.href = url;
		a.download = exportName(flow.number, flow.name);
		a.click();
		setTimeout(() => URL.revokeObjectURL(url), 1000);
		say(t('callflows.exported_done'));
	}

	async function importFile(file: File | undefined) {
		if (!file || !flow) return;
		if (file.size > 512 * 1024) {
			say(t('callflows.import_too_large'), false);
			return;
		}
		const doc = parseImport(await file.text());
		if (!doc) {
			say(t('callflows.import_invalid'), false);
			return;
		}
		const refused = refusedChange(restricted, editor.saved, doc as FlowDocument);
		if (refused) {
			say(refusal(restricted, refused), false);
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
			findings = await checkDocument(doc, { flowId: flow.id });
		} catch (err) {
			say(err instanceof ApiError ? err.message : t('callflows.import_invalid'), false);
			return;
		}
		editor.apply(doc as FlowDocument);
		editor.selected = null;
		say(t('callflows.imported_done'));
	}

	async function removeFlow() {
		if (!flow) return;
		if (
			!(await confirm({
				title: t('callflows.delete_title', { name: flow.name }),
				message: t('callflows.delete_message', { number: flow.number }),
				confirmLabel: t('callflows.delete_confirm'),
				danger: true
			}))
		)
			return;
		// A check still waiting would ask about a flow that is gone
		cancelCheck();
		try {
			await deleteFlow(flow.id);
			editor.markSaved(editor.doc);
			toast.success(t('callflows.deleted_done', { name: flow.name }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			await goto(link('/admin/incoming-calls/call-flows'));
		} catch (err) {
			say(err instanceof ApiError ? err.message : t('callflows.action_failed'), false);
			checkSoon();
		}
	}

	// Unsaved changes: the page never loads again by itself
	$effect(() => {
		if (editor.dirty) return keepPage();
	});

	beforeNavigate((nav) => {
		if (!editor.dirty || nav.type === 'leave') return;
		nav.cancel();
		void confirm({
			title: t('callflows.leave_title'),
			message: t('callflows.leave_message'),
			confirmLabel: t('callflows.leave_confirm'),
			danger: true
		}).then((ok) => {
			if (ok && nav.to) {
				editor.markSaved(editor.doc);
				// eslint-disable-next-line svelte/no-navigation-without-resolve
				void goto(nav.to.url);
			}
		});
	});

	$effect(() => {
		const warn = (e: BeforeUnloadEvent) => {
			if (editor.dirty) e.preventDefault();
		};
		window.addEventListener('beforeunload', warn);
		return () => window.removeEventListener('beforeunload', warn);
	});

	const statusLine = $derived(
		flow
			? [
					t('callflows.number_is', { number: flow.number }),
					flow.published_version
						? t('callflows.runs_version', { version: formatNumber(flow.published_version) })
						: t('callflows.runs_nothing'),
					editor.dirty ? t('callflows.unsaved') : ''
				].filter(Boolean)
			: []
	);

	const tabs = $derived([
		{ id: 'story', label: t('callflows.story.view_story') },
		{ id: 'map', label: t('callflows.story.view_map') }
	]);
</script>

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page">
		<h1>{t('callflows.not_found_title')}</h1>
		<p>{t('callflows.not_found')}</p>
		<Button href={link('/admin/incoming-calls/call-flows')}>{t('callflows.back_to_list')}</Button>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !flow}
	<div class="page"><States kind="loading" message={t('callflows.loading_one')} /></div>
{:else}
	<div class="page page-wide designer-page">
		<div class="page-head">
			<h1>{flow.name}</h1>
			<div class="page-actions">
				{#if canEdit}
					<Button
						variant={editor.dirty ? 'primary' : 'secondary'}
						class="save-draft"
						icon={ICONS.save}
						busy={saving}
						disabled={!editor.dirty || !!unsavable}
						onclick={() => void save()}>{t('callflows.save_draft')}</Button
					>
					<!-- One filled action: saving while there are changes, else publishing; none with nothing to publish -->
					<Button
						class="publish"
						icon="publish"
						variant={editor.dirty || nothingToPublish || publishReason ? 'secondary' : 'primary'}
						disabled={nothingToPublish || !!publishReason}
						aria-describedby={publishReason ? 'publish-reason' : undefined}
						onclick={() => (publishing = true)}>{t('callflows.publish')}</Button
					>
					<Button class="test-run" icon={ICONS.start} onclick={() => void tryIt()}
						>{t('callflows.story.try')}</Button
					>
				{/if}
				<MenuButton label={t('callflows.more')} class="more-menu">
					{#if canEdit}
						<MenuItem icon="call" onselect={() => void ringMe()}>{t('callflows.call_me')}</MenuItem>
					{/if}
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
					{#if canEdit}
						<MenuGroup label={t('callflows.danger_group')}>
							<MenuItem icon={ICONS.delete} danger onselect={() => void removeFlow()}
								>{t('callflows.delete')}</MenuItem
							>
						</MenuGroup>
					{/if}
				</MenuButton>
			</div>
			<p class="page-description">
				{#if flow.description}<span class="flow-about">{flow.description}</span>{/if}
				{statusLine.join(' ')}
			</p>
		</div>
		{#if unsavable}<p role="alert">{refusal(restricted, unsavable)}</p>{/if}
		{#if publishReason}<p id="publish-reason">{publishReason}</p>{/if}
		{#if destinationsFailed}<p role="alert">{t('callrules.dest_load_failed')}</p>{/if}
		<div class="designer-tools">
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

			<Tabs
				{tabs}
				value={view}
				label={t('callflows.view_label')}
				onchange={(v) => (view = v as 'story' | 'map')}
			/>
			{#if canEdit}
				<Button
					size="sm"
					variant="ghost"
					icon="undo"
					disabled={!editor.canUndo}
					title={editor.undoBlocked ? blockedReason : undefined}
					onclick={() => editor.undo()}>{t('callflows.undo')}</Button
				>
				<Button
					size="sm"
					variant="ghost"
					disabled={!editor.canRedo}
					title={editor.redoBlocked ? blockedReason : undefined}
					onclick={() => editor.redo()}>{t('callflows.redo')}</Button
				>
			{/if}
			{#if view === 'story' && flow.published_version > 0}
				<Select
					small
					width="medium"
					class="figure-days"
					aria-label={t('callflows.figures_label')}
					options={[
						{ value: 0, label: t('callflows.figures_off') },
						{ value: 7, label: t('callflows.figures_7') },
						{ value: 30, label: t('callflows.figures_30') }
					]}
					bind:value={figureDays}
				/>
			{/if}
			{#if view === 'map' && canEdit && catalogue}
				<MenuButton label={t('callflows.add_component')} icon={ICONS.add} class="add-component">
					{#each CATEGORIES as cat (cat)}
						{@const comps = catalogue.components.filter((c) => c.category === cat && c.type !== 'start')}
						{#if comps.length}
							<MenuGroup label={textOf(CATEGORY_KEY, cat)}>
								{#each comps as c (c.type)}
									{@const blocked = typeReason(restricted, c.type)}
									<MenuItem disabled={!!blocked} onselect={() => add(c.type)}
										>{blocked || typeName(c.type)}</MenuItem
									>
								{/each}
							</MenuGroup>
						{/if}
					{/each}
				</MenuButton>
			{/if}
			<div class="designer-status" aria-live="polite"><FormStatus message={status} {tone} /></div>
		</div>

		{#if unpublished.length}
			<Disclosure
				title={t('callflows.story.unpublished', { count: formatNumber(unpublished.length) })}
				level={2}
			>
				<ul class="changes">
					{#each unpublished as c, i (i)}
						<li>
							{c.node
								? t(CHANGE_KEY[c.kind], { step: c.node.label || sentence(c.node, names, t) })
								: t(CHANGE_KEY.settings)}
						</li>
					{/each}
				</ul>
			</Disclosure>
		{/if}

		{#if wholeFindings.length}
			<ul class="whole-problems">
				{#each wholeFindings as f, i (i)}
					<li class={f.severity}>
						<span class={['mark', f.severity]} aria-hidden="true">{f.severity === 'error' ? '!' : '?'}</span>
						{f.message}
					</li>
				{/each}
			</ul>
		{/if}

		{#if lastRun}
			<p class="run-line">
				<span>{t('callflows.run_shown', { count: formatNumber(lastRun.path.length) })}</span>
				<Button
					size="sm"
					variant="link"
					onclick={() => {
						lastRun = null;
						stepAt = '';
					}}>{t('callflows.run_clear')}</Button
				>
			</p>
		{/if}

		{#if view === 'story'}
			<StoryView
				{editor}
				{restricted}
				{catalogue}
				{findings}
				{names}
				{extensions}
				{schedules}
				{promptOptions}
				queues={queueOptions}
				flows={flowOptions}
				departmentId={flow.department_id}
				{defaultSchedule}
				flowId={flow.id}
				readonly={!canEdit}
				path={lastRun?.path ?? []}
				current={stepAt}
				{figures}
			/>
			<section class="fallback" aria-labelledby="fallback-title">
				<h2 id="fallback-title">{t('callflows.story.fallback')}</h2>
				<p>
					{fallbackText}
					<Button size="sm" variant="link" aria-haspopup="dialog" onclick={() => (sheet = 'document')}
						>{t('callflows.story.change_fallback')}</Button
					>
				</p>
			</section>
		{:else}
			<div class="page-cols">
				<div class="designer-main">
					<Canvas
						bind:this={canvas}
						{editor}
						{catalogue}
						{findings}
						path={lastRun?.path ?? []}
						readonly={!canEdit}
						onopen={openPanel}
						ondelete={(nodeId) => void removeNodeAsk(nodeId)}
						describedby="canvas-keys"
					/>
					<p id="canvas-keys" class="canvas-keys">{t('callflows.canvas_keys')}</p>
					{#if findings.some((f) => f.node_id)}
						<ul class="problem-list">
							{#each findings.filter((f) => f.node_id) as f, i (i)}
								<li class={f.severity}>
									<span class={['mark', f.severity]} aria-hidden="true"
										>{f.severity === 'error' ? '!' : '?'}</span
									>
									<Button size="sm" variant="link" onclick={() => select(f.node_id)}
										>{nodeName(f.node_id)}</Button
									>
									<span>{f.message}</span>
								</li>
							{/each}
						</ul>
					{/if}
					<Disclosure title={t('callflows.keys_title')} level={2}>
						<ul class="key-help">
							<li>{t('callflows.keys_tab')}</li>
							<li>{t('callflows.keys_arrows')}</li>
							<li>{t('callflows.keys_move')}</li>
							<li>{t('callflows.keys_enter')}</li>
							<li>{t('callflows.keys_delete')}</li>
							<li>{t('callflows.keys_undo')}</li>
							<li>{t('callflows.keys_connect')}</li>
							<li>{t('callflows.keys_mouse')}</li>
						</ul>
					</Disclosure>
				</div>
				<aside class="page-side">
					<NodePanel
						{editor}
						reason={selectedNode ? stepReason(restricted, editor.doc, selectedNode) : ''}
						{catalogue}
						{findings}
						{extensions}
						{schedules}
						queues={queueOptions}
						flows={flowOptions}
						{promptOptions}
						departmentId={flow.department_id}
						readonly={!canEdit}
						ondelete={(nodeId) => void removeNodeAsk(nodeId)}
						headingId="panel-title"
					/>
				</aside>
			</div>
		{/if}
	</div>

	{#if publishing}
		<Dialog title={t('callflows.publish_title')} onclose={() => (publishing = false)}>
			<p>
				{errors.length
					? tn('callflows.publish_blocked_one', 'callflows.publish_blocked_other', errors.length, {
							count: formatNumber(errors.length)
						})
					: t('callflows.publish_message')}
			</p>
			{#if !errors.length}
				<Field label={t('callflows.note')} hint={t('callflows.note_hint')}>
					{#snippet children(f)}<Input {...f} data-autofocus maxlength={200} bind:value={note} />{/snippet}
				</Field>
			{/if}
			{#snippet footer()}
				<Button onclick={() => (publishing = false)}>{t('common.cancel')}</Button>
				{#if !errors.length}
					<Button variant="primary" onclick={() => void publish()}>{t('callflows.publish_confirm')}</Button>
				{/if}
			{/snippet}
		</Dialog>
	{/if}
	{#if sheet === 'test'}
		<TestSheet
			flowId={flow.id}
			doc={editor.saved}
			published={flow.published_version > 0}
			dirty={editor.dirty}
			{names}
			onstep={(nodeId) => {
				stepAt = nodeId;
				if (view === 'map' && nodeId) canvas?.show(nodeId);
			}}
			onclose={() => (sheet = '')}
			onrun={(r) => {
				lastRun = r;
				announce(t('callflows.run_done', { count: formatNumber(r.path.length) }));
			}}
		/>
	{:else if sheet === 'versions'}
		<VersionsSheet
			flowId={flow.id}
			current={flow.published_version}
			dirty={editor.dirty}
			{canEdit}
			onclose={() => (sheet = '')}
			onrestored={(d) => {
				flow = d;
				editor.load(d.draft);
				findings = d.findings;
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
					(fs) => (findings = fs),
					() => {}
				)}
		/>
	{:else if sheet === 'document'}
		<DocumentSheet
			doc={editor.doc}
			{catalogue}
			departmentId={flow.department_id}
			readonly={!canEdit}
			onclose={() => (sheet = '')}
			onapply={(d) => editor.apply(d)}
		/>
	{:else if sheet === 'details'}
		<DetailsSheet
			{flow}
			{departments}
			onclose={() => (sheet = '')}
			onsaved={(d) => {
				if (flow) flow = { ...d, draft: flow.draft };
			}}
		/>
	{/if}
{/if}

<style>
	.flow-about {
		display: block;
	}
	.designer-status {
		flex: 1 1 16rem;
	}
	.designer-tools {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
		margin-block-end: var(--space-4);
	}
	.designer-main {
		min-inline-size: 0;
	}
	.canvas-keys {
		color: var(--np-ink-2);
		font-size: var(--text-sm);
		margin: var(--space-2) 0 0;
	}
	.run-line {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: baseline;
		margin: 0 0 var(--space-3);
		color: var(--np-ink-2);
	}
	.changes {
		margin: 0;
		padding-inline-start: var(--space-5);
	}
	.whole-problems,
	.problem-list {
		list-style: none;
		margin: var(--space-3) 0;
		padding: 0;
		display: grid;
		gap: var(--space-1);
	}
	.whole-problems li,
	.problem-list li {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: baseline;
	}
	.mark {
		flex: none;
		display: inline-grid;
		place-items: center;
		inline-size: 1.125rem;
		block-size: 1.125rem;
		border-radius: var(--np-radius-round);
		color: var(--np-inverse);
		font-size: 0.75rem;
		font-weight: 700;
	}
	.mark.error {
		background: var(--np-red);
	}
	.mark.warning {
		background: var(--np-amber);
	}
	.fallback {
		margin-block-start: var(--space-6);
	}
	.fallback h2 {
		font-size: var(--text-md);
		margin: 0 0 var(--space-1);
	}
	.fallback p {
		margin: 0;
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: baseline;
	}
	.key-help {
		margin: 0;
		padding-inline-start: var(--space-5);
		max-inline-size: var(--np-reading-w);
	}
</style>
