/**
 * Once after each sign-in, a person whose password reset waits for their
 * address to be confirmed (an account with a system role, decision P151e)
 * hears so, with the one action that mails the link. The sign-in page
 * marks a sign-in (markSignedIn); the console and the web caller take the
 * mark when they start (promptAddressOnce).
 */
import { getMe, sendEmailConfirmation } from '#lib/api/me.ts';
import { t } from '#lib/i18n/i18n.svelte.ts';
import { failureText } from '#lib/people/step-up.svelte.ts';
import { toast } from '#lib/ui/toasts.svelte.ts';

const KEY = 'neopbx.signedIn';

/** Notes a sign-in in this tab. */
export function markSignedIn(): void {
	try {
		sessionStorage.setItem(KEY, '1');
	} catch {
		/* no session storage: no prompt, the account page still says it */
	}
}

/** Takes the mark of a sign-in in this tab: true once after each. */
function takeSignedIn(): boolean {
	try {
		const signedIn = sessionStorage.getItem(KEY) === '1';
		sessionStorage.removeItem(KEY);
		return signedIn;
	} catch {
		return false;
	}
}

/** Says once after a sign-in that the address waits for its confirmation. */
export async function promptAddressOnce(): Promise<void> {
	if (!takeSignedIn()) return;
	const me = await getMe().catch(() => null);
	if (!me?.email_confirm_for_reset || me.email_pending) return;
	toast.show({
		type: 'warning',
		message: t('account.email_confirm_for_reset'),
		action: {
			label: t('account.email_confirm_send'),
			onclick: () =>
				void sendEmailConfirmation().then(
					(saved) =>
						toast.info(t('account.email_confirm_sent', { email: saved.email_pending || saved.email })),
					(err: unknown) => {
						const text = failureText(err, t('errors.network'));
						if (text) toast.error(text);
					}
				)
		}
	});
}
