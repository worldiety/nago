/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

/** LocalFile is a file or an empty folder on the computer of the user. */
export interface LocalFile {
	/** path is relative to the selection and separated by slashes. */
	path: string;
	size: number;
	type: string;
	/** modified are milliseconds since the epoch. */
	modified: number;
	dir?: boolean;
	/** problem tells, why there is nothing to send, e.g. because the browser cannot read a folder. */
	problem?: Problem;
	read(start: number, end: number): Promise<ArrayBuffer>;
}

/** Selection are the files, which the user has picked or dropped at once. */
export interface LocalSelection {
	/** files walks through all of them, which may be called again. */
	files(): AsyncIterable<LocalFile>;
}

/** Target is the import of a window, see core.ImportFilesOptions. */
export interface Target {
	scope: string;
	receiver: string;
	/**
	 * revision tells, which options of the import the user has seen, because it may have been rendered again with other
	 * ones in the meantime. Zero stands for the latest ones.
	 */
	revision: number;
	directories: boolean;
	/** maxBytes is zero without a limit. */
	maxBytes: number;
	accept: string[];
}

export type Problem =
	| 'tooLarge'
	| 'wrongType'
	| 'noFolders'
	| 'onlyOne'
	| 'unreadable'
	| 'changed'
	| 'refused'
	/** the page has changed, before the backend got to know the selection */
	| 'outdated'
	/** a proxy between the browser and the backend does not let it pass */
	| 'blocked'
	| 'ended'
	| 'restarted'
	| 'moreRestarted'
	/** the backend explains it */
	| 'failed';

export interface FileStatus {
	id: string;
	state: 'waiting' | 'receiving' | 'completing' | 'done' | 'skipped' | 'failed';
	offset: number;
	partSize?: number;
	busy?: boolean;
	title?: string;
	message?: string;
}

export interface AnnouncedFile {
	id: string;
	path: string;
	size: number;
	type: string;
	modified: number;
	dir?: boolean;
}

/**
 * ErrorKind tells, why a request has failed: the backend does not know the selection anymore, it does not accept the
 * request, a proxy considers it as too large, there is no connection, or too many files are on their way.
 */
export type ErrorKind = 'gone' | 'refused' | 'blocked' | 'network' | 'busy';

/** TransferError tells, whether it makes sense to send a request again. */
export class TransferError extends Error {
	readonly kind: ErrorKind;

	constructor(kind: ErrorKind, message = '') {
		super(`${kind} ${message}`);
		this.kind = kind;
	}
}

/** temporary tells, that the same request may succeed later. */
function temporary(kind: ErrorKind): boolean {
	return kind === 'network' || kind === 'busy';
}

function kindOf(error: unknown): ErrorKind {
	return error instanceof TransferError ? error.kind : 'network';
}

/** Watched are files of a selection, about which only the backend knows how to go on. */
export interface Watched {
	token: string;
	files: string[];
}

export interface WatchedStatus {
	/** ended tells, that the backend does not know the selection anymore. */
	ended?: boolean;
	files: FileStatus[];
}

/** TransferApi are the requests to the backend, see core.Application.TransferHandler. All reject by a TransferError. */
export interface TransferApi {
	select(token: string, target: Target, files: AnnouncedFile[], signal: AbortSignal): Promise<{ parallel: number }>;
	status(token: string, files: string[], signal: AbortSignal): Promise<FileStatus[]>;
	/** watch answers in the same order, as soon as any file does not wait anymore, at the latest after the time. */
	watch(selections: Watched[], waitMillis: number, signal: AbortSignal): Promise<WatchedStatus[]>;
	part(
		token: string,
		file: string,
		offset: number,
		body: ArrayBuffer,
		progress: (sent: number) => void,
		signal: AbortSignal
	): Promise<FileStatus | undefined>;
	/** end cancels the files or all, if there are none. */
	end(token: string, files: string[]): Promise<void>;
}

export interface Clock {
	now(): number;
	/** sleep resolves after the time or as soon as the signal aborts. */
	sleep(millis: number, signal: AbortSignal): Promise<void>;
}

export interface AddOptions {
	/** quiet files do not show up, because whoever added them shows them. They do not wait for other files. */
	quiet?: boolean;
	progress?: (sent: number, total: number) => void;
	signal?: AbortSignal;
}

