<!--
  Settings › Speech (server.config): transcripts of voicemail and
  recordings, the local engine (whisper.cpp, an optional download: the
  model, its install, and the limits that keep calls first), summaries
  per department, text to speech, and an OpenAI-compatible service with
  the admin's key (GET and PATCH /api/speech/settings, GET
  /api/speech/status and /api/speech/models). Nothing leaves the server
  unless a role is set to the service; wherever one is, a notice says
  what then goes there. A save from a browser session needs a step-up.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import {
		checkSpeechService,
		getSpeechSettings,
		getSpeechStatus,
		installSpeechModel,
		listSpeechModels,
		removeSpeechModel,
		saveSpeechSettings,
		speakText,
		type SpeechModel,
		type SpeechSettings,
		type SpeechStatus
	} from '#lib/api/speech.ts';
	import { formatBytes, formatPercent, languageName, formatWords } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import {
		LANGUAGE_CHOICES,
		ROLE_KEY,
		SPEED_KEY,
		fieldInvalid,
		hostOf,
		installKey,
		installShare,
		jobKey,
		leavingRoles,
		settingsChange,
		type FormValues
	} from '#lib/speech/speech.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Meter from '#lib/ui/Meter.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import ChoiceSegments from '#lib/ui/settings/ChoiceSegments.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	interface Values extends FormValues {
		api_key: string;
	}

	function valuesOf(s: SpeechSettings | null): Values {
		return {
			transcription: s?.transcription ?? 'local',
			transcribe_voicemail: s?.transcribe_voicemail ?? true,
			transcribe_recordings: s?.transcribe_recordings ?? false,
			language: s?.language ?? '',
			model: s?.local.model ?? 'base',
			threads: String(s?.local.threads ?? 0),
			nice: String(s?.local.nice ?? 10),
			max_jobs: String(s?.local.max_jobs ?? 1),
			time_budget_minutes: String(Math.round((s?.local.time_budget_seconds ?? 600) / 60)),
			max_audio_minutes: String(Math.round((s?.local.max_audio_seconds ?? 3600) / 60)),
			text_generation: s?.text_generation ?? 'off',
			summarize_voicemail: s?.summarize_voicemail ?? false,
			summarize_recordings: s?.summarize_recordings ?? false,
			score_sentiment: s?.score_sentiment ?? false,
			summary_department_ids: [...(s?.summary_department_ids ?? [])],
			summary_prompt: s?.summary_prompt ?? '',
			text_to_speech: s?.text_to_speech ?? 'off',
			base_url: s?.service.base_url ?? '',
			speech_to_text_model: s?.service.speech_to_text_model ?? '',
			text_model: s?.service.text_model ?? '',
			text_to_speech_model: s?.service.text_to_speech_model ?? '',
			voice: s?.service.voice ?? '',
			allow_private: s?.service.allow_private ?? false,
			timeout_seconds: String(s?.service.timeout_seconds ?? 120),
			retries: String(s?.service.retries ?? 2),
			api_key: ''
		};
	}

	const engineWord = (v: unknown) =>
		v === 'local'
			? t('speech.engine_local')
			: v === 'openai'
				? t('speech.engine_openai')
				: t('speech.engine_off');

	const draft = new SettingsDraft<Values>(valuesOf(null), {
		transcription: { label: t('speech.transcription'), format: engineWord },
		transcribe_voicemail: { label: t('speech.transcribe_voicemail') },
		transcribe_recordings: { label: t('speech.transcribe_recordings') },
		language: { label: t('speech.language') },
		model: { label: t('speech.model') },
		threads: { label: t('speech.threads') },
		nice: { label: t('speech.nice') },
		max_jobs: { label: t('speech.max_jobs') },
		time_budget_minutes: { label: t('speech.time_budget') },
		max_audio_minutes: { label: t('speech.max_audio') },
		text_generation: { label: t('speech.text_generation'), format: engineWord },
		summarize_voicemail: { label: t('speech.summarize_voicemail') },
		summarize_recordings: { label: t('speech.summarize_recordings') },
		score_sentiment: { label: t('speech.score_sentiment') },
		summary_department_ids: { label: t('speech.summary_departments') },
		summary_prompt: {
			label: t('speech.summary_prompt'),
			format: (v) => (v ? t('speech.prompt_own') : t('speech.prompt_built_in'))
		},
		text_to_speech: { label: t('speech.text_to_speech'), format: engineWord },
		base_url: { label: t('speech.base_url') },
		speech_to_text_model: { label: t('speech.speech_to_text_model') },
		text_model: { label: t('speech.text_model') },
		text_to_speech_model: { label: t('speech.text_to_speech_model') },
		voice: { label: t('speech.voice') },
		allow_private: { label: t('speech.allow_private') },
		timeout_seconds: { label: t('speech.timeout') },
		retries: { label: t('speech.retries') },
		api_key: { label: t('speech.api_key'), format: () => '••••' }
	});
	$effect(() => draft.track());

	let loaded = $state(false);
	let error = $state<string | null>(null);
	let saved = $state.raw<SpeechSettings | null>(null);
	let status = $state.raw<SpeechStatus | null>(null);
	let models = $state.raw<SpeechModel[]>([]);
	let departments = $state.raw<Department[]>([]);

	async function load() {
		try {
			const [s, st, m] = await Promise.all([getSpeechSettings(), getSpeechStatus(), listSpeechModels()]);
			saved = s;
			draft.load(valuesOf(s));
			status = st;
			models = m;
			loaded = true;
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
		try {
			departments = await allDepartments();
		} catch {
			departments = [];
		}
	}

	async function refreshStatus() {
		try {
			const [st, m] = await Promise.all([getSpeechStatus(), listSpeechModels()]);
			status = st;
			models = m;
		} catch {
			// the next poll tries again
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	// While an install runs or jobs wait, read the status again.
	$effect(() => {
		if (!status || (status.install.state !== 'running' && !status.queue.length)) return;
		const timer = setInterval(() => void refreshStatus(), 2000);
		return () => clearInterval(timer);
	});

	const invalid = $derived(
		(
			[
				'threads',
				'nice',
				'max_jobs',
				'time_budget_minutes',
				'max_audio_minutes',
				'timeout_seconds',
				'retries',
				'base_url',
				'summary_prompt'
			] as const
		).some((f) => fieldInvalid(draft.values, f))
	);

	async function save() {
		if (invalid) return;
		await saveAndConfirm(draft, async (changes) => {
			const fields = changes.map((c) => c.field);
			const body = settingsChange(draft.values, fields);
			if (fields.includes('api_key')) body.api_key = draft.values.api_key;
			const next = await withStepUp(() => saveSpeechSettings(body));
			saved = next;
			draft.load(valuesOf(next));
			void refreshStatus();
		});
	}

	const err = (field: keyof FormValues, key: string) => (fieldInvalid(draft.values, field) ? t(key) : '');

	const leaving = $derived(leavingRoles(draft.values));
	const host = $derived(hostOf(draft.values.base_url) || t('speech.the_service'));
	const engineOptions = $derived([
		{ value: 'off', label: t('speech.engine_off') },
		{ value: 'local', label: t('speech.engine_local') },
		{ value: 'openai', label: t('speech.engine_openai') }
	]);
	const serviceOptions = $derived([
		{ value: 'off', label: t('speech.engine_off') },
		{ value: 'openai', label: t('speech.engine_openai') }
	]);
	const languageOptions = $derived([
		{ value: '', label: t('speech.language_box') },
		{ value: 'auto', label: t('speech.language_auto') },
		...LANGUAGE_CHOICES.map((c) => ({ value: c, label: languageName(c, c) }))
	]);
	const modelOptions = $derived(
		models.map((m) => ({
			value: m.name,
			label: t(m.installed ? 'speech.model_option_installed' : 'speech.model_option', {
				name: m.name,
				size: formatBytes(m.size_bytes)
			})
		}))
	);
	const chosen = $derived(models.find((m) => m.name === draft.values.model) ?? null);
	const roleState = (role: string) => status?.roles.find((r) => r.role === role) ?? null;
	const sttState = $derived(roleState('speech_to_text'));
	const installing = $derived(status?.install.state === 'running');
	const share = $derived(status ? installShare(status.install) : null);

	// ---- The local engine's install ----
	let installStatus = $state('');
	async function install(name: string) {
		installStatus = '';
		try {
			await withStepUp(() => installSpeechModel(name));
			await refreshStatus();
		} catch (e) {
			installStatus = e instanceof Error && e.message ? e.message : t('speech.install_failed_download');
		}
	}

	async function remove(m: SpeechModel) {
		const ok = await confirm({
			title: t('speech.remove_model_title', { name: m.name }),
			message:
				m.name === saved?.local.model ? t('speech.remove_model_in_use') : t('speech.remove_model_confirm'),
			confirmLabel: t('speech.remove_model'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => removeSpeechModel(m.name));
			toast.success(t('speech.model_removed', { name: m.name }));
			await refreshStatus();
		} catch (e) {
			toast.error(e instanceof Error && e.message ? e.message : t('speech.request_failed'));
		}
	}

	// ---- The service ----
	let checking = $state(false);
	let checkStatus = $state('');
	let checkTone = $state<'ok' | 'error'>('ok');
	async function check() {
		checking = true;
		checkStatus = '';
		try {
			const r = await checkSpeechService();
			checkTone = 'ok';
			checkStatus = t('speech.check_ok', { count: String(r.models) });
		} catch (e) {
			checkTone = 'error';
			checkStatus = e instanceof Error && e.message ? e.message : t('speech.request_failed');
		} finally {
			checking = false;
		}
	}

	async function removeKey() {
		const ok = await confirm({
			title: t('speech.remove_key_title'),
			message: t('speech.remove_key_confirm'),
			confirmLabel: t('speech.remove_key'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			const next = await withStepUp(() => saveSpeechSettings({ api_key: '' }));
			saved = next;
			toast.success(t('speech.key_removed'));
		} catch (e) {
			toast.error(e instanceof Error && e.message ? e.message : t('speech.request_failed'));
		}
	}

	// ---- Text to speech ----
	let sample = $state('');
	let speaking = $state(false);
	let speakStatus = $state('');
	let audioURL = $state('');
	async function listen() {
		speaking = true;
		speakStatus = '';
		try {
			const blob = await speakText(sample.trim() || t('speech.speak_sample'), '');
			if (audioURL) URL.revokeObjectURL(audioURL);
			audioURL = URL.createObjectURL(blob);
		} catch (e) {
			speakStatus = e instanceof Error && e.message ? e.message : t('speech.request_failed');
		} finally {
			speaking = false;
		}
	}
	$effect(() => () => {
		if (audioURL) URL.revokeObjectURL(audioURL);
	});

	function toggleDepartment(id: string, on: boolean) {
		const now = draft.values.summary_department_ids.filter((x) => x !== id);
		draft.set('summary_department_ids', on ? [...now, id] : now);
	}
</script>

{#snippet text(
	field:
		| 'threads'
		| 'nice'
		| 'max_jobs'
		| 'time_budget_minutes'
		| 'max_audio_minutes'
		| 'timeout_seconds'
		| 'retries',
	f: { id: string; describedby: string | undefined; invalid: boolean }
)}
	<Input
		id={f.id}
		describedby={f.describedby}
		invalid={f.invalid}
		width="short"
		inputmode="numeric"
		value={draft.values[field]}
		oninput={(e) => draft.set(field, e.currentTarget.value)}
	/>
{/snippet}

{#snippet line(
	field: 'base_url' | 'speech_to_text_model' | 'text_model' | 'text_to_speech_model' | 'voice',
	f: { id: string; describedby: string | undefined; invalid: boolean },
	width: 'medium' | 'host'
)}
	<Input
		id={f.id}
		describedby={f.describedby}
		invalid={f.invalid}
		{width}
		spellcheck={false}
		autocomplete="off"
		value={draft.values[field]}
		oninput={(e) => draft.set(field, e.currentTarget.value)}
	/>
{/snippet}

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !loaded}
	<States kind="loading" />
{:else}
	<SettingsBody>
		{#if leaving.length}
			<Notice
				class="speech-leaving"
				tone="warning"
				title={t('speech.leaving_title')}
				message={t('speech.leaving_roles', {
					roles: formatWords(leaving.map((r) => t(ROLE_KEY[r]))),
					host
				})}
			/>
		{:else}
			<p class="speech-private">{t('speech.nothing_leaves')}</p>
		{/if}

		<SettingsGroup
			id="speech-transcripts-group"
			title={t('speech.transcripts_title')}
			description={t('speech.transcripts_desc')}
			consequence={t('speech.new_messages')}
		>
			<SettingRow
				id="speech-transcription"
				label={t('speech.transcription')}
				help={t('speech.transcription_help')}
				changed={draft.isChanged('transcription')}
				group
			>
				{#snippet control(f)}
					<ChoiceSegments
						id={f.id}
						labelledby={f.labelledby}
						describedby={f.describedby}
						options={engineOptions}
						value={draft.values.transcription}
						onchange={(v) => draft.set('transcription', v)}
					/>
				{/snippet}
			</SettingRow>
			{#if draft.values.transcription === 'openai'}
				<Notice tone="warning" message={t('speech.leaving_audio', { host })} />
			{/if}
			{#if sttState && draft.values.transcription === saved?.transcription && draft.values.transcription !== 'off'}
				<p class="engine-state">
					<Status
						tone={sttState.ready ? 'good' : 'warning'}
						label={sttState.ready ? t('speech.engine_ready') : t('speech.engine_not_ready')}
					/>
				</p>
			{/if}
			<SettingRow
				id="speech-transcribe-voicemail"
				label={t('speech.transcribe_voicemail')}
				help={saved?.voicemail_transcripts_differ
					? `${t('speech.transcribe_voicemail_help')} ${t('speech.mailboxes_differ')}`
					: t('speech.transcribe_voicemail_help')}
				checked={draft.values.transcribe_voicemail}
				changed={draft.isChanged('transcribe_voicemail')}
				onchange={(on) => draft.set('transcribe_voicemail', on)}
			/>
			<SettingRow
				id="speech-transcribe-recordings"
				label={t('speech.transcribe_recordings')}
				help={saved?.recording_transcripts_differ
					? `${t('speech.transcribe_recordings_help')} ${t('speech.transcripts_differ')}`
					: t('speech.transcribe_recordings_help')}
				checked={draft.values.transcribe_recordings}
				changed={draft.isChanged('transcribe_recordings')}
				onchange={(on) => draft.set('transcribe_recordings', on)}
			/>
			<SettingRow
				id="speech-language"
				label={t('speech.language')}
				help={t('speech.language_help')}
				changed={draft.isChanged('language')}
			>
				{#snippet control(f)}
					<Select
						id={f.id}
						describedby={f.describedby}
						width="medium"
						options={languageOptions}
						value={draft.values.language}
						onchange={(e) => draft.set('language', e.currentTarget.value)}
					/>
				{/snippet}
			</SettingRow>
		</SettingsGroup>

		<SettingsMore id="speech-more" title={t('speech.more')}>
			<SettingsGroup
				id="speech-local-group"
				title={t('speech.local_title')}
				description={t('speech.local_desc')}
				consequence={t('speech.next_job')}
			>
				{#if status && !status.local.cpu_supported}
					<Notice tone="warning" message={t('speech.cpu_unsupported', { arch: status.local.arch })} />
				{/if}
				<p class="local-state">
					{#if status?.local.engine_installed}
						{t('speech.engine_installed', { version: status.local.engine_version })}
					{:else}
						{t('speech.engine_missing')}
					{/if}
				</p>
				<SettingRow
					id="speech-model"
					label={t('speech.model')}
					help={chosen
						? t('speech.model_help', {
								speed: t(SPEED_KEY[chosen.speed]),
								memory: formatBytes(chosen.memory_bytes)
							})
						: ''}
					changed={draft.isChanged('model')}
				>
					{#snippet control(f)}
						<Select
							id={f.id}
							describedby={f.describedby}
							width="medium"
							options={modelOptions}
							value={draft.values.model}
							onchange={(e) => draft.set('model', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
				<div class="install">
					{#if chosen && (!chosen.installed || !status?.local.engine_installed)}
						<Button
							class="install-model"
							icon={ICONS.download}
							busy={installing}
							disabled={installing || !status?.local.cpu_supported}
							onclick={() => void install(chosen.name)}
							>{t('speech.install', { name: chosen.name, size: formatBytes(chosen.size_bytes) })}</Button
						>
					{/if}
					{#if status && status.install.state !== 'idle'}
						<p class="install-state" aria-live="polite">
							{t(installKey(status.install), { name: status.install.model })}
						</p>
					{/if}
					{#if share !== null}
						<Meter value={share} max={1} text={formatPercent(share, { fraction: true })} />
					{/if}
					<FormStatus message={installStatus} tone="error" />
					<p class="licence">{t('speech.models_licence')}</p>
				</div>
				{#if models.some((m) => m.installed)}
					<ul class="installed" aria-label={t('speech.installed_models')}>
						{#each models.filter((m) => m.installed) as m (m.name)}
							<li>
								<span>{t('speech.model_option', { name: m.name, size: formatBytes(m.size_bytes) })}</span>
								<Button size="sm" variant="danger-quiet" icon={ICONS.delete} onclick={() => void remove(m)}
									>{t('speech.remove_model_ask')}</Button
								>
							</li>
						{/each}
					</ul>
				{/if}
				<SettingRow
					id="speech-threads"
					label={t('speech.threads')}
					help={t('speech.threads_help', { count: String(status?.default_threads ?? 1) })}
					changed={draft.isChanged('threads')}
					error={err('threads', 'speech.threads_invalid')}
				>
					{#snippet control(f)}{@render text('threads', f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-nice"
					label={t('speech.nice')}
					help={t('speech.nice_help')}
					changed={draft.isChanged('nice')}
					error={err('nice', 'speech.nice_invalid')}
				>
					{#snippet control(f)}{@render text('nice', f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-max-jobs"
					label={t('speech.max_jobs')}
					help={t('speech.max_jobs_help')}
					changed={draft.isChanged('max_jobs')}
					error={err('max_jobs', 'speech.max_jobs_invalid')}
				>
					{#snippet control(f)}{@render text('max_jobs', f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-time-budget"
					label={t('speech.time_budget')}
					help={t('speech.time_budget_help')}
					changed={draft.isChanged('time_budget_minutes')}
					error={err('time_budget_minutes', 'speech.minutes_invalid')}
				>
					{#snippet control(f)}{@render text('time_budget_minutes', f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-max-audio"
					label={t('speech.max_audio')}
					help={t('speech.max_audio_help')}
					changed={draft.isChanged('max_audio_minutes')}
					error={err('max_audio_minutes', 'speech.minutes_invalid')}
				>
					{#snippet control(f)}{@render text('max_audio_minutes', f)}{/snippet}
				</SettingRow>
				<p class="speed">
					{#if status && status.speed_jobs > 0}
						{t('speech.speed_measured', {
							share: formatPercent(status.speed_percent / 100, { fraction: true }),
							count: String(status.speed_jobs)
						})}
					{:else}
						{t('speech.speed_unknown')}
					{/if}
				</p>
			</SettingsGroup>

			<SettingsGroup
				id="speech-summaries-group"
				title={t('speech.summaries_title')}
				description={t('speech.summaries_desc')}
				consequence={t('speech.new_messages')}
			>
				<SettingRow
					id="speech-text-generation"
					label={t('speech.text_generation')}
					help={t('speech.text_generation_help')}
					changed={draft.isChanged('text_generation')}
					group
				>
					{#snippet control(f)}
						<ChoiceSegments
							id={f.id}
							labelledby={f.labelledby}
							describedby={f.describedby}
							options={serviceOptions}
							value={draft.values.text_generation}
							onchange={(v) => draft.set('text_generation', v)}
						/>
					{/snippet}
				</SettingRow>
				{#if draft.values.text_generation === 'openai'}
					<Notice tone="warning" message={t('speech.leaving_text', { host })} />
				{/if}
				<SettingRow
					id="speech-summarize-voicemail"
					label={t('speech.summarize_voicemail')}
					checked={draft.values.summarize_voicemail}
					changed={draft.isChanged('summarize_voicemail')}
					onchange={(on) => draft.set('summarize_voicemail', on)}
				/>
				<SettingRow
					id="speech-summarize-recordings"
					label={t('speech.summarize_recordings')}
					checked={draft.values.summarize_recordings}
					changed={draft.isChanged('summarize_recordings')}
					onchange={(on) => draft.set('summarize_recordings', on)}
				/>
				<SettingRow
					id="speech-score-sentiment"
					label={t('speech.score_sentiment')}
					help={t('speech.score_sentiment_help')}
					checked={draft.values.score_sentiment}
					changed={draft.isChanged('score_sentiment')}
					onchange={(on) => draft.set('score_sentiment', on)}
				/>
				<SettingRow
					id="speech-summary-departments"
					label={t('speech.summary_departments')}
					help={t('speech.summary_departments_help')}
					changed={draft.isChanged('summary_department_ids')}
					group
				>
					{#snippet control(f)}
						<div class="departments" role="group" aria-labelledby={f.labelledby}>
							{#each departments as d (d.id)}
								<Checkbox
									label={d.name}
									checked={draft.values.summary_department_ids.includes(d.id)}
									onchange={(e) => toggleDepartment(d.id, e.currentTarget.checked)}
								/>
							{:else}
								<p class="muted">{t('speech.no_departments')}</p>
							{/each}
						</div>
					{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-summary-prompt"
					label={t('speech.summary_prompt')}
					help={t('speech.summary_prompt_help')}
					changed={draft.isChanged('summary_prompt')}
					error={err('summary_prompt', 'speech.prompt_too_long')}
					onreset={draft.values.summary_prompt ? () => draft.set('summary_prompt', '') : undefined}
					resetLabel={draft.values.summary_prompt ? t('speech.prompt_reset') : undefined}
				>
					{#snippet control(f)}
						<Textarea
							id={f.id}
							describedby={f.describedby}
							invalid={f.invalid}
							rows={5}
							maxlength={8000}
							value={draft.values.summary_prompt}
							oninput={(e) => draft.set('summary_prompt', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
			</SettingsGroup>

			<SettingsGroup
				id="speech-tts-group"
				title={t('speech.tts_title')}
				description={t('speech.tts_desc')}
				consequence={t('speech.right_away')}
			>
				<SettingRow
					id="speech-text-to-speech"
					label={t('speech.text_to_speech')}
					help={t('speech.text_to_speech_help')}
					changed={draft.isChanged('text_to_speech')}
					group
				>
					{#snippet control(f)}
						<ChoiceSegments
							id={f.id}
							labelledby={f.labelledby}
							describedby={f.describedby}
							options={serviceOptions}
							value={draft.values.text_to_speech}
							onchange={(v) => draft.set('text_to_speech', v)}
						/>
					{/snippet}
				</SettingRow>
				{#if draft.values.text_to_speech === 'openai'}
					<Notice tone="warning" message={t('speech.leaving_tts', { host })} />
				{/if}
				{#if saved?.text_to_speech === 'openai'}
					<div class="try">
						<Input
							class="speak-text"
							aria-label={t('speech.speak_label')}
							width="host"
							placeholder={t('speech.speak_sample')}
							value={sample}
							oninput={(e) => (sample = e.currentTarget.value)}
						/>
						<Button class="speak" icon={ICONS.start} busy={speaking} onclick={() => void listen()}
							>{t('speech.speak')}</Button
						>
					</div>
					{#if audioURL}
						<audio class="spoken" controls src={audioURL} aria-label={t('speech.speak_label')}></audio>
					{/if}
					<FormStatus message={speakStatus} tone="error" />
				{/if}
			</SettingsGroup>

			<SettingsGroup
				id="speech-service-group"
				title={t('speech.service_title')}
				description={t('speech.service_desc')}
				consequence={t('speech.right_away')}
			>
				<SettingRow
					id="speech-base-url"
					label={t('speech.base_url')}
					help={t('speech.base_url_help')}
					changed={draft.isChanged('base_url')}
					error={err('base_url', 'speech.base_url_invalid')}
				>
					{#snippet control(f)}{@render line('base_url', f, 'host')}{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-api-key"
					label={t('speech.api_key')}
					help={saved?.api_key_set ? t('speech.api_key_set') : t('speech.api_key_help')}
					changed={draft.isChanged('api_key')}
				>
					{#snippet control(f)}
						<Input
							id={f.id}
							describedby={f.describedby}
							type="password"
							width="medium"
							autocomplete="new-password"
							value={draft.values.api_key}
							oninput={(e) => draft.set('api_key', e.currentTarget.value)}
						/>
					{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-stt-model"
					label={t('speech.speech_to_text_model')}
					help={t('speech.speech_to_text_model_help')}
					changed={draft.isChanged('speech_to_text_model')}
				>
					{#snippet control(f)}{@render line('speech_to_text_model', f, 'medium')}{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-text-model"
					label={t('speech.text_model')}
					changed={draft.isChanged('text_model')}
				>
					{#snippet control(f)}{@render line('text_model', f, 'medium')}{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-tts-model"
					label={t('speech.text_to_speech_model')}
					changed={draft.isChanged('text_to_speech_model')}
				>
					{#snippet control(f)}{@render line('text_to_speech_model', f, 'medium')}{/snippet}
				</SettingRow>
				<SettingRow id="speech-voice" label={t('speech.voice')} changed={draft.isChanged('voice')}>
					{#snippet control(f)}{@render line('voice', f, 'medium')}{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-allow-private"
					label={t('speech.allow_private')}
					help={t('speech.allow_private_help')}
					checked={draft.values.allow_private}
					changed={draft.isChanged('allow_private')}
					onchange={(on) => draft.set('allow_private', on)}
				/>
				<SettingRow
					id="speech-timeout"
					label={t('speech.timeout')}
					changed={draft.isChanged('timeout_seconds')}
					error={err('timeout_seconds', 'speech.timeout_invalid')}
				>
					{#snippet control(f)}{@render text('timeout_seconds', f)}{/snippet}
				</SettingRow>
				<SettingRow
					id="speech-retries"
					label={t('speech.retries')}
					help={t('speech.retries_help')}
					changed={draft.isChanged('retries')}
					error={err('retries', 'speech.retries_invalid')}
				>
					{#snippet control(f)}{@render text('retries', f)}{/snippet}
				</SettingRow>
				{#if saved?.service.base_url}
					<div class="service-actions">
						<Button class="check-service" busy={checking} onclick={() => void check()}
							>{t('speech.check')}</Button
						>
						{#if saved.api_key_set}
							<Button
								class="remove-key"
								variant="danger-quiet"
								icon={ICONS.delete}
								onclick={() => void removeKey()}>{t('speech.remove_key_ask')}</Button
							>
						{/if}
					</div>
					<FormStatus message={checkStatus} tone={checkTone} />
				{/if}
			</SettingsGroup>

			<SettingsGroup
				id="speech-jobs-group"
				title={t('speech.jobs_title')}
				description={t('speech.jobs_desc')}
			>
				{#if status && status.queue.length}
					<ul class="jobs" aria-label={t('speech.jobs_title')}>
						{#each status.queue as j (j.kind + j.source + j.source_id)}
							<li>
								<Status
									tone={j.running ? 'waiting' : 'neutral'}
									label={t(j.running ? 'speech.job_running' : 'speech.job_waiting', {
										what: t(jobKey(j.kind, j.source))
									})}
								/>
							</li>
						{/each}
					</ul>
				{:else if status}
					<p class="muted line">{t('speech.jobs_empty')}</p>
				{/if}
				{#if status && status.recent.some((d) => !d.ok)}
					<p class="muted line">
						{t('speech.jobs_failed', { count: String(status.recent.filter((d) => !d.ok).length) })}
					</p>
				{/if}
			</SettingsGroup>
		</SettingsMore>
		{#snippet bar()}<ChangesBar {draft} onsave={save} />{/snippet}
	</SettingsBody>
	<StepUpHost />
{/if}

<style>
	.speech-private,
	.local-state,
	.speed,
	.licence,
	.install-state,
	.muted {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
		color: var(--text-muted);
	}
	.engine-state {
		margin: 0 0 var(--space-3);
	}
	/* Lines and blocks between the rows of a group line up with the rows' text */
	.engine-state,
	.local-state,
	.speed,
	.install,
	.installed,
	.try,
	.service-actions,
	.jobs,
	.line {
		padding-inline: var(--row-pad-x);
	}
	.install {
		display: grid;
		gap: var(--space-2);
		justify-items: start;
		max-width: var(--measure);
		margin-block-end: var(--space-4);
	}
	.installed,
	.jobs {
		list-style: none;
		margin: 0 0 var(--space-4);
		padding: 0;
		display: grid;
		gap: var(--space-2);
		max-width: var(--measure);
	}
	.installed li {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
	.departments {
		display: grid;
		gap: var(--space-1);
	}
	.try,
	.service-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		align-items: center;
		margin-block: var(--space-2);
	}
	.spoken {
		max-width: 100%;
	}
</style>
