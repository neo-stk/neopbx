<!--
  Add a trunk (trunk.edit), in two steps. First the provider: a search over
  the template catalogue (GET /api/providers, every page) by provider,
  product and the names people know them by, in the chosen country (the
  server's at first) and, once something is typed, in the others below
  it; or "My provider is not listed", the generic SIP trunk. Then what
  that provider needs: how it connects when the product has more than one
  way, asked in plain words; for a template only the fields its variant
  names, labelled with the provider's own words (providers.fields.*),
  with the template's notes as hints (GET /api/providers/{id},
  profile.notes, in the provider documentation's language); for a
  generic trunk every field. An account where every number signs in by
  itself (login_per_number) takes its numbers one per row, each with its
  own login where the provider gives one per number, and adds one line
  per number; one where every block of numbers does (login_per_block)
  takes the first and last number of each block per row, and adds one
  line per block. The server checks each trunk against Asterisk before it
  saves it (trunk_invalid).
-->
<script lang="ts">
	import { tick, untrack } from 'svelte';
	import {
		createTrunk,
		getProvider,
		type Provider,
		type ProviderVariant,
		type Trunk
	} from '#lib/api/trunks.ts';
	import { formatNumber, regionName, formatWords } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import {
		CALLER_ID_MODES,
		DTMF_MODES,
		NUMBER_FORMATS,
		TRANSPORTS,
		countriesOf,
		defaultTransport,
		fieldLabelKey,
		genericBody,
		parseNumbers,
		blocksThatOverlap,
		perNumberBodies,
		MAX_RANGE,
		pickProviders,
		rangeSize,
		templateBody,
		toE164,
		transportKey,
		variantTitleKey,
		type GenericValues,
		type NumberLogin,
		type TemplateValues
	} from '#lib/trunks/trunks.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import SearchField from '#lib/ui/SearchField.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import States from '#lib/ui/States.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import { FormError, createForm, type FieldErrors, type Form } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		providers: Provider[];
		/** The server's country, whose templates the search starts in */
		home?: string;
		onclose: () => void;
		/** A line was added (one of several, for an account with one login per number) */
		onadded?: (t: Trunk) => void;
		/** Every line asked for was added */
		onsaved: (lines: Trunk[]) => void;
	}

	let { providers, home = '', onclose, onadded, onsaved }: Props = $props();

	/* ── Step 1: the provider ── */

	let step = $state<'provider' | 'template' | 'generic'>('provider');
	const countries = $derived(countriesOf(providers));
	let country = $state(
		untrack(() => {
			const list = countriesOf(providers);
			return list.includes(home) ? home : list.includes('DE') ? 'DE' : '';
		})
	);
	let search = $state('');
	const picked = $derived(pickProviders(providers, country, search));
	const foundCount = $derived(picked.here.length + picked.elsewhere.length);
	const countryOptions = $derived([
		{ value: '', label: t('trunks.country_all') },
		...countries.map((c) => ({ value: c, label: regionName(c) }))
	]);

	let chosen = $state.raw<Provider | null>(null);
	let loadingTemplate = $state(false);
	let templateError = $state<string | null>(null);

	/** The row or button that changed the step is gone: the keyboard goes on at the new step's first field */
	async function focusStep() {
		await tick();
		document.querySelector<HTMLElement>('.trunk-create-sheet .sheet-body [data-autofocus]')?.focus();
	}

	/* Going back or picking another provider drops the answer still on its way */
	let pickGen = 0;
	async function pick(p: Provider) {
		const gen = ++pickGen;
		chosen = p;
		step = 'template';
		loadingTemplate = true;
		templateError = null;
		try {
			const full = await getProvider(p.id);
			if (gen !== pickGen) return;
			chosen = full;
			const v = chosen.variants[0];
			tpl.values.variant = v?.id ?? '';
			tpl.values.transport = defaultTransport(v);
			tpl.values.name = `${p.provider} ${p.product}`;
			rows = [newRow()];
		} catch (err) {
			if (gen !== pickGen) return;
			templateError = err instanceof Error && err.message ? err.message : t('trunks.template_failed');
		} finally {
			if (gen === pickGen) loadingTemplate = false;
		}
		void focusStep();
	}

	function pickGeneric() {
		chosen = null;
		step = 'generic';
		void focusStep();
	}

	function back() {
		pickGen++;
		step = 'provider';
		tpl.status.message = '';
		gen.status.message = '';
		void focusStep();
	}

	/* ── Step 2: a template's fields ── */

	const variant: ProviderVariant | undefined = $derived(
		chosen?.variants.find((v) => v.id === tpl.values.variant) ?? chosen?.variants[0]
	);
	const fieldIds: Set<string> = $derived(new Set(variant?.fields.map((f) => f.id) ?? []));
	const required = (id: string) => !!variant?.fields.find((f) => f.id === id)?.required;
	const labelOf = (id: string) => {
		const f = variant?.fields.find((x) => x.id === id);
		return t(fieldLabelKey(f?.label_key ?? '', id));
	};

	/* One login per number or per block: the numbers or blocks as rows, each with what the provider gave for it */
	const perBlock = $derived(!!variant?.login_per_block);
	const perNumber = $derived(!!variant?.login_per_number || perBlock);

	/* The account's own fields: those the template names, less what a row asks per number */
	const hasAccountFields = $derived(
		(variant?.fields ?? []).some((f) => f.id !== 'numbers' && !(perNumber && f.per_number)) || !perNumber
	);

	const perNumberIds: Set<string> = $derived(
		new Set(variant?.fields.filter((f) => f.per_number).map((f) => f.id) ?? [])
	);
	let rowSeq = 0;
	const newRow = (): NumberLogin & { key: number } => ({
		key: ++rowSeq,
		number: '',
		last: '',
		login: '',
		password: ''
	});
	type RowField = 'number' | 'last' | 'login' | 'password';
	const RANGE_ERROR = {
		invalid: 'numbers.range_invalid',
		length: 'numbers.range_length',
		order: 'numbers.range_order',
		size: 'numbers.range_size'
	} as const;
	let rows = $state<(NumberLogin & { key: number })[]>([newRow()]);
	let rowErrors = $state<Record<number, Partial<Record<RowField, string>>>>({});

	async function addRow() {
		rows.push(newRow());
		await tick();
		document
			.querySelector<HTMLInputElement>(`.trunk-create-sheet [data-row="${rows.at(-1)?.key}"] input`)
			?.focus();
	}

	async function removeRow(key: number) {
		const i = rows.findIndex((r) => r.key === key);
		rows = rows.filter((r) => r.key !== key);
		await tick();
		const next = rows[Math.min(i, rows.length - 1)];
		document.querySelector<HTMLInputElement>(`.trunk-create-sheet [data-row="${next?.key}"] input`)?.focus();
	}

	/** Each row's problems; true when every row is fine */
	function checkRows(): boolean {
		const errors: typeof rowErrors = {};
		const seen: string[] = [];
		const runsInto = perBlock ? blocksThatOverlap(rows) : [];
		for (const [i, r] of rows.entries()) {
			const e: Partial<Record<RowField, string>> = {};
			const n = toE164(r.number);
			if (!r.number.trim()) e.number = t('trunks.field_required');
			else if (!n) e.number = t('trunks.number_invalid');
			else if (seen.includes(n)) e.number = t('trunks.number_twice');
			if (perBlock && !e.number) {
				const { problem } = rangeSize(r.number, r.last);
				if (!r.last.trim()) e.last = t('trunks.field_required');
				else if (problem) e.last = t(RANGE_ERROR[problem], { max: formatNumber(MAX_RANGE) });
				else if (runsInto[i]) e.last = t('trunks.number_twice');
			}
			if (n) seen.push(n);
			for (const id of ['login', 'password'] as const)
				if (perNumberIds.has(id) && required(id) && !r[id].trim()) e[id] = t('trunks.field_required');
			if (Object.keys(e).length) errors[r.key] = e;
		}
		rowErrors = errors;
		return !Object.keys(errors).length;
	}

	/** Adds the lines one by one; the rows of lines added leave the form, so a retry adds only the rest */
	async function addPerNumber(v: TemplateValues) {
		if (!chosen || !variant) return;
		if (!checkRows()) {
			await tick();
			document.querySelector<HTMLElement>('.trunk-create-sheet .number-row [aria-invalid="true"]')?.focus();
			throw new FormError(t('trunks.rows_invalid'));
		}
		const lines: Trunk[] = [];
		const total = rows.length;
		for (const row of [...rows]) {
			const [body] = perNumberBodies(chosen, variant, v, [row]);
			if (!body) continue;
			try {
				const saved = await createTrunk(body);
				lines.push(saved);
				rows = rows.filter((r) => r.key !== row.key);
				onadded?.(saved);
			} catch (err) {
				const added = lines.length;
				const why = err instanceof Error && err.message ? err.message : t('trunks.action_failed');
				if (!rows.length) rows = [newRow()];
				throw new FormError(
					added
						? t('trunks.lines_partly', {
								added: formatNumber(added),
								count: formatNumber(total),
								number: row.number.trim(),
								error: why
							})
						: t('trunks.line_failed', { number: row.number.trim(), error: why })
				);
			}
		}
		toast.success(tn('trunks.lines_added_one', 'trunks.lines_added_other', lines.length));
		onsaved(lines);
		onclose();
	}

	const tpl: Form<TemplateValues> = createForm<TemplateValues>({
		initial: {
			name: '',
			variant: '',
			transport: 'udp',
			login: '',
			auth_login: '',
			password: '',
			domain: '',
			host: '',
			proxy: '',
			numbers: ''
		},
		validate: (v): FieldErrors<TemplateValues> => {
			const missing = (id: keyof TemplateValues): string | undefined =>
				fieldIds.has(id) && required(id) && !String(v[id]).trim() ? t('trunks.field_required') : undefined;
			const nums = parseNumbers(v.numbers);
			// Values a row asks for per number are checked in the rows
			const shared = (id: 'login' | 'password') =>
				perNumber && perNumberIds.has(id) ? undefined : missing(id);
			return {
				name: v.name.trim() ? undefined : t('trunks.name_required'),
				login: shared('login'),
				auth_login: missing('auth_login'),
				password: shared('password'),
				domain: missing('domain'),
				host: missing('host'),
				proxy: missing('proxy'),
				numbers: perNumber
					? undefined
					: nums.bad.length
						? t('trunks.numbers_bad', { numbers: formatWords(nums.bad) })
						: fieldIds.has('numbers') && required('numbers') && !nums.numbers.length
							? t('trunks.field_required')
							: undefined
			};
		},
		submit: async (v) => {
			if (!chosen || !variant) return;
			if (perNumber) return addPerNumber(v);
			const saved = await createTrunk(templateBody(chosen, variant, v));
			toast.success(t('trunks.added_done', { name: saved.name }));
			onadded?.(saved);
			onsaved([saved]);
			onclose();
		}
	});

	const variantChoices = $derived(
		(chosen?.variants ?? []).map((v) => ({
			value: v.id,
			title: t(variantTitleKey(v)),
			description: t(v.mode === 'address' ? 'trunks.mode_address_desc' : 'trunks.mode_register_desc')
		}))
	);
	/* How it connects, in plain words: whether the sign-in and the calls are encrypted */
	const transportChoices = $derived.by(() => {
		const v = variant;
		if (!v) return [];
		return v.transports.map((tr) => ({
			value: tr,
			title:
				tr === v.recommended_transport
					? t('trunks.transport_recommended', { transport: t(transportKey(v, tr)) })
					: t(transportKey(v, tr)),
			description: tr === 'tls' ? 'TLS' : ''
		}));
	});

	/* ── Step 2: a generic trunk ── */

	const gen = createForm<GenericValues>({
		initial: {
			name: '',
			mode: 'register',
			host: '',
			port: '',
			transport: 'udp',
			username: '',
			auth_username: '',
			password: '',
			from_user: '',
			from_domain: '',
			match: '',
			codecs: 'alaw, ulaw',
			caller_id_mode: 'pai',
			number_format: 'e164',
			dtmf_mode: 'rfc4733',
			srtp: false,
			t38: false,
			bulk_registration: false,
			numbers: ''
		},
		validate: (v) => {
			const nums = parseNumbers(v.numbers);
			const port = Number(v.port);
			return {
				name: v.name.trim() ? undefined : t('trunks.name_required'),
				host: v.host.trim() ? undefined : t('trunks.field_required'),
				port:
					v.port && !(Number.isInteger(port) && port > 0 && port < 65536)
						? t('trunks.port_invalid')
						: undefined,
				username: v.mode === 'register' && !v.username.trim() ? t('trunks.field_required') : undefined,
				password: v.mode === 'register' && !v.password ? t('trunks.field_required') : undefined,
				numbers: nums.bad.length ? t('trunks.numbers_bad', { numbers: formatWords(nums.bad) }) : undefined
			};
		},
		submit: async (v) => {
			const saved = await createTrunk(genericBody(v));
			toast.success(t('trunks.added_done', { name: saved.name }));
			onadded?.(saved);
			onsaved([saved]);
			onclose();
		}
	});

	const form = $derived(step === 'generic' ? gen : tpl);

	const opt = (list: readonly string[], prefix: Record<string, string>) =>
		list.map((x) => ({ value: x, label: t(prefix[x] ?? x) }));
	const CALLER_ID_KEY: Record<string, string> = {
		pai: 'trunks.cid_pai',
		ppi: 'trunks.cid_ppi',
		from: 'trunks.cid_from'
	};
	const FORMAT_KEY: Record<string, string> = {
		e164: 'trunks.format_e164',
		e164_no_plus: 'trunks.format_e164_no_plus',
		national: 'trunks.format_national',
		international_00: 'trunks.format_international_00'
	};
	const DTMF_KEY: Record<string, string> = {
		rfc4733: 'trunks.dtmf_rfc4733',
		inband: 'trunks.dtmf_inband',
		info: 'trunks.dtmf_info',
		auto: 'trunks.dtmf_auto'
	};
	const notes = $derived(variant?.profile?.notes ?? []);
