/**
 * Step-up: a sensitive change (removing a second factor, Sign in as, the
 * sign-in settings) needs the password, and the second factor when the
 * account has one, proven again within five minutes. The server answers
 * such a request with 403 step_up_required; withStepUp() then asks for the
 * password in the step-up dialog (StepUpHost on the page), proves it with
 * POST /api/auth/step-up and sends the request once more.
 *
 *   await withStepUp(() => removeSecondFactor(id));
 *
 * Cancelling the dialog throws StepUpCancelled: the page says nothing,
 * since the person chose not to go on.
 */

import { ApiError } from '#lib/api/client.ts';
import { Cancelled } from '#lib/ui/form.svelte.ts';

/** A form whose submit throws it keeps its changes and says nothing */
export class StepUpCancelled extends Cancelled {
	constructor() {
		super('step-up cancelled');
		this.name = 'StepUpCancelled';
	}
}

export function isStepUpRequired(err: unknown): boolean {
	return err instanceof ApiError && err.code === 'step_up_required';
}

class StepUpRequest {
	/** The dialog is open and waits for the password */
	open = $state(false);
	#resolve: ((proven: boolean) => void) | null = null;

	/** Opens the dialog; resolves true once the step-up worked, false when it was cancelled */
	ask(): Promise<boolean> {
		this.#resolve?.(false);
		this.open = true;
		return new Promise((resolve) => (this.#resolve = resolve));
	}

	/** The dialog's answer */
	finish(proven: boolean): void {
		this.open = false;
		const resolve = this.#resolve;
		this.#resolve = null;
		resolve?.(proven);
	}
}

export const stepUpRequest = new StepUpRequest();

/** Runs the request; on step_up_required asks for the password and runs it once more */
export async function withStepUp<T>(run: () => Promise<T>): Promise<T> {
	try {
		return await run();
	} catch (err) {
		if (!isStepUpRequired(err)) throw err;
		if (!(await stepUpRequest.ask())) throw new StepUpCancelled();
		return run();
	}
}

/** The sentence for a failed action, or null when the person cancelled the step-up */
export function failureText(err: unknown, fallback: string): string | null {
	if (err instanceof StepUpCancelled) return null;
	return err instanceof Error && err.message ? err.message : fallback;
}
