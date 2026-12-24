/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

// Run with: npm test (node strips the types itself, no further dependencies)
import assert from 'node:assert/strict';
import { afterEach, beforeEach, describe, test } from 'node:test';
import type {
	AnnouncedFile,
	Clock,
	FileStatus,
	LocalFile,
	LocalSelection,
	Target,
	TransferApi,
	Watched,
} from '../src/shared/transfer/transferQueue.ts';
import { accepts, backoff, pageSize, TransferError, TransferQueue } from '../src/shared/transfer/transferQueue.ts';

/** FakeClock runs through each pause at once and remembers it. */
class FakeClock implements Clock {
	time = 1_000_000;
	pauses: number[] = [];

	now(): number {
		return this.time;
	}

	async sleep(millis: number, signal: AbortSignal): Promise<void> {
		// let everything else happen before
		await new Promise((resolve) => setTimeout(resolve, 1));
		if (signal.aborted) return;
		// the pauses of an idle poll are not interesting
		if (millis <= 30_000) this.pauses.push(millis);
		this.time += millis;
	}
}

interface ServerFile extends AnnouncedFile {
	status: FileStatus;
	received: number[];
}

/** FakeServer behaves like core.Application.TransferHandler. */
class FakeServer implements TransferApi {
	files = new Map<string, ServerFile>();
	partSize = 10;
	parallel = 2;
	/** decide answers for each file, what the application does with it. */
	decide: (file: AnnouncedFile) => FileStatus['state'] | Partial<FileStatus> = () => 'receiving';
	/** fault may reject any request instead of answering it. */
	fault: (
		request: string,
		count: number
	) => 'before' | 'after' | 'gone' | 'refused' | 'blocked' | 'busy' | undefined = () => undefined;
	requests: string[] = [];
	pages: number[] = [];
	targets: Target[] = [];
	ended: string[][] = [];
	running = new Set<string>();
	/** occupied are the files, which keep others from being sent. */
	occupied = new Set<string>();
	maxRunning = 0;
	maxPending = 0;
	/** complete is called after the last part. Meanwhile, the file is completing. */
	complete: ((id: string) => Promise<void>) | undefined;
	/** hold blocks the answer of a part, until the test goes on. */
	hold: (id: string) => Promise<void> = async () => undefined;

	/** closed ends everything, what a test has left behind. */
	closed = false;

	/** separate tells the files of different selections apart. Otherwise, this server knows only one selection. */
	separate = false;
	/** gone are the tokens of ended selections. */
	gone = new Set<string>();

	private counts = new Map<string, number>();

	key(token: string, id: string): string {
		return this.separate ? `${token}/${id}` : id;
	}

	private async answer<T>(request: string, signal: AbortSignal | undefined, act: () => T | Promise<T>): Promise<T> {
		await new Promise((resolve) => setTimeout(resolve, 0));
		if (signal?.aborted) throw new TransferError('network', 'aborted');
		if (this.closed) throw new TransferError('gone');

		const count = (this.counts.get(request) ?? 0) + 1;
		this.counts.set(request, count);
		this.requests.push(request);
		const fault = this.fault(request, count);
		if (fault === 'before') throw new TransferError('network');
		if (fault && fault !== 'after') throw new TransferError(fault);

		const res = await act();
		if (fault === 'after') throw new TransferError('network');
		return res;
	}

	select(token: string, to: Target, files: AnnouncedFile[], signal: AbortSignal) {
		return this.answer('select', signal, () => {
			this.pages.push(files.length);
			this.targets.push(to);
			for (const file of files) {
				if (this.files.has(this.key(token, file.id))) continue;

				const decision = this.decide(file);
				const status = typeof decision === 'string' ? { state: decision } : { ...decision };
				this.files.set(this.key(token, file.id), {
					...file,
					received: [],
					status: { id: file.id, state: 'receiving', offset: 0, partSize: this.partSize, ...status },
				});
			}

			const pending = [...this.files.values()].filter((f) => !isFinished(f.status)).length;
			this.maxPending = Math.max(this.maxPending, pending);
			return { parallel: this.parallel };
		});
	}

