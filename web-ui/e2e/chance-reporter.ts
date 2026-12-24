import type { FullConfig, Reporter, Suite, TestCase } from '@playwright/test/reporter';
import { randomUUID } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

/**
 * In CI a failed test runs once more. This writes each test that failed at
 * first to $RUNNER_TEMP/chance, one file each, in the form of
 * .github/ci/again.py, for the list "Tests that fail by chance"
 * (docs/flaky-tests.md), and what each spec took to $RUNNER_TEMP/times.
 */
export default class ChanceReporter implements Reporter {
	#suite: Suite | undefined;

	onBegin(_config: FullConfig, suite: Suite) {
		this.#suite = suite;
	}

	onEnd() {
		const temp = process.env.RUNNER_TEMP;
		if (!process.env.CI || !temp) return;
		// What each spec took, for parts of the same length (.github/ci/seconds.py)
		const took = new Map<string, number>();
		for (const test of this.#suite?.allTests() ?? []) {
			if (test.titlePath()[1] !== 'chromium' || test.results.every((r) => r.status === 'skipped')) continue;
			const spec = path.relative('e2e', test.location.file).split(path.sep).join('/');
			took.set(spec, (took.get(spec) ?? 0) + (test.results[0]?.duration ?? 0) / 1000);
		}
		for (const [spec, seconds] of took) write(path.join(temp, 'times'), { spec, took: seconds });

		const repeated = (this.#suite?.allTests() ?? []).filter((t) => t.results.length > 1);
		if (repeated.length === 0) return;
		for (const test of repeated) {
			const name = nameOf(test);
			const log = test.results[0]?.errors.map((e) => e.message ?? e.value ?? '').join('\n') ?? '';
			const record = {
				kind: 'browser',
				test: name,
				second: test.outcome() === 'flaky' ? 'passed' : 'failed',
				guard:
					/emergency|112|permission|not allowed|no access|role|hidden|withh|anonym|consent|recording notice/i.test(
						name
					),
				// eslint-disable-next-line no-control-regex -- the colours of Playwright's messages
				log: log.replace(/\u001b\[[0-9;]*m/g, '').slice(-6000)
			};
			write(path.join(temp, 'chance'), record);
		}
	}

	printsToStdio() {
		return false;
	}
}

function write(folder: string, record: object) {
	fs.mkdirSync(folder, { recursive: true });
	fs.writeFileSync(path.join(folder, `${randomUUID()}.json`), JSON.stringify(record));
}

function nameOf(test: TestCase): string {
	const [, project, , ...titles] = test.titlePath();
	const file = path.relative(process.cwd(), test.location.file).split(path.sep).join('/');
	return `[${project}] ${file} › ${titles.join(' › ')}`;
}