/** Failure is a file, which has not been transferred. */
export interface Failure {
	path: string;
	problem: Problem;
	title?: string;
	message?: string;
	/** maxBytes explains tooLarge. */
	maxBytes?: number;
}

/** ActiveFile is a file on its way. */
export interface ActiveFile {
	key: string;
	path: string;
	size: number;
	sent: number;
	completing: boolean;
}

export interface Snapshot {
	/** running tells, whether there is anything left to do. */
	running: boolean;
	/** undecided tells, that the application has not decided about any file yet, e.g. because it asks the user. */
	undecided: boolean;
	active: ActiveFile[];
	/** files are all known ones, which are going to be transferred or have been finished in any way. */
	files: number;
	finished: number;
	skipped: number;
	canceled: number;
	bytes: number;
	sent: number;
	/** counting tells, that files and bytes still grow. */
	counting: boolean;
	/** offline tells, that the backend does not answer, but it is tried again. */
	offline: boolean;
	/**
	 * queued tells, that the backend does not take some files yet, because the window has too many unfinished ones. The
	 * application does not know them, thus nobody else tells the user.
	 */
	queued: boolean;
	/** progress is between 0 and 1. */
	progress: number;
	/** remainingSeconds is zero, if unknown. */
	remainingSeconds: number;
	failures: Failure[];
	/** failed is the number of all failures, of which only the first ones are kept. */
	failed: number;
}

/** pageSize is how many files are announced at once. The backend accepts no more. */
export const pageSize = 100;

/** holdMillis is how long the backend may take to answer, that something has changed. */
export const holdMillis = 20_000;

/** maxWatched is how many selections are watched at once. The backend accepts no more. */
const maxWatched = 128;

/** keepAliveMillis is how often the backend hears at least of a selection, which it forgets after half an hour. */
const keepAliveMillis = 5 * 60_000;

/** slots is how many files are sent at the same time. */
const slots = 2;

/**
 * maxCompleting is how many files may wait for the application at the same time, after they have been sent. Meanwhile,
 * the next ones are sent, so that an application can store many small files at once.
 */
const maxCompleting = 64;

/** maxActive is how many files are shown in detail. */
const maxActive = 4;

const maxFailures = 100;

/** busyMillis is the pause, after which the backend may have a place for one more file. */
const busyMillis = 1000;

/**
 * fileEffort is how many bytes could be sent instead of all, what a file needs apart from its content. Otherwise, a
 * folder of tiny files besides a large one seems to take days.
 */
const fileEffort = 256 * 1024;

/** speedMillis is the time, over which the speed is measured. */
const speedMillis = 10_000;

/** backoff is the pause before the next attempt. */
export function backoff(attempt: number): number {
	return Math.min(1000 * 2 ** attempt, 30_000);
}

/**
 * typesByExtension are the types of files, for which a browser asks the operating system and may get anything, e.g. the
 * type of Excel for a csv.
 */
const typesByExtension: Record<string, string[]> = {
	csv: ['text/csv'],
	json: ['application/json'],
	md: ['text/markdown'],
	xml: ['application/xml', 'text/xml'],
	yaml: ['application/yaml'],
	yml: ['application/yaml'],
	zip: ['application/zip'],
};

/** accepts tells, whether a file matches the list of an accept attribute. A file of an unknown type is accepted. */
export function accepts(accept: string[], path: string, type: string): boolean {
	const rules = accept
		.flatMap((rule) => rule.split(','))
		.map((rule) => rule.trim().toLowerCase())
		.filter((rule) => rule !== '');
	if (rules.length === 0) return true;

	const name = path.toLowerCase();
	const mime = type.toLowerCase().split(';')[0].trim();
	const types = [mime, ...(typesByExtension[/\.([^./]+)$/.exec(name)?.[1] ?? ''] ?? [])];
	return (
		rules.some((rule) => {
			if (rule === '*' || rule === '*/*') return true;
			if (rule.startsWith('.')) return name.endsWith(rule);
			if (rule.endsWith('/*')) return types.some((t) => t.startsWith(rule.slice(0, -1)));
			return types.includes(rule);
		}) ||
		(mime === '' && rules.some((rule) => !rule.startsWith('.')))
	);
}

