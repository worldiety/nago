// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package cfgai

import (
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"go.wdy.de/nago/application/ai"
	"go.wdy.de/nago/application/ai/completion"
	uicompletion "go.wdy.de/nago/application/ai/completion/ui"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/session"
	"go.wdy.de/nago/application/ai/transcription"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/ui"
)

// Assistant bundles everything an application needs to put a working AI assistant on its screens, so that it
// does not have to reproduce provider lookup, model resolution, settings, caching and diagnostics itself.
//
// Obtain it from [Management.Assistant] and call [Assistant.Button].
type Assistant struct {
	useCases ai.UseCases
	sessions session.UseCases

	// models holds a *modelCache per provider.ID.
	models sync.Map

	// speechModels holds a *modelCache per provider.ID with the models, which turn speech into text.
	speechModels sync.Map

	// speechDefaults holds the latest model.ID per provider.ID, which dictation took without a choice of the operator.
	speechDefaults sync.Map

	// complained remembers which kind of problem has already been logged. A missing token must not become a
	// log line per page render, nor a banner that follows the user around the application.
	complained sync.Map
}

// AssistantOptions is what an application still has to say about its own assistant: what it is called, and
// what it can do.
//
// Everything else - which provider, which model, how long an answer may get, whether it may write, whether it
// is visible at all - is an operator decision and comes from [AssistantSettings].
type AssistantOptions struct {
	// Title is the panel heading. Optional; defaults to the provider name.
	Title string

	// Tags scope the persisted history. Use one tag for the whole application if the assistant follows the
	// user from screen to screen: a conversation started on one page and continued on another is one
	// conversation, not two. Optional.
	Tags []string

	// Agents are the selectable personas with their prompts and tools. Usually exactly one.
	Agents []uicompletion.Agent

	// MaxTurns bounds the agentic loop per question. Optional.
	MaxTurns int

	// MaxCompactions bounds how often the agentic loop may shorten the history per question, see
	// [completion.RunOptions.MaxCompactions]. Optional.
	MaxCompactions int

	// History persists conversations and offers a restore button. Optional.
	History bool

	// FileUpload lets the user attach files to a message. Optional.
	FileUpload bool

	// UploadHint is a short notice next to the upload button, see [uicompletion.ChatOptions.UploadHint].
	// Optional.
	UploadHint string

	// OnAttach takes over attachments before the built-in handling, see [uicompletion.ChatOptions.OnAttach].
	// Optional.
	OnAttach uicompletion.OnAttach

	// Dictation tells, how the users speak a message, see [Dictation]. Whether there is a microphone and which model
	// listens is decided by [AssistantSettings.Transcription]. Optional.
	Dictation Dictation

	// AskUser lets the model ask a clarifying question mid-run. Optional.
	AskUser bool

	// DisableCurrentTime removes the built-in current_time tool, which tells the model today's date and the
	// current time. Optional; the tool is on by default.
	DisableCurrentTime bool

	// WebResearch decides whether the model may search the web and read web pages, see
	// [completion.WebSearchTool] and [completion.WebFetchTool]. The provider runs both itself: Anthropic
	// natively, the Nago AI Service also for its other models. Other providers ignore them, and a model which
	// refuses the tools continues without them. Searches are billed by the provider apart from the tokens, and
	// the queries leave the application. Optional; the zero value follows the operator's
	// [AssistantSettings.WebSearch] and [AssistantSettings.WebFetch], which are off by default.
	WebResearch WebResearch

	// Confirmation decides whether the user approves each call of a tool marked [completion.Tool.Mutating]
	// before it runs, or only the calls of tools marked [completion.Tool.RequiresApproval]. Optional; the zero
	// value follows the operator's [AssistantSettings.SkipConfirmation].
	Confirmation Confirmation

	// Delegation lets the model hand independent tasks to sub-agents which work on them in parallel, see
	// [uicompletion.DelegationOptions]. Sub-agents are read-only whenever changes must be confirmed (see
	// Confirmation) or the operator's read-only setting is active. Optional; nil disables it.
	Delegation *uicompletion.DelegationOptions

	// Corner places the floating button. Optional; defaults to the bottom right.
	Corner uicompletion.Corner

	// Label is the button caption. Optional.
	Label string
}

