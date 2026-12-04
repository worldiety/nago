<template>
	<div class="stepper-container" :aria-label="ariaLabelStepper" :style="stepperContainerStyles" aria-live="polite">
		<div v-if="isSimple" class="simple-text">
			<template v-if="(ui.value ?? 0) < (ui.steps?.value.length ?? 0)">
				{{ ui.simpleText }}
			</template>
			<template v-else>
				{{ ui.completedText }}
			</template>
		</div>
		<div
			v-if="ui.steps && ui.steps.value.length > 1"
			ref="stepper"
			class="stepper"
			:class="{
				'vertical': isVertical,
				'simple': isSimple,
				'simple-list': isSimpleList,
				'no-numbers': !ui.numbers,
				'no-lines': !ui.lines,
			}"
			:style="stepperStyles"
		>
			<div>
				<!-- empty space in front of first step -->
			</div>
			<template v-for="(step, index) in ui.steps.value" :key="`step_${index}`">
				<div
					class="step"
					:class="{
						active: (ui.value ?? 0) === index,
						complete: (ui.value ?? 0) > index,
					}"
					:style="stepStyles"
				>
					<div
						class="invisible-step"
						:style="invisibleStepStyles"
						role="group"
						:aria-labelledby="`step_${index}_title`"
						:aria-describedby="`step_${index}_subtitle`"
					>
						<div class="bubble" :style="bubbleStyles" aria-hidden="true">
							<span v-if="ui.numbers" class="label">
								{{ index + 1 }}
							</span>
							<IconCheck />
						</div>
						<div v-if="isHorizontal || isVertical || isSimpleList" class="content" :style="contentStyles">
							<div
								v-if="step.title"
								:id="`step_${index}_title`"
								class="title"
								:aria-label="getStepAriaLabel(index)"
								role="heading"
							>
								{{ step.title }}
							</div>
							<div v-if="step.subtitle && !isSimpleList" :id="`step_${index}_subtitle`" class="subtitle">
								{{ step.subtitle }}
							</div>
						</div>
					</div>
					<div class="bubble" :style="bubbleStyles" aria-hidden="true">
						<span v-if="ui.numbers" class="label">
							{{ index + 1 }}
						</span>
						<IconCheck />
					</div>
					<div
						v-if="isHorizontal || isVertical || isSimpleList"
						class="content"
						:style="contentStyles"
						aria-hidden="true"
					>
						<div v-if="step.title" class="title">
							{{ step.title }}
						</div>
						<div v-if="step.subtitle && !isSimpleList" class="subtitle" aria-hidden="true">
							{{ step.subtitle }}
						</div>
					</div>
					<div
						v-if="index < ui.steps.value.length - 1"
						class="line"
						:style="lineStyles"
						aria-hidden="true"
					></div>
					<div
						v-if="index < ui.steps.value.length - 1"
						class="line-active"
						:style="activeLineStyles"
						aria-hidden="true"
					></div>
				</div>
			</template>
		</div>
	</div>
</template>
<script lang="ts" setup>
import { Stepper, StepperLayoutValues } from '@/shared/proto/nprotoc_gen';
import { computed, nextTick, onBeforeUnmount, onMounted, onUpdated, ref, watch } from 'vue';
import IconCheck from '@/assets/svg/check.svg';
import { useI18n } from 'vue-i18n';

interface Props {
	ui: Stepper;
}

const props = defineProps<Props>();
const { t } = useI18n();

const stepper = ref<HTMLDivElement>();
const lineLength = ref(0);
const resizing = ref(false);
const resizingTimeout = ref();
const transitionDuration = computed<number>(() => (resizing.value ? 0 : 200));

const isHorizontal = computed<boolean>(() => props.ui.layout === StepperLayoutValues.StepperLayoutHorizontal);
const isVertical = computed<boolean>(() => props.ui.layout === StepperLayoutValues.StepperLayoutVertical);
const isSimple = computed<boolean>(() => props.ui.layout === StepperLayoutValues.StepperLayoutSimple);
const isSimpleList = computed<boolean>(() => props.ui.layout === StepperLayoutValues.StepperLayoutSimpleList);

const ariaLabelStepper = computed<string>(() => {
	if (!props.ui.steps || !props.ui.steps.value.length) return t('stepper.aria.progressUnknown');
	if ((props.ui.value ?? 0) >= props.ui.steps.value.length) return t('stepper.aria.progressComplete');
	return `${t('stepper.aria.progress')}: ${t('stepper.aria.step', { current: (props.ui.value ?? 0) + 1, total: props.ui.steps.value.length })}`;
});