/** either returns a signal, which aborts with the first one. It has to be released, because the signals live longer. */
function either(...signals: AbortSignal[]): { signal: AbortSignal; release: () => void } {
	const controller = new AbortController();
	const abort = () => controller.abort();
	for (const signal of signals) {
		if (signal.aborted) abort();
		signal.addEventListener('abort', abort);
	}

	return {
		signal: controller.signal,
		release: () => signals.forEach((signal) => signal.removeEventListener('abort', abort)),
	};
}

/** Signal lets others wait for a change. */
class Signal {
	private listeners: (() => void)[] = [];

	fire(): void {
		const listeners = this.listeners;
		this.listeners = [];
		for (const listener of listeners) listener();
	}

	next(): Promise<void> {
		return new Promise((resolve) => this.listeners.push(resolve));
	}
}

interface Transfer {
	id: string;
	file: LocalFile;
	status: FileStatus;
	sent: number;
	abort: AbortController;
	/** announced tells, that the backend knows the file. */
	announced: boolean;
	started: boolean;
	finished: boolean;
}

/** Selection is what the queue knows about the files, which have been selected at once. */
class Selection {
	readonly token: string;
	readonly target: Target;
	readonly options: AddOptions;
	readonly changed = new Signal();
	readonly abort = new AbortController();
	/** files are the announced ones, which are not finished. */
	readonly files = new Map<string, Transfer>();
	/** announcing ends with a cancel, while the files, which are already completing, still need the selection. */
	readonly announcing = new AbortController();
	parallel = 1;
	announced = 0;
	/** opened tells, that the backend knows the selection, but not necessarily any file. */
	opened = false;
	/** queued tells, that the backend does not take the files yet, because the window has too many unfinished ones. */
	queued = false;
	/** walked tells, that all files are announced. */
	walked = false;
	/** ended tells, that the backend does not know the selection anymore. */
	ended = false;
	/** lost tells, why it has ended by itself. */
	lost: Problem | undefined;
	/** decided tells, that the application has decided about at least one of the files. */
	decided = false;
	contact = 0;
	succeeded = 0;
	/** counted are all files, which are known so far, and handled those, which are finished in any way. */
	readonly counted = { files: 0, bytes: 0 };
	readonly handled = { files: 0, bytes: 0 };

	constructor(token: string, target: Target, options: AddOptions) {
		this.token = token;
		this.target = target;
		this.options = options;
	}

	/** waiting are the files, about which only the backend knows how to go on. */
	waiting(): string[] {
		return [...this.files.values()].filter((t) => t.announced && isWaiting(t.status)).map((t) => t.id);
	}

	/** ready is the next file to send, unless enough of them are on their way. */
	ready(): Transfer | undefined {
		let running = 0;
		let completing = 0;
		let next: Transfer | undefined;
		for (const t of this.files.values()) {
			if (this.sent(t)) completing++;
			else if (t.started) running++;
			else if (t.status.state === 'receiving') next ??= t;
		}

		return running < this.parallel && running + completing < maxCompleting ? next : undefined;
	}

	/** sent tells, that the next file does not have to wait for this one. */
	sent(t: Transfer): boolean {
		return this.parallel > 1 && t.status.state === 'completing';
	}
}

function problemOfKind(kind: ErrorKind, selection: Selection): Problem {
	if (kind === 'gone') return selection.opened ? 'ended' : 'outdated';

	return kind === 'blocked' ? 'blocked' : 'refused';
}

function isCompleting(t: Transfer): boolean {
	return t.status.state === 'completing' || (t.sent === t.file.size && t.file.size > 0);
}

function isWaiting(status: FileStatus): boolean {
	return !!status.busy || status.state === 'waiting' || status.state === 'completing';
}

/**
 * TransferQueue sends the files of the user to the backend. It neither knows the page nor a component, so that nothing,
 * which is rendered, disturbs it. It never keeps more than a part of each file and a few hundred names in memory, no
 * matter how many files the user has dropped, and goes on after an interruption of the connection.
 */
export class TransferQueue {
	private readonly api: TransferApi;
	private readonly clock: Clock;
	private readonly newToken: () => string;
	private readonly onChange: () => void;

	private readonly selections = new Set<Selection>();
	private readonly slotFreed = new Signal();
	private usedSlots = 0;
	private polling = false;
	/** settling tells, that the pending request is answered soon, because it asks for a completing file. */
	private settling = false;
	private poked = new AbortController();
	private retry = new AbortController();
	/** troubled are all, whose last request got no answer. */
	private readonly troubled = new Set<object>();
	private counting = 0;
	private samples: { at: number; effort: number }[] = [];
	private effort = 0;
	private totals = emptyTotals();