// Dictation is what an application knows about the spoken messages of its users, see [AssistantOptions.Dictation].
type Dictation struct {
	// Language is what the users speak, e.g. de. Empty takes the locale of the window, and und lets the model detect
	// it.
	Language string

	// Keywords are names and terms, which the users say and which shall be spelled like this, e.g. of products or
	// customers. They are sent to the provider with each recording.
	Keywords []string

	// MaxDuration is the longest recording. Zero applies [ui.DefaultAudioDuration].
	MaxDuration time.Duration
}

// Confirmation decides whether the user approves changes of the assistant, see [AssistantOptions.Confirmation].
type Confirmation int

const (
	// ConfirmationGlobal follows the operator's [AssistantSettings.SkipConfirmation] and
	// [AssistantSettings.ConfirmMarkedOnly], which ask before every change by default.
	ConfirmationGlobal Confirmation = iota
	// ConfirmationAlways asks before every change, regardless of the global settings.
	ConfirmationAlways
	// ConfirmationNever runs changes without asking, regardless of the global settings.
	ConfirmationNever
	// ConfirmationMarked asks only before calls of tools marked [completion.Tool.RequiresApproval], e.g. deleting
	// data or granting rights, regardless of the global settings. Other changes run without asking.
	ConfirmationMarked
)

// confirm resolves the effective behaviour.
func (c Confirmation) confirm(cfg AssistantSettings) bool {
	switch c {
	case ConfirmationAlways:
		return true
	case ConfirmationNever, ConfirmationMarked: // the latter confirms only marked tools, see confirmMarked
		return false
	default:
		return !cfg.SkipConfirmation && !cfg.ConfirmMarkedOnly
	}
}

// confirmMarked resolves whether only the marked tools are confirmed.
func (c Confirmation) confirmMarked(cfg AssistantSettings) bool {
	switch c {
	case ConfirmationMarked:
		return true
	case ConfirmationGlobal:
		return !cfg.SkipConfirmation && cfg.ConfirmMarkedOnly
	default:
		return false
	}
}

// WebResearch decides whether the assistant may research the web, see [AssistantOptions.WebResearch].
type WebResearch int

const (
	// WebResearchGlobal follows the operator's [AssistantSettings.WebSearch] and [AssistantSettings.WebFetch],
	// which are off by default.
	WebResearchGlobal WebResearch = iota
	// WebResearchAlways lets the model search the web and read web pages, regardless of the global settings.
	WebResearchAlways
	// WebResearchNever offers neither, regardless of the global settings, e.g. to an assistant whose
	// conversations must not leave the application in a search query.
	WebResearchNever
)

// tools resolves the server tools of the effective behaviour.
func (w WebResearch) tools(cfg AssistantSettings) []completion.ServerTool {
	search, fetch := cfg.WebSearch, cfg.WebFetch
	switch w {
	case WebResearchAlways:
		search, fetch = true, true
	case WebResearchNever:
		search, fetch = false, false
	}

	var res []completion.ServerTool
	if search {
		res = append(res, completion.WebSearchTool())
	}

	if fetch {
		res = append(res, completion.WebFetchTool())
	}

	return res
}

var (
	// ErrAssistantNotSignedIn is returned by [Assistant.ChatOptions], if nobody is signed in.
	ErrAssistantNotSignedIn = errors.New("ai: nobody is signed in")
	// ErrAssistantHidden is returned by [Assistant.ChatOptions], if an operator hid the assistant, see
	// [AssistantSettings.Hidden].
	ErrAssistantHidden = errors.New("ai: an operator hid the assistant")
	// ErrAssistantPending is returned by [Assistant.ChatOptions], as long as the providers have not yet told, which
	// of them offers the model. The window renders again, when they have answered. It only happens for a model,
	// which an operator chose before providers could be chosen, and only if there are several providers.
	ErrAssistantPending = errors.New("ai: the providers have not yet told which of them offers the model")
)

