<!--
  Where a call goes, for a form that holds the destination as "kind:id"
  (destValue) and '' for none: the extensions, IVR menus and voicemail boxes
  the person may see, or the kinds given. Inside a Field:
  <DestinationPicker {...f} bind:value />.
-->
<script module lang="ts">
	const MENU_KINDS = ['extension', 'ivr_menu', 'voicemail'];
</script>

<script lang="ts">
	import type { ComponentProps } from 'svelte';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { destOf, destValue } from './menu.ts';

	type Props = Omit<ComponentProps<typeof DestinationPicker>, 'value' | 'none' | 'skip' | 'onchange'> & {
		value: string;
		/** The label of the empty choice; '' offers none */
		none?: string;
		/** The record itself, as "kind:id", which cannot send a call to itself */
		self?: string;
		onchange?: (value: string) => void;
	};

	let { value = $bindable(), none = '', self = '', kinds = MENU_KINDS, onchange, ...rest }: Props = $props();
</script>

<DestinationPicker
	{...rest}
	{kinds}
	none={none || undefined}
	placeholder={t('ivr.choose_destination')}
	unseen={t('ivr.target_unknown')}
	skip={(o) => destValue(o) === self}
	bind:value={() => destOf(value), (d) => (value = destValue(d))}
	onchange={(d) => onchange?.(destValue(d))}
/>