	private known(token: string, files: string[]): ServerFile[] {
		return files.map((id) => this.files.get(this.key(token, id))).filter((f) => !!f);
	}

	status(token: string, files: string[], signal: AbortSignal) {
		return this.answer('status', signal, () => this.known(token, files).map((f) => ({ ...f.status })));
	}

	watch(selections: Watched[], wait: number, signal: AbortSignal) {
		return this.answer('watch', signal, async () => {
			const known = selections.flatMap(({ token, files }) => this.known(token, files));
			const ended = () => selections.some(({ token }) => this.gone.has(token));
			while (wait > 0 && known.length > 0 && !ended() && known.every((f) => isWaiting(f.status))) {
				if (signal.aborted) throw new TransferError('network', 'aborted');
				if (this.closed) throw new TransferError('gone');
				await new Promise((resolve) => setTimeout(resolve, 1));
			}

			return selections.map(({ token, files }) =>
				this.gone.has(token)
					? { ended: true, files: [] }
					: { files: this.known(token, files).map((f) => ({ ...f.status })) }
			);
		});
	}

	part(
		token: string,
		id: string,
		offset: number,
		body: ArrayBuffer,
		progress: (n: number) => void,
		signal: AbortSignal
	) {
		return this.answer(`part ${id}@${offset}`, signal, async () => {
			this.running.add(id);
			this.maxRunning = Math.max(this.maxRunning, this.running.size);
			progress(Math.floor(body.byteLength / 2));
			await this.hold(id);
			if (signal.aborted) {
				this.running.delete(id);
				throw new TransferError('network', 'aborted');
			}

			const file = this.files.get(this.key(token, id));
			assert.ok(file, `unknown file ${id}`);
			if (!this.occupied.has(id) && this.occupied.size >= this.parallel) throw new TransferError('busy');

			this.occupied.add(id);
			assert.equal(offset, file.status.offset);
			file.received.push(...new Uint8Array(body));
			file.status.offset += body.byteLength;
			if (file.status.offset === file.size) {
				file.status.state = this.complete ? 'completing' : 'done';
				void this.complete?.(id).then(() => (file.status.state = 'done'));
				this.running.delete(id);
				this.occupied.delete(id);
			}

			return { ...file.status };
		});
	}

	end(_: string, files: string[]) {
		return this.answer('end', undefined, () => {
			this.ended.push(files);
			for (const id of files) this.occupied.delete(id);
		});
	}

	content(path: string): number[] {
		return [...this.files.values()].find((f) => f.path === path)?.received ?? [];
	}
}

function isFinished(status: FileStatus): boolean {
	return ['done', 'skipped', 'failed'].includes(status.state);
}

function isWaiting(status: FileStatus): boolean {
	return !!status.busy || status.state === 'waiting' || status.state === 'completing';
}

function bytes(size: number, seed = 1): Uint8Array {
	return Uint8Array.from({ length: size }, (_, i) => (i * 7 + seed) % 251);
}

function file(path: string, size: number, more: Partial<LocalFile> = {}): LocalFile {
	const content = bytes(size, path.length);
	return {
		path,
		size,
		type: '',
		modified: 0,
		read: async (start, end) => content.slice(start, end).buffer,
		...more,
	};
}

function selected(...files: LocalFile[]): LocalSelection {
	return {
		async *files() {
			yield* files;
		},
	};
}

const target: Target = { scope: 'scope', receiver: 'import', revision: 0, directories: true, maxBytes: 0, accept: [] };

async function until(condition: () => boolean): Promise<void> {
	for (let i = 0; i < 2000; i++) {
		if (condition()) return;
		await new Promise((resolve) => setTimeout(resolve, 1));
	}

	assert.fail('nothing happened');
}

