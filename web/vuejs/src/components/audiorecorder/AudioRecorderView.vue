<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script lang="ts">
import { RecorderSession } from '@/components/audiorecorder/session';
import type { AudioRecorder } from '@/shared/proto/nprotoc_gen';

/** SharedSession is a session together with the components, which currently show it. */
interface SharedSession {
	session: RecorderSession;
	/** ui is the latest properties, which the session acts for. */
	ui: AudioRecorder;
	views: number;
	/** refocus tells, that the focus was on the recorder, when its view has been replaced. */
	refocus: boolean;
}

/**
 * sessions are the recorders by their id. A view is replaced by another one, when the backend renders another layout,
 * which it usually does, as soon as a recorder becomes active. The recording must not end with it.
 */
const sessions = new Map<string, SharedSession>();

/** graceMillis is how long a recording waits for its next view, before it is discarded. */
const graceMillis = 1000;
</script>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import CheckIcon from '@/assets/svg/check.svg';
import CloseIcon from '@/assets/svg/close.svg';
import MicrophoneIcon from '@/assets/svg/microphone.svg';
import { startCapture } from '@/components/audiorecorder/capture';
import { levelCount } from '@/components/audiorecorder/session';
import { frameCSS } from '@/components/shared/frame';
import { bool2Str } from '@/components/shared/util';
import { useServiceAdapter } from '@/composables/serviceAdapter';
import { nextRID } from '@/eventhandling';
import { UpdateStateValueRequested } from '@/shared/proto/nprotoc_gen';
import { fromFiles } from '@/shared/transfer/localFiles';
import { transferFiles } from '@/shared/transfer/transfers';

const props = defineProps<{
	ui: AudioRecorder;
}>();

const serviceAdapter = useServiceAdapter();

const root = ref<HTMLElement>();
const shared = share();
const { session } = shared;
const state = session.state;

const frameStyles = computed<string>(() => frameCSS(props.ui.frame).join(';'));

/** bars fill up the missing levels, so that the newest one is always at the same place. */
const bars = computed<number[]>(() => [...Array(levelCount - state.levels.length).fill(0), ...state.levels]);

/** limitVisible tells, that the recording ends soon by itself. */
const limitVisible = computed<boolean>(() => {
	const max = props.ui.maxDuration ?? 0;
	return max > 0 && max - state.seconds <= 30;
});

function share(): SharedSession {
	const id = props.ui.id ?? '';
	const existing = sessions.get(id);
	if (existing) return existing;

	const created: SharedSession = {
		ui: props.ui,
		views: 0,
		refocus: false,
		session: new RecorderSession({
			capture: startCapture,
			activeChanged: (active) => sendActive(created, active),
			upload: (recording, progress, signal) => upload(created, recording, progress, signal),
		}),
	};
	sessions.set(id, created);
	return created;
}

function sendActive(target: SharedSession, active: boolean): void {
	serviceAdapter.sendEvent(new UpdateStateValueRequested(target.ui.inputValue, 0, nextRID(), bool2Str(active)));
}

async function upload(
	target: SharedSession,
	recording: Blob,
	progress: (percent: number) => void,
	signal: AbortSignal
): Promise<boolean> {
	const { id, scopeID } = target.ui;
	if (!id || !scopeID) return false;

	const received = await transferFiles(
		fromFiles([new File([recording], 'recording.wav', { type: recording.type })]),
		{ scope: scopeID, receiver: id, revision: 0, directories: false, maxBytes: 0, accept: [] },
		{
			// the recorder shows the progress itself
			quiet: true,
			progress: (sent, total) => progress(total > 0 ? Math.round((sent / total) * 100) : 0),
			signal,
		}
	);
	if (received === 0) console.warn('the recording has not been received');
	return received > 0;
}

function time(seconds: number): string {
	return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
}

/** click does what a button says, unless the click was meant for the button, which has been there before. */
function click(step: () => void): void {
	if (session.settled) step();
}

/** focusMain moves the focus to the button, which is the next step. */
function focusMain(): void {
	nextTick(() => root.value?.querySelector<HTMLElement>('[data-main]')?.focus());
}

watch(
	() => props.ui,
	(ui) => {
		shared.ui = ui;
		session.maxSeconds = ui.maxDuration ?? 0;
	},
	{ immediate: true }
);