// assistantProblem is a misconfiguration, which [Assistant.Button] logs once per kind.
type assistantProblem struct {
	kind string
	err  error
}

func (p assistantProblem) Error() string {
	return p.err.Error()
}

func (p assistantProblem) Unwrap() error {
	return p.err
}

// ChatOptions resolves the chat options exactly like [Assistant.Button] does, so that a chat embedded into a page
// by [uicompletion.Chat] runs with the same provider, model and safety settings as the floating one, including
// the operator's [AssistantSettings.ReadOnly]. [AssistantOptions.Corner] and [AssistantOptions.Label] only apply
// to the button.
//
// It fails with [ErrAssistantNotSignedIn], [ErrAssistantHidden] or [ErrAssistantPending], or with an error naming the
// missing permissions or the reason why no provider and model could be determined.
//
// It is meant for rendering, thus it never waits for a provider. As long as the default model is unknown, the agents
// have none, and the chat asks the provider for it with the first message. The window renders again, when the model is
// known or turns out to be missing.
func (a *Assistant) ChatOptions(wnd core.Window, opts AssistantOptions) (uicompletion.ChatOptions, error) {
	if wnd.Subject() == nil || !wnd.Subject().Valid() {
		return uicompletion.ChatOptions{}, ErrAssistantNotSignedIn
	}

	cfg := core.GlobalSettings[AssistantSettings](wnd)
	if cfg.Hidden {
		return uicompletion.ChatOptions{}, ErrAssistantHidden
	}

	// Diagnose the most common cause first and by name, because it is invisible from the UI: without the
	// framework permissions the provider lookup below simply yields nothing, which looks exactly like "no
	// provider configured" and sends whoever debugs it to the wrong place.
	if missing := uicompletion.MissingPermissions(wnd.Subject()); len(missing) > 0 {
		return uicompletion.ChatOptions{}, assistantProblem{kind: "permissions", err: fmt.Errorf(
			"the AI assistant stays hidden because the acting role lacks %v; assign the %q role to the users who should use it",
			missing, RoleAssistantUser)}
	}

	chosen, modelID, err := a.resolve(wnd.Subject(), cfg, func(c Candidate) ([]model.Model, error) {
		models, err, known := a.cacheOf(c).peek(wnd, listModels(wnd.Subject(), c))
		if !known {
			return nil, errModelsUnknown
		}

		return models, err
	})
	if errors.Is(err, errModelsUnknown) {
		return uicompletion.ChatOptions{}, ErrAssistantPending
	}

	if err != nil {
		return uicompletion.ChatOptions{}, assistantProblem{kind: "model", err: fmt.Errorf(
			"the AI assistant stays hidden because no provider and model could be determined: %w; check the vault and the global settings", err)}
	}

	agents := make([]uicompletion.Agent, len(opts.Agents))
	copy(agents, opts.Agents)
	for i := range agents {
		// The operator's choice wins over whatever the application hard-coded, unless the agent deliberately
		// pins its own model - a specialist agent may need a specific one.
		if agents[i].Model == "" {
			agents[i].Model = modelID
		}

		if agents[i].MaxTokens == 0 {
			agents[i].MaxTokens = cfg.MaxTokensOr(DefaultAssistantMaxTokens)
		}

		// like the model: the operator's choice, unless the agent deliberately sets its own
		if agents[i].Thinking == completion.ThinkingAuto {
			agents[i].Thinking, agents[i].ThinkingBudget = cfg.Thinking.Options()
		}
	}

	return uicompletion.ChatOptions{
		Sessions:           a.sessions,
		Completions:        chosen.Completions,
		Provider:           chosen.Provider,
		Title:              opts.Title,
		Tags:               opts.Tags,
		MaxTurns:           opts.MaxTurns,
		MaxCompactions:     opts.MaxCompactions,
		History:            opts.History,
		FileUpload:         opts.FileUpload,
		UploadHint:         opts.UploadHint,
		OnAttach:           opts.OnAttach,
		Dictation:          a.DictationOptions(wnd, opts.Dictation),
		AskUser:            opts.AskUser,
		DisableCurrentTime: opts.DisableCurrentTime,
		ServerTools:        opts.WebResearch.tools(cfg),
		ReadOnly:           cfg.ReadOnly,
		ConfirmMutations:   opts.Confirmation.confirm(cfg),
		ConfirmMarked:      opts.Confirmation.confirmMarked(cfg),
		Agents:             agents,
		Delegation:         opts.Delegation,
	}, nil
}