	constructor(api: TransferApi, clock: Clock, newToken: () => string, onChange: () => void) {
		this.api = api;
		this.clock = clock;
		this.newToken = newToken;
		this.onChange = onChange;
	}

	/** add sends all files to the target. It resolves with the number of transferred files, when it is over. */
	async add(selected: LocalSelection, target: Target, options: AddOptions = {}): Promise<number> {
		if (this.idle()) this.clear();

		const selection = new Selection(this.newToken(), target, options);
		selection.contact = this.clock.now();
		this.selections.add(selection);
		options.signal?.addEventListener('abort', () => this.cancelSelection(selection));
		const counted = options.quiet ? undefined : this.count(selected, selection);

		this.change(selection);
		if (target.revision) void this.open(selection);
		await this.announceAll(selected, selection);
		selection.walked = true;
		while (selection.files.size > 0) await selection.changed.next();

		if (selection.lost) await counted;
		this.settle(selection);
		if (!selection.ended) {
			selection.ended = true;
			// frees the memory of the backend, which may even know files, whose announcement has been canceled
			void this.end(selection, []);
		}

		selection.abort.abort();
		this.selections.delete(selection);
		// nobody needs the pending request anymore
		if (this.selections.size === 0) this.poked.abort();
		this.change(selection);
		return selection.succeeded;
	}

	/** refuse tells the user about files, which are not possible at all. */
	refuse(...failures: Failure[]): void {
		if (this.idle()) this.clear();
		for (const failure of failures) this.fail(failure);
		this.onChange();
	}

	/** cancel ends the file with the key of its snapshot. It is too late for a completing one. */
	cancel(key: string): void {
		for (const selection of this.selections) {
			const [token, id] = key.split(' ');
			const transfer = selection.files.get(id);
			if (selection.token === token && transfer && transfer.status.state !== 'completing') {
				void this.end(selection, [id]);
				this.finish(selection, transfer, 'canceled');
			}
		}
	}

	/** cancelAll ends everything but the quiet files. */
	cancelAll(): void {
		for (const selection of [...this.selections]) {
			if (!selection.options.quiet) this.cancelSelection(selection);
		}
	}

	/** clear forgets everything, which is finished. */
	clear(): void {
		const { failures, failed } = emptyTotals();
		this.totals = this.idle() ? emptyTotals() : { ...this.totals, failures, failed };
		if (this.idle()) this.samples = [];
		this.onChange();
	}

	/** tokens are the secrets of all selections, which the backend may still know. */
	tokens(): string[] {
		return [...this.selections].filter((s) => !s.ended && s.opened).map((s) => s.token);
	}

	/** reconnect tries everything again, which is waiting for its next attempt. */
	reconnect(): void {
		this.retry.abort();
		this.retry = new AbortController();
	}

	/** idle tells, that no file is on its way, which the user sees. */
	idle(): boolean {
		return ![...this.selections].some((s) => !s.options.quiet);
	}

	snapshot(): Snapshot {
		const active: ActiveFile[] = [];
		let sent = this.totals.sent;
		for (const s of this.selections) {
			if (s.options.quiet) continue;

			for (const t of s.files.values()) {
				sent += t.sent;
				if (t.started) {
					const completing = isCompleting(t);
					active.push({
						key: `${s.token} ${t.id}`,
						path: t.file.path,
						size: t.file.size,
						sent: t.sent,
						completing,
					});
				}
			}
		}

		// the user can still cancel those, which are not completing
		active.sort((a, b) => Number(a.completing) - Number(b.completing));
		const { files, finished, skipped, canceled, bytes, failures, failed } = this.totals;
		const visible = [...this.selections].filter((s) => !s.options.quiet);
		const total = Math.max(bytes, sent) + Math.max(files, finished) * fileEffort;
		const done = sent + finished * fileEffort;
		const speed = this.speed();
		return {
			running: visible.length > 0,
			undecided: visible.length > 0 && !visible.some((s) => s.decided),
			active: active.slice(0, maxActive),
			files: Math.max(files, finished),
			finished,
			skipped,
			canceled,
			bytes: Math.max(bytes, sent),
			sent,
			counting: this.counting > 0,
			offline: this.troubled.size > 0,
			queued: visible.some((s) => s.queued),
			progress: total > 0 ? done / total : 0,
			remainingSeconds: speed > 0 ? (total - done) / speed : 0,
			failures: [...failures],
			failed,
		};
	}

