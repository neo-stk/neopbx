<!--
  One line to a provider (/admin/lines/providers/<id>, trunk.view): its
  state at the top in the console's words (GET /api/trunks/{id}/status,
  package lines) with Test connection (POST /api/trunks/{id}/test, which
  says what failed in plain words), then one form for the connection, the
  numbers and caller ID, the limits and the calls it carries, with one
  Save (PATCH /api/trunks/{id}, only what changed). The numbers on it,
  the departments that may use it and what happened to it lately (GET
  /api/trunks/{id}/history) follow, and for trunk.edit what the places of
  the called number carried on its last calls (GET
  /api/trunks/{id}/called-places), where a line made by hand also picks
  the place it reads. Under the calls for unknown numbers one switch lets
  them take faxes too (PUT/DELETE /api/fax/detection/lines/{id},
  number.edit in every department of the line), into the own box of the
  line's first department unless another is chosen. On and off is the switch in the head;
  Delete is at the end. Changes need trunk.edit from a system role; the
  state follows the live events (trunk.state, trunk.calls, pbx.link).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { beforeNavigate, goto } from '$app/navigation';
	import { keepPage } from '#lib/state/keep-page.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		deleteTrunk,
		getProvider,
		getTrunk,
		getTrunkStatus,
		listCalledPlaces,
		listDIDs,
		listTrunkHistory,
		testTrunk,
		updateTrunk,
		type DID,
		type Destination,
		type Provider,
		type Trunk,
		type TrunkCalledPlace,
		type TrunkEvent,
		type TrunkFields,
		type TrunkStatus
	} from '#lib/api/trunks.ts';
	import { getNetworkSettings } from '#lib/api/settings.ts';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import {
		allBoxes,
		listLineDetection,
		removeLineDetection,
		setLineDetection,
		type DIDFax
	} from '#lib/api/fax.ts';
	import FaxSwitch from '#lib/fax/FaxSwitch.svelte';
	import { lineBox, lineNote, type Line } from '#lib/fax/listen.ts';
	import { formatNumber, formatPhone } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { natProblemText } from '#lib/home/home.ts';
	import { changesState, historyKey, lineWords, sinceKey, sinceKind, testWords } from '#lib/lines/lines.ts';
	import { link } from '#lib/nav.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import {
		CALLER_ID_KEY,
		CALLER_ID_MODES,
		GENERIC,
		TRANSPORTS,
		fieldLabelKey,
		toE164
	} from '#lib/trunks/trunks.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Input from '#lib/ui/Input.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import type { Column } from '#lib/ui/table.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { saveOnTop } from '#lib/util/edits.ts';
	import TrunkDepartmentsSheet from './TrunkDepartmentsSheet.svelte';

	const allowed = can('trunk.view');
	const canEdit = canWrite('trunk.edit');
	const id = $derived(page.params.id ?? '');

	let trunk = $state.raw<Trunk | null>(null);
	/** The copy the form was filled from */
	let base: Trunk | null = null;
	let status = $state.raw<TrunkStatus | null>(null);
	let template = $state.raw<Provider | null>(null);
	let departments = $state.raw<Department[]>([]);
	let dids = $state.raw<DID[]>([]);
	let didTotal = $state(0);
	let history = $state.raw<TrunkEvent[]>([]);
	let places = $state.raw<TrunkCalledPlace[]>([]);
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	/** SIP over IPv6 is on, so the line can reach its provider over it */
	let ipv6On = $state(false);
	/** The box the line's calls for unknown numbers take faxes into, null when they take none */
	let fax = $state.raw<DIDFax | null>(null);
	let faxNote = $state.raw<Line | null>(null);
	let faxLoaded = $state(false);

	const generic = $derived(trunk?.template_id === GENERIC);
	const variant = $derived(template?.variants.find((v) => v.id === trunk?.variant) ?? template?.variants[0]);
	const fieldOf = (fid: string) => variant?.fields.find((f) => f.id === fid);

	interface Values {
		name: string;
		transport: string;
		login: string;
		auth_login: string;
		domain: string;
		host: string;
		proxy: string;
		bulk_registration: boolean;
		/** ipv4 or ipv6 towards the provider's name, '' for the server's choice (#2657) */
		ip_version: string;
		g_host: string;
		g_port: string;
		g_username: string;
		g_from_domain: string;
		g_from_user: string;
		/** Which header carries the number shown (pai, ppi, from) */
		g_caller_id_mode: string;
		/** The host every request goes through (#393): '' for none */
		g_proxy: string;
		g_proxy_port: string;
		/** The second server (#213): '' for none */
		g_second_host: string;
		g_second_port: string;
		g_second_register: string;
		g_bulk_registration: boolean;
		password: string;
		main_number: string;
		call_limit: string;
		inbound: boolean;
		outbound: boolean;
		foreign_numbers: boolean;
		/** Sends the caller's place with emergency calls; a line over UDP cannot */
		emergency_location: boolean;
		default_destination: Destination | null;
		/** Where a line made by hand reads the called number: '' (request, then P-Called-Party-ID or To), to, called_party */
		called_from: string;
	}

	/** The place a line made by hand reads, as the form's choice */
	function calledFrom(g: Trunk['settings']): string {
		if (g.inbound_source === 'to') return 'to';
		if (g.inbound_source === 'header' && g.inbound_header.toLowerCase() === 'p-called-party-id')
			return 'called_party';
		return '';
	}

	function valuesOf(tr: Trunk): Values {
		return {
			name: tr.name,
			transport: tr.transport,
			login: tr.inputs.login,
			auth_login: tr.inputs.auth_login,
			domain: tr.inputs.domain,
			host: tr.inputs.host,
			proxy: tr.inputs.proxy,
			bulk_registration: !!tr.inputs.bulk_registration,
			ip_version: (tr.template_id === GENERIC ? tr.settings.ip_version : tr.inputs.ip_version) ?? '',
			g_host: tr.settings.host,
			g_port: tr.settings.port ? String(tr.settings.port) : '',
			g_username: tr.settings.username,
			g_from_domain: tr.settings.from_domain ?? '',
			g_from_user: tr.settings.from_user ?? '',
			g_caller_id_mode: tr.settings.caller_id_mode || 'pai',
			g_proxy: tr.settings.outbound_proxy ?? '',
			g_proxy_port: tr.settings.outbound_proxy_port ? String(tr.settings.outbound_proxy_port) : '',
			g_second_host: tr.settings.second_server?.host ?? '',
			g_second_port: tr.settings.second_server?.port ? String(tr.settings.second_server.port) : '',
			g_second_register: tr.settings.second_server?.register || 'on_failure',
			g_bulk_registration: tr.settings.bulk_registration,
			password: '',
			main_number: tr.main_number ? formatPhone(tr.main_number) : '',
			call_limit: tr.call_limit ? String(tr.call_limit) : '',
			inbound: tr.inbound,
			outbound: tr.outbound,
			foreign_numbers: tr.foreign_numbers,
			emergency_location: tr.emergency_location,
			default_destination: tr.default_destination,
			called_from: tr.settings ? calledFrom(tr.settings) : ''
		};
	}

	const form = createForm<Values>({
		initial: valuesOf({
			name: '',
			transport: '',
			inputs: { login: '', auth_login: '', domain: '', host: '', proxy: '' },
			settings: {
				host: '',
				port: 0,
				username: '',
				inbound_source: '',
				inbound_header: '',
				bulk_registration: false,
				second_server: null
			},
			main_number: '',
			call_limit: 0,
			inbound: true,
			outbound: true,
			foreign_numbers: false,
			emergency_location: false,
			default_destination: null
		} as unknown as Trunk),
		validate: (v) => {
			const limit = Number(v.call_limit || 0);
			return {
				name: v.name.trim() ? undefined : t('trunks.name_required'),
				main_number: v.main_number.trim() && !toE164(v.main_number) ? t('trunks.number_invalid') : undefined,
				call_limit:
					Number.isInteger(limit) && limit >= 0 && limit <= 10000 ? undefined : t('trunks.limit_invalid'),
				g_port:
					generic && v.g_port && !(Number(v.g_port) > 0 && Number(v.g_port) < 65536)
						? t('trunks.port_invalid')
						: undefined,
				g_proxy_port:
					generic && v.g_proxy_port && !(Number(v.g_proxy_port) > 0 && Number(v.g_proxy_port) < 65536)
						? t('trunks.port_invalid')
						: undefined,
				g_second_port:
					generic && v.g_second_port && !(Number(v.g_second_port) > 0 && Number(v.g_second_port) < 65536)
						? t('trunks.port_invalid')
						: undefined
			};
		},
		submit: async (v) => {
			if (!base) return;
			const { id } = base;
			const result = await saveOnTop({
				record: base,
				mine: v,
				valuesOf,
				send: (mine, tr) => {
					const body = changesOn(tr, mine);
					return Object.keys(body).length ? updateTrunk(tr.id, body, tr.updated_at) : Promise.resolve(tr);
				},
				read: () => getTrunk(id)
			});
			if ('fresh' in result) {
				trunk = base = result.fresh;
				form.reset(valuesOf(base));
				form.values = result.values;
				throw new FormError(t('errors.changed_meanwhile'));
			}
			trunk = base = result.saved;
			toast.success(t('trunks.saved_done', { name: base.name }));
			void loadStatus();
			return valuesOf(base);
		},
		savedMessage: t('lines.saved')
	});

	/** What the form changed on a line; its settings and inputs go out whole, with what the line holds in the rest */
	function changesOn(tr: Trunk, v: Values): TrunkFields {
		const before = valuesOf(tr);
		const body: TrunkFields = {};
		if (v.name.trim() !== before.name) body.name = v.name.trim();
		if (v.transport !== before.transport) body.transport = v.transport;
		if (v.password) body.password = v.password;
		const main = v.main_number.trim() ? (toE164(v.main_number) ?? '') : '';
		if (main !== tr.main_number) body.main_number = main;
		if (Number(v.call_limit || 0) !== tr.call_limit) body.call_limit = Number(v.call_limit || 0);
		if (v.inbound !== before.inbound) body.inbound = v.inbound;
		if (v.outbound !== before.outbound) body.outbound = v.outbound;
		if (v.foreign_numbers !== before.foreign_numbers) body.foreign_numbers = v.foreign_numbers;
		const location = v.emergency_location && v.transport !== 'udp';
		if (location !== before.emergency_location) body.emergency_location = location;
		const dest = (d: Destination | null) => (d ? `${d.kind}:${d.id}` : '');
		if (dest(v.default_destination) !== dest(before.default_destination))
			body.default_destination = v.default_destination;
		if (generic) {
			if (
				v.g_host !== before.g_host ||
				v.g_port !== before.g_port ||
				v.g_username !== before.g_username ||
				v.g_from_domain !== before.g_from_domain ||
				v.g_from_user !== before.g_from_user ||
				v.g_caller_id_mode !== before.g_caller_id_mode ||
				v.g_proxy !== before.g_proxy ||
				v.g_proxy_port !== before.g_proxy_port ||
				v.called_from !== before.called_from ||
				v.g_second_host !== before.g_second_host ||
				v.g_second_port !== before.g_second_port ||
				v.g_second_register !== before.g_second_register ||
				v.g_bulk_registration !== before.g_bulk_registration ||
				v.ip_version !== before.ip_version
			) {
				const was = tr.settings.second_server;
				const second = v.g_second_host.trim()
					? {
							host: v.g_second_host.trim(),
							port: Number(v.g_second_port) || 0,
							outbound_proxy: was?.outbound_proxy ?? '',
							outbound_proxy_port: was?.outbound_proxy_port ?? 0,
							register: v.g_second_register
						}
					: null;
				const place =
					v.called_from === before.called_from
						? { inbound_source: tr.settings.inbound_source, inbound_header: tr.settings.inbound_header }
						: v.called_from === 'to'
							? { inbound_source: 'to', inbound_header: '' }
							: v.called_from === 'called_party'
								? { inbound_source: 'header', inbound_header: 'P-Called-Party-ID' }
								: { inbound_source: 'request_uri', inbound_header: '' };
				body.settings = {
					...tr.settings,
					host: v.g_host.trim(),
					port: Number(v.g_port) || 0,
					username: v.g_username.trim(),
					from_domain: v.g_from_domain.trim(),
					from_user: v.g_from_user.trim(),
					caller_id_mode:
						v.g_caller_id_mode === before.g_caller_id_mode ? tr.settings.caller_id_mode : v.g_caller_id_mode,
					outbound_proxy: v.g_proxy.trim(),
					outbound_proxy_port: v.g_proxy.trim() ? Number(v.g_proxy_port) || 0 : 0,
					second_server: second,
					bulk_registration: v.g_bulk_registration,
					ip_version: v.ip_version,
					...place
				};
			}
		} else {
			const inputs = { ...tr.inputs };
			let changed = false;
			for (const k of ['login', 'auth_login', 'domain', 'host', 'proxy'] as const) {
				if (v[k] !== before[k]) {
					inputs[k] = v[k].trim();
					changed = true;
				}
			}
			if (v.bulk_registration !== before.bulk_registration) {
				inputs.bulk_registration = v.bulk_registration;
				changed = true;
			}
			if (v.ip_version !== before.ip_version) {
				inputs.ip_version = v.ip_version;
				changed = true;
			}
			if (changed) body.inputs = inputs;
		}
		return body;
	}

	let generation = 0;
	async function load() {
		const gen = ++generation;
		try {
			const tr = await getTrunk(id);
			if (gen !== generation) return;
			trunk = base = tr;
			form.reset(valuesOf(tr));
			loadError = null;
			notFound = false;
			void loadStatus();
			void loadNumbers();
			void loadHistory();
			void loadPlaces();
			void loadFax();
			void loadIPv6();
			if (tr.template_id !== GENERIC)
				getProvider(tr.template_id).then(
					(p) => gen === generation && (template = p),
					() => {}
				);
		} catch (err) {
			if (gen !== generation) return;
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('lines.load_failed');
		}
	}

	async function loadFax() {
		if (!can('number.view')) return;
		try {
			const l = (await listLineDetection()).find((x) => x.trunk_id === id);
			fax = l ? { box_id: l.box_id, box_name: l.box_name } : null;
			faxNote = lineNote(l);
			faxLoaded = true;
		} catch {
			faxLoaded = false;
		}
	}

	/** Turned on without a choice: the own box of the line's first department */
	async function faxOn(box?: string): Promise<DIDFax> {
		const tr = trunk;
		if (!tr) throw new Error(t('fax.action_failed'));
		const chosen =
			box ??
			lineBox(
				await allBoxes(),
				tr.departments.map((d) => d.department_id),
				departments.find((d) => d.is_default)?.id ?? ''
			);
		if (!chosen) throw new Error(t('fax.switch_no_box'));
		const l = await setLineDetection(tr.id, chosen);
		return { box_id: l.box_id, box_name: l.box_name };
	}

	async function loadIPv6() {
		if (!can('server.config')) return;
		try {
			ipv6On = (await getNetworkSettings()).sip_ipv6 !== 'off';
		} catch {
			ipv6On = false;
		}
	}

	async function loadStatus() {
		try {
			status = await getTrunkStatus(id);
		} catch {
			status = null;
		}
	}

	async function loadNumbers() {
		if (!can('number.view')) return;
		try {
			const p = await listDIDs({ trunk_id: id, limit: 10, offset: 0 });
			dids = p.items;
			didTotal = p.total;
		} catch {
			dids = [];
		}
	}

	const PLACE_KEY: Readonly<Record<string, string>> = {
		request_uri: 'lines.place_request',
		to: 'lines.place_to',
		called_party: 'lines.place_called_party',
		header: 'lines.place_header'
	};
	const placeColumns = $derived<Column<TrunkCalledPlace>[]>([
		{ id: 'at', label: t('lines.col_at'), cell: placeAtCell },
		{ id: 'request', label: t('lines.place_request'), cell: placeRequestCell },
		{ id: 'to', label: t('lines.place_to'), cell: placeToCell },
		{ id: 'called_party', label: t('lines.place_called_party'), cell: placeCalledCell },
		{ id: 'used', label: t('lines.col_read_from'), cell: placeUsedCell, primary: true }
	]);

	async function loadPlaces() {
		if (!canEdit) return;
		try {
			places = await listCalledPlaces(id);
		} catch {
			places = [];
		}
	}

	async function loadHistory() {
		try {
			history = await listTrunkHistory(id);
		} catch {
			history = [];
		}
	}

	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => void load());
		const ctrl = new AbortController();
		if (can('department.view'))
			allDepartments(ctrl.signal).then(
				(list) => (departments = list),
				() => (departments = [])
			);
		const stop = onConsoleEvents((event) => {
			const about = (event.trunk as { id?: unknown } | undefined)?.id;
			if (event.type === 'trunk.calls' && about === id && status) {
				const calls = (event.trunk as { calls_up?: unknown }).calls_up;
				if (typeof calls === 'number') status = { ...status, calls_up: calls };
			} else if (changesState(event.type) && (event.type !== 'trunk.state' || about === id)) {
				untrack(() => {
					void loadStatus();
					if (event.type === 'trunk.state') void loadHistory();
				});
			}
		});
		return () => {
			ctrl.abort();
			stop();
		};
	});

	$effect(() => setPageTitle(trunk?.name ?? null));

	// Unsaved changes: the page never loads again by itself
	$effect(() => {
		if (form.dirty) return keepPage();
	});

	beforeNavigate((nav) => {
		if (form.dirty && !form.busy && !window.confirm(t('lines.leave_unsaved'))) nav.cancel();
	});

	let testing = $state(false);
	/* While a test runs the line says Testing, also before the live event comes */
	const words = $derived(lineWords(testing && status ? { state: 'testing', reason: '' } : status));

	/* ── Test connection ── */

	let testLine = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({
		message: '',
		tone: 'neutral'
	});

	async function runTest() {
		if (!trunk) return;
		testing = true;
		testLine = { message: t('lines.testing'), tone: 'neutral' };
		try {
			const res = await testTrunk(trunk.id);
			const w = testWords(res.result);
			const message = t(w.key, { host: res.host || t('lines.provider_address') });
			testLine = res.nat_problem
				? {
						message: `${message} ${t('lines.test_nat', {
							problem: natProblemText(res.nat_problem, {
								address: res.nat_address,
								external: res.external_address,
								network: res.nat_network,
								names: trunk.name
							})
						})}`,
						tone: 'error'
					}
				: { message, tone: w.tone };
			void loadStatus();
		} catch (err) {
			testLine = {
				message: err instanceof Error && err.message ? err.message : t('lines.test_failed'),
				// The line's last sign-in still waits for its answer: nothing failed
				tone: err instanceof ApiError && err.code === 'trunk_sign_in_under_way' ? 'neutral' : 'error'
			};
		} finally {
			testing = false;
		}
	}

	/* ── On, off, delete ── */

	let busy = $state('');
	let assigning = $state(false);

	async function setEnabled(enabled: boolean) {
		if (!trunk) return;
		if (!enabled) {
			const ok = await confirm({
				title: t('lines.off_title'),
				message: t('trunks.disable_confirm', { name: trunk.name }),
				confirmLabel: t('trunks.disable'),
				confirmIcon: ICONS.disable,
				danger: true
			});
			if (!ok) return;
		}
		busy = 'enable';
		try {
			trunk = await updateTrunk(trunk.id, { enabled });
			toast.success(t(enabled ? 'trunks.enabled_done' : 'trunks.disabled_done', { name: trunk.name }));
			testLine = { message: '', tone: 'neutral' };
			void loadStatus();
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('trunks.action_failed'));
		} finally {
			busy = '';
		}
	}

	async function remove() {
		if (!trunk) return;
		const ok = await confirm({
			title: t('lines.delete_title'),
			message: t('lines.delete_confirm', { name: trunk.name }),
			confirmLabel: t('lines.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		busy = 'delete';
		try {
			await deleteTrunk(trunk.id);
			toast.success(t('trunks.deleted_done', { name: trunk.name }));
			form.reset(form.values);
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/lines'));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('trunks.action_failed'));
		} finally {
			busy = '';
		}
	}

	const deptName = (did: string) => departments.find((d) => d.id === did)?.name ?? did;
	const transports = $derived(
		generic ? [...TRANSPORTS] : (variant?.transports ?? (trunk ? [trunk.transport] : []))
	);
	const address = $derived(
		status?.host ? `${status.host}${status.port ? `:${status.port}` : ''}` : (trunk?.settings.host ?? '')
	);
	const kindText = $derived(
		!trunk
			? ''
			: generic
				? t('lines.by_hand')
				: template
					? `${template.provider} ${template.product}`
					: trunk.template_id
	);
</script>

{#snippet placeAtCell(p: TrunkCalledPlace)}<Time value={p.at} />{/snippet}
{#snippet placeRequestCell(p: TrunkCalledPlace)}{p.request}{/snippet}
{#snippet placeToCell(p: TrunkCalledPlace)}{p.to}{/snippet}
{#snippet placeCalledCell(p: TrunkCalledPlace)}{p.called_party}{/snippet}
{#snippet placeUsedCell(p: TrunkCalledPlace)}{PLACE_KEY[p.used]
		? t(PLACE_KEY[p.used] ?? '', { header: p.header })
		: p.used}{/snippet}

{#snippet onSecond()}
	{#if status?.server === 'second'}
		{#if status.server_since}<span
				>{t('lines.on_second_since')}
				<Time value={status.server_since} relative={false} kind={sinceKind(status.server_since)} />.</span
			>{:else}<span>{t('lines.on_second')}</span>{/if}
	{/if}
{/snippet}

{#snippet bandText()}
	{#if !trunk || !status}
		{t('lines.state_loading')}
	{:else if status.state === 'up'}
		{#if words.reasonKey}<span>{t(words.reasonKey)}.</span>{/if}
		{#if status.since}<span
				>{t(sinceKey('lines.up_since', status.since_at_least))}
				<Time value={status.since} relative={false} kind={sinceKind(status.since)} />.</span
			>{/if}
		{@render onSecond()}
		<span>{tn('lines.calls_now_one', 'lines.calls_now_other', status.calls_up)}.</span>
	{:else if status.state === 'down'}
		{#if words.reasonKey}{t(words.reasonKey)}.{/if}
		{#if status.since}{t(sinceKey('lines.down_since', status.since_at_least))}
			<Time value={status.since} relative={false} kind={sinceKind(status.since)} />.{/if}
		{@render onSecond()}
		{#if status.reason === 'rejected'}{t('lines.down_rejected_hint')}{:else}{t('lines.down_hint')}{/if}
	{:else if status.state === 'off'}
		{t('lines.off_text')}
	{:else if status.state === 'no_engine'}
		{t(words.reasonKey || 'lines.reason_engine_off')}.
	{:else}
		{t('lines.waiting_text')}
	{/if}
{/snippet}

{#snippet field(fid: 'login' | 'auth_login' | 'domain' | 'host' | 'proxy')}
	{@const f0 = fieldOf(fid)}
	{#if f0}
		<div class="row">
			<label for="pr-{fid}">{t(fieldLabelKey(f0.label_key, fid))}</label>
			<Input
				id="pr-{fid}"
				autocomplete="off"
				readonly={!canEdit}
				class={fid === 'login' || fid === 'auth_login' ? 'mono' : 'mono'}
				bind:value={form.values[fid]}
			/>
		</div>
	{/if}
{/snippet}

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page page-reading">
		<div class="page-head"><h1>{t('lines.not_found_title')}</h1></div>
		<p>{t('trunks.not_found')}</p>
		<p><Button href={link('/admin/lines')} icon={ICONS.open}>{t('lines.back_to_list')}</Button></p>
	</div>
{:else if loadError}
	<div class="page page-reading"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !trunk}
	<div class="page page-reading"><States kind="loading" message={t('lines.loading_one')} /></div>
{:else}
	{@const tr = trunk}
	<div class="page page-reading line-page">
		<a class="back" href={link('/admin/lines')}>
			<span aria-hidden="true">←</span>
			{t('server.nav.entry_lines')}
		</a>
		<div class="head">
			<div class="head-copy">
				<h1>{tr.name}</h1>
				<p class="meta">
					{#if address}<span class="mono">{address}</span>{/if}
					<span>{kindText}</span>
				</p>
			</div>
			{#if canEdit}
				<Switch
					class="line-enabled"
					label={t('lines.enabled')}
					checked={tr.enabled}
					disabled={busy === 'enable'}
					onclick={(e: MouseEvent) => {
						// The switch shows the saved state until the server took the change
						e.preventDefault();
						void setEnabled(!tr.enabled);
					}}
				/>
			{/if}
		</div>

		<div
			class={[
				'band',
				words.tone === 'danger' && 'is-danger',
				words.tone === 'warning' && 'is-warn',
				(words.tone === 'neutral' || words.tone === 'waiting') && 'is-neutral'
			]}
			role="status"
		>
			<div class="band-copy">
				<span class="band-title"><Status tone={words.tone} label={t(words.key)} /></span>
				<p>{@render bandText()}</p>
				{#if status?.names_unanswered}<p>{t('lines.names_unanswered')}</p>{/if}
				{#if status?.from_user_hint}
					{@const asked = status.from_user_hint}
					<p>
						{t('lines.from_user_asked', { provider: asked.provider, value: asked.value })}
						{#if asked.caller_id_mode === 'pai' || asked.caller_id_mode === 'ppi'}
							{t('lines.from_user_asked_mode', { mode: t(CALLER_ID_KEY[asked.caller_id_mode]) })}
						{/if}
						{#if asked.portal}{t('lines.from_user_asked_portal')}{/if}
					</p>
				{/if}
				{#if testLine.message}
					<p class={['test-line', `is-${testLine.tone}`]}>{testLine.message}</p>
				{:else if canEdit && status?.registers && status.state !== 'off'}
					<p class="test-note">{t('lines.test_note_register')}</p>
				{/if}
			</div>
			{#if canEdit}
				<Button class="test-connection" size="sm" busy={testing} onclick={() => void runTest()}
					>{t('lines.test')}</Button
				>
			{/if}
		</div>

		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			<section class="section" aria-labelledby="line-connection-title">
				<h2 id="line-connection-title" class="section-title">{t('lines.section_connection')}</h2>
				<div class="rows">
					<div class="row">
						<label for="pr-name">{t('trunks.name')}</label>
						<div class="control">
							<Input
								id="pr-name"
								readonly={!canEdit}
								invalid={!!form.errors.name}
								describedby={form.errors.name ? 'err-name' : undefined}
								bind:value={form.values.name}
							/>
							{#if form.errors.name}<span class="err" id="err-name">{form.errors.name}</span>{/if}
						</div>
					</div>
					{#if generic}
						<div class="row">
							<label for="pr-g_host">{t('lines.server')}</label>
							<Input id="pr-g_host" class="mono" readonly={!canEdit} bind:value={form.values.g_host} />
						</div>
						<div class="row">
							<label for="pr-g_port">{t('lines.port_transport')}</label>
							<span class="inline">
								<Input
									id="pr-g_port"
									width="short"
									inputmode="numeric"
									readonly={!canEdit}
									placeholder="5060"
									invalid={!!form.errors.g_port}
									describedby={form.errors.g_port ? 'err-port' : undefined}
									bind:value={form.values.g_port}
								/>
								{#if form.errors.g_port}<span class="err" id="err-port">{form.errors.g_port}</span>{/if}
								<Select
									width="short"
									aria-label={t('trunks.transport')}
									disabled={!canEdit}
									options={transports.map((x) => ({ value: x, label: x.toUpperCase() }))}
									bind:value={form.values.transport}
								/>
							</span>
						</div>
						{#if canEdit}
							<div class="row">
								<label for="pr-g_username">{t('trunks.username')}</label>
								<Input
									id="pr-g_username"
									class="mono"
									autocomplete="off"
									bind:value={form.values.g_username}
								/>
							</div>
						{/if}
						<div class="row">
							<label for="pr-g_from_domain">{t('trunks.from_domain')}</label>
							<Input
								id="pr-g_from_domain"
								class="mono"
								autocomplete="off"
								readonly={!canEdit}
								bind:value={form.values.g_from_domain}
							/>
						</div>
						{#if canEdit}
							<div class="row">
								<label for="pr-g_from_user"
									>{t('trunks.from_user')}<span class="hint">{t('trunks.from_user_hint')}</span></label
								>
								<Input
									id="pr-g_from_user"
									class="mono"
									autocomplete="off"
									bind:value={form.values.g_from_user}
								/>
							</div>
						{/if}
						<div class="row">
							<label for="pr-g_caller_id_mode">{t('trunks.caller_id_mode')}</label>
							<Select
								id="pr-g_caller_id_mode"
								width="host"
								disabled={!canEdit}
								options={CALLER_ID_MODES.map((m) => ({ value: m, label: t(CALLER_ID_KEY[m]) }))}
								bind:value={form.values.g_caller_id_mode}
							/>
						</div>
						<div class="row">
							<label for="pr-g_proxy">{t('providers.fields.account_proxy')}</label>
							<span class="inline">
								<Input
									id="pr-g_proxy"
									class="mono"
									autocomplete="off"
									readonly={!canEdit}
									placeholder={t('lines.second_server_none')}
									bind:value={form.values.g_proxy}
								/>
								<Input
									width="short"
									inputmode="numeric"
									aria-label={t('lines.proxy_port')}
									readonly={!canEdit}
									placeholder="5060"
									invalid={!!form.errors.g_proxy_port}
									describedby={form.errors.g_proxy_port ? 'err-proxy-port' : undefined}
									bind:value={form.values.g_proxy_port}
								/>
								{#if form.errors.g_proxy_port}<span class="err" id="err-proxy-port"
										>{form.errors.g_proxy_port}</span
									>{/if}
							</span>
						</div>
						<div class="row">
							<label for="pr-g_second_host"
								>{t('lines.second_server')}<span class="hint">{t('lines.second_server_hint')}</span></label
							>
							<span class="inline">
								<Input
									id="pr-g_second_host"
									class="mono"
									readonly={!canEdit}
									placeholder={t('lines.second_server_none')}
									bind:value={form.values.g_second_host}
								/>
								<Input
									width="short"
									inputmode="numeric"
									aria-label={t('lines.second_server_port')}
									readonly={!canEdit}
									placeholder="5060"
									invalid={!!form.errors.g_second_port}
									describedby={form.errors.g_second_port ? 'err-second-port' : undefined}
									bind:value={form.values.g_second_port}
								/>
								{#if form.errors.g_second_port}<span class="err" id="err-second-port"
										>{form.errors.g_second_port}</span
									>{/if}
							</span>
						</div>
						{#if tr.settings.mode === 'register'}
							<div class="row">
								<span class="label">{t('trunks.numbers_title')}</span>
								<Checkbox
									label={t('trunks.bulk_registration')}
									hint={t('trunks.bulk_registration_hint')}
									disabled={!canEdit}
									bind:checked={form.values.g_bulk_registration}
								/>
							</div>
						{/if}
						{#if form.values.g_second_host.trim() && tr.settings.mode === 'register'}
							<div class="row">
								<label for="pr-g_second_register">{t('lines.second_register')}</label>
								<div class="control">
									<Select
										id="pr-g_second_register"
										disabled={!canEdit}
										options={[
											{ value: 'on_failure', label: t('lines.second_register_on_failure') },
											{ value: 'always', label: t('lines.second_register_always') }
										]}
										bind:value={form.values.g_second_register}
									/>
								</div>
							</div>
						{/if}
					{:else}
						{@render field('login')}
						{@render field('auth_login')}
						{@render field('domain')}
						{@render field('host')}
						{@render field('proxy')}
						{#if tr.inputs.bulk_registration !== undefined}
							<div class="row">
								<span class="label">{t('trunks.numbers_title')}</span>
								<Checkbox
									label={t('trunks.bulk_registration')}
									disabled={!canEdit}
									bind:checked={form.values.bulk_registration}
								/>
							</div>
						{/if}
						{#if transports.length > 1}
							<div class="row">
								<label for="pr-transport">{t('trunks.transport')}</label>
								<Select
									id="pr-transport"
									disabled={!canEdit}
									options={transports.map((x) => ({ value: x, label: x.toUpperCase() }))}
									bind:value={form.values.transport}
								/>
							</div>
						{/if}
					{/if}
					{#if ipv6On || form.values.ip_version}
						<div class="row">
							<label for="pr-ip_version"
								>{t('lines.ip_version')}<span class="hint">{t('lines.ip_version_hint')}</span></label
							>
							<Select
								id="pr-ip_version"
								disabled={!canEdit}
								options={[
									{ value: '', label: t('lines.ip_version_auto') },
									{ value: 'ipv4', label: 'IPv4' },
									{ value: 'ipv6', label: 'IPv6' }
								]}
								bind:value={form.values.ip_version}
							/>
						</div>
					{/if}
					{#if canEdit}
						<div class="row">
							<label for="pr-password"
								>{t('trunks.password_new')}<span class="hint"
									>{tr.has_password ? t('lines.password_kept') : t('trunks.password_none')}</span
								></label
							>
							<Input
								id="pr-password"
								type="password"
								autocomplete="new-password"
								bind:value={form.values.password}
							/>
						</div>
					{/if}
					{#if status?.same_provider.length}
						<div class="row">
							<span class="label">{t('lines.same_provider')}</span>
							<ul class="same-provider">
								{#each status.same_provider as mate (mate.trunk_id)}
									<li>
										<a href={link(`/admin/lines/providers/${mate.trunk_id}`)}>{mate.name}</a>
										{#if !mate.agrees}<span class="parted"
												>{t('lines.same_provider_parted')}
												{#if mate.since}<Time value={mate.since} />{/if}</span
											>{/if}
									</li>
								{/each}
							</ul>
						</div>
					{/if}
				</div>
			</section>

			<section class="section" aria-labelledby="line-numbers-title">
				<h2 id="line-numbers-title" class="section-title">{t('lines.section_numbers')}</h2>
				<div class="rows">
					<div class="row">
						<label for="pr-main"
							>{t('lines.caller_id')}<span class="hint">{t('lines.caller_id_hint')}</span></label
						>
						<div class="control">
							<Input
								id="pr-main"
								inputmode="tel"
								readonly={!canEdit}
								invalid={!!form.errors.main_number}
								describedby={form.errors.main_number ? 'err-main' : undefined}
								bind:value={form.values.main_number}
							/>
							{#if form.errors.main_number}<span class="err" id="err-main">{form.errors.main_number}</span
								>{/if}
						</div>
					</div>
					<div class="row">
						<label for="pr-limit"
							>{t('lines.max_calls')}<span class="hint">{t('lines.max_calls_hint')}</span></label
						>
						<div class="control">
							<Input
								id="pr-limit"
								class="short"
								inputmode="numeric"
								readonly={!canEdit}
								invalid={!!form.errors.call_limit}
								describedby={form.errors.call_limit ? 'err-limit' : undefined}
								bind:value={form.values.call_limit}
							/>
							{#if form.errors.call_limit}<span class="err" id="err-limit">{form.errors.call_limit}</span
								>{/if}
						</div>
					</div>
					<div class="row">
						<span class="label">{t('lines.carries')}</span>
						<span class="checks">
							<Checkbox label={t('trunks.inbound')} disabled={!canEdit} bind:checked={form.values.inbound} />
							<Checkbox
								label={t('trunks.outbound')}
								disabled={!canEdit}
								bind:checked={form.values.outbound}
							/>
						</span>
					</div>
					<div class="row">
						<span class="label"
							>{t('extensions.forwarded_caller')}<span class="hint">{t('trunks.foreign_numbers_hint')}</span
							></span
						>
						<span class="checks">
							<Checkbox
								label={t('trunks.foreign_numbers')}
								disabled={!canEdit}
								bind:checked={form.values.foreign_numbers}
							/>
						</span>
					</div>
					<div class="row">
						<span class="label"
							>{t('server.emergency_notice.title')}<span class="hint"
								>{t(
									form.values.transport === 'udp'
										? 'trunks.emergency_location_udp'
										: 'trunks.emergency_location_hint'
								)}</span
							></span
						>
						<Checkbox
							label={t('trunks.emergency_location_send')}
							disabled={!canEdit || form.values.transport === 'udp'}
							bind:checked={
								() => form.values.emergency_location && form.values.transport !== 'udp',
								(on) => (form.values.emergency_location = on)
							}
						/>
					</div>
					{#if generic}
						<div class="row">
							<label for="pr-called"
								>{t('lines.called_from')}<span class="hint">{t('lines.called_from_hint')}</span></label
							>
							<div class="control">
								<Select
									id="pr-called"
									disabled={!canEdit}
									options={[
										{ value: '', label: t('lines.called_from_auto') },
										{ value: 'to', label: t('lines.called_from_to') },
										{ value: 'called_party', label: t('lines.called_from_called_party') }
									]}
									bind:value={form.values.called_from}
								/>
							</div>
						</div>
					{/if}
					<div class="row">
						<span class="label">{t('lines.unknown_numbers')}</span>
						<DestinationPicker
							aria-label={t('lines.unknown_numbers')}
							none={t('trunks.default_refuse')}
							disabled={!canEdit}
							bind:value={form.values.default_destination}
						/>
					</div>
				</div>
			</section>

			{#if canEdit}
				<SaveBar {form} label={t('lines.save')} />
			{/if}
		</form>

		{#if faxLoaded}
			<section class="section" aria-labelledby="line-fax-title">
				<h2 id="line-fax-title" class="section-title">{t('fax.section')}</h2>
				<FaxSwitch
					class="line-fax"
					label={t('fax.switch_line_label')}
					bind:value={fax}
					editable={canWrite('number.edit')}
					turnOn={faxOn}
					turnOff={() => removeLineDetection(tr.id).then(() => {})}
					loadBoxes={() => allBoxes()}
					note={faxNote ? t(faxNote.key, faxNote.values) : ''}
					onchange={() => void loadFax()}
				/>
			</section>
		{/if}

		{#if can('number.view')}
			<section class="section" aria-labelledby="line-dids-title">
				<div class="section-head">
					<h2 id="line-dids-title" class="section-title">{t('lines.section_on_line')}</h2>
					<a class="head-link" href={link(`/admin/incoming-calls?trunk=${encodeURIComponent(tr.id)}`)}
						>{t('lines.numbers_open')}</a
					>
				</div>
				{#if dids.length}
					<ul class="numbers">
						{#each dids as d (d.id)}
							<li>
								<span class="num">{phoneText(d.number)}</span>
								{#if d.name}<span class="muted">{d.name}</span>{/if}
							</li>
						{/each}
					</ul>
					{#if didTotal > dids.length}<p class="muted more">
							{t('trunks.numbers_more', { count: formatNumber(didTotal - dids.length) })}
						</p>{/if}
				{:else}
					<p class="muted more">{t('lines.numbers_empty')}</p>
				{/if}
			</section>
		{/if}

		<section class="section" aria-labelledby="line-depts-title">
			<div class="section-head">
				<h2 id="line-depts-title" class="section-title">{t('lines.section_departments')}</h2>
				{#if canEdit}
					<Button class="edit-departments" size="sm" variant="ghost" onclick={() => (assigning = true)}
						>{t('lines.departments_change')}</Button
					>
				{/if}
			</div>
			{#if tr.departments.length}
				<ul class="numbers">
					{#each tr.departments as a (a.department_id)}
						<li>
							<span>{deptName(a.department_id)}</span>
							<span class="muted"
								>{a.call_limit
									? tn('lines.dept_limit_one', 'lines.dept_limit_other', a.call_limit)
									: t('trunks.no_limit')}</span
							>
						</li>
					{/each}
				</ul>
			{:else}
				<p class="muted more">{t('lines.departments_none')}</p>
			{/if}
		</section>

		<section class="section" aria-labelledby="line-history-title">
			<h2 id="line-history-title" class="section-title">{t('lines.section_history')}</h2>
			{#if history.length || status?.last_error}
				<ul class="history">
					{#if status?.last_error}
						<li>
							<span>{t('lines.last_call_failed', { reason: status.last_error })}</span>
							<span class="muted"><Time value={status.last_error_at} /></span>
						</li>
					{/if}
					{#each history as h (h.at + h.state)}
						<li>
							<span>{t(historyKey(h))}</span>
							<span class="muted"><Time value={h.at} /></span>
						</li>
					{/each}
				</ul>
			{:else}
				<p class="muted more">{t('lines.history_empty')}</p>
			{/if}
		</section>

		{#if canEdit && places.length}
			<!-- Where the provider put the called number on the last calls (#1308) -->
			<Disclosure class="called-places" title={t('lines.called_places')}>
				{#if generic}
					<p class="muted more">{t('lines.called_places_hint')}</p>
				{/if}
				<Table rows={places} columns={placeColumns} key={(p) => p.at} label={t('lines.called_places')} />
			</Disclosure>
		{/if}

		{#if status}
			<!-- Asterisk's own words, for whoever debugs a provider (#877) -->
			<Disclosure class="more-facts" title={t('lines.more')}>
				<Facts
					label={t('lines.more')}
					items={[
						{ label: t('lines.raw_registration'), value: status.registration || t('lines.raw_none') },
						{
							label: t('lines.raw_reachable'),
							value:
								status.reachable === null
									? t('lines.raw_not_checked')
									: status.reachable
										? t('lines.raw_yes')
										: t('lines.raw_no')
						}
					]}
				/>
			</Disclosure>
		{/if}

		{#if canEdit}
			<div class="danger-row">
				<Button
					class="delete-line"
					variant="danger-quiet"
					busy={busy === 'delete'}
					onclick={() => void remove()}>{t('lines.delete')}</Button
				>
			</div>
		{/if}
	</div>

	{#if assigning}
		<TrunkDepartmentsSheet
			trunk={tr}
			{departments}
			onclose={() => (assigning = false)}
			onsaved={(x) => (trunk = x)}
		/>
	{/if}
{/if}

<style>
	.same-provider {
		display: grid;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.parted {
		display: block;
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.line-page {
		max-width: 720px;
	}
	.back {
		display: inline-flex;
		align-items: center;
		gap: 8px;
		align-self: flex-start;
		color: var(--np-ink-2);
		font-size: 13px;
		font-weight: 500;
		text-decoration: none;
	}
	.back:hover {
		color: var(--np-ink);
	}
	.head {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: 14px;
	}
	.head h1 {
		margin: 0;
	}
	.meta {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 12px;
		margin: 4px 0 0;
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.mono,
	.line-page :global(input.mono) {
		font-family: var(--mono);
	}
	.band {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: 16px;
		padding-block: 14px 14px;
	}
	.band-copy {
		display: grid;
		gap: 4px;
	}
	.band-title {
		font-size: 15px;
		font-weight: 600;
	}
	.band p {
		margin: 0;
		color: var(--np-ink-2);
		font-size: 13px;
		font-variant-numeric: tabular-nums;
	}
	.band .test-line {
		color: var(--np-ink);
		font-weight: 500;
	}
	.band .test-line.is-error {
		color: var(--danger);
	}
	.band .test-note {
		color: var(--np-ink-2);
	}
	.more-facts {
		margin-block-start: 12px;
	}
	.section-title {
		margin: 0;
		padding-bottom: 8px;
		color: var(--np-ink-2);
		font-size: 13px;
		font-weight: 600;
	}
	.line-page :global(.section) {
		margin: 0;
		padding: 0;
		gap: 0;
	}
	.line-page form {
		display: flex;
		flex-direction: column;
		gap: var(--space-6);
	}
	.section-head {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 8px 16px;
	}
	.head-link {
		font-size: 13px;
		font-weight: 500;
	}
	.rows {
		border-top: 1px solid var(--np-line);
	}
	.row {
		display: grid;
		grid-template-columns: minmax(10rem, 15rem) minmax(0, 1fr);
		align-items: center;
		gap: 8px 24px;
		min-height: 50px;
		padding: 7px 0;
		border-bottom: 1px solid var(--np-line);
	}
	.row > label,
	.row > .label {
		display: grid;
		gap: 2px;
		font-size: 14px;
		font-weight: 500;
	}
	.hint {
		color: var(--np-ink-2);
		font-size: 12px;
		font-weight: 400;
	}
	.inline,
	.checks {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px 16px;
	}
	.line-page :global(input.short) {
		max-width: 8rem;
	}
	.row :global(.no-legend .target-label) {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
	}
	.numbers,
	.history {
		margin: 0;
		padding: 0;
		list-style: none;
		border-top: 1px solid var(--np-line);
	}
	.numbers li,
	.history li {
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		gap: 4px 16px;
		padding: 10px 0;
		border-bottom: 1px solid var(--np-line);
		font-size: 14px;
	}
	.num {
		font-variant-numeric: tabular-nums;
	}
	.control {
		display: grid;
		gap: 4px;
	}
	.err {
		color: var(--danger);
		font-size: 13px;
	}
	.muted {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.more {
		margin: 8px 0 0;
	}
	.danger-row {
		padding-top: 12px;
		border-top: 1px solid var(--np-line);
	}
	@media (max-width: 640px) {
		.row {
			grid-template-columns: minmax(0, 1fr);
			gap: 6px;
		}
	}
</style>