// the focused button disappears with each step, and the focus must not get lost with it
watch(
	() => state.status,
	() => {
		if (root.value?.contains(document.activeElement)) focusMain();
	},
	{ flush: 'pre' }
);

onMounted(() => {
	shared.views++;
	if (shared.refocus) {
		shared.refocus = false;
		// the user may already type somewhere else, because the next view may come a while after the former one
		if (!document.activeElement || document.activeElement === document.body) focusMain();
	}

	// e.g. the recording has been discarded together with its former view, or this is another window
	if (session.active !== (props.ui.value ?? false)) sendActive(shared, session.active);
});

onBeforeUnmount(() => {
	shared.views--;
	shared.refocus = root.value?.contains(document.activeElement) ?? false;

	const id = props.ui.id ?? '';
	setTimeout(() => {
		if (shared.views > 0) return;

		// what the user has finished still arrives
		if (state.status !== 'uploading') session.discard();
		if (sessions.get(id) === shared && !session.active) sessions.delete(id);
	}, graceMillis);
});
</script>

<template>
	<div
		:id="ui.id"
		ref="root"
		class="audio-recorder"
		:class="{ active: state.status !== 'idle' }"
		:style="frameStyles"
	>
		<button
			v-if="state.status === 'idle'"
			type="button"
			class="button-secondary !p-0 !w-10"
			data-main
			:disabled="ui.disabled"
			:title="ui.accessibilityLabel || $t('audioRecorder.record')"
			:aria-label="ui.accessibilityLabel || $t('audioRecorder.record')"
			@click="click(() => session.start())"
		>
			<MicrophoneIcon class="icon" />
		</button>

		<template v-else>
			<p v-if="state.status === 'failed'" role="alert" class="message error">
				{{ $t(`audioRecorder.${state.error}`, [state.detail]) }}
			</p>
			<p v-else-if="state.status === 'starting'" role="status" class="message">
				{{ $t('audioRecorder.starting') }}
			</p>
			<p v-else-if="state.status === 'uploading'" class="message">
				{{ $t('audioRecorder.uploading', [state.percent]) }}
			</p>
			<template v-else>
				<span role="status" class="sr-only">{{ $t('audioRecorder.recording') }}</span>
				<MicrophoneIcon class="icon recording" />
				<span role="timer" class="time">
					{{ time(state.seconds) }}<template v-if="limitVisible"> / {{ time(ui.maxDuration ?? 0) }}</template>
				</span>
				<span class="levels" aria-hidden="true">
					<span
						v-for="(level, i) in bars"
						:key="i"
						:style="{ height: `${Math.round(10 + level * 90)}%` }"
					></span>
				</span>
			</template>

			<div class="actions">
				<button
					type="button"
					class="button-secondary"
					:data-main="state.status !== 'recording' && !state.retry ? '' : undefined"
					@click="click(() => session.discard())"
				>
					<CloseIcon class="small-icon" />
					<span>{{
						$t(state.status === 'failed' && !state.retry ? 'audioRecorder.close' : 'audioRecorder.discard')
					}}</span>
				</button>
				<button
					v-if="state.status === 'recording'"
					type="button"
					class="button-secondary"
					data-main
					@click="click(() => session.finish())"
				>
					<CheckIcon class="small-icon" />
					<span>{{ $t('audioRecorder.finish') }}</span>
				</button>
				<button
					v-if="state.retry"
					type="button"
					class="button-secondary"
					data-main
					@click="click(() => session.upload())"
				>
					<span>{{ $t('audioRecorder.retry') }}</span>
				</button>
			</div>
		</template>
	</div>
</template>

<style scoped>
@reference '@/assets/css/tailwind.css';

.audio-recorder {
	@apply flex flex-wrap items-center gap-2;

	&.active {
		@apply grow;
	}
}

.icon {
	@apply size-6 shrink-0;

	&.recording {
		@apply text-SE0;
	}
}

.small-icon {
	@apply size-4 shrink-0;
}

.message {
	@apply grow basis-40 text-sm;

	&.error {
		@apply text-SE0;
	}
}

.time {
	@apply text-sm font-medium tabular-nums text-SE0;
}

/* the oldest levels are cut off, before the buttons move to the next line */
.levels {
	@apply flex h-6 max-w-20 grow basis-10 items-center justify-end gap-0.5 overflow-hidden;

	span {
		@apply w-[3px] shrink-0 rounded-full bg-SE0;
	}
}

.actions {
	@apply ml-auto flex gap-2;
}
</style>
