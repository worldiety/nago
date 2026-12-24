<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts" setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { useI18n } from 'vue-i18n';
import ChevronDownIcon from '@/assets/svg/chevron-down.svg';
import CloseIcon from '@/assets/svg/close.svg';
import { formatBytes, remainingTime } from '@/shared/transfer/format';
import type { Failure } from '@/shared/transfer/transferQueue';
import { transferQueue, transferSnapshot } from '@/shared/transfer/transfers';

/** showMillis keeps the panel hidden for a file, which is there in no time. */
const showMillis = 600;

/** successMillis is, how long a success stays visible. */
const successMillis = 4000;

const { t, locale } = useI18n();

const visible = ref(false);
// on a phone, the details would cover most of the page
const collapsed = ref(!window.matchMedia('(min-width: 640px)').matches);
const askCancel = ref(false);
const hovered = ref(false);

const s = transferSnapshot;
// the application itself shows the files, about which it has not decided yet, but it does not know the queued ones
const running = computed(() => s.value.running && (!s.value.undecided || s.value.queued));
const ended = computed(() => !running.value && s.value.finished + s.value.failed > 0);
/** queued tells, that nothing happens, until the backend takes the next files. */
const queued = computed(() => s.value.queued && s.value.active.length === 0);
const percent = computed(() => Math.floor(s.value.progress * 100));
const uploaded = computed(() => Math.max(0, s.value.finished - s.value.skipped - s.value.canceled - s.value.failed));

const title = computed(() => {
	if (running.value) {
		const { finished, files } = s.value;
		return t('transfer.running', { done: number(finished), files: number(files) }, files);
	}

	if (s.value.failed > 0) return t('transfer.failed', { n: number(s.value.failed) }, s.value.failed);
	if (uploaded.value === 0 && s.value.skipped > 0 && s.value.canceled === 0) return t('transfer.nothingNew');
	if (uploaded.value === 0) return t('transfer.canceled');
	return t('transfer.done', { n: number(uploaded.value) }, uploaded.value);
});

const details = computed(() => {
	const { offline, counting, sent, bytes, remainingSeconds, skipped, canceled } = s.value;
	const parts: string[] = [];
	if (running.value) {
		if (offline) return t('transfer.offline');
		if (queued.value) return t('transfer.queued');

		parts.push(t('transfer.amount', { sent: size(sent), bytes: size(bytes) }));
		if (counting) parts.push(t('transfer.counting'));
		else if (remainingSeconds > 0) parts.push(remaining(remainingSeconds));
	}

	if (skipped > 0) parts.push(t('transfer.skipped', { n: number(skipped) }, skipped));
	// otherwise, it is the title
	if (!running.value && canceled > 0 && (uploaded.value > 0 || s.value.failed > 0)) {
		parts.push(t('transfer.canceledFiles', { n: number(canceled) }, canceled));
	}

	return parts.join(' · ');
});

/** announcement is for a screen reader, which must not repeat each percent. */
const announcement = computed(() => {
	if (!visible.value) return '';
	if (!running.value) return title.value;
	if (s.value.offline) return t('transfer.offline');
	return t(queued.value ? 'transfer.queued' : 'transfer.started');
});

let showTimer: ReturnType<typeof setTimeout> | undefined;
let closeTimer: ReturnType<typeof setTimeout> | undefined;

function clearTimers(): void {
	clearTimeout(showTimer);
	clearTimeout(closeTimer);
	showTimer = closeTimer = undefined;
}

watch(
	[running, ended, () => s.value.failed, () => s.value.skipped, hovered],
	() => {
		if (running.value) {
			clearTimeout(closeTimer);
			// each skipped file comes along here, so a pending timer must go on
			if (!visible.value) showTimer ??= setTimeout(() => (visible.value = true), showMillis);
			return;
		}

		clearTimers();
		askCancel.value = false;
		if (s.value.failed > 0) {
			visible.value = true;
			collapsed.value = false;
		} else if (ended.value && (visible.value || s.value.skipped > 0)) {
			visible.value = true;
			if (!hovered.value) closeTimer = setTimeout(close, successMillis);
		} else if (!ended.value) {
			visible.value = false;
		}
	},
	{ immediate: true }
);

onBeforeUnmount(clearTimers);

function close(): void {
	visible.value = false;
	transferQueue.clear();
}

function cancelAll(): void {
	askCancel.value = false;
	transferQueue.cancelAll();
}

function number(n: number): string {
	return n.toLocaleString(locale.value);
}

function size(bytes: number): string {
	return formatBytes(bytes, locale.value);
}

function remaining(seconds: number): string {
	const { unit, n } = remainingTime(seconds);
	return t(`transfer.remaining.${unit}`, { n }, n);
}

function reason(failure: Failure): string {
	if (failure.problem === 'failed') {
		return [failure.title, failure.message].filter((text) => !!text).join(': ');
	}

	return t(`transfer.problem.${failure.problem}`, { max: size(failure.maxBytes ?? 0) });
}