	/** unfinished are the names of the files, which got lost, if the page goes away now. */
	unfinished(max: number): { paths: string[]; more: boolean } {
		const visible = [...this.selections].filter((s) => !s.options.quiet);
		const paths = [
			...visible.flatMap((s) => [...s.files.values()].map((t) => t.file.path)),
			...this.totals.failures.filter((f) => f.problem === 'ended').map((f) => f.path),
		];
		return { paths: paths.slice(0, max), more: paths.length > max || visible.some((s) => !s.walked) };
	}

	/** count adds up all files, while the first ones are already on their way. */
	private async count(selected: LocalSelection, selection: Selection): Promise<void> {
		this.counting++;
		let uncounted = 0;
		try {
			for await (const file of selected.files()) {
				// after a loss, the user wants to know how many are missing
				if (!selection.lost && (selection.ended || selection.announcing.signal.aborted)) break;

				if (!file.dir) {
					this.totals.files++;
					this.totals.bytes += file.size;
					selection.counted.files++;
					selection.counted.bytes += file.size;
				}

				if (++uncounted % 500 === 0) this.onChange();
			}
		} finally {
			this.counting--;
			this.onChange();
		}
	}

	/** settle takes those files into account, which have not been announced before the end. */
	private settle(selection: Selection): void {
		if (selection.options.quiet || !(selection.lost || selection.announcing.signal.aborted)) return;

		const rest = Math.max(0, selection.counted.files - selection.handled.files);
		this.totals.finished += rest;
		this.totals.sent += Math.max(0, selection.counted.bytes - selection.handled.bytes);
		if (selection.lost) this.totals.failed += rest;
		else this.totals.canceled += rest;
	}

	/**
	 * open lets the backend know the selection, before there is any file to announce. It may take a while to walk through
	 * a folder, but the backend soon forgets an area, which is not rendered anymore.
	 */
	private async open(selection: Selection): Promise<void> {
		const { signal } = selection.announcing;
		const answer = await this.persist(selection, signal, () =>
			this.api.select(selection.token, selection.target, [], signal)
		);
		if (!answer) return;

		selection.opened = true;
		this.poll();
	}

	private async announceAll(selected: LocalSelection, selection: Selection): Promise<void> {
		let page: Transfer[] = [];
		const over = () => selection.ended || selection.announcing.signal.aborted;
		const flush = async () => {
			// a large folder is announced step by step
			while (selection.files.size > pageSize && !over()) await selection.changed.next();
			if (over() || page.length === 0) return;

			const files = page;
			page = [];
			await this.announce(selection, files);
		};

		let id = 0;
		let since = this.clock.now();
		for await (const file of selected.files()) {
			if (over()) return;

			const problem = this.problemOf(file, selection.target);
			if (problem) {
				this.finishUnsent(selection, file, problem);
				continue;
			}

			if (page.length === 0) since = this.clock.now();
			page.push({
				id: String(id++),
				file,
				status: { id: '', state: 'waiting', offset: 0 },
				sent: 0,
				abort: new AbortController(),
				announced: false,
				started: false,
				finished: false,
			});

			// a slow drive must not delay the first files
			if (page.length === pageSize || this.clock.now() - since > 1000) await flush();
		}

		await flush();
	}

	private problemOf(file: LocalFile, target: Target): Problem | undefined {
		if (file.problem) return file.problem;
		if (file.dir) return target.directories ? undefined : 'noFolders';
		if (target.maxBytes > 0 && file.size > target.maxBytes) return 'tooLarge';
		return accepts(target.accept, file.path, file.type) ? undefined : 'wrongType';
	}

	private async announce(selection: Selection, page: Transfer[]): Promise<void> {
		for (const t of page) selection.files.set(t.id, t);
		this.change(selection);

		const files = page.map(({ id, file: { path, size, type, modified, dir } }) => ({
			id,
			path,
			size,
			type,
			modified,
			dir,
		}));
		const { signal } = selection.announcing;
		const answer = await this.persist(selection, signal, () =>
			this.api.select(selection.token, selection.target, files, signal)
		);
		if (!answer) return;

		for (const t of page) t.announced = true;
		selection.opened = true;
		selection.announced += files.length;
		selection.parallel = Math.max(1, answer.parallel);
		this.poll();
	}

