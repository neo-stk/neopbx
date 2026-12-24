import type { FullConfig, Reporter, Suite, TestCase } from '@playwright/test/reporter';
import { randomUUID } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

/**
 * In CI a failed test runs once more. This writes each test that failed at
 * first to $RUNNER_TEMP/chance, one file each, in the form of
 * .github/ci/again.py, for the list "Tests that fail by chance"
 * (docs/flaky-tests.md).
 */
export default class ChanceReporter implements Reporter {
	#suite: Suite | undefined;

	onBegin(_config: FullConfig, suite: Suite) {
		this.#suite = suite;
	}

	onEnd() {
		const temp = process.env.RUNNER_TEMP;
		if (!process.env.CI || !temp) return;
		const repeated = (this.#suite?.allTests() ?? []).filter((t) => t.results.length > 1);
		if (repeated.length === 0) return;
		const folder = path.join(temp, 'chance');
		fs.mkdirSync(folder, { recursive: true });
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
			fs.writeFileSync(path.join(folder, `${randomUUID()}.json`), JSON.stringify(record));
		}
	}

	printsToStdio() {
		return false;
	}
}

function nameOf(test: TestCase): string {
	const [, project, , ...titles] = test.titlePath();
	const file = path.relative(process.cwd(), test.location.file).split(path.sep).join('/');
	return `[${project}] ${file} › ${titles.join(' › ')}`;
}