function fileName(path: string): string {
	return path.substring(path.lastIndexOf('/') + 1);
}
</script>

<template>
	<div class="sr-only" role="status">{{ announcement }}</div>
	<!-- on the left, because a floating button, e.g. of the chat, is on the right -->
	<section
		v-if="visible"
		class="transfers absolute right-2 bottom-2 left-2 sm:right-auto sm:left-4 sm:bottom-4 sm:w-96 pointer-events-auto rounded-xl bg-M2 text-M8 text-sm shadow-lg border border-M5"
		:aria-label="$t('transfer.label')"
		@mouseenter="hovered = true"
		@mouseleave="hovered = false"
	>
		<header class="flex items-start gap-2 p-3">
			<div class="grow min-w-0">
				<div class="font-medium">{{ title }}</div>
				<div v-if="details" class="text-xs mt-0.5" :class="{ 'text-SE0': running && s.offline }">
					{{ details }}
				</div>
			</div>
			<span v-if="running" class="shrink-0 whitespace-nowrap tabular-nums pt-px">{{ percent }} %</span>
			<button
				v-if="s.active.length > 0 || s.failures.length > 0"
				type="button"
				class="icon-button"
				:aria-expanded="!collapsed"
				:aria-label="$t(collapsed ? 'transfer.expand' : 'transfer.collapse')"
				:title="$t(collapsed ? 'transfer.expand' : 'transfer.collapse')"
				@click="collapsed = !collapsed"
			>
				<chevron-down-icon class="h-3" :class="{ '-scale-y-100': collapsed }" aria-hidden="true" />
			</button>
			<button
				type="button"
				class="icon-button"
				:aria-label="$t(running ? 'transfer.cancelAll' : 'transfer.close')"
				:title="$t(running ? 'transfer.cancelAll' : 'transfer.close')"
				@click="running ? (askCancel = !askCancel) : close()"
			>
				<close-icon class="h-3" aria-hidden="true" />
			</button>
		</header>

		<div
			v-if="running"
			class="mx-3 mb-3 h-1.5 rounded-full bg-M5 overflow-hidden"
			role="progressbar"
			aria-valuemin="0"
			aria-valuemax="100"
			:aria-valuenow="percent"
			:aria-label="$t('transfer.label')"
		>
			<div class="h-full bg-I0 transition-all duration-300" :style="{ width: percent + '%' }"></div>
		</div>

		<div v-if="askCancel" class="flex items-center gap-2 px-3 pb-3" role="group">
			<span class="grow">{{ $t('transfer.askCancel') }}</span>
			<button type="button" class="button-tertiary small" @click="askCancel = false">
				{{ $t('transfer.continue') }}
			</button>
			<button type="button" class="button-secondary small" @click="cancelAll">
				{{ $t('transfer.cancel') }}
			</button>
		</div>

		<ul v-if="!collapsed && s.active.length > 0" class="border-t border-M5 p-3 flex flex-col gap-2">
			<li v-for="file in s.active" :key="file.key" class="flex items-center gap-2">
				<div class="grow min-w-0">
					<div class="truncate" :title="file.path">{{ fileName(file.path) }}</div>
					<div class="text-xs">
						<template v-if="file.completing">{{ $t('transfer.completing') }}</template>
						<template v-else>
							{{ $t('transfer.amount', { sent: size(file.sent), bytes: size(file.size) }) }}
						</template>
					</div>
				</div>
				<button
					type="button"
					class="icon-button"
					:disabled="file.completing"
					:aria-label="$t('transfer.cancelFile', { name: fileName(file.path) })"
					:title="$t('transfer.cancelFile', { name: fileName(file.path) })"
					@click="transferQueue.cancel(file.key)"
				>
					<close-icon class="h-2.5" aria-hidden="true" />
				</button>
			</li>
		</ul>

		<ul
			v-if="!collapsed && s.failures.length > 0"
			class="border-t border-M5 p-3 flex flex-col gap-2 max-h-60 overflow-y-auto"
			tabindex="0"
			:aria-label="$t('transfer.failures')"
		>
			<li v-for="(failure, i) in s.failures" :key="i">
				<div v-if="failure.path" class="break-all font-medium">{{ failure.path }}</div>
				<div class="text-SE0">{{ reason(failure) }}</div>
			</li>
			<li v-if="s.failed > s.failures.length">
				{{
					$t(
						'transfer.moreFailures',
						{ n: number(s.failed - s.failures.length) },
						s.failed - s.failures.length
					)
				}}
			</li>
		</ul>
	</section>
</template>

<style scoped>
@reference '@/assets/css/tailwind.css';

.icon-button {
	@apply shrink-0 p-1.5 rounded-lg text-M8 hover:bg-M5;
	@apply focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-I0;

	&:disabled {
		@apply opacity-40 pointer-events-none;
	}
}
</style>