	/**
	 * persist repeats the request, until there is an answer. Without an answer, the selection has ended or the signal
	 * has been aborted.
	 */
	private async persist<T>(
		selection: Selection,
		signal: AbortSignal,
		request: () => Promise<T>
	): Promise<T | undefined> {
		const request_ = {};
		try {
			for (let attempt = 0; !signal.aborted && !selection.ended; attempt++) {
				try {
					const answer = await request();
					selection.contact = this.clock.now();
					this.queue(selection, false);
					return answer;
				} catch (e) {
					if (signal.aborted || selection.ended) return undefined;

					const kind = kindOf(e);
					if (!temporary(kind)) {
						this.lose(selection, problemOfKind(kind, selection));
						return undefined;
					}

					this.trouble(request_, kind === 'network');
					this.queue(selection, kind === 'busy');
					await this.pause(kind === 'busy' ? busyMillis : backoff(attempt), signal);
				}
			}

			return undefined;
		} finally {
			this.trouble(request_, false);
		}
	}

	/** pause waits until the next attempt, which is at once, if the connection is back. */
	private async pause(millis: number, signal: AbortSignal): Promise<void> {
		const ended = either(signal, this.retry.signal);
		await this.clock.sleep(millis, ended.signal);
		ended.release();
	}

	private trouble(cause: object, troubled: boolean): void {
		if (troubled === this.troubled.has(cause)) return;

		if (troubled) this.troubled.add(cause);
		else this.troubled.delete(cause);
		this.onChange();
	}

	private queue(selection: Selection, queued: boolean): void {
		if (queued === selection.queued) return;

		selection.queued = queued;
		this.onChange();
	}

	/**
	 * poll asks for all files, which wait for the application. There is only one such request at the same time, no matter
	 * how many selections there are, because a browser has only a few connections.
	 */
	private poll(): void {
		this.poked.abort();
		this.poked = new AbortController();
		if (this.polling) return;

		this.polling = true;
		void this.pollAll().finally(() => (this.polling = false));
	}

	private async pollAll(): Promise<void> {
		let attempt = 0;
		while (this.selections.size > 0) {
			const poked = this.poked.signal;
			const now = this.clock.now();
			const due = [...this.selections]
				.filter((s) => !s.ended && s.opened && (s.waiting().length > 0 || now - s.contact >= keepAliveMillis))
				.sort((a, b) => a.contact - b.contact)
				.slice(0, maxWatched);
			if (due.length === 0) {
				await this.clock.sleep(keepAliveMillis / 5, poked);
				continue;
			}

			const watched = due.map((s) => ({ token: s.token, files: s.waiting() }));
			this.settling = due.some((s) => [...s.files.values()].some((t) => t.status.state === 'completing'));
			const hold = watched.every((w) => w.files.length === 0) ? 0 : this.settling ? 1000 : holdMillis;
			try {
				const answers = await this.api.watch(watched, hold, poked);
				attempt = 0;
				this.trouble(this, false);
				due.forEach((selection, i) => {
					// it may have ended in the meantime
					if (selection.ended) return;

					const answer = answers[i];
					if (!answer || answer.ended) {
						this.lose(selection, 'ended');
						return;
					}

					selection.contact = this.clock.now();
					this.apply(selection, watched[i].files, answer.files);
				});
			} catch (e) {
				if (poked.aborted) continue;

				if (!temporary(kindOf(e))) {
					for (const selection of due) this.lose(selection, 'ended');
					continue;
				}

				this.trouble(this, true);
				await this.pause(backoff(attempt++), poked);
			} finally {
				this.settling = false;
			}
		}

		this.trouble(this, false);
	}

	private apply(selection: Selection, asked: string[], answer: FileStatus[]): void {
		const states = new Map(answer.map((status) => [status.id, status]));
		for (const id of asked) {
			const transfer = selection.files.get(id);
			if (transfer) this.update(selection, transfer, states.get(id));
		}

		this.start(selection);
	}

