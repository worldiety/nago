<!--
 Copyright (c) 2026 worldiety GmbH

 This file is part of the NAGO Low-Code Platform.
 Licensed under the terms specified in the LICENSE file.

 SPDX-License-Identifier: Custom-License
-->

<script setup lang="ts">
import AudioRecorderView from '@/components/audiorecorder/AudioRecorderView.vue';
import type { AudioRecorder } from '@/shared/proto/nprotoc_gen';

defineProps<{
	ui: AudioRecorder;
}>();
</script>

<template>
	<!-- another recorder may take this place, e.g. on the next page, and must not take over the recording of this one -->
	<AudioRecorderView :key="ui.id" :ui="ui" />
</template>