// DictationOptions resolves the microphone exactly like [Assistant.ChatOptions] does, so that an input field, which does
// not belong to a [uicompletion.Chat], listens with the same model and follows the same choice of the operator, see
// [AssistantSettings.Transcription]. The result is also what [uicompletion.ChatOptions.Dictation] takes for a chat you
// wire yourself. Its language is already that of the window, if opts has none.
//
// It returns nil, if there is no microphone: nobody is signed in, the operator turned it off or no provider offers a
// model for it. The reason is logged once, if somebody has to fix it. [AssistantSettings.Hidden] does not matter, because
// it hides the assistant and not an input field, which the application shows anyway.
//
// It is meant for rendering, thus it never waits for a provider. There is no microphone, as long as the model is unknown,
// and the window renders again, when the providers have answered. In contrast, the transcriptions of the result wait, so
// call them in the background.
func (a *Assistant) DictationOptions(wnd core.Window, opts Dictation) *uicompletion.DictationOptions {
	if wnd.Subject() == nil || !wnd.Subject().Valid() {
		return nil
	}

	if opts.Language == "" {
		opts.Language = wnd.Locale().String()
	}

	return a.dictation(wnd.Subject(), core.GlobalSettings[AssistantSettings](wnd), opts, func(t transcriber) ([]model.Model, error) {
		models, err, known := a.speechCacheOf(t).peek(wnd, listSpeechModels(wnd.Subject(), t))
		if !known {
			return nil, errModelsUnknown
		}

		return models, err
	})
}

// dictation returns the microphone of the chat, or nil, if the operator turned it off or if there is no model for it,
// which must not take the chat away. Only without a choice of the operator, modelsOf is asked for the models. As long as
// it does not know them, see errModelsUnknown, there is no microphone.
func (a *Assistant) dictation(subject auth.Subject, cfg AssistantSettings, opts Dictation, modelsOf func(t transcriber) ([]model.Model, error)) *uicompletion.DictationOptions {
	if cfg.Transcription == TranscriptionOff {
		return nil
	}

	transcribers, err := a.transcribers(subject)
	if err != nil {
		a.complain("transcription", fmt.Sprintf("the microphone of the assistant stays hidden: %v", err))
		return nil
	}

	var chosen transcriber
	var modelID model.ID
	var ok bool
	if cfg.Transcription == "" {
		chosen, modelID, ok = a.defaultTranscriber(transcribers, modelsOf)
	} else {
		find := func(id provider.ID) int {
			return slices.IndexFunc(transcribers, func(t transcriber) bool { return t.provider.Identity() == id })
		}

		var pid provider.ID
		pid, modelID, ok = cfg.Transcription.split(func(id provider.ID) bool { return find(id) >= 0 })
		if ok {
			chosen = transcribers[find(pid)]
		} else {
			a.complain("transcription", fmt.Sprintf("the microphone of the assistant stays hidden, because the provider of the model %q is gone or turns no speech into text; pick another one in the global settings", cfg.Transcription))
		}
	}

	if !ok {
		return nil
	}

	return &uicompletion.DictationOptions{
		Transcriptions: chosen.transcriptions,
		Model:          modelID,
		Language:       opts.Language,
		Keywords:       opts.Keywords,
		MaxDuration:    opts.MaxDuration,
	}
}

