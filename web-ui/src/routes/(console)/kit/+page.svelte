<!--
  Component kit (developer page: the dev server, and a build made with
  NEOPBX_KIT=1 for screenshots; +page.ts answers 404 in any other build).
  Every component in src/lib/ui in every state: the core controls first,
  then the rest. Hover and focus are shown with .is-hover and .is-focus: on
  mount the page copies every :hover and :focus(-visible) rule of the loaded
  stylesheets to those classes. Sample text is in S below (developer text,
  not translated).
-->
<script lang="ts">
	import { onMount } from 'svelte';
	import CallerKit from '#lib/caller/CallerKit.svelte';
	import GroupMapEditor from '#lib/identity/GroupMapEditor.svelte';
	import type { RuleRow } from '#lib/identity/identity.ts';
	import '#lib/caller/tokens.css';
	import { formatBytes, formatDuration, formatNumber, formatPercent } from '#lib/i18n/format.ts';
	import Avatar from '#lib/ui/Avatar.svelte';
	import BooleanStatus from '#lib/ui/BooleanStatus.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Chart from '#lib/ui/Chart.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import CodeBlock from '#lib/ui/CodeBlock.svelte';
	import ColorField from '#lib/ui/ColorField.svelte';
	import ColumnChooser from '#lib/ui/ColumnChooser.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Empty from '#lib/ui/Empty.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import LangFlag from '#lib/ui/LangFlag.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuDivider from '#lib/ui/MenuDivider.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Meter from '#lib/ui/Meter.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import AttentionRow from '#lib/ui/AttentionRow.svelte';
	import Pagination from '#lib/ui/Pagination.svelte';
	import Presence from '#lib/ui/Presence.svelte';
	import QR from '#lib/ui/QR.svelte';
	import Radio from '#lib/ui/Radio.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import SegmentedFilter from '#lib/ui/SegmentedFilter.svelte';
	import Select from '#lib/ui/Select.svelte';
	import ShareBar from '#lib/ui/ShareBar.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import ShowWhen, { showWhenControl } from '#lib/ui/ShowWhen.svelte';
	import Split from '#lib/ui/Split.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Steps from '#lib/ui/Steps.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Tabs from '#lib/ui/Tabs.svelte';
	import Tag from '#lib/ui/Tag.svelte';
	import TagSet from '#lib/ui/TagSet.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import Time from '#lib/ui/Time.svelte';
	import Toast from '#lib/ui/Toast.svelte';
	import Toolbar from '#lib/ui/Toolbar.svelte';
	import User from '#lib/ui/User.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import ValueField from '#lib/ui/ValueField.svelte';
	import Version from '#lib/ui/Version.svelte';
	import DestinationPicker from '#lib/ivr/DestinationPicker.svelte';
	import HoursStatus from '#lib/officehours/HoursStatus.svelte';
	import WeekEditor from '#lib/officehours/WeekEditor.svelte';
	import PathLine from '#lib/incoming/PathLine.svelte';
	import type { IncomingPath, IncomingStep } from '#lib/api/incoming.ts';
	import type { Column, SortState } from '#lib/ui/table.ts';

	// Sample text: a developer page, so it is not in the translation files
	let kitHours = $state<import('#lib/api/schedules.ts').ScheduleRange[]>([
		{ day: 'monday', start: '08:00', end: '17:00' },
		{ day: 'tuesday', start: '17:00', end: '08:00' }
	]);
	let kitBreaks = $state<import('#lib/api/schedules.ts').ScheduleRange[]>([
		{ day: 'monday', start: '12:00', end: '12:30' }
	]);
	let kitDestination = $state('queue:4');
	const kitTargets = [
		{ value: 'extension:5', kind: 'extension', number: '202', name: 'Reception' },
		{ value: 'ivr_menu:2', kind: 'ivr_menu', number: '801', name: 'Support menu' }
	];

	const kitStep = (x: Partial<IncomingStep>): IncomingStep => ({
		kind: 'extension',
		id: '1',
		number: '',
		name: '',
		hidden: false,
		offline: false,
		during: null,
		elsewhere: false,
		when: '',
		after_seconds: 0,
		reason: '',
		keys: null,
		...x
	});
	const kitPath = (x: Partial<IncomingPath>): IncomingPath => ({
		did_id: '1',
		number: '+493023125100',
		name: '',
		department_id: '1',
		trunk_id: '1',
		schedule: null,
		open: [],
		closed: null,
		break: null,
		holiday: null,
		caller_rules: 0,
		fax_detect: false,
		...x
	});
	const kitPaths: IncomingPath[] = [
		kitPath({
			schedule: { id: '1', name: 'Berlin office', state: 'open', hidden: false },
			open: [
				kitStep({
					kind: 'ivr_menu',
					name: 'Main menu',
					keys: [
						{ key: '1', step: kitStep({ kind: 'queue', number: '700', name: 'Support line' }) },
						{ key: '0', step: kitStep({ kind: 'ring_group', number: '600', name: 'Front desk' }) }
					]
				})
			],
			closed: [kitStep({ kind: 'voicemail', number: '590', name: 'Main' })]
		}),
		kitPath({
			open: [
				kitStep({ number: '203', name: 'Lukas Meyer', offline: true }),
				kitStep({ kind: 'personal_voicemail', name: 'Lukas Meyer', when: 'at_once' })
			]
		}),
		kitPath({
			open: [
				kitStep({ number: '200', name: 'Clara Fernhill' }),
				kitStep({ kind: 'end', id: '', when: 'no_answer', after_seconds: 20 })
			]
		}),
		kitPath({ open: [kitStep({ kind: 'refuse', id: '', reason: 'line_off' })] }),
		kitPath({ open: [kitStep({ kind: 'ivr_menu', id: '', hidden: true })] })
	];

	const S = {
		kit: 'Component kit',
		officeHours: 'Office hours and IVR menus',
		buttons: 'Buttons',
		iconButtons: 'Icon buttons',
		menus: 'Menu button and menu',
		fields: 'Fields',
		checks: 'Checkboxes and radios',
		segmented: 'Segmented control (view filters)',
		tabs: 'Tabs',
		toolbar: 'Toolbar',
		table: 'Table',
		inline: 'Inline actions and values',
		dataDisplay: 'Data display',
		sheets: 'Sheets and dialogs',
		moreFields: 'More fields',
		forms: 'Save bar, status, danger zone',
		groupMap: 'Group map of a provider or the directory',
		mapEmpty: 'No rules',
		mapRules: 'Rules',
		mapSystem: 'A rule for a system role',
		mapIncomplete: 'Incomplete rules',
		mapDisabled: 'Disabled',
		feedback: 'Toasts, notices, states',
		disclosure: 'Disclosure',
		paginationBar: 'Pagination bar',
		people: 'Avatars and presence',
		values: 'Values',
		text: 'Code, steps, flags, QR',
		lists: 'Row list and split',
		tableStates: 'Table states and selection',
		charts: 'Charts',
		vDefault: 'default',
		vHover: 'hover',
		vFocus: 'focus',
		vOpen: 'open',
		vDisabled: 'disabled',
		kSecondary: 'secondary',
		kPrimary: 'primary',
		kGhost: 'ghost',
		kDangerQuiet: 'danger-quiet',
		kDanger: 'danger',
		kSm: 'sm',
		kSmGhost: 'sm ghost',
		kSmPrimary: 'sm primary',
		kClose: 'close',
		kKebab: 'row menu',
		kCopy: 'copy',
		export: 'Export',
		addUser: 'Add user',
		newFolder: 'New group',
		deleteDots: 'Delete…',
		deleteExtension: 'Delete extension',
		approve: 'Approve',
		reject: 'Reject',
		newGroup: 'New queue',
		saveFlow: 'Save rule',
		close: 'Close',
		actions: 'Actions',
		copy: 'Copy',
		connect: 'Call',
		closeSearch: 'Close search',
		searchMessages: 'Search voicemail',
		columns: 'Columns',
		edit: 'Edit',
		tagsHover: 'Tags (hover)',
		moveFocus: 'Move to group (focus)',
		view: 'View',
		platform: 'Model',
		lastSeen: 'Last seen',
		lDefault: 'Default',
		hDefault: 'Placeholder in --text-muted.',
		lFocus: 'Focus',
		lDisabled: 'Disabled',
		lInvalid: 'Invalid',
		eInvalid: 'Use a port from 1 to 65535.',
		lSelect: 'Select',
		lSearch: 'Search field',
		searchExtensions: 'Search by number, name or group',
		lSmallSelect: 'Small select',
		apply: 'Apply',
		lTextarea: 'Text area',
		showDeleted: 'Show deleted',
		checked: 'Checked',
		radio: 'Radio',
		twoFactor: 'Require two-factor sign-in',
		twoFactorHint: 'Everyone sets up an authenticator app at the next sign-in.',
		ringStrategy: 'Ring strategy',
		approval: 'Ring all',
		approvalDesc: 'Every phone of the group rings at once.',
		open: 'In order',
		openDesc: 'Phones ring one after the other, the first one first.',
		status: 'Status',
		all: 'All',
		onlineHover: 'Registered (hover)',
		offlineFocus: 'Offline (focus)',
		banned: 'Blocked',
		list: 'List',
		grid: 'Grid',
		online: 'Online',
		offline: 'Offline',
		overview: 'Overview',
		forwardingHover: 'Forwarding (hover)',
		phonesFocus: 'Phones (focus)',
		overviewFocus: 'Overview (open, focus)',
		forwarding: 'Forwarding',
		phones: 'Phones',
		search: 'Search',
		tagsMenu: 'Groups',
		extension: 'Extension',
		extensions: 'Extensions',
		selected: 'Reception 2 (selected)',
		justNow: 'Just now',
		hoursAgo: '11h ago',
		inSentence: 'A link in a sentence that runs an action is a link button:',
		resolved: '3 answered',
		notVariant: 'It is not a button variant.',
		valueField: 'Extension number',
		warning: 'Warning',
		approved: 'Approved',
		waiting: 'Waiting',
		queued: 'Queued',
		rejected: 'Rejected',
		noSignal: 'No signal',
		degraded: 'Degraded',
		failed: 'Failed',
		ddGood: 'Status, good',
		ddWaiting: 'Status, waiting',
		ddNeutral: 'Status, neutral',
		ddWarning: 'Status, warning',
		ddDanger: 'Status, danger',
		ddOnOff: 'On / off',
		ddCategory: 'Category, source, type',
		ddTagIcon: 'Tag with an icon',
		ddTags: 'Tags',
		ddValues: 'Number, address, port',
		ddVersion: 'Version',
		ddTime: 'Time',
		ddPerson: 'Person',
		ddAvatars: 'Avatar colours, sizes',
		ddNoValue: 'No value',
		ddNumbers: 'Number, size, length, share',
		cStatus: '<Status tone="good" label>',
		cStatusW: '<Status tone="waiting" label>',
		cStatusN: '<Status tone="neutral" label>',
		cStatusWa: '<Status tone="warning" label>',
		cStatusD: '<Status tone="danger" label>',
		cBool: '<BooleanStatus value>',
		cTag: '<Tag label>',
		cTagIcon: '<Tag label icon="history">',
		cTags: '<TagSet tags>',
		cValue: '<ValueCopy value copy>',
		cVersion: '<Version version>',
		cTime: '<Time value>',
		cUser: '<User user avatar picture>',
		cAvatar: '<Avatar user size picture>',
		cEmpty: '<Empty> / <Empty word="Never">',
		cNumbers: 'formatNumber / formatBytes / formatDuration / formatPercent',
		localNetwork: 'Local network',
		provisioningLink: 'Provisioning link',
		operator: 'Operator',
		scheduled: 'Scheduled',
		manual: 'Manual',
		firmware: 'Firmware',
		never: 'Never',
		pendingPhone: 'A phone waiting for provisioning',
		anExtension: 'An extension',
		numbersTable: 'Numbers in a table',
		ipAddress: 'IP address',
		cameVia: 'Came in via',
		asked: 'Asked',
		byErika: 'by Erika Mustermann',
		openPhone: 'Open phone',
		id: 'Number',
		name: 'Name',
		type: 'Type',
		tags: 'Tags',
		call: 'Call',
		answeredBy: 'Answered by',
		length: 'Length',
		recordingSize: 'Recording size',
		transfers: 'Transfers',
		waitShare: 'Wait share',
		recording: 'Recording',
		calls: 'Calls',
		openSheet: 'Open the sheet',
		openWide: 'Open a wide sheet',
		openDialog: 'Open a dialog',
		openStacked: 'Open a dialog over the sheet',
		sheetTitle: 'Add SIP trunk',
		sheetSub: 'A line to the phone network. Calls go out and come in through the provider.',
		displayName: 'Display name',
		displayNameHint: 'How it appears in the trunk list.',
		connection: 'Connection',
		technology: 'Transport',
		host: 'Registrar',
		port: 'Port',
		signIn: 'Sign-in',
		password: 'Password',
		askEvery: 'Register with a password',
		saveOnServer: 'Allow by address',
		savedPassword: 'Password',
		savedPasswordHint: 'Shown only while "Register with a password" is chosen.',
		reached: 'Registered at sip.example.com on port 5061.',
		cancel: 'Cancel',
		testConnection: 'Test registration',
		save: 'Save',
		wideTitle: 'Edit office hours',
		wideSub: 'Calls outside these hours go to the after-hours destination.',
		dialogTitle: 'Delete extension?',
		dialogMessage: 'Extension 201 leaves the list. Its phones stop ringing.',
		discardTitle: 'Discard changes?',
		discardMessage: 'The trunk is not saved yet.',
		discard: 'Discard',
		timeout: 'Session timeout',
		timeoutHint: 'Minutes without activity before someone is signed out.',
		appliesNew: 'Applies to new sessions.',
		relayPort: 'SIP port',
		afterRestart: 'Applies after a restart of the server.',
		useProxy: 'Use a proxy',
		useProxyHint: 'Calls to the provider go through it.',
		proxyHost: 'Outbound proxy',
		accent: 'Accent colour',
		accentHex: 'Accent colour, hex value',
		logo: 'Logo',
		logoHint: 'PNG or SVG, up to 1 MB.',
		saveSignIn: 'Save SIP settings',
		saved: 'Saved.',
		couldNotSave: 'Could not save: the server did not answer.',
		testing: 'Testing…',
		reset: 'Reset',
		resetNote: 'These change the whole server at once.',
		regenTitle: 'Renew all phone passwords',
		regenDesc: 'Every phone stops registering until it is provisioned again.',
		regen: 'Renew…',
		wipeTitle: 'Delete all call records',
		wipeDesc: 'The call log is emptied; recordings stay.',
		wipe: 'Delete all…',
		countLine: '{count} extensions, {online} registered',
		tSaved: 'Saved',
		tRenamed: 'The extension was renamed.',
		tCouldNot: 'Could not save',
		tNoAnswer: 'The server did not answer.',
		tRestart: 'Restart needed to apply.',
		tOffline: 'Two phones are offline.',
		tNoTitle: 'Message without a title.',
		nInfo: 'Phones load their new settings on the next restart.',
		nWarning: 'Restoring a backup replaces every phone password. Every phone must be provisioned again.',
		nDanger: 'The trunk does not answer on port 5061.',
		nOk: 'Backups run every night at 02:00.',
		nTitle: 'Two-factor sign-in is off',
		nTitleMsg: 'Anyone with a password can sign in.',
		aMail: 'Mail delivery is failing',
		aMailDetail: '1 message failed to send.',
		aMailAction: 'Open mail',
		aEmergency: 'No line is chosen for emergency calls',
		aEmergencyDetail: 'Emergency calls take whichever line is on. Choose the line and the number they show.',
		aEmergencyAction: 'Open emergency calls',
		loadingRequests: 'Loading voicemail…',
		noRequests: 'No voicemail. Messages appear here when someone leaves one.',
		couldNotLoad: 'Could not load voicemail.',
		tryAgain: 'Try again',
		serverDetails: 'Server details',
		threeRules: '3 rules',
		openDisclosure: 'Advanced options',
		disclosureBody: 'Content of the open section.',
		pages: 'Pages',
		ben: 'Ben Cole',
		zoe: 'Zoe Hart',
		noah: 'Noah Park',
		eva: 'Eva Lind',
		tom: 'Tom Fischer',
		admin: 'admin',
		erika: 'Erika Mustermann',
		max: 'Max Muster',
		symbols: '***',
		away: 'Away',
		busy: 'Busy',
		serverKey: 'Provisioning address',
		config: 'SIP server',
		version: 'Version',
		uptime: 'Uptime',
		relay: 'Trunk',
		notSet: 'Not set',
		disk: 'Disk',
		extensionsShare: 'Extensions',
		install: 'provisioning.cfg',
		step1: 'Plug the phone in.',
		step2: "Open the phone's web page.",
		step3: 'Enter the provisioning address.',
		english: 'English',
		german: 'Deutsch',
		arabic: 'العربية',
		chineseTw: '繁體中文',
		unmapped: 'Esperanto',
		qrLabel: 'QR code for signing in to the app',
		missedCalls: 'Missed calls',
		missedCallsSub: 'Calls nobody answered',
		helpRequests: 'Voicemail',
		helpSub: 'New messages',
		noAlerts: 'No alerts.',
		buttonRow: 'Row that runs one thing',
		buttonRowSub: 'A button over the whole row',
		withActions: 'Row with actions',
		withActionsSub: 'Opens with a click anywhere; the buttons stay separate',
		current: 'Current item',
		plainRow: 'Plain row',
		plainSub: 'Nothing to open',
		ago: '2h ago',
		chat: 'Voicemail',
		pickConversation: 'Pick a message on the start side.',
		selectAll: 'Select all',
		loadingExtensions: 'Loading extensions…',
		noExtensions: 'No extensions match the filter.',
		couldNotLoadExtensions: 'Could not load the extensions.',
		lineLabel: 'Calls at once',
		lineSummary: 'Between 9 and 14 calls ran at once at the busiest hour; most on Thursday.',
		colLabel: 'Calls per day',
		colSummary: 'Most calls were on Tuesday (31).',
		day: 'Day',
		windowsS: 'Inbound',
		linuxS: 'Outbound',
		connections: 'Calls',
		deskHost: 'pbx.example.com',
		codePs: 'curl -fsSL https://pbx.example.com/install.sh | sudo bash',
		codeSh: 'docker compose pull\ndocker compose up -d'
	} as const;

	const DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
	const PICTURE =
		"data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 48 48'%3E%3Crect width='48' height='48' fill='%23b7c4cc'/%3E%3Ccircle cx='24' cy='19' r='9' fill='%23eef2f4'/%3E%3Cpath d='M8 48c2-11 9-16 16-16s14 5 16 16z' fill='%23eef2f4'/%3E%3C/svg%3E";
	const ago = (h: number) => new Date(Date.now() - h * 3600e3);

	/* ── Interactive state of the kit ── */
	let menuOpen = $state(true);
	let segValue = $state('all');
	let viewValue = $state('list');
	let tabA = $state('overview');
	let tabB = $state('overview');
	let mode = $state('approval');
	let radioRow = $state('a');
	let proxy = $state(true);
	let proxyOff = $state(false);
	let accent = $state('#1b62cf');
	let page = $state(4);
	let pageSize = $state(25);
	let colModel = $state(true);
	let colSeen = $state(false);
	let sheetOpen = $state(false);
	let wideOpen = $state(false);
	let dialogOpen = $state(false);
	let stackedOpen = $state(false);
	let selection = $state(new Set<string>(['202']));
	let sort = $state<SortState | null>({ column: 'extension', dir: 'asc' });
	let chooserCols = $state([
		{ id: 'model', label: S.platform, hideable: true, visible: true },
		{ id: 'seen', label: S.lastSeen, hideable: true, visible: false }
	]);

	function openStacked() {
		sheetOpen = true;
		// The dialog opens after the sheet is on screen, so it stacks on it
		setTimeout(() => (stackedOpen = true), 50);
	}

	/* ── Hover and focus as classes (the kit's .is-hover / .is-focus) ── */

	function splitList(text: string): string[] {
		const parts: string[] = [];
		let depth = 0;
		let start = 0;
		for (let i = 0; i < text.length; i++) {
			const c = text[i];
			if (c === '(') depth++;
			else if (c === ')') depth--;
			else if (c === ',' && depth === 0) {
				parts.push(text.slice(start, i));
				start = i + 1;
			}
		}
		parts.push(text.slice(start));
		return parts;
	}

	function mirrorStates() {
		const add: string[] = [];
		const walk = (list: CSSRuleList) => {
			for (const r of Array.from(list)) {
				if (r instanceof CSSMediaRule) {
					if (window.matchMedia(r.media.mediaText).matches) walk(r.cssRules);
					continue;
				}
				if (!(r instanceof CSSStyleRule) || !/:hover|:focus/.test(r.selectorText)) continue;
				const sel = splitList(r.selectorText)
					.map((s) => s.trim())
					.filter((s) => /:hover|:focus/.test(s))
					.map((s) =>
						s.replace(/:hover/g, '.is-hover').replace(/:focus-visible|:focus-within|:focus/g, '.is-focus')
					)
					.join(', ');
				add.push(`${sel} { ${r.style.cssText} }`);
			}
		};
		for (const sheet of Array.from(document.styleSheets)) {
			try {
				walk(sheet.cssRules);
			} catch {
				/* a sheet from another origin */
			}
		}
		const st = document.createElement('style');
		st.dataset.kitStates = '';
		st.textContent = add.join('\n');
		document.head.appendChild(st);
		return () => st.remove();
	}

	/** Adds a state class to elements inside a component that has no class prop for them */
	function mark(selector: string, cls: string) {
		return (node: HTMLElement) => {
			node.querySelectorAll(selector).forEach((el) => el.classList.add(cls));
		};
	}

	onMount(() => {
		let undo: (() => void) | undefined;
		void document.fonts.ready.then(() => (undo = mirrorStates()));
		return () => undo?.();
	});

	/* ── Group map samples ── */

	const mapRoles = [
		{ value: 'system_admin', label: 'Administrator' },
		{ value: 'manager', label: 'Manager' },
		{ value: 'agent', label: 'Agent' }
	];
	const mapDepartments = [
		{ value: '1', label: 'Reception' },
		{ value: '2', label: 'Support' }
	];
	const mapSystemRoles = ['system_admin'];
	const mapStates: { label: string; rows: RuleRow[]; disabled?: boolean }[] = $state([
		{ label: S.mapEmpty, rows: [] },
		{
			label: S.mapRules,
			rows: [
				{ group: 'phone-support', role: 'agent', department_id: '2' },
				{ group: 'phone-leads', role: 'manager', department_id: '1' }
			]
		},
		{ label: S.mapSystem, rows: [{ group: 'phone-admins', role: 'system_admin', department_id: '' }] },
		{
			label: S.mapIncomplete,
			rows: [
				{ group: '', role: 'agent', department_id: '2' },
				{ group: 'phone-night', role: 'agent', department_id: '' }
			]
		},
		{
			label: S.mapDisabled,
			rows: [{ group: 'phone-support', role: 'agent', department_id: '2' }],
			disabled: true
		}
	]);

	/* ── Table samples ── */

	interface ExtensionRow {
		id: string;
		name: string;
		tone: string;
		status: string;
		seen: string;
	}
	const extensionRows: ExtensionRow[] = [
		{ id: '201', name: 'Reception 1', tone: 'online', status: S.online, seen: S.justNow },
		{ id: '202', name: S.selected, tone: 'offline', status: S.offline, seen: S.hoursAgo }
	];

	interface PendingRow {
		name: string;
		id: string;
		model: string;
		v: string;
		ip: string;
		via: string;
		asked: Date;
		waiting: boolean;
	}
	const pendingRows: PendingRow[] = [
		{
			name: 'Front desk phone',
			id: '80:5e:c0:12:34:56',
			model: 'Yealink T54W',
			v: '96.86.0.70',
			ip: '192.0.2.31',
			via: S.localNetwork,
			asked: ago(3),
			waiting: true
		},
		{
			name: 'Warehouse phone',
			id: '00:04:13:ab:cd:ef',
			model: 'Snom D785',
			v: '10.1.159.12',
			ip: '',
			via: S.provisioningLink,
			asked: ago(52),
			waiting: false
		}
	];

	interface DetailRow {
		id: string;
		name: string;
		type: string;
		seen: Date;
		online: boolean;
		tags: string[];
	}
	const detailRows: DetailRow[] = [
		{
			id: '201',
			name: 'Reception 1',
			type: 'User',
			seen: ago(0.01),
			online: true,
			tags: ['office', 'reception']
		},
		{
			id: '290',
			name: 'Meeting room',
			type: 'Room',
			seen: ago(11),
			online: false,
			tags: []
		}
	];

	interface NumRow {
		caller: string;
		answeredBy: string;
		secs: number;
		size: number;
		transfers: number;
		waitShare: number;
		rec: boolean;
	}
	const numRows: NumRow[] = [
		{
			caller: '+49 30 23125100',
			answeredBy: 'Erika Mustermann',
			secs: 542,
			size: 4337664,
			transfers: 1,
			waitShare: 41,
			rec: true
		},
		{ caller: '+49 30 23125199', answeredBy: 'Reception', secs: 1839, size: 0, transfers: 0, waitShare: 7.5, rec: false }
	];

	const extensionColumns: Column<ExtensionRow>[] = [
		{ id: 'extension', label: S.extension, cell: extCell, sortValue: (r) => r.id, primary: true },
		{ id: 'status', label: S.status, cell: extStatus },
		{ id: 'seen', label: S.lastSeen, cell: extSeen },
		{ id: 'actions', label: S.actions, labelHidden: true, cell: extActions, align: 'actions' }
	];
	const pendingColumns: Column<PendingRow>[] = [
		{ id: 'phone', label: S.extension, cell: pendingPhone, primary: true },
		{ id: 'model', label: S.platform, cell: pendingModel },
		{ id: 'ip', label: S.ipAddress, cell: pendingIp },
		{ id: 'via', label: S.cameVia, cell: pendingVia },
		{ id: 'asked', label: S.asked, cell: pendingAsked },
		{ id: 'status', label: S.status, cell: pendingStatus },
		{ id: 'actions', label: S.actions, labelHidden: true, cell: pendingActions, align: 'actions' }
	];
	const detailColumns: Column<DetailRow>[] = [
		{ id: 'id', label: S.id, cell: detId },
		{ id: 'name', label: S.name, cell: detName },
		{ id: 'type', label: S.type, cell: detType },
		{ id: 'seen', label: S.lastSeen, cell: detSeen },
		{ id: 'status', label: S.status, cell: detStatus },
		{ id: 'tags', label: S.tags, cell: detTags }
	];
	const numColumns: Column<NumRow>[] = [
		{ id: 'caller', label: S.call, cell: nCaller },
		{ id: 'answeredBy', label: S.answeredBy, cell: nAnsweredBy },
		{ id: 'secs', label: S.length, cell: nSecs, align: 'num' },
		{ id: 'size', label: S.recordingSize, cell: nSize, align: 'num' },
		{ id: 'transfers', label: S.transfers, cell: nTransfers, align: 'num' },
		{ id: 'waitShare', label: S.waitShare, cell: nWaitShare, align: 'num' },
		{ id: 'rec', label: S.recording, cell: nRec }
	];
	const selColumns: Column<ExtensionRow>[] = [
		{ id: 'extension', label: S.extension, cell: extCell, sortValue: (r) => r.id, primary: true },
		{ id: 'status', label: S.status, cell: extStatus, sortValue: (r) => r.status },
		{ id: 'seen', label: S.lastSeen, cell: extSeen },
		{ id: 'actions', label: S.actions, labelHidden: true, cell: extActions, align: 'actions' }
	];