const stepperContainerStyles = computed<string>(() => {
	const styles = `padding-left: ${bubbleSize.value / 2}px; padding-right: ${bubbleSize.value / 2}px;`;
	// the bubbles and the texts of a vertical stepper are centered on the start of their step and would be clipped at
	// the top, the texts are higher than the small bubbles of a simple list
	if (isVertical.value || isSimpleList.value)
		return `${styles} padding-top: ${Math.max(bubbleSize.value / 2, 10)}px;`;
	return styles;
});

const stepperStyles = computed<string>(() => {
	if (!props.ui.steps) return '';
	if (isVertical.value)
		return `grid-template-rows: auto repeat(${props.ui.steps.value.length - 1}, minmax(0, 1fr)) auto;`;
	return `grid-template-columns: repeat(${props.ui.steps.value.length + 1}, minmax(0, 1fr));`;
});

const stepStyles = computed<string>(() => {
	if (isHorizontal.value || isSimple.value) return `min-width: ${stepSize.value}px;`;
	if (isVertical.value || isSimpleList.value) return `min-height: ${stepSize.value}px;`;

	return '';
});

const invisibleStepStyles = computed<string>(() => {
	if (isHorizontal.value || isSimple.value)
		return `left: -${bubbleSize.value / 2}px; padding-left: ${bubbleSize.value / 2}px;`;
	if (isVertical.value || isSimpleList.value) return `top: -${bubbleSize.value / 2}px;`;

	return '';
});

const bubbleStyles = computed<string>(() => {
	let styles = `width: ${bubbleSize.value}px; height: ${bubbleSize.value}px; transition-duration: ${transitionDuration.value}ms;`;
	if (isHorizontal.value || isSimple.value) {
		styles += ` transform: translateX(-50%);`;
	}
	return styles;
});

const contentStyles = computed<string>(() => {
	let styles = `transition-duration: ${transitionDuration.value}ms;`;
	if (isHorizontal.value || isSimple.value) return styles;

	styles += ` top: ${bubbleSize.value / 2}px;`;

	return styles;
});

// line styles contain tiny offsets to prevent render errors
const lineStyles = computed<string>(() => {
	let styles;
	if (isVertical.value || isSimpleList.value) {
		// the translate property replaces the one of the -translate-y-1/2 class, whereas a transform would add to it
		styles = `height: ${lineLength.value + 2}px; translate: -50% ${-bubbleSize.value / 2}px;`;
		if (bubbleSize.value) styles += ` left: ${bubbleSize.value / 2}px; top: ${bubbleSize.value - 1}px;`;
		return styles;
	}

	styles = `width: ${lineLength.value + 2}px;`;
	if (bubbleSize.value) styles += ` left: ${bubbleSize.value / 2 - 1}px; top: ${bubbleSize.value / 2}px;`;
	return styles;
});

const activeLineStyles = computed<string>(() => {
	return `transition-duration: ${transitionDuration.value}ms; ${lineStyles.value}`;
});

const stepSize = computed<number>(() => {
	if (isHorizontal.value || isVertical.value) return 100;
	if (isSimple.value) return 20;
	if (isSimpleList.value) return 30;

	return 0;
});

const bubbleSize = computed<number>(() => {
	if (isHorizontal.value || isVertical.value) return 30;
	if (isSimple.value || isSimpleList.value) return 10;

	return 0;
});

function getStepAriaLabel(stepIndex: number): string {
	if (!props.ui.steps || !props.ui.steps.value.length) return '';
	const step = props.ui.steps.value[stepIndex];
	if (!step) return '';

	if ((props.ui.value ?? 0) === stepIndex) return `${t('stepper.aria.current')}, ${step.title}`;
	if ((props.ui.value ?? 0) > stepIndex) return `${t('stepper.aria.complete')}, ${step.title}`;
	return `${t('stepper.aria.upcoming')}, ${step.title}`;
}

function calcLineLength() {
	if (!stepper.value) return;

	const step = stepper.value.querySelector('.step');
	if (!step) return;

	const bubble = step.querySelector('.bubble');
	if (!bubble) return;

	if (isVertical.value || isSimpleList.value) lineLength.value = step.clientHeight - bubble.clientHeight;
	else lineLength.value = step.clientWidth - bubble.clientWidth;
}