// defaultTranscriber returns the first model, which [isDefaultSpeechModel] accepts, so that the microphone works out of
// the box like the chat does. It returns false, if there is none or as long as an earlier provider has not answered,
// because the recordings must not go to another provider a moment later.
func (a *Assistant) defaultTranscriber(transcribers []transcriber, modelsOf func(t transcriber) ([]model.Model, error)) (transcriber, model.ID, bool) {
	for _, t := range transcribers {
		id := t.provider.Identity()
		models, err := modelsOf(t)
		if errors.Is(err, errModelsUnknown) {
			return transcriber{}, "", false
		}

		if err != nil {
			a.complain("transcription default:"+string(id), fmt.Sprintf("the assistant cannot pick a model for the microphone: %v", err))
			// a user may be speaking right now, thus a list which fails later does not take the microphone away
			if m, ok := a.speechDefaults.Load(id); ok {
				return t, m.(model.ID), true
			}

			continue
		}

		if i := slices.IndexFunc(models, isDefaultSpeechModel); i >= 0 {
			a.speechDefaults.Store(id, models[i].ID)
			return t, models[i].ID, true
		}

		a.speechDefaults.Delete(id)
	}

	return transcriber{}, "", false
}

// speechModelMarkers identify the models, which the assistant takes for the microphone, if the operator chose none.
var speechModelMarkers = []string{"voxtral", "whisper", "transcribe", "transcription", "transkription"}

// isDefaultSpeechModel tells, whether the id or the name of the model contains one of the speechModelMarkers, like
// Voxtral of the Nago AI Service or gpt-transcribe of OpenAI. Any other model is left to the operator.
func isDefaultSpeechModel(m model.Model) bool {
	text := strings.ToLower(string(m.ID) + "\n" + m.Name)
	return slices.ContainsFunc(speechModelMarkers, func(marker string) bool { return strings.Contains(text, marker) })
}

// transcriber is a configured provider, which turns speech into text.
type transcriber struct {
	provider       provider.Provider
	transcriptions transcription.Transcriptions
}

// transcribers lists the configured providers, which turn speech into text. They do not need to offer completions.
func (a *Assistant) transcribers(subject auth.Subject) ([]transcriber, error) {
	var res []transcriber
	for p, err := range a.useCases.FindAllProvider(subject) {
		if err != nil {
			return nil, fmt.Errorf("the acting role may not list AI providers (%s): %w", ai.PermFindAllProvider, err)
		}

		if t := provider.TranscriptionsOf(p); t.IsSome() {
			res = append(res, transcriber{provider: p, transcriptions: t.Unwrap()})
		}
	}

	return res, nil
}

// transcriptionModels lists the models of the provider, which turn speech into text, see [Assistant.Models]. It waits
// for the provider, if the list is not known or has expired.
func (a *Assistant) transcriptionModels(subject auth.Subject, t transcriber) ([]model.Model, error) {
	return a.speechCacheOf(t).list(listSpeechModels(subject, t))
}

func (a *Assistant) speechCacheOf(t transcriber) *modelCache {
	cache, _ := a.speechModels.LoadOrStore(t.provider.Identity(), &modelCache{})
	return cache.(*modelCache)
}

// listSpeechModels returns the function, which asks the provider for its models, which turn speech into text.
func listSpeechModels(subject auth.Subject, t transcriber) func() ([]model.Model, error) {
	return collectModels(subject, t.provider, t.transcriptions.Models)
}

// transcriptionOption is an entry of the picker of [AssistantSettings.Transcription].
type transcriptionOption struct {
	choice ModelChoice
	label  string
}

// transcriptionOptions are the entries of the picker. A provider which fails is missing, because it must not hide the
// models of the others.
func (a *Assistant) transcriptionOptions(subject auth.Subject) []transcriptionOption {
	options := []transcriptionOption{{choice: TranscriptionOff, label: "Aus"}}

	transcribers, err := a.transcribers(subject)
	if err != nil {
		a.complain("transcription models", fmt.Sprintf("the speech model picker of the assistant stays empty: %v", err))
		return options
	}

	for _, t := range transcribers {
		models, err := a.transcriptionModels(subject, t)
		if err != nil {
			a.complain("transcription models:"+string(t.provider.Identity()), fmt.Sprintf("the speech model picker of the assistant misses a provider: %v", err))
			continue
		}

		for _, m := range models {
			options = append(options, transcriptionOption{
				choice: NewModelChoice(t.provider.Identity(), m.ID),
				// always with the provider, because it usually is another one than that of the chat
				label: modelOption{provider: t.provider, model: m, qualified: true}.label(),
			})
		}
	}

	return options
}

