/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */
import type { ErrorKind, FileStatus, TransferApi, WatchedStatus } from './transferQueue';
import { holdMillis, TransferError } from './transferQueue';

/** endpoint is core.TransferEndpoint. */
const endpoint = '/api/nago/v1/transfer/';

/** silenceMillis is, after which time without any progress a request is given up, e.g. after the computer slept. */
const silenceMillis = 2 * holdMillis + 30_000;

interface Request {
	token?: string;
	headers?: Record<string, string>;
	body: string | ArrayBuffer;
	progress?: (sent: number) => void;
	signal?: AbortSignal;
}

/** post sends a request. It does not use fetch, which does not tell the progress. */
function post<T>(name: string, { token, headers, body, progress, signal }: Request): Promise<T> {
	return new Promise<T>((resolve, reject) => {
		const request = new XMLHttpRequest();
		const abort = () => request.abort();
		let silence: ReturnType<typeof setTimeout>;
		const alive = () => {
			clearTimeout(silence);
			silence = setTimeout(abort, silenceMillis);
		};

		if (signal?.aborted) {
			reject(new TransferError('network', 'aborted'));
			return;
		}

		signal?.addEventListener('abort', abort);
		request.upload.addEventListener('progress', (event) => {
			alive();
			progress?.(event.loaded);
		});
		request.addEventListener('loadend', () => {
			clearTimeout(silence);
			signal?.removeEventListener('abort', abort);
			const { status } = request;
			if (status >= 200 && status < 300) {
				if (status !== 204 && !request.response) reject(new TransferError('refused', 'unexpected answer'));
				else resolve(request.response as T);
				return;
			}

			reject(new TransferError(kindOf(status), String(status)));
		});

		request.open('POST', endpoint + name);
		request.responseType = 'json';
		if (token) request.setRequestHeader('X-Nago-Transfer', token);
		for (const [key, value] of Object.entries(headers ?? {})) request.setRequestHeader(key, value);
		alive();
		request.send(body);
	});
}

function kindOf(status: number): ErrorKind {
	if (status === 404) return 'gone';
	if (status === 413) return 'blocked';
	if (status === 429) return 'busy';

	// a proxy answers with 502, 503 or 504, while the application restarts
	return status === 0 || status >= 500 || status === 408 || status === 425 ? 'network' : 'refused';
}

const json = { 'Content-Type': 'application/json' };

/** httpTransferApi sends the requests to core.Application.TransferHandler. */
export const httpTransferApi: TransferApi = {
	select(token, { scope, receiver, revision }, files, signal) {
		const body = JSON.stringify({ scope, receiver, revision, files });
		return post('select', { token, headers: json, body, signal });
	},

	async status(token, files, signal) {
		const body = JSON.stringify({ files });
		return (await post<{ files: FileStatus[] }>('status', { token, headers: json, body, signal })).files;
	},

	async watch(selections, wait, signal) {
		const body = JSON.stringify({ selections, wait });
		return (await post<{ selections: WatchedStatus[] }>('watch', { headers: json, body, signal })).selections;
	},

	async part(token, file, offset, body, progress, signal) {
		const headers = {
			'Content-Type': 'application/octet-stream',
			'X-Nago-File': file,
			'X-Nago-Offset': String(offset),
		};
		return (await post<{ files: FileStatus[] }>('part', { token, headers, body, progress, signal })).files[0];
	},

	async end(token, files) {
		await post('end', { headers: json, body: JSON.stringify({ token, files }) });
	},
};

/** endByBeacon ends the selections, while the page goes away and cannot send anything else anymore. */
export function endByBeacon(tokens: string[]): void {
	for (const token of tokens) navigator.sendBeacon?.(endpoint + 'end', JSON.stringify({ token, files: [] }));
}
