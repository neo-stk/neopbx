<!--
  One IVR menu (/receptionists/<id>, ivr.view), saved as one form
  (ivr.edit):

  - The key table: what each key does (a destination, play the menu
    again, end the call, go back, choose a language, dial by name) and what the spoken
    menu says for it.
  - Greetings per language: a prompt, or an uploaded recording that plays
    instead (uploaded, listened to and removed at once).
  - Behaviour: dialling an extension during the menu, how long it waits,
    how often it repeats, how many wrong keys it takes, and where the call
    goes then. Languages by the caller's number. Office hours.
  - Delete, apart at the end; the server refuses while something sends
    calls to the menu.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import {
		allAnnouncements,
		allPromptSets,
		type Announcement,
		type PromptSet
	} from '#lib/api/announcements.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { announcementPrompts, promptText } from '#lib/callflows/names.ts';
	import {
		allExtensions,
		allMenus,
		deleteMenu,
		getMenu,
		updateMenu,
		type Extension,
		type IVRLanguageRule,
		type IVRMenu,
		type IVROption
	} from '#lib/api/ivr.ts';
	import { allSchedules, type Schedule } from '#lib/api/schedules.ts';
	import { listVoicemailTargets, type DestinationOption } from '#lib/api/trunks.ts';
	import { formatNumber, formatWords } from '#lib/i18n/format.ts';
	import type { FromMenu } from '#lib/api/callflows.ts';
	import FlowFromMenuSheet, { LEFT_KEY } from './FlowFromMenuSheet.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import DestinationPicker from '#lib/ivr/DestinationPicker.svelte';
	import HoursRouting from '#lib/ivr/HoursRouting.svelte';
	import {
		ACTIONS,
		ACTION_KEY,
		GREETING_PROMPTS,
		KEYS,
		OPTION_PROMPTS,
		cleanOptions,
		destOf,
		destValue,
		newOption,
		optionProblem,
		targets,
		validPattern
	} from '#lib/ivr/menu.ts';
	import { link } from '#lib/nav.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can, canWrite, session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Field from '#lib/ui/Field.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import GreetingRecording from './GreetingRecording.svelte';

	const allowed = can('ivr.view');
	const id = $derived(page.params.id ?? '');
	const canEdit = canWrite('ivr.edit');
	const canFlow = canWrite('callflow.edit');

	let menu = $state.raw<IVRMenu | null>(null);
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	let extensions = $state.raw<Extension[]>([]);
	let menus = $state.raw<IVRMenu[]>([]);
	let boxes = $state.raw<DestinationOption[]>([]);
	let schedules = $state.raw<Schedule[]>([]);
	let announcements = $state.raw<Announcement[]>([]);
	let promptSets = $state.raw<PromptSet[]>([]);

	interface Values {
		name: string;
		language: string;
		prompt_set_id: string;
		greetings: { language: string; prompt: string }[];
		options: IVROption[];
		language_rules: IVRLanguageRule[];
		direct_dial: boolean;
		timeout_seconds: number;
		repeats: number;
		max_invalid: number;
		timeout_destination: string;
		invalid_destination: string;
		schedule_id: string;
		closed: string;
		breakTo: string;
		holiday: string;
	}

	function valuesOf(m: IVRMenu): Values {
		return {
			name: m.name,
			language: m.language,
			prompt_set_id: m.prompt_set_id,
			greetings: m.greetings.map((g) => ({ language: g.language, prompt: g.prompt })),
			options: m.options,
			language_rules: m.language_rules,
			direct_dial: m.direct_dial,
			timeout_seconds: m.timeout_seconds,
			repeats: m.repeats,
			max_invalid: m.max_invalid,
			timeout_destination: destValue(m.timeout_destination),
			invalid_destination: destValue(m.invalid_destination),
			schedule_id: m.schedule_id,
			closed: destValue(m.closed_destination),
			breakTo: destValue(m.break_destination),
			holiday: destValue(m.holiday_destination)
		};
	}

	const form = createForm<Values>({
		initial: {
			name: '',
			language: '',
			prompt_set_id: '',
			greetings: [],
			options: [],
			language_rules: [],
			direct_dial: false,
			timeout_seconds: 5,
			repeats: 2,
			max_invalid: 3,
			timeout_destination: '',
			invalid_destination: '',
			schedule_id: '',
			closed: '',
			breakTo: '',
			holiday: ''
		},
		validate: (v) => ({
			name: v.name.trim() ? undefined : t('ivr.name_required'),
			options: v.options.some((o) => optionProblem(o, v.options)) ? t('ivr.options_invalid') : undefined,
			language_rules: v.language_rules.some((r) => !validPattern(r.caller_pattern) || !r.language)
				? t('ivr.rules_invalid')
				: undefined
		}),
		submit: async (v) => {
			if (!menu) return;
			try {
				const saved = await updateMenu(menu.id, {
					name: v.name.trim(),
					language: v.language,
					prompt_set_id: v.prompt_set_id,
					greetings: v.greetings,
					options: cleanOptions(v.options),
					language_rules: v.language_rules,
					direct_dial: v.direct_dial,
					timeout_seconds: Number(v.timeout_seconds),
					repeats: Number(v.repeats),
					max_invalid: Number(v.max_invalid),
					timeout_destination: destOf(v.timeout_destination),
					invalid_destination: destOf(v.invalid_destination),
					schedule_id: v.schedule_id,
					closed_destination: v.schedule_id ? destOf(v.closed) : null,
					break_destination: v.schedule_id ? destOf(v.breakTo) : null,
					holiday_destination: v.schedule_id ? destOf(v.holiday) : null
				});
				menu = saved;
				return valuesOf(saved);
			} catch (err) {
				throw new FormError(failureText(err, t('ivr.save_failed')) ?? '');
			}
		}
	});

	async function load() {
		try {
			const m = await getMenu(id);
			menu = m;
			form.reset(valuesOf(m));
			loadError = null;
			notFound = false;
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('ivr.load_failed');
		}
	}

	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => {
			menu = null;
			void load();
		});
	});

	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		allExtensions(ctrl.signal).then(
			(x) => (extensions = x),
			() => (extensions = [])
		);
		allMenus(ctrl.signal).then(
			(m) => (menus = m),
			() => (menus = [])
		);
		listVoicemailTargets(ctrl.signal).then(
			(b) => (boxes = b),
			() => (boxes = [])
		);
		if (can('prompt.view')) {
			allAnnouncements(ctrl.signal).then(
				(a) => (announcements = a),
				() => (announcements = [])
			);
			allPromptSets(ctrl.signal).then(
				(s) => (promptSets = s),
				() => (promptSets = [])
			);
		}
		if (can('officehours.view'))
			allSchedules(ctrl.signal).then(
				(s) => (schedules = s),
				() => (schedules = [])
			);
		return () => ctrl.abort();
	});

	$effect(() => setPageTitle(menu?.name ?? null));

	const places = $derived(targets(extensions, menus, boxes, menu?.id ?? ''));
	const languages = $derived(session.raw?.lang.available ?? []);
	const languageOptions = $derived(languages.map((l) => ({ value: l.code, label: l.native })));
	const languageName = (code: string) => languages.find((l) => l.code === code)?.native ?? code;

	/* ── The key table ── */

	function addOption() {
		const o = newOption(form.values.options);
		if (o) form.values.options = [...form.values.options, o];
	}
	function setOption(i: number, change: Partial<IVROption>) {
		form.values.options = form.values.options.map((o, j) => (j === i ? { ...o, ...change } : o));
	}
	function removeOption(i: number) {
		form.values.options = form.values.options.filter((_, j) => j !== i);
	}
	const keyOptions = (own: string) =>
		KEYS.filter((k) => k === own || !form.values.options.some((o) => o.key === k)).map((k) => ({
			value: k,
			label: k
		}));
	const actionOptions = $derived(ACTIONS.map((a) => ({ value: a, label: t(ACTION_KEY[a]) })));
	const announcementOptions = $derived(
		announcementPrompts(announcements).map((p) => ({ value: p.key, label: promptText(p) }))
	);
	const promptOptions = $derived([
		{ value: '', label: t('ivr.prompt_none') },
		...OPTION_PROMPTS.map((p) => ({ value: p.value, label: t(p.key) })),
		...announcementOptions
	]);
	const greetingOptions = $derived([
		{ value: '', label: t('ivr.prompt_none') },
		...GREETING_PROMPTS.map((p) => ({ value: p.value, label: t(p.key) })),
		...announcementOptions
	]);
	/** A prompt the list lacks stays selectable as it is, so opening the page changes nothing */
	const withOwn = (options: { value: string; label: string }[], own: string) =>
		options.some((o) => o.value === own) ? options : [...options, { value: own, label: own }];
	/** An empty choice plays the default set, so that set has one entry: the empty one, or its own where the menu names it */
	const setOptions = $derived.by(() => {
		const standard = promptSets.find((s) => s.plays_unnamed);
		const named = !!standard && form.values.prompt_set_id === standard.id;
		return [
			...(named ? [] : [{ value: '', label: standard?.name ?? t('ivr.prompt_set_none') }]),
			...promptSets.filter((s) => named || s !== standard).map((s) => ({ value: s.id, label: s.name }))
		];
	});
	const optionError = (o: IVROption) => {
		switch (optionProblem(o, form.values.options)) {
			case 'key':
				return t('ivr.option_key_twice');
			case 'destination':
				return t('ivr.option_destination_missing');
			case 'language':
				return t('ivr.option_language_missing');
		}
		return '';
	};

	/* ── Greetings and their recordings ── */

	function addGreeting() {
		const free = languages.find((l) => !form.values.greetings.some((g) => g.language === l.code));
		if (free)
			form.values.greetings = [...form.values.greetings, { language: free.code, prompt: 'ivr.welcome' }];
	}
	function removeGreetingRow(i: number) {
		form.values.greetings = form.values.greetings.filter((_, j) => j !== i);
	}
	const greetingLanguageOptions = (own: string) => [
		...(own === '' ? [{ value: '', label: t('ivr.greeting_default') }] : []),
		...languages
			.filter((l) => l.code === own || !form.values.greetings.some((g) => g.language === l.code))
			.map((l) => ({ value: l.code, label: l.native }))
	];
	/* ── Languages by the caller's number ── */

	function addRule() {
		form.values.language_rules = [
			...form.values.language_rules,
			{ caller_pattern: '+43*', language: languages[0]?.code ?? 'en' }
		];
	}
	function setRule(i: number, change: Partial<IVRLanguageRule>) {
		form.values.language_rules = form.values.language_rules.map((r, j) =>
			j === i ? { ...r, ...change } : r
		);
	}
	function removeRule(i: number) {
		form.values.language_rules = form.values.language_rules.filter((_, j) => j !== i);
	}

	/* ── Turn into a call flow ── */

	let toFlow = $state(false);
	function flowMade(made: FromMenu) {
		toFlow = false;
		const said = [made.published ? t('ivr.to_flow_done') : t('ivr.to_flow_draft')];
		if (made.moved) said.push(t('ivr.to_flow_moved', { count: formatNumber(made.moved) }));
		if (made.skipped) said.push(t('ivr.to_flow_skipped', { count: formatNumber(made.skipped) }));
		if (made.left.length)
			said.push(t('ivr.to_flow_left', { list: formatWords(made.left.map((x) => t(LEFT_KEY[x] ?? x))) }));
		toast.success(said.join(' '));
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(link(`/admin/incoming-calls/call-flows/${made.id}`));
	}

	/* ── Delete ── */

	let busy = $state('');
	async function removeMenu() {
		if (!menu) return;
		const ok = await confirm({
			title: t('ivr.delete_title'),
			message: t('ivr.delete_confirm', { name: menu.name, number: menu.number }),
			confirmLabel: t('ivr.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		busy = 'delete';
		try {
			await deleteMenu(menu.id);
			toast.success(t('ivr.deleted_done', { name: menu.name }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/incoming-calls/menus'));
		} catch (err) {
			toast.error(failureText(err, t('ivr.action_failed')) ?? '');
		} finally {
			busy = '';
		}
	}

	const timeoutOptions = [3, 5, 8, 10, 15, 20, 30, 60].map((n) => ({ value: n, label: String(n) }));
	const repeatOptions = [0, 1, 2, 3, 4, 5].map((n) => ({ value: n, label: String(n) }));
	const invalidOptions = [1, 2, 3, 4, 5].map((n) => ({ value: n, label: String(n) }));
</script>

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('ivr.not_found_title')}</h1></div>
		<p>{t('ivr.not_found')}</p>
		<p>
			<Button href={link('/admin/incoming-calls/menus')} icon={ICONS.open}>{t('ivr.back_to_list')}</Button>
		</p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !menu}
	<div class="page"><States kind="loading" message={t('ivr.loading_one')} /></div>
{:else}
	<div class="page menu-page">
		<div class="page-head">
			<h1>{menu.name}</h1>
			<p class="page-description">{t('ivr.detail_description', { number: menu.number })}</p>
			{#if canFlow}
				<Button icon={ICONS.open} onclick={() => (toFlow = true)}>{t('ivr.to_flow')}</Button>
			{/if}
		</div>
		{#if toFlow}
			<FlowFromMenuSheet {menu} onclose={() => (toFlow = false)} ondone={flowMade} />
		{/if}

		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			<fieldset class="plain" disabled={!canEdit}>
				<section class="section" aria-labelledby="keys-title">
					<div class="section-head">
						<h2 id="keys-title">{t('ivr.keys_title')}</h2>
						{#if canEdit && form.values.options.length < KEYS.length}
							<Button class="add-option" size="sm" icon={ICONS.add} onclick={addOption}
								>{t('ivr.add_key')}</Button
							>
						{/if}
					</div>
					<p class="note">{t('ivr.keys_note')}</p>
					{#if !form.values.options.length}
						<p class="empty">{t('ivr.keys_empty')}</p>
					{:else}
						<div class="table-wrap">
							<table class="keys">
								<caption class="sr-only">{t('ivr.keys_title')}</caption>
								<thead>
									<tr>
										<th scope="col">{t('ivr.key')}</th>
										<th scope="col">{t('ivr.action')}</th>
										<th scope="col">{t('ivr.target')}</th>
										<th scope="col">{t('ivr.says')}</th>
										<th scope="col"><span class="sr-only">{t('ivr.remove')}</span></th>
									</tr>
								</thead>
								<tbody>
									{#each form.values.options as o, i (i)}
										{@const why = optionError(o)}
										<tr class="option" data-key={o.key}>
											<td>
												<Select
													small
													class="option-key"
													aria-label={t('ivr.key_of', { n: formatNumber(i + 1) })}
													options={keyOptions(o.key)}
													value={o.key}
													onchange={(e) => setOption(i, { key: e.currentTarget.value as IVROption['key'] })}
												/>
											</td>
											<td>
												<Select
													small
													class="option-action"
													aria-label={t('ivr.action_of', { key: o.key })}
													options={actionOptions}
													value={o.action}
													onchange={(e) =>
														setOption(i, { action: e.currentTarget.value as IVROption['action'] })}
												/>
											</td>
											<td>
												{#if o.action === 'destination'}
													<DestinationPicker
														small
														class="option-destination"
														aria-label={t('ivr.destination_of', { key: o.key })}
														targets={places}
														value={destValue(o.destination)}
														onchange={(e) => setOption(i, { destination: destOf(e.currentTarget.value) })}
													/>
												{:else if o.action === 'language'}
													<Select
														small
														class="option-language"
														aria-label={t('ivr.language_of', { key: o.key })}
														options={[{ value: '', label: t('ivr.choose_language') }, ...languageOptions]}
														value={o.language}
														onchange={(e) => setOption(i, { language: e.currentTarget.value })}
													/>
												{:else}
													<span class="muted">{t('ivr.no_target')}</span>
												{/if}
												{#if why}<span class="why" role="alert">{why}</span>{/if}
											</td>
											<td>
												<Select
													small
													class="option-prompt"
													aria-label={t('ivr.says_of', { key: o.key })}
													options={withOwn(promptOptions, o.prompt)}
													value={o.prompt}
													onchange={(e) => setOption(i, { prompt: e.currentTarget.value })}
												/>
											</td>
											<td class="actions">
												{#if canEdit}
													<IconButton
														icon={ICONS.delete}
														class="remove-option"
														label={t('ivr.remove_key', { key: o.key })}
														onclick={() => removeOption(i)}
													/>
												{/if}
											</td>
										</tr>
									{/each}
								</tbody>
							</table>
						</div>
					{/if}
					{#if form.errors.options}<p class="error" role="alert">{form.errors.options}</p>{/if}
				</section>

				<section class="section" aria-labelledby="greetings-title">
					<div class="section-head">
						<h2 id="greetings-title">{t('ivr.greetings_title')}</h2>
						{#if canEdit && languages.some((l) => !form.values.greetings.some((g) => g.language === l.code))}
							<Button class="add-greeting" size="sm" icon={ICONS.add} onclick={addGreeting}
								>{t('ivr.add_greeting')}</Button
							>
						{/if}
					</div>
					<p class="note">{t('ivr.greetings_note')}</p>
					<ul class="greetings">
						{#each form.values.greetings as g, i (i)}
							<li class="greeting" data-language={g.language || 'default'}>
								<div class="greeting-fields">
									<Field label={t('ivr.greeting_language')} width="medium">
										{#snippet children(f)}<Select
												{...f}
												class="greeting-language"
												options={greetingLanguageOptions(g.language)}
												value={g.language}
												disabled={g.language === '' || !canEdit}
												onchange={(e) =>
													(form.values.greetings = form.values.greetings.map((x, j) =>
														j === i ? { ...x, language: e.currentTarget.value } : x
													))}
											/>{/snippet}
									</Field>
									<Field
										label={t('ivr.greeting_prompt')}
										hint={g.prompt.startsWith('announcement.') ? undefined : t('ivr.greeting_prompt_hint')}
										width="medium"
									>
										{#snippet children(f)}<Select
												{...f}
												class="greeting-prompt"
												options={withOwn(greetingOptions, g.prompt)}
												value={g.prompt}
												onchange={(e) =>
													(form.values.greetings = form.values.greetings.map((x, j) =>
														j === i ? { ...x, prompt: e.currentTarget.value } : x
													))}
											/>{/snippet}
									</Field>
									{#if canEdit && g.language !== ''}
										<IconButton
											icon={ICONS.delete}
											class="remove-greeting"
											label={t('ivr.remove_greeting', { language: languageName(g.language) })}
											onclick={() => removeGreetingRow(i)}
										/>
									{/if}
								</div>
								<GreetingRecording
									{menu}
									language={g.language}
									languageName={g.language ? languageName(g.language) : t('ivr.greeting_default')}
									{canEdit}
									onchanged={(m) => (menu = m)}
								/>
							</li>
						{/each}
					</ul>
				</section>

				<section class="section" aria-labelledby="behaviour-title">
					<h2 id="behaviour-title">{t('ivr.behaviour_title')}</h2>
					<Field label={t('ivr.name')} error={form.errors.name} required>
						{#snippet children(f)}<Input {...f} class="menu-name" bind:value={form.values.name} />{/snippet}
					</Field>
					<Field label={t('ivr.language')} hint={t('ivr.language_hint')} width="medium">
						{#snippet children(f)}<Select
								{...f}
								options={[{ value: '', label: t('ivr.language_department') }, ...languageOptions]}
								bind:value={form.values.language}
							/>{/snippet}
					</Field>
					{#if form.values.prompt_set_id || promptSets.some((s) => !s.is_default || s.recordings)}
						<Field label={t('audit.target_prompt_set')} width="medium">
							{#snippet children(f)}<Select
									{...f}
									class="prompt-set"
									options={withOwn(setOptions, form.values.prompt_set_id)}
									bind:value={form.values.prompt_set_id}
								/>{/snippet}
						</Field>
					{/if}
					<Checkbox
						label={t('ivr.direct_dial')}
						hint={t('ivr.direct_dial_hint')}
						class="direct-dial"
						bind:checked={form.values.direct_dial}
					/>
					<div class="numbers">
						<Field label={t('ivr.timeout_seconds')} width="short">
							{#snippet children(f)}<Select
									{...f}
									class="timeout-seconds"
									options={timeoutOptions}
									bind:value={form.values.timeout_seconds}
								/>{/snippet}
						</Field>
						<Field label={t('ivr.repeats')} width="short">
							{#snippet children(f)}<Select
									{...f}
									class="repeats"
									options={repeatOptions}
									bind:value={form.values.repeats}
								/>{/snippet}
						</Field>
						<Field label={t('ivr.max_invalid')} width="short">
							{#snippet children(f)}<Select
									{...f}
									class="max-invalid"
									options={invalidOptions}
									bind:value={form.values.max_invalid}
								/>{/snippet}
						</Field>
					</div>
					<Field label={t('ivr.timeout_destination')} hint={t('ivr.timeout_destination_hint')} width="host">
						{#snippet children(f)}<DestinationPicker
								{...f}
								class="timeout-destination"
								targets={places}
								none={t('ivr.goodbye')}
								bind:value={form.values.timeout_destination}
							/>{/snippet}
					</Field>
					<Field label={t('ivr.invalid_destination')} hint={t('ivr.invalid_destination_hint')} width="host">
						{#snippet children(f)}<DestinationPicker
								{...f}
								class="invalid-destination"
								targets={places}
								none={t('ivr.goodbye')}
								bind:value={form.values.invalid_destination}
							/>{/snippet}
					</Field>
				</section>

				<section class="section" aria-labelledby="rules-title">
					<div class="section-head">
						<h2 id="rules-title">{t('ivr.rules_title')}</h2>
						{#if canEdit}
							<Button class="add-rule" size="sm" icon={ICONS.add} onclick={addRule}
								>{t('ivr.add_rule')}</Button
							>
						{/if}
					</div>
					<p class="note">{t('ivr.rules_note')}</p>
					{#if !form.values.language_rules.length}
						<p class="empty">{t('ivr.rules_empty')}</p>
					{/if}
					<ul class="rules">
						{#each form.values.language_rules as r, i (i)}
							<li class="rule">
								<Input
									small
									class="rule-pattern"
									aria-label={t('ivr.rule_pattern_of', { n: formatNumber(i + 1) })}
									aria-invalid={validPattern(r.caller_pattern) ? undefined : true}
									value={r.caller_pattern}
									onchange={(e) => setRule(i, { caller_pattern: e.currentTarget.value.trim() })}
								/>
								<Select
									small
									class="rule-language"
									width="medium"
									aria-label={t('ivr.rule_language_of', { n: formatNumber(i + 1) })}
									options={languageOptions}
									value={r.language}
									onchange={(e) => setRule(i, { language: e.currentTarget.value })}
								/>
								{#if canEdit}
									<IconButton
										icon={ICONS.delete}
										label={t('ivr.remove_rule', { n: formatNumber(i + 1) })}
										onclick={() => removeRule(i)}
									/>
								{/if}
							</li>
						{/each}
					</ul>
					{#if form.errors.language_rules}<p class="error" role="alert">{form.errors.language_rules}</p>{/if}
				</section>

				{#if can('officehours.view')}
					<section class="section" aria-labelledby="menu-hours-title">
						<h2 id="menu-hours-title">{t('ivr.hours_title')}</h2>
						<p class="note">{t('ivr.hours_note')}</p>
						<HoursRouting
							bind:schedule={form.values.schedule_id}
							bind:closed={form.values.closed}
							bind:breakTo={form.values.breakTo}
							bind:holiday={form.values.holiday}
							{schedules}
							targets={places}
						/>
					</section>
				{/if}
			</fieldset>
			{#if canEdit}<SaveBar {form} label={t('ivr.save')} />{/if}
		</form>

		{#if canEdit}
			<DangerZone
				title={t('ivr.danger_title')}
				rows={[
					{
						title: t('ivr.delete'),
						consequence: t('ivr.delete_consequence'),
						action: t('ivr.delete_menu'),
						busy: busy === 'delete',
						onclick: () => void removeMenu()
					}
				]}
			/>
		{/if}
	</div>
{/if}

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.empty,
	.muted {
		color: var(--text-muted);
	}
	.plain {
		display: flex;
		flex-direction: column;
		gap: var(--space-6);
		border: 0;
		margin: 0;
		padding: 0;
		min-width: 0;
	}
	.menu-page > form {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.table-wrap {
		overflow-x: auto;
	}
	.keys {
		width: 100%;
		border-collapse: collapse;
	}
	.keys th,
	.keys td {
		padding: var(--space-2);
		border-block-end: 1px solid var(--border);
		text-align: start;
		vertical-align: top;
	}
	.keys thead th {
		color: var(--text-muted);
		font-size: var(--text-sm);
		font-weight: var(--strong);
	}
	.actions {
		width: 1%;
	}
	.why,
	.error {
		display: block;
		color: var(--danger);
		font-size: var(--text-sm);
		margin: var(--space-1) 0 0;
	}
	.greetings,
	.rules {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: var(--space-4);
	}
	.greeting {
		padding-block-end: var(--space-4);
		border-block-end: 1px solid var(--border);
	}
	.greeting-fields {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: 0 var(--space-4);
	}
	.numbers {
		display: flex;
		flex-wrap: wrap;
		gap: 0 var(--space-4);
	}
	.rule {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.rules :global(.rule-pattern) {
		width: 12rem;
	}
</style>