</script>

{#snippet inputFor(id: 'login' | 'auth_login' | 'domain' | 'host' | 'proxy')}
	<Field label={labelOf(id)} error={tpl.errors[id]} required={required(id)}>
		{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={tpl.values[id]} />{/snippet}
	</Field>
{/snippet}

<Sheet
	class="trunk-create-sheet"
	title={t('lines.add')}
	subtitle={step === 'provider'
		? t('trunks.step_provider')
		: step === 'generic'
			? t('trunks.generic')
			: chosen
				? `${chosen.provider} ${chosen.product}`
				: ''}
	status={step === 'provider' ? '' : form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	wide
	{onclose}
>
	{#if step === 'provider'}
		<p class="note">{t('trunks.provider_note')}</p>
		<div class="pick-row">
			<Field label={t('trunks.country')} width="medium">
				{#snippet children(f)}<Select {...f} options={countryOptions} bind:value={country} />{/snippet}
			</Field>
			<SearchField label={t('trunks.provider_search')} bind:value={search} data-autofocus />
		</div>
		<p class="sr-only" role="status">
			{search.trim() ? tn('trunks.providers_found_one', 'trunks.providers_found_other', foundCount) : ''}
		</p>
		<RowList label={t('trunks.providers')}>
			{#each picked.here as p (p.id)}
				<ListRow
					title={p.provider}
					sub={country
						? p.product
						: t('trunks.product_in', { product: p.product, country: regionName(p.country) })}
					chevron
					onclick={() => void pick(p)}
				/>
			{:else}
				<ListRow title={t('trunks.providers_none')} empty />
			{/each}
		</RowList>
		{#if picked.elsewhere.length}
			<h3 class="group-title" id="providers-elsewhere">{t('trunks.providers_elsewhere')}</h3>
			<RowList label={t('trunks.providers_elsewhere')}>
				{#each picked.elsewhere as p (p.id)}
					<ListRow
						title={p.provider}
						sub={t('trunks.product_in', { product: p.product, country: regionName(p.country) })}
						chevron
						onclick={() => void pick(p)}
					/>
				{/each}
			</RowList>
		{/if}
		<div class="not-listed">
			<RowList>
				<ListRow
					title={t('trunks.not_listed')}
					sub={t('trunks.not_listed_sub')}
					chevron
					onclick={pickGeneric}
				/>
			</RowList>
		</div>
	{:else if step === 'template'}
		{#if loadingTemplate}
			<States kind="loading" message={t('trunks.template_loading')} />
		{:else if templateError}
			<States kind="error" message={templateError} onretry={() => chosen && void pick(chosen)} />
		{:else if chosen && variant}
			<form id={tpl.id} onsubmit={tpl.onsubmit} novalidate>
				<Field label={t('trunks.name')} error={tpl.errors.name} required>
					{#snippet children(f)}<Input {...f} data-autofocus bind:value={tpl.values.name} />{/snippet}
				</Field>
				{#if chosen.variants.length > 1}
					<FormSection title={t('trunks.variant')}>
						<ChoiceList
							label={t('trunks.variant')}
							choices={variantChoices}
							bind:value={tpl.values.variant}
							onchange={(id) => {
								const v = chosen?.variants.find((x) => x.id === id);
								tpl.values.transport = defaultTransport(v);
							}}
						/>
					</FormSection>
				{/if}
				{#if transportChoices.length > 1}
					<FormSection
						title={variant.transports.includes('tls') ? t('trunks.encryption') : t('trunks.transport')}
					>
						<ChoiceList
							label={variant.transports.includes('tls') ? t('trunks.encryption') : t('trunks.transport')}
							choices={transportChoices}
							bind:value={tpl.values.transport}
						/>
					</FormSection>
				{/if}
				{#if hasAccountFields}
					<FormSection title={t('trunks.account')}>
						<p class="note">{t('trunks.account_note', { provider: chosen.provider })}</p>
						{#if fieldIds.has('login') && !(perNumber && perNumberIds.has('login'))}{@render inputFor(
								'login'
							)}{/if}
						{#if fieldIds.has('auth_login')}{@render inputFor('auth_login')}{/if}
						{#if fieldIds.has('password') && !(perNumber && perNumberIds.has('password'))}
							<Field label={labelOf('password')} error={tpl.errors.password} required={required('password')}>
								{#snippet children(f)}<Input
										{...f}
										type="password"
										autocomplete="new-password"
										bind:value={tpl.values.password}
									/>{/snippet}
							</Field>
						{/if}
						{#if fieldIds.has('domain')}{@render inputFor('domain')}{/if}
						{#if fieldIds.has('host')}{@render inputFor('host')}{/if}
						{#if fieldIds.has('proxy')}{@render inputFor('proxy')}{/if}
						{#if fieldIds.has('numbers') && !perNumber}
							<Field
								label={labelOf('numbers')}
								hint={t('trunks.numbers_hint')}
								error={tpl.errors.numbers}
								required={required('numbers')}
							>
								{#snippet children(f)}<Textarea
										{...f}
										rows={3}
										placeholder="+49 30 23125000"
										bind:value={tpl.values.numbers}
									/>{/snippet}
							</Field>
						{/if}
					</FormSection>
				{/if}
				{#if perNumber}
					<FormSection title={t(perBlock ? 'trunks.blocks_title' : 'trunks.numbers_title')}>
						<p class="note">{t(perBlock ? 'trunks.per_block_note' : 'trunks.per_number_note')}</p>
						{#each rows as row, i (row.key)}
							{@const e = rowErrors[row.key] ?? {}}
							<div
								class="number-row"
								role="group"
								aria-label={t(perBlock ? 'trunks.block_n' : 'trunks.number_n', { n: formatNumber(i + 1) })}
								data-row={row.key}
							>
								<Field
									label={perBlock
										? t('trunks.block_first')
										: labelOf('numbers') === t('providers.fields.numbers')
											? t('trunks.phone_number')
											: labelOf('numbers')}
									error={e.number}
									required
									width="medium"
								>
									{#snippet children(f)}<Input
											{...f}
											inputmode="tel"
											autocomplete="off"
											placeholder="+49 30 23125000"
											bind:value={row.number}
										/>{/snippet}
								</Field>
								{#if perBlock}
									<Field label={t('trunks.block_last')} error={e.last} required width="medium">
										{#snippet children(f)}<Input
												{...f}
												inputmode="tel"
												autocomplete="off"
												placeholder="+49 30 23125099"
												bind:value={row.last}
											/>{/snippet}
									</Field>
								{/if}
								{#if perNumberIds.has('login')}
									<Field label={labelOf('login')} error={e.login} required={required('login')} width="medium">
										{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={row.login} />{/snippet}
									</Field>
								{/if}
								{#if perNumberIds.has('password')}
									<Field
										label={labelOf('password')}
										error={e.password}
										required={required('password')}
										width="medium"
									>
										{#snippet children(f)}<Input
												{...f}
												type="password"
												autocomplete="new-password"
												bind:value={row.password}
											/>{/snippet}
									</Field>
								{/if}
								{#if rows.length > 1}
									<Button class="row-remove" onclick={() => void removeRow(row.key)}
										>{t(perBlock ? 'trunks.remove_block' : 'trunks.remove_number', {
											n: formatNumber(i + 1)
										})}</Button
									>
								{/if}
							</div>
						{/each}
						<Button onclick={() => void addRow()}
							>{t(perBlock ? 'trunks.add_block' : 'trunks.add_number')}</Button
						>
						<p class="note out">{t('trunks.per_number_out')}</p>
					</FormSection>
				{/if}
				{#if notes.length}
					<Notice tone="info" title={t('trunks.notes_title', { provider: chosen.provider })}>
						<ul class="notes" lang="en">
							{#each notes as n, i (i)}<li>{n}</li>{/each}
						</ul>
					</Notice>
				{/if}
			</form>
		{/if}
	{:else}
		<form id={gen.id} onsubmit={gen.onsubmit} novalidate>
			<Field label={t('trunks.name')} error={gen.errors.name} required>
				{#snippet children(f)}<Input {...f} data-autofocus bind:value={gen.values.name} />{/snippet}
			</Field>
			<FormSection title={t('trunks.connection')}>
				<ChoiceList
					label={t('trunks.mode')}
					choices={[
						{
							value: 'register',
							title: t('trunks.variant_register'),
							description: t('trunks.mode_register_desc')
						},
						{
							value: 'address',
							title: t('trunks.variant_address'),
							description: t('trunks.mode_address_desc')
						}
					]}
					bind:value={gen.values.mode}
				/>
				<Field
					label={t('trunks.host')}
					hint={t('trunks.host_hint')}
					error={gen.errors.host}
					required
					width="host"
				>
					{#snippet children(f)}<Input
							{...f}
							placeholder={t('trunks.host_placeholder')}
							bind:value={gen.values.host}
						/>{/snippet}
				</Field>
				<Field label={t('trunks.port')} hint={t('trunks.port_hint')} error={gen.errors.port} width="short">
					{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={gen.values.port} />{/snippet}
				</Field>
				<Field label={t('trunks.transport')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={TRANSPORTS.map((x) => ({ value: x, label: x.toUpperCase() }))}
							bind:value={gen.values.transport}
						/>{/snippet}
				</Field>
			</FormSection>
			<FormSection title={t('trunks.account')}>
				<Field
					label={t('trunks.username')}
					error={gen.errors.username}
					required={gen.values.mode === 'register'}
				>
					{#snippet children(f)}<Input {...f} autocomplete="off" bind:value={gen.values.username} />{/snippet}
				</Field>
				<Field label={t('trunks.auth_username')} hint={t('trunks.auth_username_hint')}>
					{#snippet children(f)}<Input
							{...f}
							autocomplete="off"
							bind:value={gen.values.auth_username}
						/>{/snippet}
				</Field>
				<Field
					label={t('trunks.password')}
					error={gen.errors.password}
					required={gen.values.mode === 'register'}
				>
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="new-password"
							bind:value={gen.values.password}
						/>{/snippet}
				</Field>
				{#if gen.values.mode === 'register'}
					<Checkbox
						label={t('trunks.bulk_registration')}
						hint={t('trunks.bulk_registration_hint')}
						bind:checked={gen.values.bulk_registration}
					/>
				{/if}
				<Field label={t('trunks.from_user')} hint={t('trunks.from_user_hint')}>
					{#snippet children(f)}<Input {...f} bind:value={gen.values.from_user} />{/snippet}
				</Field>
				<Field label={t('trunks.from_domain')}>
					{#snippet children(f)}<Input {...f} bind:value={gen.values.from_domain} />{/snippet}
				</Field>
				<Field label={t('trunks.match')} hint={t('trunks.match_hint')}>
					{#snippet children(f)}<Input
							{...f}
							placeholder="192.0.2.0/24"
							bind:value={gen.values.match}
						/>{/snippet}
				</Field>
			</FormSection>
			<FormSection title={t('trunks.numbers_title')}>
				<Field label={t('trunks.caller_id_mode')} width="host">
					{#snippet children(f)}<Select
							{...f}
							options={opt(CALLER_ID_MODES, CALLER_ID_KEY)}
							bind:value={gen.values.caller_id_mode}
						/>{/snippet}
				</Field>
				<Field label={t('trunks.number_format')} hint={t('trunks.number_format_hint')} width="host">
					{#snippet children(f)}<Select
							{...f}
							options={opt(NUMBER_FORMATS, FORMAT_KEY)}
							bind:value={gen.values.number_format}
						/>{/snippet}
				</Field>
				<Field label={t('trunks.numbers')} hint={t('trunks.numbers_hint')} error={gen.errors.numbers}>
					{#snippet children(f)}<Textarea
							{...f}
							rows={3}
							placeholder="+49 30 23125000"
							bind:value={gen.values.numbers}
						/>{/snippet}
				</Field>
			</FormSection>
			<FormSection title={t('trunks.media')}>
				<Field label={t('trunks.codecs')} hint={t('trunks.codecs_hint')}>
					{#snippet children(f)}<Input {...f} bind:value={gen.values.codecs} />{/snippet}
				</Field>
				<Field label={t('trunks.dtmf')} width="host">
					{#snippet children(f)}<Select
							{...f}
							options={opt(DTMF_MODES, DTMF_KEY)}
							bind:value={gen.values.dtmf_mode}
						/>{/snippet}
				</Field>
				<Checkbox label={t('trunks.srtp')} hint={t('trunks.srtp_hint')} bind:checked={gen.values.srtp} />
				<Checkbox label={t('trunks.t38')} bind:checked={gen.values.t38} />
			</FormSection>
		</form>
	{/if}
	{#snippet footer()}
		{#if step === 'provider'}
			<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		{:else}
			<Button class="sheet-footer-start" onclick={back}>{t('trunks.back')}</Button>
			<Button
				variant="primary"
				type="submit"
				form={form.id}
				busy={form.busy}
				disabled={step === 'template' && (loadingTemplate || !!templateError)}>{t('lines.add')}</Button
			>
		{/if}
	{/snippet}
</Sheet>

<style>
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.pick-row {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: 0 var(--space-4);
		margin-block-end: var(--space-3);
	}
	/* The search lines up with the country field, which keeps a field's gap under it */
	.pick-row > :global(.search-wrapper) {
		margin-block-end: var(--space-4);
	}
	.notes {
		margin: 0;
		padding-inline-start: 1.25em;
	}
	.group-title {
		margin: var(--space-5) 0 var(--space-2);
		font-size: var(--text-sm);
		font-weight: 600;
		color: var(--text-muted);
	}
	.not-listed {
		margin-block-start: var(--space-5);
	}
	.number-row {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: 0 var(--space-4);
		padding-block: var(--space-2);
		border-bottom: 1px solid var(--rule);
	}
	.number-row:first-of-type {
		border-top: 1px solid var(--rule);
	}
	.number-row + :global(.btn) {
		margin-block-start: var(--space-3);
	}
	.number-row :global(.row-remove) {
		margin-block-end: var(--space-3);
	}
	.out {
		margin-block-start: var(--space-4);
	}
	.notes > li + li {
		margin-block-start: var(--space-1);
	}
</style>