// The states of the floating assistant, see [Assistant.Open] and keptState.
const (
	assistantOpenState    = "nago.ai.assistant.open"
	assistantDraftState   = "nago.ai.assistant.draft"
	assistantSessionState = "nago.ai.assistant.session"
)

// keptState returns the state of the floating assistant with the given id. A navigation to another page
// destroys the window together with its states, so the state starts with the value which the scope, i.e. the
// browser tab, has kept, and the scope keeps the value again when the window is closed. Thus, the assistant
// stays open with its draft and conversation, while the user moves from page to page. The value is kept per
// subject, so that a user who signs in within the same tab never sees the assistant of the former one.
func keptState[T any](wnd core.Window, id string) *core.State[T] {
	kept := core.TransientStateOf[T](wnd, id+"."+string(wnd.Subject().ID()))

	var state *core.State[T]
	state = core.StateOf[T](wnd, id).Init(func() T {
		// once per window, the observers of a closed window are not called again
		wnd.AddDestroyObserver(func() {
			kept.Set(state.Get())
		}, core.DestroyOnClose)

		return kept.Get()
	})

	return state
}

// Available reports whether the assistant is shown in the window, e.g. to offer an action which opens it. It is
// false for the same reasons [Assistant.ChatOptions] fails: nobody is signed in, an operator hid it, the role
// lacks the permissions, or no provider and model could be determined.
func (a *Assistant) Available(wnd core.Window) bool {
	_, err := a.ChatOptions(wnd, AssistantOptions{})
	return err == nil
}

// Open opens the floating assistant of the window, see [Assistant.Decorate], and puts the draft into its input
// field. The user still decides to send it, so a page never starts a model call or a tool by itself. A running
// conversation is kept; text the user already typed is replaced. Open returns false and does nothing, if the
// assistant is not available in the window. A window has at most one floating assistant, which stays open while
// the user navigates to other pages of the same browser tab.
func (a *Assistant) Open(wnd core.Window, draft string) bool {
	if !a.Available(wnd) {
		return false
	}

	keptState[string](wnd, assistantDraftState).Set(draft)
	keptState[bool](wnd, assistantOpenState).Set(true)
	return true
}

// Button returns the floating assistant button, or nil when the assistant cannot or should not run right now:
// nobody is signed in, an operator hid it, no provider is configured, or no model could be determined. It never waits
// for a provider, see [Assistant.ChatOptions].
//
// The assistant follows the user from page to page within the browser tab: it stays open and keeps its draft
// and, with [AssistantOptions.History], its conversation including a running turn, see keptState.
//
// Returning nil rather than an error view is deliberate - the button lives in a decorator and appears on every
// screen, so a misconfiguration must not turn into a banner on every page. The reason is logged instead, once
// per kind, with enough detail to act on. Use [uicompletion.MissingPermissions] if you want to surface a
// missing role in your own UI. See [Assistant.ChatOptions] to embed the chat into a page instead.
func (a *Assistant) Button(wnd core.Window, opts AssistantOptions) core.View {
	chatOpts, err := a.ChatOptions(wnd, opts)
	if err != nil {
		var problem assistantProblem
		if errors.As(err, &problem) {
			a.complain(problem.kind, problem.Error())
		}

		return nil
	}

	// only the floating assistant listens to Open, an embedded chat keeps its own input field and conversation
	chatOpts.Open = keptState[bool](wnd, assistantOpenState)
	chatOpts.Draft = keptState[string](wnd, assistantDraftState)
	chatOpts.Session = keptState[session.ID](wnd, assistantSessionState)

	button := uicompletion.ChatButton(chatOpts)
	button = button.Corner(opts.Corner)

	if opts.Label != "" {
		button = button.Label(opts.Label)
	}

	return button
}