describe('TransferQueue', () => {
	let server: FakeServer;
	let clock: FakeClock;
	let queue: TransferQueue;

	beforeEach(() => {
		server = new FakeServer();
		clock = new FakeClock();
		let token = 0;
		queue = new TransferQueue(
			server,
			clock,
			() => `token${++token}`,
			() => undefined
		);
	});

	afterEach(() => {
		server.closed = true;
	});

	test('sends all files in parts', async () => {
		const done = await queue.add(selected(file('a.bin', 25), file('dir/b.bin', 10), file('empty', 0)), target);
		assert.equal(done, 3);
		assert.deepEqual(server.content('a.bin'), [...bytes(25, 5)]);
		assert.deepEqual(server.content('dir/b.bin'), [...bytes(10, 9)]);
		const { running, files, finished, bytes: total, sent, failures } = queue.snapshot();
		assert.deepEqual(
			{ running, files, finished, total, sent, failures },
			{
				running: false,
				files: 3,
				finished: 3,
				total: 35,
				sent: 35,
				failures: [],
			}
		);
		await until(() => server.ended.length > 0);
		assert.deepEqual(server.ended, [[]], 'the backend may forget the selection');
	});

	test('sends at most two files at the same time, over all selections', async () => {
		const files = Array.from({ length: 6 }, (_, i) => file(`f${i}`, 30));
		await Promise.all([queue.add(selected(...files), target)]);
		assert.equal(server.maxRunning, 2);
		assert.equal(server.requests.filter((r) => r.startsWith('part')).length, 18);
	});

	test('sends one file after another in their order, if the application wants it', async () => {
		server.parallel = 1;
		await queue.add(selected(file('a', 20), file('b', 5), file('c', 5)), target);
		assert.equal(server.maxRunning, 1);
		assert.deepEqual(
			server.requests.filter((r) => r.startsWith('part')),
			['part 0@0', 'part 0@10', 'part 1@0', 'part 2@0']
		);
	});

	test('sends the next files, while others are completing', async () => {
		const completing: (() => void)[] = [];
		server.complete = () => new Promise((resolve) => completing.push(resolve));
		const added = queue.add(selected(...Array.from({ length: 150 }, (_, i) => file(`f${i}`, 5))), target);
		await until(() => completing.length === 64);
		await new Promise((resolve) => setTimeout(resolve, 20));
		assert.equal(completing.length, 64, 'the application must not be overrun');
		assert.ok(server.maxRunning <= 2);
		assert.equal(queue.snapshot().finished, 0);
		assert.ok(queue.snapshot().active.length <= 4);

		// a pending request for the status is not aborted by each file
		const requests = server.requests.filter((r) => r === 'watch').length;
		assert.ok(requests < 40, `${requests} requests`);

		server.complete = async () => undefined;
		completing.forEach((resolve) => resolve());
		assert.equal(await added, 150);
	});

	test('a completing file blocks the next one, if the order counts', async () => {
		server.parallel = 1;
		let go = () => {};
		server.complete = () => new Promise((resolve) => (go = resolve));
		const added = queue.add(selected(file('a', 5), file('b', 5)), target);
		await until(() => server.files.get('0')?.status.state === 'completing');
		await new Promise((resolve) => setTimeout(resolve, 20));
		assert.equal(server.requests.includes('part 1@0'), false);
		server.complete = async () => undefined;
		go();
		assert.equal(await added, 2);
	});

	test('goes on after a lost connection', async () => {
		server.fault = (request, count) => {
			if (request === 'select' && count <= 2) return count === 1 ? 'before' : 'after';
			if (request === 'part 0@10' && count <= 3) return 'before';
			if (request === 'part 0@20' && count === 1) return 'after';
			if (request === 'watch' && count === 1) return 'before';
			if (request === 'status' && count === 2) return 'before';
			return undefined;
		};
		assert.equal(await queue.add(selected(file('a', 35)), target), 1);
		assert.deepEqual(server.content('a'), [...bytes(35, 1)]);
		assert.equal(server.requests.filter((r) => r === 'part 0@20').length, 1, 'a received part is not sent twice');
		assert.ok(clock.pauses.includes(1000) && clock.pauses.includes(2000) && clock.pauses.includes(4000));
		assert.equal(queue.snapshot().offline, false);
	});

	test('tells, that it is offline, and tries it at once, when the connection is back', async () => {
		let offline = true;
		server.fault = () => (offline ? 'before' : undefined);
		clock.sleep = (_, signal) => new Promise((resolve) => signal.addEventListener('abort', () => resolve()));
		const added = queue.add(selected(file('a', 5)), target);
		await until(() => queue.snapshot().offline);
		offline = false;
		queue.reconnect();
		assert.equal(await added, 1);
		assert.equal(queue.snapshot().offline, false);
	});

	test('a file, which is refused within a part, does not look like a lost connection', async () => {
		let offline = false;
		queue = new TransferQueue(
			server,
			clock,
			() => 'token',
			() => (offline ||= queue.snapshot().offline)
		);

		// the backend answers and closes the connection, while the browser still sends
		server.hold = async (id) => {
			Object.assign(server.files.get(id)!.status, { state: 'failed', title: 'Nein', message: 'Zu spät' });
		};
		server.fault = (request) => (request === 'part 0@0' ? 'after' : undefined);
		assert.equal(await queue.add(selected(file('a', 25)), target), 0);
		assert.deepEqual(queue.snapshot().failures, [
			{ path: 'a', problem: 'failed', title: 'Nein', message: 'Zu spät' },
		]);
		assert.equal(offline, false);
		assert.deepEqual(clock.pauses, [], 'the user learns the reason at once');
	});

	test('tells, that it is offline, if only the parts do not get through', async () => {
		const offline: boolean[] = [];
		server.fault = (request, count) => {
			if (request === 'part 0@0') offline.push(queue.snapshot().offline);
			return request === 'part 0@0' && count <= 3 ? 'before' : undefined;
		};
		assert.equal(await queue.add(selected(file('a', 5)), target), 1);
		assert.deepEqual(offline, [false, false, true, true]);
		assert.deepEqual(clock.pauses, [1000, 2000, 4000]);
		assert.equal(queue.snapshot().offline, false);
	});

	test('tells, that files are queued, because the window has too many unfinished ones', async () => {
		let full = true;
		server.fault = (request) => (request === 'select' && full ? 'busy' : undefined);
		const quiet = queue.add(selected(file('q', 5)), target, { quiet: true });
		await until(() => server.requests.length > 1);
		assert.equal(queue.snapshot().queued, false, 'whoever added a quiet file shows it');

		for (const revision of [0, 7]) {
			full = true;
			const added = queue.add(selected(file('a', 5)), { ...target, revision });
			await until(() => queue.snapshot().queued);
			assert.equal(queue.snapshot().undecided, true);
			assert.equal(queue.snapshot().offline, false);
			full = false;
			await added;
			assert.equal(queue.snapshot().queued, false);
		}

		await quiet;
	});

	test('a queued file can be canceled', async () => {
		server.fault = (request) => (request === 'select' ? 'busy' : undefined);
		const added = queue.add(selected(file('a', 5)), { ...target, revision: 7 });
		await until(() => queue.snapshot().queued);
		queue.cancelAll();
		assert.equal(await added, 0);
		assert.equal(queue.snapshot().queued, false);
		assert.equal(queue.snapshot().canceled, 1);
	});

	test('sends the part at once, when the connection is back', async () => {
		let offline = false;
		server.hold = async () => {
			if (server.requests.filter((r) => r.startsWith('part')).length === 1) offline = true;
		};
		server.fault = (request) => (offline && request !== 'select' ? 'before' : undefined);
		clock.sleep = (_, signal) => new Promise((resolve) => signal.addEventListener('abort', () => resolve()));
		const added = queue.add(selected(file('a', 25)), target);
		await until(() => queue.snapshot().offline);
		offline = false;
		queue.reconnect();
		assert.equal(await added, 1);
		assert.deepEqual(server.content('a'), [...bytes(25, 1)]);
	});

	test('announces a huge folder step by step', async () => {
		let walked = 0;
		let read = 0;
		const count = 1234;
		const folder: LocalSelection = {
			async *files() {
				for (let i = 0; i < count; i++) {
					walked++;
					assert.ok(walked - read <= count + 4 * pageSize, 'the folder must not be read into the memory');
					yield file(`f/${i}`, 1, {
						read: async () => {
							read++;
							return new ArrayBuffer(1);
						},
					});
				}
			},
		};

		assert.equal(await queue.add(folder, target), count);
		assert.ok(Math.max(...server.pages) <= pageSize);
		assert.ok(server.maxPending <= 2 * pageSize + 1, `${server.maxPending} files were pending`);
		assert.equal(queue.snapshot().finished, count);
	});

	test('does not ask for files, before the backend knows them', async () => {
		const files = Array.from({ length: 250 }, (_, i) => file(`f${i}`, 1));
		server.fault = (request, count) => (request === 'select' && count === 2 ? 'before' : undefined);
		assert.equal(await queue.add(selected(...files), target), 250);
		assert.equal(queue.snapshot().failed, 0);
	});

	test('goes on, after a file has been canceled without a connection', async () => {
		server.parallel = 1;
		let go = () => {};
		const held = new Promise<void>((resolve) => (go = resolve));
		server.hold = (id) => (id === '0' && server.occupied.has('0') ? held : Promise.resolve());
		server.fault = (request, count) => (request === 'end' && count <= 10 ? 'before' : undefined);
		const added = queue.add(selected(file('a', 20), file('b', 20)), target);
		await until(() => server.running.has('0') && server.occupied.has('0'));
		queue.cancel(queue.snapshot().active[0].key);
		go();
		await until(() => server.requests.filter((r) => r === 'part 1@0').length > 0);
		assert.equal(queue.snapshot().offline, false, 'the backend has answered, that it is busy');
		assert.equal(await added, 1);
	});

	test('counts all files, which are missing after the end', async () => {
		const files = Array.from({ length: 1000 }, (_, i) => file(`f${i}`, 1));
		server.fault = (request) => (request === 'part 150@0' ? 'gone' : undefined);
		const done = await queue.add(selected(...files), target);
		const { failed, finished, files: known, running, progress } = queue.snapshot();
		assert.ok(done > 0);
		assert.deepEqual([done + failed, finished, known, running, progress], [1000, 1000, 1000, false, 1]);
	});

	test('shows its progress, while files are skipped', async () => {
		server.decide = (f) => (f.path === 'last' ? 'waiting' : 'skipped');
		const added = queue.add(selected(file('same', 5), file('last', 5)), target);
		await until(() => queue.snapshot().skipped === 1);
		assert.equal(queue.snapshot().undecided, false);
		server.files.get('1')!.status.state = 'skipped';
		assert.equal(await added, 0);
	});

	test('refuses several files at once', async () => {
		queue.refuse({ path: 'a', problem: 'restarted' }, { path: 'b', problem: 'restarted' });
		assert.deepEqual(
			queue.snapshot().failures.map((f) => f.path),
			['a', 'b']
		);
	});

	test('blames the proxy, if a part is too large for it', async () => {
		server.fault = (request) => (request.startsWith('part') ? 'blocked' : undefined);
		await queue.add(selected(file('a', 5)), target);
		assert.deepEqual(
			queue.snapshot().failures.map((f) => f.problem),
			['blocked']
		);
	});

	test('tells the reason of each failure', async () => {
		server.decide = (f) => {
			if (f.path === 'denied') return { state: 'failed', title: 'Nein', message: 'Kein Recht' };
			if (f.path === 'same') return 'skipped';
			return 'receiving';
		};
		const limited = { ...target, maxBytes: 100, accept: ['.txt', 'image/*'], directories: false };
		const count = await queue.add(
			selected(
				file('large.txt', 101),
				file('a.pdf', 1, { type: 'application/pdf' }),
				file('ok.TXT', 1, { type: 'text/plain' }),
				file('denied', 1),
				file('same', 1),
				file('changed.txt', 20, { read: async () => new ArrayBuffer(3) }),
				file('gone.txt', 20, { read: async () => Promise.reject(new Error('NotReadableError')) }),
				file('folder', 0, { dir: true }),
				file('locked', 0, { dir: true, problem: 'unreadable' })
			),
			limited
		);
		assert.equal(count, 1);

		const snapshot = queue.snapshot();
		assert.deepEqual(Object.fromEntries(snapshot.failures.map((f) => [f.path, f.problem])), {
			'large.txt': 'tooLarge',
			'a.pdf': 'wrongType',
			'denied': 'failed',
			'changed.txt': 'changed',
			'gone.txt': 'changed',
			'folder': 'noFolders',
			'locked': 'unreadable',
		});
		assert.equal(snapshot.failures.find((f) => f.path === 'denied')?.message, 'Kein Recht');
		assert.equal(snapshot.skipped, 1);
		assert.equal(snapshot.failed, 7);
		assert.equal(snapshot.sent, snapshot.bytes, 'nothing is left');
		// the changed files
		await until(() => server.ended.filter((ids) => ids.length > 0).length === 2);
	});

	test('keeps only the first failures of a large folder', async () => {
		const files = Array.from({ length: 250 }, (_, i) => file(`f${i}`, 5));
		await queue.add(selected(...files), { ...target, maxBytes: 1 });
		const { failures, failed } = queue.snapshot();
		assert.deepEqual([failures.length, failed], [100, 250]);
		assert.equal(server.requests.includes('select'), false);
	});

	test('estimates the time of many tiny files besides a large one', async () => {
		// the application needs at least a second for each file, and the pauses of the queue need some time, too
		server.hold = async () => void (clock.time += 1000);
		server.partSize = 64 * 1024;
		const files = Array.from({ length: 40 }, (_, i) => file(`f${i}`, 5));
		let estimate = 0;
		const added = queue.add(selected(...files, file('large', 64 * 1024, 1)), target);
		await until(() => {
			const { finished, remainingSeconds } = queue.snapshot();
			if (finished >= 10 && finished < 40) estimate = remainingSeconds;
			return estimate > 0 || finished > 40;
		});
		assert.ok(estimate > 5 && estimate < 120, `${estimate} seconds`);

		await added;
		assert.equal(queue.snapshot().progress, 1);
	});

	test('cancels a single file', async () => {
		let go = () => {};
		const held = new Promise<void>((resolve) => (go = resolve));
		server.hold = (id) => (id === '0' ? held : Promise.resolve());
		const added = queue.add(selected(file('a', 20), file('b', 20)), target);
		await until(() => queue.snapshot().finished === 1);
		const [active] = queue.snapshot().active;
		assert.deepEqual([active.path, active.sent, active.size], ['a', 5, 20]);

		queue.cancel(active.key);
		go();
		assert.equal(await added, 1);
		await until(() => server.ended.some((ids) => ids[0] === '0'));
		assert.equal(queue.snapshot().canceled, 1);
		assert.equal(queue.snapshot().failed, 0);
	});

	test('cancels everything but a completing file', async () => {
		server.partSize = 5;
		let go = () => {};
		const held = new Promise<void>((resolve) => (go = resolve));
		server.hold = () => held;
		const added = queue.add(selected(...Array.from({ length: 300 }, (_, i) => file(`f${i}`, 20))), target);
		await until(() => queue.snapshot().active.length === 2);
		const first = server.files.get('0');
		assert.ok(first);
		queue.cancelAll();
		go();
		assert.equal(await added, 0);
		assert.equal(queue.snapshot().running, false);
		await until(() => server.ended.length > 0);
		assert.deepEqual(server.ended.at(-1), []);
		assert.ok(server.files.size <= 2 * pageSize + 1);
	});

	test('a completing file is not canceled', async () => {
		server.decide = (f) => (f.path === 'a' ? 'completing' : 'receiving');
		server.hold = () => new Promise(() => undefined);
		const added = queue.add(selected(file('a', 5), file('b', 5)), target);
		await until(() => queue.snapshot().active.length === 1);
		await until(() => queue.snapshot().undecided === false);
		queue.cancelAll();
		assert.equal(queue.snapshot().canceled, 1);
		assert.deepEqual(queue.snapshot().running, true);
		server.files.get('0')!.status.state = 'done';
		assert.equal(await added, 1);
	});

	test('waits for the application, as long as it takes', async () => {
		server.decide = () => 'waiting';
		const added = queue.add(selected(file('a', 5)), target);
		await until(() => server.requests.includes('watch'));
		assert.equal(queue.snapshot().undecided, true);
		await new Promise((resolve) => setTimeout(resolve, 20));
		assert.equal(server.requests.filter((r) => r === 'watch').length, 1, 'a pending request is enough');
		server.files.get('0')!.status.state = 'receiving';
		assert.equal(await added, 1);
		assert.equal(queue.snapshot().undecided, false);
	});

	test('a single request watches many selections, so that each decision takes effect at once', async () => {
		server.separate = true;
		server.decide = () => 'waiting';
		const added = Array.from({ length: 32 }, (_, i) => queue.add(selected(file(`f${i}`, 5)), target));
		await until(() => server.files.size === 32);
		await new Promise((resolve) => setTimeout(resolve, 20));
		const before = server.requests.filter((r) => r === 'watch').length;
		await new Promise((resolve) => setTimeout(resolve, 20));
		assert.equal(server.requests.filter((r) => r === 'watch').length, before, 'the last request is pending');

		// one of the last ones is decided first
		server.files.get('token31/0')!.status.state = 'receiving';
		assert.equal(await added[30], 1);
		assert.ok(server.requests.filter((r) => r === 'watch').length <= before + 2);
		assert.equal(queue.snapshot().finished, 1);

		// another one has ended by itself, which does not concern the others
		server.gone.add('token2');
		assert.equal(await added[1], 0);
		assert.deepEqual(queue.snapshot().failures, [{ path: 'f1', problem: 'ended' }]);
		assert.equal(queue.snapshot().finished, 2);

		for (const f of server.files.values()) if (f.status.state === 'waiting') f.status.state = 'receiving';
		assert.equal((await Promise.all(added)).filter((n) => n === 1).length, 31);
	});

	test('a canceled selection does not disturb the others, and the last one ends the request', async () => {
		server.separate = true;
		server.decide = () => 'waiting';
		const abort = new AbortController();
		const first = queue.add(selected(file('a', 5)), target, { signal: abort.signal });
		const second = queue.add(selected(file('b', 5)), target);
		await until(() => server.files.size === 2 && server.requests.at(-1) === 'watch');
		abort.abort();
		assert.equal(await first, 0);
		server.files.get('token2/0')!.status.state = 'receiving';
		assert.equal(await second, 1);

		const third = queue.add(selected(file('c', 5)), target);
		await until(() => server.files.size === 3 && server.requests.at(-1) === 'watch');
		queue.cancelAll();
		assert.equal(await third, 0);
		assert.deepEqual([queue.snapshot().running, queue.snapshot().offline], [false, false]);
	});

	test('files, which are added meanwhile, do not wait for the pending request', async () => {
		server.decide = (f) => (f.path === 'slow' ? 'waiting' : 'receiving');
		const slow = queue.add(selected(file('slow', 5)), target);
		await until(() => server.requests.includes('watch'));
		// this server knows only one selection, so the id must be another one
		const fast = queue.add(
			selected(file('noise', 0, { dir: true, problem: 'unreadable' }), file('fast', 5)),
			target
		);
		server.files.delete('0');
		server.files.set('0', {
			...file('fast', 5),
			id: '0',
			received: [],
			status: { id: '0', state: 'receiving', offset: 0, partSize: 10 },
		});
		assert.equal(await fast, 1);
		queue.cancelAll();
		await slow;
	});

	test('ends, if the backend does not know the selection anymore', async () => {
		server.fault = (request) => (request === 'part 0@10' ? 'gone' : undefined);
		assert.equal(await queue.add(selected(file('a', 50), file('b', 50)), target), 0);
		assert.deepEqual(
			queue.snapshot().failures.map((f) => f.problem),
			['ended', 'ended']
		);
		assert.deepEqual(queue.unfinished(10), { paths: ['a', 'b'], more: false });
	});

	test('tells a refused selection from an ended one', async () => {
		server.fault = (request) => (request === 'select' ? 'gone' : undefined);
		await queue.add(selected(file('a', 50)), target);
		assert.deepEqual(
			queue.snapshot().failures.map((f) => f.problem),
			['outdated']
		);

		server.fault = (request) => (request === 'select' ? 'refused' : undefined);
		await queue.add(selected(file('a', 50)), target);
		assert.deepEqual(
			queue.snapshot().failures.map((f) => f.problem),
			['refused']
		);
	});

	test('the backend knows the area of the drop, before the first file is found', async () => {
		let found = () => {};
		const searching = new Promise<void>((resolve) => (found = resolve));
		const slow: LocalSelection = {
			async *files() {
				await searching;
				yield file('a', 5);
			},
		};
		const dropped = { ...target, revision: 7 };
		const added = queue.add(slow, dropped);
		await until(() => queue.tokens().length === 1);
		assert.deepEqual([server.pages, server.targets], [[0], [dropped]]);
		found();
		assert.equal(await added, 1);
		assert.deepEqual(
			[server.pages, server.targets],
			[
				[0, 1],
				[dropped, dropped],
			]
		);
	});

	test('the files are lost at once, if the area of the drop is outdated', async () => {
		server.fault = (request) => (request === 'select' ? 'gone' : undefined);
		const added = queue.add(selected(file('a', 5), file('b', 5)), { ...target, revision: 7 });
		assert.equal(await added, 0);
		const { failed, failures } = queue.snapshot();
		assert.equal(failed, 2);
		assert.ok(failures.every((f) => f.problem === 'outdated'));
		assert.deepEqual(queue.tokens(), []);
	});

	test('an area, which has nothing to announce, is closed again', async () => {
		await queue.add(selected(file('large', 5)), { ...target, revision: 7, maxBytes: 1 });
		await until(() => server.ended.length === 1);
		assert.deepEqual(queue.tokens(), []);
	});

	test('a quiet file neither shows up nor waits', async () => {
		server.hold = (id) => (id === '1' ? new Promise(() => undefined) : Promise.resolve());
		const progress: number[] = [];
		const abort = new AbortController();
		const quiet = queue.add(selected(file('recording.wav', 20)), target, {
			quiet: true,
			progress: (sent) => progress.push(sent),
			signal: abort.signal,
		});
		assert.equal(queue.idle(), true);
		assert.equal(await quiet, 1);
		assert.equal(progress.at(-1), 20);
		assert.deepEqual([queue.snapshot().files, queue.snapshot().finished], [0, 0]);
	});

	test('a quiet file can be aborted', async () => {
		server.hold = () => new Promise(() => undefined);
		const abort = new AbortController();
		const quiet = queue.add(selected(file('recording.wav', 20)), target, { quiet: true, signal: abort.signal });
		await until(() => server.running.size === 1);
		abort.abort();
		assert.equal(await quiet, 0);
	});

	test('starts to count again after everything is done', async () => {
		await queue.add(selected(file('a', 5)), { ...target, maxBytes: 1 });
		assert.equal(queue.snapshot().failed, 1);
		await queue.add(selected(file('b', 5)), target);
		assert.deepEqual([queue.snapshot().failed, queue.snapshot().files], [0, 1]);
	});

	test('gives a sign of life for files, which wait for their turn', async () => {
		server.hold = () => new Promise(() => undefined);
		void queue.add(selected(file('a', 5), file('b', 5), file('c', 5)), target);
		await until(() => server.running.size === 2);
		const before = server.requests.filter((r) => r === 'watch').length;
		await until(() => server.requests.filter((r) => r === 'watch').length > before + 1);
		assert.ok(clock.time < 1_000_000 + 60 * 60_000);
	});
});

test('backoff grows up to half a minute', () => {
	assert.deepEqual([0, 1, 2, 3, 4, 5, 60].map(backoff), [1000, 2000, 4000, 8000, 16000, 30000, 30000]);
});

test('accepts works like the attribute of a file input', () => {
	const rows: [string[], string, string, boolean][] = [
		[[], 'a.exe', 'x/y', true],
		[['*/*'], 'a.exe', 'x/y', true],
		[['image/*'], 'a.png', 'image/png', true],
		[['image/*'], 'a.pdf', 'application/pdf', false],
		[['image/png,.PDF'], 'A.pdf', 'application/pdf', true],
		[['image/png', '.pdf'], 'a.jpg', 'image/jpeg', false],
		[['text/plain'], 'a.txt', 'text/plain; charset=utf-8', true],
		[['text/markdown'], 'a.md', '', true],
		[['.pdf'], 'a.md', '', false],
		[['text/csv'], 'a.CSV', 'application/vnd.ms-excel', true],
		[['text/csv'], 'csv', 'application/vnd.ms-excel', false],
	];
	for (const [accept, path, type, want] of rows) assert.equal(accepts(accept, path, type), want, `${accept} ${path}`);
});