	/** update takes over what the backend knows about the file. It has forgotten a file without a status. */
	private update(selection: Selection, transfer: Transfer, status: FileStatus | undefined): void {
		if (transfer.finished) return;

		if (!status) {
			this.finish(selection, transfer, 'failed', { path: transfer.file.path, problem: 'ended' });
			return;
		}

		transfer.status = status;
		selection.decided ||= status.state !== 'waiting';
		this.progress(
			selection,
			transfer,
			status.state === 'receiving' && !status.busy ? status.offset : transfer.sent
		);
		switch (status.state) {
			case 'done':
				this.progress(selection, transfer, transfer.file.size);
				this.finish(selection, transfer, status.state);
				break;
			case 'skipped':
				this.finish(selection, transfer, status.state);
				break;
			case 'failed': {
				const { title, message } = status;
				const problem = title || message ? 'failed' : 'ended';
				this.finish(selection, transfer, 'failed', { path: transfer.file.path, problem, title, message });
				break;
			}
			default:
				this.change(selection);
		}
	}

	/** start sends as many files as possible. */
	private start(selection: Selection): void {
		for (let t = selection.ready(); t; t = selection.ready()) {
			t.started = true;
			void this.send(selection, t).finally(() => this.start(selection));
		}
	}

	private async send(selection: Selection, transfer: Transfer): Promise<void> {
		const needsSlot = !selection.options.quiet;
		if (needsSlot) {
			while (this.usedSlots >= slots && !transfer.finished) await this.slotFreed.next();
			if (transfer.finished) return;
			this.usedSlots++;
		}

		try {
			let attempt = 0;
			while (!transfer.finished) {
				if (selection.sent(transfer)) {
					// a new request would abort the pending one, whose connection is lost then
					if (!this.settling) this.poll();
					return;
				}

				if (isWaiting(transfer.status)) {
					this.poll();
					await selection.changed.next();
					continue;
				}

				const { offset } = transfer.status;
				await this.sendPart(selection, transfer, attempt);
				attempt = transfer.status.offset > offset ? 0 : attempt + 1;
			}
		} finally {
			this.trouble(transfer, false);
			if (needsSlot) {
				this.usedSlots--;
				this.slotFreed.fire();
			}
		}
	}

	private async sendPart(selection: Selection, transfer: Transfer, attempt: number): Promise<void> {
		const { file, id, abort } = transfer;
		const { offset, partSize = file.size } = transfer.status;
		const end = Math.min(offset + partSize, file.size);

		// Reading the part before is the only way to find out, that the file has been changed or that its drive is gone.
		// Otherwise, it looks like a lost connection.
		const body = await file.read(offset, end).catch(() => undefined);
		if (transfer.finished) return;

		if (body?.byteLength !== end - offset) {
			void this.end(selection, [id]);
			this.finish(selection, transfer, 'failed', { path: file.path, problem: 'changed' });
			return;
		}

		let retryMillis = backoff(attempt);
		try {
			const progress = (sent: number) => {
				// all bytes are on their way, but the backend has not confirmed them
				if (!transfer.finished) this.progress(selection, transfer, Math.min(offset + sent, end));
			};
			const status = await this.api.part(selection.token, id, offset, body, progress, abort.signal);
			this.trouble(transfer, false);
			selection.contact = this.clock.now();
			this.update(selection, transfer, status);
			if (transfer.status.state !== 'receiving' || transfer.status.busy || transfer.status.offset > offset)
				return;
		} catch (e) {
			if (transfer.finished) return;

			const kind = kindOf(e);
			if (kind === 'gone') {
				this.lose(selection, 'ended');
				return;
			}

			if (!temporary(kind)) {
				void this.end(selection, [id]);
				this.finish(selection, transfer, 'failed', {
					path: file.path,
					problem: problemOfKind(kind, selection),
				});
				return;
			}

			// the first time, only the status tells, whether the connection is really lost
			this.trouble(transfer, kind === 'network' && attempt > 0);
			if (kind === 'busy') retryMillis = busyMillis;
		}

		this.progress(selection, transfer, offset);
		const reconnected = this.retry.signal;

		// The backend may have received the part, even though its answer got lost. Or the application has refused the file
		// in the middle of the part. Then the backend answers and closes the connection, while the browser still sends,
		// which looks like a lost connection.
		const answer = await this.persist(selection, abort.signal, () =>
			this.api.status(selection.token, [id], abort.signal)
		);
		if (!answer) return;

		this.update(selection, transfer, answer[0]);
		if (transfer.finished || isWaiting(transfer.status) || transfer.status.offset > offset) return;

		if (!reconnected.aborted) await this.pause(retryMillis, abort.signal);
	}