// Decorate wraps a view with the assistant button, which is the usual way to make it available everywhere:
//
//	cfg.SetDecorator(func(wnd core.Window, view core.View) core.View {
//		return mgmt.Assistant.Decorate(wnd, scaffold(wnd, view), opts)
//	})
//
// Attaching it here rather than to each page means it genuinely appears on every screen, including the ones
// the framework brings along. When the assistant cannot run, the view is returned untouched.
//
// The button floats above the page and takes no space. The view is stretched to the full width, so a page
// looks the same with and without the assistant, whether the scaffold wraps the assistant or the other way
// round.
func (a *Assistant) Decorate(wnd core.Window, view core.View, opts AssistantOptions) core.View {
	button := a.Button(wnd, opts)
	if button == nil {
		return view
	}

	// A stack centers its children by default, which would shrink a scaffold to the width of its content.
	return ui.VStack(view, button).FullWidth().Alignment(ui.Stretch)
}

// Candidate is a configured provider which can run a completion.
type Candidate struct {
	Provider    provider.Provider
	Completions completion.Completions
}

// Providers lists the configured providers which can run a completion, sorted by name.
//
// The ways this can fail are told apart deliberately. They were once one silent "no" whose message named the
// vault - so the first person to debug a missing assistant went looking at the secret while the actual cause
// was a role holding no framework permission. A diagnosis that points at the wrong place costs more than none.
func (a *Assistant) Providers(subject auth.Subject) ([]Candidate, error) {
	configured := 0
	var res []Candidate

	for p, err := range a.useCases.FindAllProvider(subject) {
		if err != nil {
			return nil, fmt.Errorf("the acting role may not list AI providers (%s): %w", ai.PermFindAllProvider, err)
		}

		configured++

		if c := p.Completions(); c.IsSome() {
			res = append(res, Candidate{Provider: p, Completions: c.Unwrap()})
		}
	}

	if len(res) > 0 {
		return res, nil
	}

	if configured == 0 {
		return nil, fmt.Errorf("no AI provider is configured; add a provider token in the vault")
	}

	return nil, fmt.Errorf("%d AI provider(s) are configured, but none of them offers completions", configured)
}

// Resolve decides which provider and which model answer.
//
// There is no provider dropdown in the chat on purpose: the assistant is a fixture of the application, not a
// place to experiment. The operator picks provider and model together in [AssistantSettings.Model]:
//   - A choice naming a configured provider costs nothing at all.
//   - A bare model id, stored before providers could be chosen, is never replaced, because an API may accept
//     ids its model list does not show, e.g. aliases. It goes to the first provider offering it, otherwise to
//     the first provider, just like before providers could be chosen.
//   - Without a choice, or if the chosen provider is gone, the first provider with its first model is used.
//
// Looking at the offered models is a network call, hence the cache behind [Assistant.Models]. It may still wait for
// the provider, so do not call it on the event loop of a window, e.g. to render: the window would freeze meanwhile. Use
// [Assistant.ChatOptions] there. A failure is returned rather than swallowed: silently falling back turns an
// unreachable provider into "no model set", which again sends whoever has to fix it looking in the wrong place.
func (a *Assistant) Resolve(subject auth.Subject, cfg AssistantSettings) (Candidate, model.ID, error) {
	return a.resolve(subject, cfg, func(c Candidate) ([]model.Model, error) {
		return a.Models(subject, c)
	})
}

// errModelsUnknown tells [Assistant.resolve] that a provider has not answered yet.
var errModelsUnknown = errors.New("the models are not known yet")