</script>

{#snippet extCell(r: ExtensionRow)}<span class="mono">{r.id}</span><span class="cell-sub">{r.name}</span>{/snippet}
{#snippet extStatus(r: ExtensionRow)}<Status tone={r.tone} label={r.status} />{/snippet}
{#snippet extSeen(r: ExtensionRow)}{r.seen}{/snippet}
{#snippet extActions(r: ExtensionRow)}<Button size="sm">{S.connect}</Button><MenuButton
		kebab
		label="{S.actions} {r.id}"><MenuItem icon="edit">{S.edit}</MenuItem></MenuButton
	>{/snippet}

{#snippet pendingPhone(r: PendingRow)}<span class="row-name">{r.name}</span><span class="cell-sub"
		><ValueCopy value={r.id} copy={false} /></span
	>{/snippet}
{#snippet pendingModel(r: PendingRow)}{r.model}<span class="cell-sub">{S.firmware} <Version version={r.v} /></span
	>{/snippet}
{#snippet pendingIp(r: PendingRow)}<ValueCopy value={r.ip} />{/snippet}
{#snippet pendingVia(r: PendingRow)}<Tag label={r.via} />{/snippet}
{#snippet pendingAsked(r: PendingRow)}<Time value={r.asked} />{/snippet}
{#snippet pendingStatus(r: PendingRow)}{#if r.waiting}<Status tone="waiting" label={S.waiting} />{:else}<Status
			tone="good"
			label={S.approved}
		/><span class="cell-sub">{S.byErika}</span>{/if}{/snippet}
{#snippet pendingActions(r: PendingRow)}{#if r.waiting}<Button size="sm" icon="approve">{S.approve}</Button><Button
			size="sm"
			variant="danger-quiet"
			icon="reject">{S.reject}</Button
		>{:else}<Button size="sm" variant="ghost" href="#kit-dd">{S.openPhone}</Button>{/if}<MenuButton
		kebab
		label="{S.actions} {r.name}"><MenuItem icon="edit">{S.edit}</MenuItem></MenuButton
	>{/snippet}

{#snippet detId(r: DetailRow)}<ValueCopy value={r.id} />{/snippet}
{#snippet detName(r: DetailRow)}{r.name}{/snippet}
{#snippet detType(r: DetailRow)}<Tag label={r.type} />{/snippet}
{#snippet detSeen(r: DetailRow)}<Time value={r.seen} empty={S.never} />{/snippet}
{#snippet detStatus(r: DetailRow)}<Status
		tone={r.online ? 'good' : 'neutral'}
		label={r.online ? S.online : S.offline}
	/>{/snippet}
{#snippet detTags(r: DetailRow)}<TagSet tags={r.tags} />{/snippet}

{#snippet nCaller(r: NumRow)}{r.caller}{/snippet}
{#snippet nAnsweredBy(r: NumRow)}<User user={r.answeredBy} />{/snippet}
{#snippet nSecs(r: NumRow)}{formatDuration(r.secs)}{/snippet}
{#snippet nSize(r: NumRow)}{formatBytes(r.size)}{/snippet}
{#snippet nTransfers(r: NumRow)}{formatNumber(r.transfers)}{/snippet}
{#snippet nWaitShare(r: NumRow)}{formatPercent(r.waitShare)}{/snippet}
{#snippet nRec(r: NumRow)}<BooleanStatus value={r.rec} />{/snippet}

{#snippet stepWithCode()}{S.step3} <code translate="no">https://pbx.example.com/p</code>{/snippet}
{#snippet factStatus()}<Status tone="good" label={S.online} />{/snippet}
{#snippet factTime()}<Time value={ago(30)} />{/snippet}
{#snippet factValue()}<ValueCopy value="sip.example.com:5061" />{/snippet}
{#snippet rowAvatar()}<Avatar user={S.zoe} />{/snippet}
{#snippet rowEnd()}<Time value={ago(2)} />{/snippet}
{#snippet rowActions()}<Button size="sm">{S.connect}</Button><MenuButton kebab label={S.actions}
		><MenuItem icon="edit">{S.edit}</MenuItem></MenuButton
	>{/snippet}

<div class="kit" id="kit">
	<h1 class="kit-title">{S.kit}</h1>

	<!-- ═════ The core controls ═════ -->

	<section class="kit-section" id="kit-buttons">
		<h2>{S.buttons}</h2>
		<div class="kit-grid">
			<span></span><span class="kit-head">{S.vDefault}</span><span class="kit-head">{S.vHover}</span><span
				class="kit-head">{S.vFocus}</span
			><span class="kit-head">{S.vDisabled}</span>
			<span class="kit-label">{S.kSecondary}</span>
			{#each ['', 'is-hover', 'is-focus', 'dis'] as st (st)}
				<Button class={st === 'dis' ? '' : st} disabled={st === 'dis'}>{S.export}</Button>
			{/each}
			<span class="kit-label">{S.kPrimary}</span>
			{#each ['', 'is-hover', 'is-focus', 'dis'] as st (st)}
				<Button variant="primary" icon="add" class={st === 'dis' ? '' : st} disabled={st === 'dis'}
					>{S.addUser}</Button
				>
			{/each}
			<span class="kit-label">{S.kGhost}</span>
			{#each ['', 'is-hover', 'is-focus', 'dis'] as st (st)}
				<Button variant="ghost" icon="add" class={st === 'dis' ? '' : st} disabled={st === 'dis'}
					>{S.newFolder}</Button
				>
			{/each}
			<span class="kit-label">{S.kDangerQuiet}</span>
			{#each ['', 'is-hover', 'is-focus', 'dis'] as st (st)}
				<Button variant="danger-quiet" class={st === 'dis' ? '' : st} disabled={st === 'dis'}
					>{S.deleteDots}</Button
				>
			{/each}
			<span class="kit-label">{S.kDanger}</span>
			{#each ['', 'is-hover', 'is-focus', 'dis'] as st (st)}
				<Button variant="danger" class={st === 'dis' ? '' : st} disabled={st === 'dis'}
					>{S.deleteExtension}</Button
				>
			{/each}
			<span class="kit-label">{S.kSm}</span>
			{#each ['', 'is-hover', 'is-focus', 'dis'] as st (st)}
				<Button size="sm" class={st === 'dis' ? '' : st} disabled={st === 'dis'}>{S.approve}</Button>
			{/each}
			<span class="kit-label">{S.kSmGhost}</span>
			{#each ['', 'is-hover', 'is-focus', 'dis'] as st (st)}
				<Button size="sm" variant="ghost" icon="add" class={st === 'dis' ? '' : st} disabled={st === 'dis'}
					>{S.newGroup}</Button
				>
			{/each}
			<span class="kit-label">{S.kSmPrimary}</span>
			{#each ['', 'is-hover', 'is-focus', 'dis'] as st (st)}
				<Button size="sm" variant="primary" class={st === 'dis' ? '' : st} disabled={st === 'dis'}
					>{S.saveFlow}</Button
				>
			{/each}
		</div>
	</section>

	<section class="kit-section" id="kit-icon-buttons">
		<h2>{S.iconButtons}</h2>
		<div class="kit-grid kit-grid-5">
			<span></span><span class="kit-head">{S.vDefault}</span><span class="kit-head">{S.vHover}</span><span
				class="kit-head">{S.vFocus}</span
			><span class="kit-head">{S.vOpen}</span><span class="kit-head">{S.vDisabled}</span>
			<span class="kit-label">{S.kClose}</span>
			<IconButton icon="close" label={S.close} class="modal-close" />
			<IconButton icon="close" label={S.close} class="modal-close is-hover" />
			<IconButton icon="close" label={S.close} class="modal-close is-focus" />
			<span></span>
			<IconButton icon="close" label={S.close} class="modal-close" disabled />
			<span class="kit-label">{S.kKebab}</span>
			<IconButton icon="more_vert" label={S.actions} class="kebab-btn" />
			<IconButton icon="more_vert" label={S.actions} class="kebab-btn is-hover" />
			<IconButton icon="more_vert" label={S.actions} class="kebab-btn is-focus" />
			<IconButton icon="more_vert" label={S.actions} class="kebab-btn" aria-expanded="true" />
			<IconButton icon="more_vert" label={S.actions} class="kebab-btn" disabled />
			<span class="kit-label">{S.kCopy}</span>
			<IconButton icon="copy" label={S.copy} class="copy-btn" />
			<IconButton icon="copy" label={S.copy} class="copy-btn is-hover" />
			<IconButton icon="copy" label={S.copy} class="copy-btn is-focus" />
			<span></span>
			<IconButton icon="copy" label={S.copy} class="copy-btn" disabled />
		</div>
		<div class="kit-row">
			<Button size="sm">{S.connect}</Button><MenuButton kebab label={S.actions}
				><MenuItem icon="edit">{S.edit}</MenuItem></MenuButton
			><span class="mono kit-gap" translate="no">201</span><IconButton
				icon="copy"
				label="{S.copy} 201"
				class="copy-btn"
			/>
		</div>
		<div class="kit-stack">
			<Toolbar>
				{#snippet search()}<SearchField label={S.searchMessages} />{/snippet}
				<IconButton icon="close" label={S.closeSearch} />
				{#snippet end()}<Button>{S.export}</Button>{/snippet}
			</Toolbar>
		</div>
	</section>

	<section class="kit-section" id="kit-menus">
		<h2>{S.menus}</h2>
		<div class="kit-row kit-top">
			<MenuButton label={S.columns} bind:open={menuOpen}>
				<MenuItem icon="edit">{S.edit}</MenuItem>
				<MenuItem icon="tags" class="is-hover">{S.tagsHover}</MenuItem>
				<MenuItem icon="folder" class="is-focus">{S.moveFocus}</MenuItem>
				<MenuDivider />
				<MenuItem icon="delete" danger>{S.deleteDots}</MenuItem>
			</MenuButton>
			<span class="kit-menu-gap"></span>
			<MenuButton label={S.view} class="kit-checkmenu">
				<MenuItem type="checkbox" bind:checked={colModel}>{S.platform}</MenuItem>
				<MenuItem type="checkbox" bind:checked={colSeen}>{S.lastSeen}</MenuItem>
			</MenuButton>
			<ColumnChooser
				columns={chooserCols}
				align="start"
				onchange={(id, visible) =>
					(chooserCols = chooserCols.map((c) => (c.id === id ? { ...c, visible } : c)))}
			/>
		</div>
	</section>

	<section class="kit-section" id="kit-fields">
		<h2>{S.fields}</h2>
		<div class="kit-fields">
			<Field label={S.lDefault} hint={S.hDefault}>
				{#snippet children(f)}<Input {...f} placeholder={S.deskHost} />{/snippet}
			</Field>
			<Field label={S.lFocus}>
				{#snippet children(f)}<Input {...f} class="is-focus" value="pbx.example.com" />{/snippet}
			</Field>
			<Field label={S.lDisabled}>
				{#snippet children(f)}<Input {...f} value="5060" disabled />{/snippet}
			</Field>
			<Field label={S.lInvalid} error={S.eInvalid}>
				{#snippet children(f)}<Input {...f} value="70000" />{/snippet}
			</Field>
			<Field label={S.lSelect}>
				{#snippet children(f)}<Select
						{...f}
						options={[{ value: 'eb', label: 'Europe/Berlin' }]}
						value="eb"
					/>{/snippet}
			</Field>
			<Field label={S.lSearch}>
				{#snippet children(f)}<SearchField id={f.id} label={S.searchExtensions} />{/snippet}
			</Field>
			<Field label={S.lSmallSelect}>
				{#snippet children(f)}<span class="kit-row kit-flush"
						><Select {...f} small class="kit-auto" options={[{ value: 20, label: '20' }]} value={20} /><Button
							size="sm">{S.apply}</Button
						></span
					>{/snippet}
			</Field>
			<Field label={S.lTextarea}>
				{#snippet children(f)}<Textarea {...f} rows={3} value="pool.ntp.org" />{/snippet}
			</Field>
		</div>
	</section>

	<section class="kit-section" id="kit-checks">
		<h2>{S.checks}</h2>
		<div class="kit-row">
			<Checkbox inline label={S.showDeleted} />
			<Checkbox inline label={S.checked} checked />
			<Checkbox inline label={S.lFocus} inputClass="is-focus" />
			<Checkbox inline label={S.lDisabled} disabled />
			<span class="kit-contents">
				<Radio label={S.radio} name="kr" value="a" bind:group={radioRow} />
				<Radio label={S.radio} name="kr" value="b" bind:group={radioRow} />
			</span>
			<Switch inline label={S.online} checked />
		</div>
		<div class="kit-stack">
			<Checkbox label={S.twoFactor} hint={S.twoFactorHint} checked />
		</div>
		<div class="kit-stack">
			<ChoiceList
				label={S.ringStrategy}
				bind:value={mode}
				choices={[
					{ value: 'approval', title: S.approval, description: S.approvalDesc },
					{ value: 'open', title: S.open, description: S.openDesc }
				]}
			/>
		</div>
	</section>

	<section class="kit-section" id="kit-segmented">
		<h2>{S.segmented}</h2>
		<div class="kit-row">
			<span
				class="kit-contents"
				{@attach mark('.filter-btn:nth-child(2)', 'is-hover')}
				{@attach mark('.filter-btn:nth-child(3)', 'is-focus')}
			>
				<SegmentedFilter
					label={S.status}
					bind:value={segValue}
					options={[
						{ value: 'all', label: S.all },
						{ value: 'online', label: S.onlineHover },
						{ value: 'offline', label: S.offlineFocus },
						{ value: 'banned', label: S.banned, disabled: true }
					]}
				/>
			</span>
			<SegmentedFilter
				label={S.view}
				bind:value={viewValue}
				options={[
					{ value: 'list', label: S.list },
					{ value: 'grid', label: S.grid }
				]}
			/>
		</div>
	</section>

	<section class="kit-section" id="kit-tabs">
		<h2>{S.tabs}</h2>
		<div
			class="kit-stack"
			{@attach mark('.tab:nth-child(2)', 'is-hover')}
			{@attach mark('.tab:nth-child(3)', 'is-focus')}
		>
			<Tabs
				label={S.tabs}
				bind:value={tabA}
				tabs={[
					{ id: 'overview', label: S.overview },
					{ id: 'forwarding', label: S.forwardingHover },
					{ id: 'phones', label: S.phonesFocus }
				]}
			/>
		</div>
		<div class="kit-stack" {@attach mark('.tab:nth-child(1)', 'is-focus')}>
			<Tabs
				label={S.tabs}
				bind:value={tabB}
				tabs={[
					{ id: 'overview', label: S.overviewFocus },
					{ id: 'forwarding', label: S.forwarding }
				]}
			/>
		</div>
	</section>

	<section class="kit-section" id="kit-toolbar">
		<h2>{S.toolbar}</h2>
		<div class="kit-stack">
			<Toolbar>
				{#snippet search()}<SearchField label={S.search} placeholder={S.searchExtensions} />{/snippet}
				<SegmentedFilter
					label={S.status}
					value="all"
					options={[
						{ value: 'all', label: S.all },
						{ value: 'online', label: S.online },
						{ value: 'offline', label: S.offline }
					]}
				/>
				{#snippet end()}<Checkbox inline label={S.showDeleted} /><MenuButton label={S.tagsMenu}
						><MenuItem>{S.edit}</MenuItem></MenuButton
					>{/snippet}
			</Toolbar>
		</div>
	</section>

	<section class="kit-section" id="kit-table">
		<h2>{S.table}</h2>
		<div class="kit-stack">
			<Table
				label={S.extensions}
				rows={extensionRows}
				columns={extensionColumns}
				key={(r) => r.id}
				bind:sort
				rowClass={(r) => r.id === '202' && 'selected'}
			/>
		</div>
		<div class="kit-row" {@attach mark('.pagination-btn:nth-child(4)', 'is-hover')}>
			<Pagination page={1} pageCount={3} label={S.pages} />
		</div>
	</section>

	<section class="kit-section" id="kit-inline">
		<h2>{S.inline}</h2>
		<p class="kit-stack">
			{S.inSentence}
			<Button variant="link">{S.resolved}</Button>. {S.notVariant}
		</p>
		<div class="kit-row"><ValueField value="201" label={S.valueField} /></div>
		<div class="kit-row">
			<Status tone="online" label={S.online} /><Status tone="offline" label={S.offline} /><Status
				tone="warning"
				label={S.warning}
			/><Status tone="banned" label={S.banned} />
		</div>
	</section>

	<section class="kit-section" id="kit-dd">
		<h2>{S.dataDisplay}</h2>
		<div class="kit-dd">
			<span class="kit-label">{S.ddGood}</span>
			<span class="kit-sample"
				><Status tone="good" label={S.online} /><Status tone="approved" label={S.approved} /></span
			>
			<code>{S.cStatus}</code>
			<span class="kit-label">{S.ddWaiting}</span>
			<span class="kit-sample"
				><Status tone="waiting" label={S.waiting} /><Status tone="queued" label={S.queued} /></span
			>
			<code>{S.cStatusW}</code>
			<span class="kit-label">{S.ddNeutral}</span>
			<span class="kit-sample"
				><Status tone="neutral" label={S.offline} /><Status tone="rejected" label={S.rejected} /></span
			>
			<code>{S.cStatusN}</code>
			<span class="kit-label">{S.ddWarning}</span>
			<span class="kit-sample"
				><Status tone="warning" label={S.noSignal} /><Status tone="degraded" label={S.degraded} /></span
			>
			<code>{S.cStatusWa}</code>
			<span class="kit-label">{S.ddDanger}</span>
			<span class="kit-sample"
				><Status tone="danger" label={S.failed} /><Status tone="banned" label={S.banned} /></span
			>
			<code>{S.cStatusD}</code>
			<span class="kit-label">{S.ddOnOff}</span>
			<span class="kit-sample"><BooleanStatus value={true} /><BooleanStatus value={false} /></span>
			<code>{S.cBool}</code>
			<span class="kit-label">{S.ddCategory}</span>
			<span class="kit-sample"
				><Tag label={S.localNetwork} /><Tag label={S.provisioningLink} /><Tag label={S.operator} /></span
			>
			<code>{S.cTag}</code>
			<span class="kit-label">{S.ddTagIcon}</span>
			<span class="kit-sample"
				><Tag label={S.scheduled} icon="history" /><Tag label={S.manual} icon="user" /></span
			>
			<code>{S.cTagIcon}</code>
			<span class="kit-label">{S.ddTags}</span>
			<span class="kit-sample"><TagSet tags={['office', 'finance', 'reception desk 2']} /></span>
			<code>{S.cTags}</code>
			<span class="kit-label">{S.ddValues}</span>
			<span class="kit-sample"
				><ValueCopy value="201" /><ValueCopy value="192.0.2.24" copy={false} /><ValueCopy
					value="sip.example.com:5061"
					copy={false}
				/></span
			>
			<code>{S.cValue}</code>
			<span class="kit-label">{S.ddVersion}</span>
			<span class="kit-sample"
				><Version version="v1.4.2" /><span class="text-muted">{S.firmware} <Version version="1.4.2" /></span
				></span
			>
			<code>{S.cVersion}</code>
			<span class="kit-label">{S.ddTime}</span>
			<span class="kit-sample"
				><Time value={ago(3)} /><Time value={ago(0.2)} /><Time value={ago(400)} /><Time
					value={ago(30)}
					relative={false}
					kind="date"
				/></span
			>
			<code>{S.cTime}</code>
			<span class="kit-label">{S.ddPerson}</span>
			<span class="kit-sample"
				><User user={S.erika} /><User user={S.erika} avatar /><User
					user={S.max}
					avatar
					picture={PICTURE}
				/></span
			>
			<code>{S.cUser}</code>
			<span class="kit-label">{S.ddAvatars}</span>
			<span class="kit-sample">
				{#each [S.ben, S.zoe, S.noah, S.eva, S.tom, S.admin] as n (n)}<Avatar user={n} />{/each}
				<Avatar user={S.erika} size="md" /><Avatar user={S.erika} size="lg" /><Avatar
					user={S.max}
					size="lg"
					picture={PICTURE}
				/>
			</span>
			<code>{S.cAvatar}</code>
			<span class="kit-label">{S.ddNoValue}</span>
			<span class="kit-sample"><Empty /><Empty word={S.never} /><TagSet tags={[]} /></span>
			<code>{S.cEmpty}</code>
			<span class="kit-label">{S.ddNumbers}</span>
			<span class="kit-sample"
				><span class="tabular">{formatNumber(12345)}</span><span class="tabular"
					>{formatBytes(1610612736)}</span
				><span class="tabular">{formatDuration(183900)}</span><span class="tabular"
					>{formatPercent(62.4)}</span
				></span
			>
			<code>{S.cNumbers}</code>
		</div>

		<h3 class="kit-h3">{S.pendingPhone}</h3>
		<div class="kit-stack">
			<Table label={S.pendingPhone} rows={pendingRows} columns={pendingColumns} key={(r) => r.id} />
		</div>
		<h3 class="kit-h3">{S.anExtension}</h3>
		<div class="kit-stack">
			<Table label={S.anExtension} rows={detailRows} columns={detailColumns} key={(r) => r.id} />
		</div>
		<h3 class="kit-h3">{S.numbersTable}</h3>
		<div class="kit-stack">
			<Table label={S.calls} rows={numRows} columns={numColumns} key={(r) => r.caller} />
		</div>
	</section>

	<section class="kit-section" id="kit-sheets">
		<h2>{S.sheets}</h2>
		<div class="kit-row">
			<Button id="kit-open-sheet" onclick={() => (sheetOpen = true)}>{S.openSheet}</Button>
			<Button id="kit-open-wide" onclick={() => (wideOpen = true)}>{S.openWide}</Button>
			<Button id="kit-open-dialog" onclick={() => (dialogOpen = true)}>{S.openDialog}</Button>
			<Button id="kit-open-stacked" onclick={openStacked}>{S.openStacked}</Button>
		</div>
	</section>

	<!-- ═════ The other components ═════ -->

	<section class="kit-section" id="x-fields">
		<h2>{S.moreFields}</h2>
		<div class="kit-fields">
			<div>
				<Field label={S.timeout} hint={S.timeoutHint} effect={S.appliesNew} width="short">
					{#snippet children(f)}<Input {...f} type="number" value="30" />{/snippet}
				</Field>
				<Field label={S.relayPort} effect={S.afterRestart} effectTone="restart" width="short">
					{#snippet children(f)}<Input {...f} type="number" value="5060" />{/snippet}
				</Field>
			</div>
			<div>
				<Checkbox
					label={S.useProxy}
					hint={S.useProxyHint}
					bind:checked={proxy}
					{...showWhenControl('kit-proxy', proxy)}
				/>
				<ShowWhen id="kit-proxy" when={proxy}>
					<Field label={S.proxyHost} width="host">
						{#snippet children(f)}<Input {...f} value="proxy.example.com:5060" />{/snippet}
					</Field>
				</ShowWhen>
				<Checkbox
					label={S.useProxy}
					bind:checked={proxyOff}
					{...showWhenControl('kit-proxy-off', proxyOff)}
				/>
				<ShowWhen id="kit-proxy-off" when={proxyOff}>
					<Field label={S.proxyHost}>
						{#snippet children(f)}<Input {...f} />{/snippet}
					</Field>
				</ShowWhen>
			</div>
			<Field label={S.accent}>
				{#snippet children(f)}<ColorField {...f} label={S.accent} bind:value={accent} />{/snippet}
			</Field>
			<Field label={S.logo} hint={S.logoHint}>
				{#snippet children(f)}<FilePicker {...f} accept="image/png,image/svg+xml" />{/snippet}
			</Field>
		</div>
	</section>

	<section class="kit-section" id="x-forms">
		<h2>{S.forms}</h2>
		<!-- Each bar in its own box: a dirty bar sticks only inside its parent, so it stays in its row -->
		<div class="kit-stack">
			<div><SaveBar label={S.saveSignIn} /></div>
			<div><SaveBar label={S.saveSignIn} dirty /></div>
			<div><SaveBar label={S.saveSignIn} status={{ state: 'saved', message: S.saved }} /></div>
			<div><SaveBar label={S.saveSignIn} dirty status={{ state: 'error', message: S.couldNotSave }} /></div>
		</div>
		<div class="kit-row">
			<FormStatus message={S.testing} /><FormStatus message={S.reached} tone="ok" /><FormStatus
				message={S.couldNotSave}
				tone="error"
			/>
		</div>
		<div class="kit-stack">
			<CountLine text={S.countLine} values={{ count: 6, online: 3 }} />
		</div>
		<div class="kit-stack">
			<DangerZone
				title={S.reset}
				note={S.resetNote}
				rows={[
					{ title: S.regenTitle, consequence: S.regenDesc, action: S.regen, onclick: () => {} },
					{ title: S.wipeTitle, consequence: S.wipeDesc, action: S.wipe, onclick: () => {}, disabled: true }
				]}
			/>
		</div>
	</section>

	<section class="kit-section" id="x-group-map">
		<h2>{S.groupMap}</h2>
		{#each mapStates as sample, i (i)}
			<h3 class="kit-h3">{sample.label}</h3>
			<div class="kit-stack">
				<GroupMapEditor
					id="kit-group-map-{i}"
					rows={sample.rows}
					roles={mapRoles}
					departments={mapDepartments}
					systemRoles={mapSystemRoles}
					disabled={sample.disabled}
					onchange={(rows) => (sample.rows = rows)}
				/>
			</div>
		{/each}
	</section>

	<section class="kit-section" id="x-feedback">
		<h2>{S.feedback}</h2>
		<div class="kit-toasts">
			<Toast toast={{ id: 90001, type: 'success', title: S.tSaved, message: S.tRenamed }} />
			<Toast toast={{ id: 90002, type: 'error', title: S.tCouldNot, message: S.tNoAnswer }} />
			<Toast toast={{ id: 90003, type: 'warning', title: S.warning, message: S.tRestart }} />
			<Toast toast={{ id: 90004, type: 'info', message: S.tOffline }} />
			<Toast toast={{ id: 90005, type: 'success', message: S.tNoTitle }} />
		</div>
		<div class="kit-stack kit-gap-y">
			<Notice message={S.nInfo} />
			<Notice tone="warning" message={S.nWarning} />
			<Notice tone="danger" message={S.nDanger} />
			<Notice tone="ok" message={S.nOk} />
			<Notice tone="warning" title={S.nTitle} message={S.nTitleMsg} />
		</div>
		<ul class="attention-list">
			<li>
				<AttentionRow
					tone="critical"
					title={S.aMail}
					detail={S.aMailDetail}
					action={S.aMailAction}
					href="#x-feedback"
				/>
			</li>
			<li>
				<AttentionRow
					tone="warning"
					title={S.aEmergency}
					detail={S.aEmergencyDetail}
					action={S.aEmergencyAction}
					onclick={() => {}}
				/>
			</li>
			<li><AttentionRow tone="warning" title={S.aEmergency} /></li>
		</ul>
		<div class="kit-stack">
			<States kind="loading" message={S.loadingRequests} />
			<States kind="empty" message={S.noRequests} />
			<States kind="error" message={S.couldNotLoad} retryLabel={S.tryAgain} onretry={() => {}} />
		</div>
	</section>

	<section class="kit-section" id="x-disclosure">
		<h2>{S.disclosure}</h2>
		<div class="kit-stack">
			<Disclosure title={S.serverDetails} meta={S.threeRules}><p>{S.disclosureBody}</p></Disclosure>
			<Disclosure title={S.openDisclosure} open level={3}><p>{S.disclosureBody}</p></Disclosure>
		</div>
	</section>

	<section class="kit-section" id="x-pagination">
		<h2>{S.paginationBar}</h2>
		<div class="kit-stack">
			<Pagination bind:page bind:pageSize total={312} pageSizes={[25, 50, 100]} label={S.pages} />
		</div>
	</section>

	<section class="kit-section" id="x-people">
		<h2>{S.people}</h2>
		<div class="kit-row">
			<Avatar user={S.erika} /><Avatar user={S.erika} size="md" /><Avatar user={S.erika} size="lg" />
			<Avatar user={S.max} picture={PICTURE} /><Avatar user={S.max} size="md" picture={PICTURE} /><Avatar
				user={S.max}
				size="lg"
				picture={PICTURE}
			/>
			<Avatar user={S.symbols} /><Avatar user={S.symbols} size="md" /><Avatar user={S.symbols} size="lg" />
		</div>
		<div class="kit-row">
			<Avatar user={S.zoe} size="md" presence="online" presenceLabel={S.online} />
			<Avatar user={S.noah} size="md" presence="away" presenceLabel={S.away} />
			<Avatar user={S.eva} size="md" presence="busy" presenceLabel={S.busy} />
			<Avatar user={S.tom} size="md" presence="offline" presenceLabel={S.offline} />
			<Avatar user={S.max} size="lg" picture={PICTURE} presence="online" presenceLabel={S.online} />
			<Avatar user={S.ben} presence="offline" presenceLabel={S.offline} />
		</div>
		<div class="kit-row">
			<span class="kit-pair"><Presence status="online" />{S.online}</span>
			<span class="kit-pair"><Presence status="away" />{S.away}</span>
			<span class="kit-pair"><Presence status="busy" />{S.busy}</span>
			<span class="kit-pair"><Presence status="offline" />{S.offline}</span>
			<User user={S.zoe} avatar presence="online" presenceLabel={S.online} />
			<User user={S.erika} avatar size="md" />
		</div>
	</section>

	<section class="kit-section" id="x-values">
		<h2>{S.values}</h2>
		<div class="kit-stack kit-gap-y">
			<span><ValueField value="QmFzZTY0IHNlcnZlciBrZXkgZm9yIHRoZSBraXQ=" label={S.serverKey} /></span>
			<span><ValueField value="QmFzZTY0IHNlcnZlciBrZXkgZm9yIHRoZSBraXQ=" label={S.serverKey} hidden /></span>
			<span class="kit-narrow"
				><ValueField value="https://pbx.example.com/p/8f3a2c1e9b7d4a60" label={S.config} /></span
			>
		</div>
		<div class="kit-stack">
			<Facts
				items={[
					{ label: S.version, value: '1.4.2' },
					{ label: S.status, value: factStatus },
					{ label: S.uptime, value: factTime },
					{ label: S.relay, value: factValue },
					{ label: S.proxyHost, value: '', empty: S.notSet },
					{ label: S.port, value: null }
				]}
			/>
		</div>
		<div class="kit-meters">
			<Meter value={0} /><Meter value={40} /><Meter value={62.4} /><Meter value={86} /><Meter
				value={97}
			/><Meter value={31} max={50} text="31 / 50" /><Meter value={null} />
		</div>
		<div class="kit-stack">
			<ShareBar
				label={S.extensionsShare}
				parts={[
					{ value: 21, label: S.online, tone: 'ok' },
					{ value: 9, label: S.offline, tone: 'muted' },
					{ value: 2, label: S.noSignal, tone: 'warning' },
					{ value: 1, label: S.banned, tone: 'danger' },
					{ value: 0, label: S.rejected, tone: 'muted' }
				]}
			/>
		</div>
	</section>

	<section class="kit-section" id="x-text">
		<h2>{S.text}</h2>
		<div class="kit-stack">
			<CodeBlock title={S.install} code={S.codePs} />
		</div>
		<div class="kit-stack">
			<CodeBlock code={S.codeSh} />
		</div>
		<div class="kit-stack">
			<Steps items={[S.step1, S.step2, stepWithCode]} />
		</div>
		<div class="kit-row">
			<LangFlag code="en" name={S.english} /><LangFlag code="de" name={S.german} /><LangFlag
				code="ar"
				name={S.arabic}
			/><LangFlag code="zh-TW" name={S.chineseTw} /><LangFlag code="eo" name={S.unmapped} /><LangFlag
				code="fr"
			/>
		</div>
		<div class="kit-row">
			<QR text="https://pbx.example.com/app/sign-in?code=4f2a9c" label={S.qrLabel} />
			<QR text="https://pbx.example.com/app" label={S.qrLabel} size={120} />
		</div>
	</section>

	<section class="kit-section" id="x-lists">
		<h2>{S.lists}</h2>
		<div class="kit-stack">
			<RowList>
				<ListRow title={S.missedCalls} sub={S.missedCallsSub} count={3} href="#x-lists" />
				<ListRow title={S.helpRequests} sub={S.helpSub} count={1} mark="danger" href="#x-lists" />
				<ListRow title={S.buttonRow} sub={S.buttonRowSub} mark="info" onclick={() => {}} />
				<ListRow
					title={S.withActions}
					sub={S.withActionsSub}
					start={rowAvatar}
					end={rowEnd}
					actions={rowActions}
					href="#x-lists"
				/>
				<ListRow title={S.current} sub={S.plainSub} current onclick={() => {}} end={rowEnd} />
				<ListRow title={S.plainRow} sub={S.plainSub} mark="warning" />
				<ListRow title={S.noAlerts} empty />
			</RowList>
		</div>
		<div class="kit-stack">
			<Split listLabel={S.chat}>
				{#snippet list()}
					<RowList>
						<ListRow title={S.zoe} sub={S.tRenamed} start={rowAvatar} current onclick={() => {}} />
						<ListRow title={S.noah} sub={S.tOffline} onclick={() => {}} />
					</RowList>
				{/snippet}
				{#snippet detail()}<p class="kit-pad">{S.pickConversation}</p>{/snippet}
			</Split>
		</div>
	</section>

	<section class="kit-section" id="x-table">
		<h2>{S.tableStates}</h2>
		<div class="kit-stack">
			<Table
				label={S.extensions}
				rows={extensionRows}
				columns={selColumns}
				key={(r) => r.id}
				bind:sort
				selectable
				bind:selection
				selectAllLabel={S.selectAll}
				onrowclick={() => {}}
			/>
		</div>
		<div class="kit-stack">
			<Table
				label={S.extensions}
				rows={[]}
				columns={extensionColumns}
				key={(r) => r.id}
				loading
				loadingText={S.loadingExtensions}
			/>
		</div>
		<div class="kit-stack">
			<Table label={S.extensions} rows={[]} columns={extensionColumns} key={(r) => r.id} emptyText={S.noExtensions} />
		</div>
		<div class="kit-stack">
			<Table
				label={S.extensions}
				rows={[]}
				columns={extensionColumns}
				key={(r) => r.id}
				error={S.couldNotLoadExtensions}
				onretry={() => {}}
			/>
		</div>
	</section>

	<section class="kit-section" id="x-office-hours">
		<h2>{S.officeHours}</h2>
		<div class="kit-row">
			<HoursStatus
				value={{
					state: 'open',
					reason: 'hours',
					holiday: '',
					open_day: '',
					until: '2027-03-05T16:00:00.000Z',
					next: 'closed',
					time_zone: 'Europe/Berlin'
				}}
			/>
			<HoursStatus
				value={{
					state: 'break',
					reason: 'break',
					holiday: '',
					open_day: '',
					until: '2027-03-05T11:30:00.000Z',
					next: 'open',
					time_zone: 'Europe/Berlin'
				}}
			/>
			<HoursStatus
				value={{
					state: 'holiday',
					reason: 'holiday',
					holiday: 'Good Friday',
					open_day: '',
					until: null,
					next: '',
					time_zone: 'Europe/Berlin'
				}}
			/>
			<HoursStatus
				value={{ state: 'closed', reason: 'override', holiday: '', open_day: '', until: null, next: '', time_zone: 'Europe/Berlin' }}
			/>
		</div>
		<WeekEditor bind:hours={kitHours} bind:breaks={kitBreaks} />
		<WeekEditor hours={kitHours} breaks={kitBreaks} disabled />
		<WeekEditor hours={kitHours} breaks={kitBreaks} disabled now={{ day: 'wednesday', minutes: 600 }} />
		{#each kitPaths as p, i (i)}
			<PathLine path={p} />
		{/each}
		<div class="kit-narrow">
			<DestinationPicker
				aria-label={S.officeHours}
				targets={kitTargets}
				none="-"
				bind:value={kitDestination}
			/>
		</div>
	</section>

	<section class="kit-section" id="x-charts">
		<h2>{S.charts}</h2>
		<div class="kit-stack">
			<Chart
				kind="line"
				label={S.lineLabel}
				summary={S.lineSummary}
				labels={DAYS}
				xHeading={S.day}
				series={[
					{ name: S.windowsS, values: [7, 8, 9, 11, 10, 6, 5] },
					{ name: S.linuxS, values: [3, 3, 4, 3, null, 2, 2] }
				]}
			/>
		</div>
		<div class="kit-stack">
			<Chart
				kind="columns"
				label={S.colLabel}
				summary={S.colSummary}
				labels={DAYS}
				xHeading={S.day}
				series={[{ name: S.connections, values: [12, 31, 18, 22, 9, 2, 0] }]}
			/>
		</div>
	</section>

	<CallerKit />
</div>

{#if sheetOpen}
	<Sheet
		title={S.sheetTitle}
		subtitle={S.sheetSub}
		status={S.reached}
		statusTone="ok"
		onclose={() => {
			sheetOpen = false;
			stackedOpen = false;
		}}
	>
		<form class="kit-form" onsubmit={(e) => e.preventDefault()}>
			<Field label={S.displayName} hint={S.displayNameHint}>
				{#snippet children(f)}<Input {...f} value="Reception PC" />{/snippet}
			</Field>
			<FormSection title={S.connection}>
				<Field label={S.technology} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={[
								{ value: 'rdp', label: 'RDP' },
								{ value: 'vnc', label: 'VNC' }
							]}
							value="rdp"
						/>{/snippet}
				</Field>
				<Field label={S.host} width="host">
					{#snippet children(f)}<Input {...f} value="sip.example.com" />{/snippet}
				</Field>
				<Field label={S.port} width="short">
					{#snippet children(f)}<Input {...f} type="number" value="3389" />{/snippet}
				</Field>
			</FormSection>
			<FormSection title={S.signIn}>
				<Field label={S.password} width="host">
					{#snippet children(f)}<Select
							{...f}
							options={[
								{ value: 'ask', label: S.askEvery },
								{ value: 'save', label: S.saveOnServer }
							]}
							value="save"
						/>{/snippet}
				</Field>
				<Field label={S.savedPassword} hint={S.savedPasswordHint} width="medium">
					{#snippet children(f)}<Input {...f} type="password" value="xxxxxxxx" />{/snippet}
				</Field>
			</FormSection>
		</form>
		{#snippet footer()}
			<Button class="sheet-footer-start" onclick={() => (sheetOpen = false)}>{S.cancel}</Button>
			<Button>{S.testConnection}</Button>
			<Button variant="primary" onclick={() => (sheetOpen = false)}>{S.save}</Button>
		{/snippet}
	</Sheet>
{/if}

{#if wideOpen}
	<Sheet title={S.wideTitle} subtitle={S.wideSub} wide status="" onclose={() => (wideOpen = false)}>
		<Table label={S.extensions} rows={extensionRows} columns={extensionColumns} key={(r) => r.id} />
		{#snippet footer()}
			<Button class="sheet-footer-start" onclick={() => (wideOpen = false)}>{S.cancel}</Button>
			<Button variant="primary" onclick={() => (wideOpen = false)}>{S.save}</Button>
		{/snippet}
	</Sheet>
{/if}

{#if dialogOpen}
	<Dialog title={S.dialogTitle} message={S.dialogMessage} onclose={() => (dialogOpen = false)}>
		{#snippet footer()}
			<Button onclick={() => (dialogOpen = false)}>{S.cancel}</Button>
			<Button variant="danger" onclick={() => (dialogOpen = false)}>{S.deleteExtension}</Button>
		{/snippet}
	</Dialog>
{/if}

{#if stackedOpen}
	<Dialog title={S.discardTitle} message={S.discardMessage} onclose={() => (stackedOpen = false)}>
		{#snippet footer()}
			<Button onclick={() => (stackedOpen = false)}>{S.cancel}</Button>
			<Button variant="danger" onclick={() => (stackedOpen = false)}>{S.discard}</Button>
		{/snippet}
	</Dialog>
{/if}

<style>
	/* Kit layout only (as in ui-kit.html): nothing here styles a component */
	/* The shell's <main> gives the page its padding */
	.kit {
		min-width: 0;
	}
	.kit-title {
		margin-bottom: var(--space-5);
	}
	.kit-section > h2 {
		margin-top: var(--space-6);
	}
	.kit-section:first-of-type > h2 {
		margin-top: 0;
	}
	.kit-h3 {
		margin-top: var(--space-5);
	}
	.kit-row {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		margin-top: var(--space-3);
	}
	/* Room for the open menu under its button */
	.kit-row.kit-top {
		align-items: flex-start;
		min-height: 230px;
	}
	.kit-row.kit-flush {
		margin: 0;
	}
	.kit-stack {
		margin-top: var(--space-3);
	}
	.kit-gap-y {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: var(--space-3);
	}
	.kit-gap-y > :global(.notice) {
		align-self: stretch;
	}
	.kit-contents {
		display: contents;
	}
	.kit-gap {
		margin-inline-start: var(--space-5);
	}
	.kit-menu-gap {
		width: 240px;
	}
	.kit-grid {
		display: grid;
		grid-template-columns: 9rem repeat(4, max-content);
		align-items: center;
		gap: var(--space-3) var(--space-4);
		margin-top: var(--space-3);
	}
	.kit-grid.kit-grid-5 {
		grid-template-columns: 9rem repeat(5, max-content);
	}
	.kit-label {
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.kit-head {
		color: var(--text-muted);
		font-size: var(--text-xs);
	}
	.kit-fields {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: var(--space-4);
		margin-top: var(--space-3);
	}
	.kit-row :global(.kit-auto) {
		width: auto;
	}
	.kit-dd {
		display: grid;
		grid-template-columns: 10rem minmax(0, 1fr) minmax(0, 1.3fr);
		align-items: center;
		gap: var(--space-3) var(--space-4);
		margin-top: var(--space-3);
	}
	.kit-sample {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-4);
		min-width: 0;
	}
	.kit-dd > code {
		color: var(--text-muted);
		font-size: var(--text-sm);
		overflow-wrap: anywhere;
	}
	.kit-toasts {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: var(--space-3);
		margin-top: var(--space-3);
	}
	.kit-pair {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
	}
	.kit-meters {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
		gap: var(--space-3) var(--space-5);
		margin-top: var(--space-3);
	}
	.kit-narrow {
		display: block;
		max-width: 360px;
	}
	.kit-pad {
		padding: var(--space-4);
		color: var(--text-muted);
	}
	.kit-form {
		display: block;
	}
	@media (max-width: 640px) {
		.kit-dd,
		.kit-fields {
			grid-template-columns: minmax(0, 1fr);
		}
		.kit-dd {
			gap: var(--space-1) 0;
		}
		.kit-dd > code {
			margin-bottom: var(--space-3);
		}
		.kit-grid,
		.kit-grid.kit-grid-5 {
			overflow-x: auto;
		}
	}
</style>
