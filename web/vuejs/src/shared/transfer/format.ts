/**
 * Copyright (c) 2026 worldiety GmbH
 *
 * This file is part of the NAGO Low-Code Platform.
 * Licensed under the terms specified in the LICENSE file.
 *
 * SPDX-License-Identifier: Custom-License
 */

const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];

/** formatBytes returns the size with a suitable unit. */
export function formatBytes(bytes: number, locale: string): string {
	let i = 0;
	// 1023.96 KiB would be shown as 1,024 KiB
	while (bytes >= 1023.95 && i < units.length - 1) {
		bytes /= 1024;
		i++;
	}

	return `${bytes.toLocaleString(locale, { maximumFractionDigits: i === 0 ? 0 : 1 })} ${units[i]}`;
}

/** remainingTime rounds up to a unit, which does not change with each update. */
export function remainingTime(seconds: number): { unit: 'seconds' | 'minutes' | 'hours' | 'days'; n: number } {
	if (seconds <= 50) return { unit: 'seconds', n: Math.max(5, Math.ceil(seconds / 5) * 5) };
	if (seconds <= 90 * 60) return { unit: 'minutes', n: Math.ceil(seconds / 60) };
	if (seconds <= 36 * 3600) return { unit: 'hours', n: Math.ceil(seconds / 3600) };
	return { unit: 'days', n: Math.ceil(seconds / 86400) };
}