// resolve implements [Assistant.Resolve] with the given source of the models. If the source does not know them yet, see
// errModelsUnknown, the model is empty for the default one, and the error is returned if even the provider depends on it.
func (a *Assistant) resolve(subject auth.Subject, cfg AssistantSettings, modelsOf func(c Candidate) ([]model.Model, error)) (Candidate, model.ID, error) {
	candidates, err := a.Providers(subject)
	if err != nil {
		return Candidate{}, "", err
	}

	byID := func(id provider.ID) (Candidate, bool) {
		for _, c := range candidates {
			if c.Provider.Identity() == id {
				return c, true
			}
		}

		return Candidate{}, false
	}

	if pid, mid, ok := cfg.Model.split(func(id provider.ID) bool { _, ok := byID(id); return ok }); ok {
		c, _ := byID(pid)
		return c, mid, nil
	}

	if cfg.Model != "" && !cfg.Model.namesProvider() {
		// A bare model id, stored before a provider could be chosen. It is never replaced, because the API may
		// accept ids its model list does not show, e.g. aliases. Only the provider offering it is looked up.
		wanted := model.ID(cfg.Model)
		if len(candidates) == 1 {
			return candidates[0], wanted, nil
		}

		for _, c := range candidates {
			models, err := modelsOf(c)
			if errors.Is(err, errModelsUnknown) {
				// a message must not go to the wrong provider
				return Candidate{}, "", err
			}

			if err != nil {
				continue
			}

			if slices.ContainsFunc(models, func(m model.Model) bool { return m.ID == wanted }) {
				return c, wanted, nil
			}
		}

		// like before providers could be chosen, the first provider is asked
		return candidates[0], wanted, nil
	}

	if cfg.Model != "" {
		a.complain("choice", fmt.Sprintf("the provider of the configured assistant model %q is gone, the default is used instead; pick one in the global settings", cfg.Model))
	}

	models, err := modelsOf(candidates[0])
	if errors.Is(err, errModelsUnknown) {
		return candidates[0], "", nil
	}

	if err != nil {
		return Candidate{}, "", err
	}

	if len(models) == 0 {
		return Candidate{}, "", fmt.Errorf("the provider %q reports no models", candidates[0].Provider.Name())
	}

	return candidates[0], models[0].ID, nil
}

// Models lists what the provider offers, at most once per cache interval and provider.
//
// It is the one place that asks. The button needs it to pick a default and the settings picker needs it to
// offer a choice, and both are rendered often enough that asking twice would be twice too many. It waits for the
// provider, if the list is not known or has expired.
func (a *Assistant) Models(subject auth.Subject, c Candidate) ([]model.Model, error) {
	return a.cacheOf(c).list(listModels(subject, c))
}

func (a *Assistant) cacheOf(c Candidate) *modelCache {
	cache, _ := a.models.LoadOrStore(c.Provider.Identity(), &modelCache{})
	return cache.(*modelCache)
}

// listModels returns the function, which asks the provider for its models.
func listModels(subject auth.Subject, c Candidate) func() ([]model.Model, error) {
	return collectModels(subject, c.Provider, c.Completions.Models)
}

// collectModels returns the function, which collects the models of the provider. It asks for them not before it is
// called, because a provider may already wait when it creates the sequence.
func collectModels(subject auth.Subject, p provider.Provider, models func(auth.Subject) iter.Seq2[model.Model, error]) func() ([]model.Model, error) {
	return func() ([]model.Model, error) {
		var out []model.Model

		for m, err := range models(subject) {
			if err != nil {
				return nil, fmt.Errorf("the model list of %q is unreachable, which usually means the API token is wrong: %w", p.Name(), err)
			}

			out = append(out, m)
		}

		return out, nil
	}
}

// Forget lets the cached model lists expire so the next caller asks the providers again. Called automatically when
// the settings or a secret change.
func (a *Assistant) Forget() {
	for _, caches := range []*sync.Map{&a.models, &a.speechModels} {
		caches.Range(func(_, cache any) bool {
			cache.(*modelCache).forget()
			return true
		})
	}
}

// complain logs a problem once per kind.
func (a *Assistant) complain(kind, message string) {
	if _, seen := a.complained.LoadOrStore(kind, true); seen {
		return
	}

	slog.Warn(message)
}