function onWindowResize() {
	if (resizingTimeout.value) clearTimeout(resizingTimeout.value);
	resizing.value = true;
	resizingTimeout.value = setTimeout(() => (resizing.value = false), 50);
	calcLineLength();
}

// the line length depends on the rendered size of the steps, which changes not only with the window, but also with
// the texts of the steps, the layout or the size of the parent, thus the stepper is observed and remeasured after each
// update of the component
const resizeObserver = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(() => calcLineLength()) : undefined;

watch(stepper, (el, oldEl) => {
	if (oldEl) resizeObserver?.unobserve(oldEl);
	if (el) resizeObserver?.observe(el);
});

onMounted(() => {
	if (stepper.value) resizeObserver?.observe(stepper.value);
	calcLineLength();
	// web fonts may change the size of the texts after the first measurement
	document.fonts?.ready.then(() => calcLineLength());
	window.addEventListener('resize', onWindowResize);
});

onUpdated(() => nextTick(calcLineLength));

onBeforeUnmount(() => {
	resizeObserver?.disconnect();
	window.removeEventListener('resize', onWindowResize);
	if (resizingTimeout.value) clearTimeout(resizingTimeout.value);
});
</script>
<style scoped>
@reference '@/assets/css/tailwind.css';
.stepper-container {
	@apply flex justify-center items-center gap-4;

	.stepper {
		@apply grid relative;

		.step {
			@apply relative flex flex-col;

			.bubble {
				@apply relative mb-2 flex justify-center items-center rounded-full text-lg z-[1] shrink-0;
				@apply outline-solid outline-2 -outline-offset-2 outline-current;
				@apply text-SI0;

				svg {
					@apply hidden;
				}
			}

			.content {
				@apply pr-4 text-SI0 -translate-x-4 flex flex-col gap-1;

				.title {
					@apply font-semibold leading-none;
				}

				.subtitle {
					@apply font-light leading-none;
				}
			}

			.line,
			.line-active {
				@apply absolute -translate-y-1/2 h-0.5 bg-current;
			}

			.line {
				@apply bg-SI0;
			}

			&.active {
				.bubble,
				.content {
					@apply text-current;
				}
			}

			&.complete {
				.bubble,
				.content {
					@apply text-current;
				}

				.bubble {
					@apply bg-current;

					.label {
						@apply text-M1;
					}
				}
			}

			&:not(.complete) {
				.line-active {
					@apply !w-0;
				}
			}

			.invisible-step {
				@apply absolute flex flex-col w-auto h-full top-0 left-0 pointer-events-none opacity-0;

				.content {
					@apply w-auto max-w-full pr-0;
				}
			}
		}

		&.vertical,
		&.simple-list {
			@apply !grid-cols-1;

			.step {
				@apply flex-row gap-4;

				.bubble {
					@apply mb-0 -translate-y-1/2;
				}

				.content {
					@apply justify-center -translate-y-1/2 translate-x-0 pr-0;

					.title,
					.subtitle {
						@apply w-max;
					}
				}

				.line,
				.line-active {
					@apply w-0.5;
				}

				&:not(.complete) {
					.line-active {
						@apply !h-0;
					}
				}

				&:last-child {
					@apply !min-h-0;
				}

				.invisible-step {
					@apply h-auto flex-row gap-4;

					.bubble {
						@apply translate-y-0;
					}

					.content {
						@apply translate-y-0;
					}
				}
			}
		}

		&.simple {
			.step {
				.bubble {
					@apply mb-0 outline-1 -outline-offset-1;

					.label {
						@apply hidden;
					}
				}

				.line,
				.line-active {
					@apply h-px;
				}
			}
		}

		&.simple-list {
			.step {
				.bubble {
					@apply mb-0 outline-1 -outline-offset-1;

					.label {
						@apply hidden;
					}
				}

				.line,
				.line-active {
					@apply w-px;
				}
			}
		}

		&.no-numbers:not(.simple, .simple-list) {
			.step {
				&.active {
					.bubble {
						&:after {
							content: '';
							@apply block size-1.5 rounded-full bg-current;
						}
					}
				}

				&.complete {
					.bubble {
						svg {
							@apply block size-3 *:fill-M1;
						}
					}
				}
			}
		}

		&.simple.no-lines,
		&.simple-list.no-lines {
			.step {
				.line,
				.line-active {
					@apply hidden;
				}
			}
		}
	}
}
</style>