	private progress(selection: Selection, transfer: Transfer, sent: number): void {
		const before = transfer.sent;
		transfer.sent = sent;
		selection.options.progress?.(sent, transfer.file.size);
		if (selection.options.quiet) return;

		this.measure(Math.max(0, sent - before));
		this.onChange();
	}

	private measure(effort: number): void {
		this.effort += effort;
		const now = this.clock.now();
		if (now - (this.samples.at(-1)?.at ?? 0) >= 500) this.samples.push({ at: now, effort: this.effort });
		while (this.samples.length > 2 && now - this.samples[0].at > speedMillis) this.samples.shift();
	}

	private speed(): number {
		const [first, last] = [this.samples[0], this.samples.at(-1)];
		if (!first || !last || last.at - first.at < 1000 || this.clock.now() - last.at > speedMillis) return 0;
		return ((last.effort - first.effort) * 1000) / (last.at - first.at);
	}

	private finish(
		selection: Selection,
		transfer: Transfer,
		result: 'done' | 'skipped' | 'canceled' | 'failed',
		failure?: Failure
	): void {
		if (transfer.finished) return;

		transfer.finished = true;
		transfer.abort.abort();
		selection.files.delete(transfer.id);
		if (result === 'done') selection.succeeded++;
		if (!selection.options.quiet && !transfer.file.dir) {
			// the rest is not going to come anymore
			this.measure(transfer.file.size - transfer.sent + fileEffort);
			this.handled(selection, transfer.file);
			if (result === 'skipped') this.totals.skipped++;
			if (result === 'canceled') this.totals.canceled++;
			if (failure) this.fail(failure);
		}

		this.change(selection);
	}

	/** finishUnsent is for a file, which the backend never gets to know. */
	private finishUnsent(selection: Selection, file: LocalFile, problem: Problem): void {
		if (selection.options.quiet) return;

		if (!file.dir) this.handled(selection, file);
		this.fail({ path: file.path, problem, maxBytes: selection.target.maxBytes });
		this.onChange();
	}

	private handled(selection: Selection, file: LocalFile): void {
		this.totals.sent += file.size;
		this.totals.finished++;
		selection.handled.files++;
		selection.handled.bytes += file.size;
	}

	private fail(failure: Failure): void {
		this.totals.failed++;
		if (this.totals.failures.length < maxFailures) this.totals.failures.push(failure);
	}

	/** lose ends the selection, which the backend does not know anymore. */
	private lose(selection: Selection, problem: Problem): void {
		if (selection.ended) return;

		selection.ended = true;
		selection.lost = problem;
		selection.announcing.abort();
		selection.abort.abort();
		for (const t of [...selection.files.values()]) {
			this.finish(selection, t, 'failed', { path: t.file.path, problem });
		}

		this.change(selection);
	}

	private cancelSelection(selection: Selection): void {
		if (selection.ended) return;

		selection.announcing.abort();
		// only the backend knows, whether it is too late for the completing ones
		const canceled = [...selection.files.values()].filter((t) => t.status.state !== 'completing');
		if (canceled.length > 0 && canceled.length < selection.files.size) {
			void this.end(
				selection,
				canceled.map((t) => t.id)
			);
		}

		for (const t of canceled) this.finish(selection, t, 'canceled');
		this.change(selection);
	}

	/**
	 * end tells the backend, that nobody is going to send the files, or that the entire selection is over without any
	 * files. It finds out the latter by itself, if that fails for long. But as long as the selection goes on, a canceled
	 * file would keep the others from being sent.
	 */
	private async end(selection: Selection, files: string[]): Promise<void> {
		const all = files.length === 0;
		const signal = all ? new AbortController().signal : selection.abort.signal;
		for (let attempt = 0; all ? attempt < 6 : !selection.ended; attempt++) {
			try {
				await this.api.end(selection.token, files);
				return;
			} catch {
				await this.pause(backoff(attempt), signal);
			}
		}
	}

	private change(selection: Selection): void {
		selection.changed.fire();
		this.slotFreed.fire();
		this.onChange();
	}
}

function emptyTotals() {
	return {
		files: 0,
		finished: 0,
		skipped: 0,
		canceled: 0,
		bytes: 0,
		sent: 0,
		failures: [] as Failure[],
		failed: 0,
	};
}
