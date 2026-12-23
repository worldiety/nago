// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uicompletion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/ai/session"
	"go.wdy.de/nago/application/rebac"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/data"
	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/pkg/std/concurrent"
	"go.wdy.de/nago/pkg/xsync"
	"go.wdy.de/nago/presentation/core"
	icons "go.wdy.de/nago/presentation/icons/flowbite/outline"
	"go.wdy.de/nago/presentation/ui"
	"go.wdy.de/nago/presentation/ui/alert"
	"go.wdy.de/nago/presentation/ui/dropdown"
)

// defaultMaxTokens caps the generated output tokens per turn when neither the chosen [Agent] nor
// [ChatOptions] specify a value. Anthropic requires a positive limit, so we always send one. Reasoning
// (thinking) tokens count against it, so it must leave room for thinking plus the actual answer.
const defaultMaxTokens = 32000

// defaultConversationHeight is the height of the scrollable conversation area of an embedded [Chat] when the
// caller does not override it via [ChatOptions.Height].
const defaultConversationHeight = ui.L400

// Agent bundles all agent-specific configuration. It is the single place for the system prompt, model, token
// budget and callable tools of one selectable assistant persona. Callers populate [ChatOptions.Agents] with
// one or more of these; the values are provider- and domain-agnostic on purpose.
type Agent struct {
	// ID is a stable identifier of this agent. It is used as the selected value of the agent picker; it may
	// be empty when only a single agent is configured.
	ID string

	// Name is the human-readable label shown in the agent picker.
	Name string

	// SystemPrompt is the static system/developer instruction sent on every turn. Overridden per turn by
	// SystemPromptFunc when set.
	SystemPrompt string

	// SystemPromptFunc, when set, is evaluated on every submit and its result replaces SystemPrompt for that
	// turn. Use it for instructions, which change seldom, e.g. an index which grows with the application. The
	// situation of the user, which changes with every page, belongs into SituationFunc instead. Optional.
	SystemPromptFunc func() string

	// SituationFunc, when set, is evaluated on every message the user sends, every answer to a question or an
	// approval and every continuation of a run, which ended at its turn limit, and describes the situation of the
	// user, e.g. the page the user is on, see [WindowContext]. The chat gives it to the model with the message, the
	// answer or the continuation, as a text the user does not see, but only when it differs from the last one the
	// model read, see [completion.WithSituation]. Unlike a SystemPromptFunc, which changes with every page, this keeps
	// the cache of the provider and the thinking of the model, and the model still knows where the user was with an
	// earlier message. Optional.
	SituationFunc func() string

	// Model overrides the provider's default model for this agent. When empty, the first model reported by
	// the provider is used. Optional.
	Model model.ID

	// MaxTokens caps the generated output tokens per turn for this agent. When zero, [defaultMaxTokens] is
	// used. Optional.
	MaxTokens int

	// Thinking and ThinkingBudget control the reasoning of the model, see [completion.Options.Thinking]. The zero
	// value leaves it to the provider. Optional.
	Thinking       completion.ThinkingMode
	ThinkingBudget int

	// Tools are the executable tools offered to the model for this agent. Because a [completion.Tool]
	// receives the acting subject on every call (see [completion.NewSubjectTool]), the same tool values can
	// be built once at start-up and shared by every window and every user - there is no need to rebuild them
	// per turn to bind an actor.
	//
	// The built-in ask_user tool and the file-upload wiring are added automatically by [ChatOptions] flags
	// and must not be listed here. Optional.
	Tools []completion.Tool
}

// resolvePrompt returns the effective system prompt for this agent (SystemPromptFunc wins over SystemPrompt).
func (a Agent) resolvePrompt() string {
	if a.SystemPromptFunc != nil {
		return a.SystemPromptFunc()
	}
	return a.SystemPrompt
}

// resolveSituation returns the situation of the user for the next message, see SituationFunc.
func (a Agent) resolveSituation() string {
	if a.SituationFunc == nil {
		return ""
	}
	return a.SituationFunc()
}

// ChatOptions configures an embedded [Chat] (and, by embedding, a floating [ChatButton]). Only Sessions,
// Completions and Provider are required; every other field is optional and toggles a capability.
type ChatOptions struct {
	// Sessions persists the conversation history. Required. Only used when History is set; still required so
	// the same options can drive both a persisted and a transient chat without restructuring.
	Sessions session.UseCases

	// Completions is the provider capability that runs each turn. Required.
	Completions completion.Completions

	// Provider is the provider the Completions belong to. Required. It supplies the display name, the default
	// model and (for FileUpload) the Files capability.
	Provider provider.Provider

	// Title is the panel/header title. Optional; defaults to the provider name.
	Title string

	// Tags scope the persisted history: created sessions are tagged with them and the history dialog lists
	// only sessions carrying all of these tags. Ignored when History is false. Optional.
	Tags []string

	// MaxTurns bounds the agentic loop per submit (see [completion.RunOptions.MaxTurns]). Optional. When a run
	// reaches it, the chat keeps what was done and offers to continue with a button instead of reporting a failure.
	MaxTurns int

	// MaxCompactions bounds how often the agentic loop may shorten the history per submit (see
	// [completion.RunOptions.MaxCompactions]). Optional.
	MaxCompactions int

	// Height overrides the height of the scrollable conversation area of an embedded chat. Optional.
	Height ui.Length

	// History enables persistence: every turn is written into a [session.Session] and a history button lets
	// the user restore previous conversations. When false the chat is transient (in-session only, no restore
	// button) and the history is not kept beyond the running turn.
	History bool

	// FileUpload enables user file attachments: the user drops files onto the chat or picks them with a button next
	// to the input. They are attached to their next message (images/PDFs uploaded to the provider and referenced by id,
	// text files inlined). It additionally wires the provider's Files capability so file-providing tools can
	// attach binaries. Both require and are ignored without a provider Files capability.
	FileUpload bool

	// UploadHint is a short notice next to the upload button, e.g. that attachments are sent to the AI provider
	// and deleted there with the conversation. Optional.
	UploadHint string

	// OnAttach takes over attachments before the built-in handling, which accepts images, PDFs and text only, see
	// [OnAttach]. With it, the upload button is shown even if the provider has no Files capability. Optional.
	OnAttach OnAttach

	// Dictation shows a microphone next to the input, with which the user speaks a message. The text is put into the
	// input field and is not sent, until the user does so. The recording goes to the provider of the
	// Transcriptions and is billed by it. Optional; nil shows no microphone.
	Dictation *DictationOptions

	// AskUser hooks the built-in ask_user clarification tool into every turn, letting the model ask the user
	// a question mid-run. The run suspends until the user answered; with History the question survives
	// closing the chat, navigating away and server restarts.
	AskUser bool

	// DisableCurrentTime removes the built-in current_time tool (see [CurrentTimeTool]), which is otherwise
	// wired into every turn. Without it a model calculates with the date of its training cut-off.
	DisableCurrentTime bool

	// ServerTools are the tools the provider runs itself, e.g. a web search, see [completion.ServerTool] and
	// [completion.WebResearchTools]. Providers without server-side tools ignore them. Optional.
	ServerTools []completion.ServerTool

	// ReadOnly removes every tool marked [completion.Tool.Mutating] before the turn starts, so the model is
	// never even told they exist. Use it for an assistant that may look but not touch.
	//
	// This is a filter, not an instruction: a tool that is not advertised cannot be called, whatever the
	// model decides to do.
	ReadOnly bool

	// ConfirmMutations asks the user to confirm every call of a tool marked [completion.Tool.Mutating]
	// before it runs, showing the tool, its stated effect and the arguments the model chose. Declining is
	// reported back to the model as a tool error, so it can offer an alternative instead of the turn failing.
	//
	// Prefer this over instructing the model in the system prompt to ask first. The prompt is a request the
	// model may ignore; this is a gate it cannot pass.
	ConfirmMutations bool

	// ConfirmMarked asks the user only before calls of tools marked [completion.Tool.RequiresApproval] and calls
	// which [completion.Tool.ApprovalFor] holds, e.g. deleting data or granting rights, while other mutating
	// calls run without asking. With delegation and
	// [DelegationOptions.AllowMutating], sub-agents get the mutating tools which do not require approval.
	// ConfirmMutations takes precedence.
	ConfirmMarked bool

	// Agents configures the selectable assistant personas. len==0 falls back to a single default agent (empty
	// prompt, provider default model, no tools). A picker is shown only when len>1.
	Agents []Agent

	// Delegation lets the model hand independent tasks to sub-agents working in parallel, see
	// [DelegationOptions]. Nil disables it.
	Delegation *DelegationOptions

	// Open controls whether the panel of a [ChatButton] is open, so that a page can open or close it. Nil keeps
	// the state inside the button. Ignored by [Chat].
	Open *core.State[bool]

	// Draft holds the text of the input field, so that a page can suggest a message. The user still decides to
	// send it. Nil keeps the state inside the chat.
	Draft *core.State[string]

	// Session holds the id of the persisted conversation the chat shows, so that it outlives the chat, e.g.
	// when the floating panel is closed and opened again or when its owner keeps it across a navigation to
	// another page. A chat continues the conversation of a non-empty id, including a run which still works on
	// it. Only used with History. Nil keeps the state inside the chat, which then continues only a conversation
	// waiting on the user.
	Session *core.State[session.ID]
}

// effectiveAgents returns the configured agents, or a single default agent when none are configured.
func (o ChatOptions) effectiveAgents() []Agent {
	if len(o.Agents) == 0 {
		return []Agent{{}}
	}
	return o.Agents
}

// resolveTools returns the tools of the agent, with mutating ones removed when the chat is read-only.
//
// Filtering here rather than expecting the caller not to configure them means an application can offer one
// tool set and let a setting decide whether it may write, without maintaining two lists that drift apart.
func (o ChatOptions) resolveTools(agent Agent) []completion.Tool {
	if !o.ReadOnly {
		return slices.Clone(agent.Tools)
	}

	tools := make([]completion.Tool, 0, len(agent.Tools))
	for _, t := range agent.Tools {
		if t.Mutating {
			continue
		}
		tools = append(tools, t)
	}

	return tools
}

// containsMutating reports whether any of the tools may change state, see [completion.Tool.MayMutate].
func containsMutating(tools []completion.Tool) bool {
	return slices.ContainsFunc(tools, completion.Tool.MayMutate)
}

// Chat renders an embeddable, code-configured chat view on top of the stateless completion API and the
// session use cases. See [ChatOptions] for the available capabilities.
func Chat(wnd core.Window, opts ChatOptions) core.View {
	return chatBody(wnd, opts, defaultConversationHeightOr(opts.Height))
}

func defaultConversationHeightOr(h ui.Length) ui.Length {
	if h != "" {
		return h
	}
	return defaultConversationHeight
}

// chatBody builds the actual chat body (agent picker, conversation, footer, history dialog). It is shared by
// the embedded [Chat] and the floating [ChatButton] panel, the latter passing its own height.
//
// Nothing here blocks on the user. A clarifying question or an approval suspends the run (see
// [completion.Start]); with History the suspension is persisted in the session, so the chat may be closed,
// the user may navigate away and the question is still there when the chat is opened again.
func chatBody(wnd core.Window, opts ChatOptions, height ui.Length) core.View {
	comps := opts.Completions
	prov := opts.Provider
	agentsList := opts.effectiveAgents()

	title := opts.Title
	if title == "" {
		title = prov.Name()
	}

	// opened is the run of a conversation at the moment the chat opened it. It is looked up before the conversation
	// is read, otherwise a run which ends in between would be neither in what was read nor found afterwards, and the
	// chat would stay on an older state. It may be over by now, which just shows the result.
	opened := core.AutoState[*activeRun](wnd)

	// resumed is the session a freshly mounted chat continues: the one of opts.Session, otherwise one which still
	// waits on the user, e.g. after the chat was closed to look something up. Evaluated once per mount.
	resumed := core.AutoState[*session.Session](wnd).Init(func() *session.Session {
		if !opts.History {
			return nil
		}

		if opts.Session != nil && opts.Session.Get() != "" {
			run, _ := activeRuns.Get(opts.Session.Get())
			if s, ok := reloadSession(wnd.Subject(), opts.Sessions, opts.Session.Get()); ok && s.ParentID == "" {
				opened.Set(run)
				return &s
			}
		}

		r := findResumable(wnd.Subject(), opts.Sessions, opts.Tags, string(prov.Identity()))
		if opts.Session != nil {
			// the kept conversation is gone, e.g. deleted in another tab
			var id session.ID
			if r != nil {
				id = r.ID
			}
			opts.Session.Set(id)
		}
		return r
	})

	history := core.AutoState[[]completion.Message](wnd).Init(func() []completion.Message {
		if r := resumed.Get(); r != nil {
			return r.Messages
		}
		return nil
	})
	// compacted is what the model reads of the conversation of a chat without History, once a compaction shortened
	// it; the session keeps that with History. history always is the whole conversation.
	compacted := core.AutoState[[]completion.Message](wnd)
	// turnLimit mirrors [session.Session.TurnLimited]: the last run ended at its turn limit and can be continued
	turnLimit := core.AutoState[bool](wnd).Init(func() bool {
		if r := resumed.Get(); r != nil {
			return r.TurnLimited
		}
		return false
	})
	// the own state is always allocated, so the order of the automatic states does not depend on the options
	prompt := core.AutoState[string](wnd)
	if opts.Draft != nil {
		prompt = opts.Draft
	}
	busy := core.AutoState[bool](wnd)
	// sessionID is the persisted conversation the panel currently continues. Empty for a fresh chat, set on
	// the first submit (lazy create), when restoring from history or when resuming a pending question. Only
	// used when History is enabled.
	sessionID := core.AutoState[session.ID](wnd).Init(func() session.ID {
		if r := resumed.Get(); r != nil {
			return r.ID
		}
		return ""
	})
	if opts.Session != nil && opts.History {
		// the resumed session has been taken from or written into it
		sessionID = opts.Session
	}
	// pending and pendingRev mirror the suspension of the current run: from the session with History, from
	// the transient run otherwise.
	pending := core.AutoState[*completion.Continuation](wnd).Init(func() *completion.Continuation {
		if r := resumed.Get(); r != nil {
			return r.Pending
		}
		return nil
	})
	pendingRev := core.AutoState[int](wnd).Init(func() int {
		if r := resumed.Get(); r != nil {
			return r.PendingRevision
		}
		return 0
	})
	showHistory := core.AutoState[bool](wnd)
	status := core.AutoState[string](wnd)
	// notice tells the user why a turn has been refused, e.g. an attachment which OnAttach rejected
	notice := core.AutoState[turnNotice](wnd)
	showTurnError := func(err error) {
		var localized std.LocalizedError
		if errors.As(err, &localized) {
			// an error of the user is no failure: no support code, no alarm, and the user's own words keep their case
			notice.Set(turnNotice{Title: localized.Title(), Message: localized.Description()})
			return
		}

		alert.ShowBannerError(wnd, err)
	}
	microphone := newDictation(wnd, opts.Dictation, prompt, notice, showTurnError)
	// cancelRun stops the run in flight (the stop button); runGen tells the events of an earlier run apart from
	// the current one, because background tasks may still report after their run ended.
	cancelRun := core.AutoState[context.CancelFunc](wnd)
	runGen := core.AutoState[int](wnd)
	// board knows what the delegated tasks do, see taskBoard, and tick renders the window anew while they work, so
	// that their clocks move on. A window which follows a run shows the board of the run.
	board := core.AutoState[*boardRef](wnd).Init(newBoardRef).Get()
	tick := core.AutoState[int](wnd)
	// transientKey groups the background tasks of a chat without History, which has no session id for that.
	transientKey := core.AutoState[string](wnd).Init(func() string { return data.RandIdent[string]() })
	registry := taskRegistry(opts.Sessions)
	if !opts.History {
		// Without History, nobody receives the answer of a run once the chat is gone, e.g. because the panel was
		// closed or the page reloaded. Its sub-agents would work on unobserved, so the run is cancelled together
		// with the states of the chat. Init registers the observer once.
		core.AutoState[bool](wnd).Init(func() bool {
			// the observer must not touch the state it belongs to, which is locked while it is destroyed
			key := transientKey.Get()
			transientKey.AddDestroyObserver(func() {
				if c := cancelRun.Get(); c != nil {
					c()
				}
				registry.Cancel(key)
			})
			return true
		})
	}
	// childID and showChild drive the read-only dialog with the transcript of a sub-agent.
	childID := core.AutoState[session.ID](wnd)
	showChild := core.AutoState[bool](wnd)
	selectedAgent := core.AutoState[string](wnd).Init(func() string { return agentsList[0].ID })

	// staged holds files the user picked but has not sent yet (only when FileUpload is enabled and the
	// provider exposes a Files capability). They are attached to the next message on submit.
	staged := core.AutoState[[]stagedFile](wnd)
	var providerFiles provider.Files
	if opts.FileUpload {
		if pf := prov.Files(); pf.IsSome() {
			providerFiles = pf.Unwrap()
		}
	}
	uploadEnabled := opts.FileUpload && (providerFiles != nil || opts.OnAttach != nil)

	// toolViews holds the views of the tools by name, see [completion.Tool.View]. A restored conversation may
	// have been held with another agent, thus all agents are asked.
	toolViews := map[string]func(wnd core.Window, args, result json.RawMessage) core.View{}
	for _, a := range agentsList {
		for _, t := range a.Tools {
			if _, ok := toolViews[t.Def.Name]; !ok && t.View != nil {
				toolViews[t.Def.Name] = t.View
			}
		}
	}

	// currentAgent resolves the selected agent, falling back to the first configured one.
	currentAgent := func() Agent {
		id := selectedAgent.Get()
		for _, a := range agentsList {
			if a.ID == id {
				return a
			}
		}
		return agentsList[0]
	}

	// uploadTargetFor tells where the files of a user turn go, whose model reads the accepted types.
	uploadTargetFor := func(accepted []file.Type) uploadTarget {
		return uploadTarget{files: providerFiles, provider: prov.Identity(), accepted: accepted}
	}

	// pickCheck refuses a picked file right away, which the model cannot read. With an OnAttach, the application
	// may take any file itself, thus only the submit decides. It asks the provider for its models, thus it runs on a
	// background goroutine only.
	var pickCheck func(sf stagedFile) error
	if opts.OnAttach == nil {
		subject := wnd.Subject()
		agentModel := currentAgent().Model
		pickCheck = func(sf stagedFile) error {
			return uploadTargetFor(completion.MediaOf(subject, comps, agentModel)).checkUpload(sf)
		}
	}

	attach := attachOptions(wnd, staged, pickCheck)

	// uploaderFor uploads the files of the tools of a run on behalf of its session, so that they are deleted at
	// the provider together with the session.
	uploaderFor := func(sid session.ID) completion.FileUploader {
		if !opts.FileUpload {
			return nil
		}

		return ProviderFileUploaderFor(prov, uploadOwner(sid))
	}

	applySession := func(s session.Session) {
		sessionID.Set(s.ID)
		history.Set(s.Messages)
		turnLimit.Set(s.TurnLimited)
		pending.Set(s.Pending)
		pendingRev.Set(s.PendingRevision)
	}

	// runToFollow returns the run of the conversation sid: the one seen when the chat opened it, otherwise one which
	// works now.
	runToFollow := func(sid session.ID) (*activeRun, bool) {
		if run := opened.Get(); run != nil {
			opened.Set(nil)
			if run.id == sid {
				return run, true
			}
		}
		return activeRuns.Get(sid)
	}

	// With History, a run keeps working when the chat is closed, because its answer is persisted anyway. A chat
	// which shows the conversation while such a run still works, e.g. after a navigation or in another tab, shows
	// it as busy, shows how far it got, follows it and lets the user stop it. The run itself belongs to the chat which
	// started it.
	attached := core.AutoState[*activeRun](wnd)
	if opts.History {
		if sid := sessionID.Get(); sid != "" && cancelRun.Get() == nil && attached.Get() == nil {
			// only whoever may continue the conversation may follow and stop its run
			if run, ok := runToFollow(sid); ok && wnd.Subject().AuditResource(session.Namespace, rebac.Instance(sid), session.PermAppend) == nil {
				attached.Set(run)
				board.set(run.board)
				busy.Set(true)
				status.Set(followingLabel)
				// the conversation may have been read before the run took up its decision
				pending.Set(nil)
				live, _, _ := run.state()
				history.Set(live)
			}
		}

		if run := attached.Get(); run != nil {
			core.OnAppear(wnd, fmt.Sprintf("attached-%s-%d", run.id, run.seq), func(ctx context.Context) {
				// shown tells whether the progress line shows the tasks of the run, it is only touched on the event loop
				shown := false
				seen := ^uint64(0)
				for over := false; !over; {
					// every state replaces the whole list, so a step is neither shown twice nor missing; this goroutine
					// posts in order, so no state lands after the end below and replaces its result. A state which only
					// tells that the tasks of the run moved on keeps the list.
					live, version, changed := run.state()
					if version != seen {
						seen = version
						wnd.Post(func() { history.Set(live) })
					}
					wnd.Post(func() {
						if attached.Get() != run {
							return
						}
						tick.Set(tick.Get() + 1)
						if label, ok := run.board.status(); ok {
							status.Set(label)
							shown = true
						} else if shown {
							status.Set(followingLabel)
							shown = false
						}
					})

					select {
					case <-changed:
					case <-run.done:
						over = true
					case <-ctx.Done():
						return
					}
				}

				wnd.Post(func() {
					if attached.Get() != run {
						return
					}
					attached.Set(nil)
					busy.Set(false)
					status.Set("")
					if reloaded, ok := reloadSession(wnd.Subject(), opts.Sessions, run.id); ok {
						applySession(reloaded)
					}
				})
			})
		}
	}

	// turnConfig resolves everything a run of the current agent needs.
	type turnConfig struct {
		// model is empty until withModel, if the agent has none of its own
		model model.ID
		// media are the types the model reads, nil as long as nobody asked for them
		media          []file.Type
		system         string
		maxTokens      int
		thinking       completion.ThinkingMode
		thinkingBudget int
		tools          []completion.Tool
		confirm        bool
		// confirmMarked holds calls of tools which require approval, while confirm holds all mutating calls
		confirmMarked bool
	}
	resolveTurn := func() turnConfig {
		agent := currentAgent()
		cfg := turnConfig{model: agent.Model, system: agent.resolvePrompt(), maxTokens: agent.MaxTokens, thinking: agent.Thinking, thinkingBudget: agent.ThinkingBudget}
		if cfg.maxTokens <= 0 {
			cfg.maxTokens = defaultMaxTokens
		}

		cfg.tools = opts.resolveTools(agent)
		if opts.AskUser {
			cfg.tools = append(cfg.tools, completion.NewAskUserTool())
		}
		if !opts.DisableCurrentTime {
			cfg.tools = withBuiltinTool(cfg.tools, CurrentTimeTool(wnd))
		}
		// Approval is requested only when there is something to approve, so a purely reading assistant
		// never stops to ask. A tool which may only mutate through sub-agents, e.g. a custom delegation tool,
		// also requires it: sub-agents cannot ask anyone and therefore stay read-only then. For the same
		// reason, a read-only chat sets it, which never asks, because its mutating tools have been removed.
		cfg.confirm = (opts.ConfirmMutations || opts.ReadOnly) && containsMutating(cfg.tools)
		cfg.confirmMarked = opts.ConfirmMarked && !cfg.confirm && slices.ContainsFunc(cfg.tools, func(t completion.Tool) bool {
			return t.Mutating && (t.RequiresApproval || t.ApprovalFor != nil)
		})
		return cfg
	}

	// taskKey is the key of the background tasks of the conversation, see [completion.TaskRegistry].
	taskKey := func(sid session.ID) string {
		if opts.History && sid != "" {
			return string(sid)
		}
		return transientKey.Get()
	}

	// runEnv is what a background run gets from [execute].
	type runEnv struct {
		subject    auth.Subject
		ctx        context.Context
		onProgress completion.ProgressFunc
		onEvent    func(completion.SubEvent)
		onUsage    func(completion.Usage)
	}

	// withModel completes cfg with the default model of the provider, if the agent has none of its own. It asks the
	// provider, which may take a while, thus every run calls it first and never the event loop. It fails only, if the
	// run is stopped meanwhile.
	withModel := func(cfg turnConfig, run runEnv) (turnConfig, error) {
		if cfg.model != "" {
			return cfg, nil
		}

		mdl, err := defaultModel(run.ctx, run.subject, comps)
		if err != nil {
			return cfg, err
		}

		cfg.model = mdl.ID
		cfg.media = mdl.Media
		return cfg, nil
	}

	// runTools completes the tools of a run with the delegation tools, which are bound to the run: its session,
	// its task budget and its progress display.
	// The returned release must be called, when the run is over.
	runTools := func(cfg turnConfig, sid session.ID, key string, run runEnv, renew bool) (tools []completion.Tool, beforeFinish func(context.Context) string, release func()) {
		release = func() {}
		var group *completion.TaskGroup
		if opts.Delegation != nil {
			group = registry.Group(key)
			release = group.Hold()
		}

		var extra []completion.Tool
		extra, beforeFinish = delegationTools(delegationRun{
			opts:          opts,
			model:         cfg.model,
			system:        cfg.system,
			tools:         cfg.tools,
			confirm:       cfg.confirm,
			confirmMarked: cfg.confirmMarked,
			fileUploader:  uploaderFor(sid),
			sessionID:     sid,
			group:         group,
			renew:         renew,
			onEvent:       run.onEvent,
			onUsage:       run.onUsage,
		})

		tools = slices.Clone(cfg.tools)
		for _, t := range extra {
			tools = withBuiltinTool(tools, t)
		}
		return tools, beforeFinish, release
	}

	appendOptions := func(cfg turnConfig, sid session.ID, run runEnv, tools []completion.Tool, beforeFinish func(context.Context) string) session.AppendOptions {
		return session.AppendOptions{
			Completions:     comps,
			Model:           cfg.model,
			System:          cfg.system,
			Tools:           tools,
			MaxTokens:       cfg.maxTokens,
			Thinking:        cfg.thinking,
			ThinkingBudget:  cfg.thinkingBudget,
			ServerTools:     opts.ServerTools,
			MaxTurns:        opts.MaxTurns,
			MaxCompactions:  opts.MaxCompactions,
			OnProgress:      run.onProgress,
			FileUploader:    uploaderFor(sid),
			Provider:        string(prov.Identity()),
			ConfirmMutating: cfg.confirm,
			ConfirmMarked:   cfg.confirmMarked,
			Context:         run.ctx,
			BeforeFinish:    beforeFinish,
		}
	}

	// runOptions continues a chat without History: short is what the model reads of the conversation whole, nil as
	// long as that is the whole conversation, and turn is what comes new.
	runOptions := func(cfg turnConfig, short, whole []completion.Message, turn []completion.Message, run runEnv, tools []completion.Tool, beforeFinish func(context.Context) string) completion.RunOptions {
		messages := slices.Concat(whole, turn)
		var conversation []completion.Message
		if short != nil {
			conversation = messages
			messages = slices.Concat(short, turn)
		}

		return completion.RunOptions{
			Options: completion.Options{
				Model:          cfg.model,
				System:         cfg.system,
				MaxTokens:      cfg.maxTokens,
				Thinking:       cfg.thinking,
				ThinkingBudget: cfg.thinkingBudget,
				Messages:       messages,
				ServerTools:    opts.ServerTools,
			},
			Conversation:    conversation,
			Tools:           tools,
			MaxTurns:        opts.MaxTurns,
			MaxCompactions:  opts.MaxCompactions,
			OnProgress:      run.onProgress,
			FileUploader:    uploaderFor(""), // a chat without History has no session
			Provider:        string(prov.Identity()),
			ConfirmMutating: cfg.confirm,
			ConfirmMarked:   cfg.confirmMarked,
			Context:         run.ctx,
			BeforeFinish:    beforeFinish,
		}
	}

	// turnOutcome is what a background run hands back to the UI.
	type turnOutcome struct {
		// history is the whole conversation, compacted what the model reads of it, without History only
		history   []completion.Message
		compacted []completion.Message
		pending   *completion.Continuation
		revision  int
		usage     completion.Usage
		// progressed tells a failed run apart from one that changed nothing (roll back the view then).
		progressed bool
		// limited tells that the run ended at its turn limit
		limited bool
		// answered tells that the model has answered in this run, which ends the offer to continue an earlier one
		answered bool
	}

	// cancelTasks cancels the background tasks of the conversation of key which are still running, once a run
	// is over, whether it failed, the model refused or it gave its answer without awaiting them: the chat
	// neither shows them nor offers to stop them any more. The results of finished tasks are kept, so a retry
	// still receives them.
	cancelTasks := func(key string) {
		if opts.Delegation != nil && opts.Delegation.BackgroundTasks {
			registry.Group(key).CancelRunning()
		}
	}

	// execute shows the optimistic view, runs work off the event loop while mirroring each model turn live,
	// and applies the outcome. rollback restores the input when a run failed without changing anything. The
	// run can be stopped via cancelRun. key identifies the background tasks of the conversation.
	execute := func(key string, optimistic []completion.Message, rollback func(), work func(run runEnv) (turnOutcome, error)) {
		prevHistory := history.Get()
		prevLimited := turnLimit.Get()
		history.Set(optimistic)
		turnLimit.Set(false)
		busy.Set(true)
		status.Set(thinkingLabel(0))

		ctx, cancel := context.WithCancel(context.Background())
		cancelRun.Set(cancel)
		gen := runGen.Get() + 1
		runGen.Set(gen)

		// the tasks of this run count from here, see taskBoard.begin
		tasks := board.get()
		tasks.begin()

		// other chats of the same conversation see the run and can stop it, see attached
		var active *activeRun
		if sid := sessionID.Get(); opts.History && sid != "" {
			active = newActiveRun(sid, cancel, slices.Clone(optimistic), tasks)
			activeRuns.Put(sid, active)
		}
		// finishActive is called on every exit path and may run twice, e.g. after a panic
		var finishOnce sync.Once
		finishActive := func() {
			finishOnce.Do(func() {
				if active != nil {
					if cur, ok := activeRuns.Get(active.id); ok && cur == active {
						activeRuns.Delete(active.id)
					}
					close(active.done)
				}
			})
		}

		// setStatus updates the progress line, unless the run it belongs to is already over.
		setStatus := func(label string) {
			wnd.Post(func() {
				if busy.Get() && runGen.Get() == gen {
					status.Set(label)
				}
			})
		}

		// Without History, nothing books the usage of the sub-agents, so the run sums it up for the log. The
		// session does that with History, see session.Session.SubUsage.
		var subMu sync.Mutex
		var subUsage completion.Usage
		var onUsage func(completion.Usage)
		if !opts.History {
			onUsage = func(u completion.Usage) {
				subMu.Lock()
				subUsage = subUsage.Add(u)
				subMu.Unlock()
			}
		}

		// Sub-agents report from their own goroutines, and never through onProgress: their turns and tools
		// are not the ones of this conversation. The board collects what they do, and pulseTasks renders it, here and
		// in every chat which follows the run.
		onEvent := tasks.observe
		if opts.Delegation != nil {
			go pulseTasks(ctx, tasks, func() {
				if active != nil {
					active.touch()
				}
				wnd.Post(func() {
					if !busy.Get() || runGen.Get() != gen {
						return
					}
					tick.Set(tick.Get() + 1)
					if label, ok := tasks.status(); ok {
						status.Set(label)
					}
				})
			})
		}

		// live mirrors the growing conversation while the loop runs so each assistant turn appears the moment
		// it arrives. lastStop remembers why the latest model turn ended, so a truncated or refused final
		// answer can be pointed out. Both are only touched on the loop's goroutine.
		live := slices.Clone(optimistic)
		var lastStop completion.StopReason
		// publish shows how far the run got, here and in every other chat of the conversation, see activeRun
		publish := func() {
			snapshot := slices.Clone(live)
			if active != nil {
				active.publish(snapshot)
			}
			wnd.Post(func() { history.Set(snapshot) })
		}
		onProgress := func(p completion.Progress) {
			switch p.Phase {
			case completion.PhaseTurnStarted:
				setStatus(thinkingLabel(p.Turn))
			case completion.PhaseModelResponded:
				if p.Result == nil {
					return
				}
				lastStop = p.Result.StopReason
				// A truncated turn is repeated or cleaned up by the loop; showing it would only flicker.
				if p.Result.StopReason == completion.StopMaxTokens || len(p.Result.Message.Content) == 0 {
					return
				}
				live = append(live, p.Result.Message)
				publish()
			case completion.PhaseToolStarted:
				name := ""
				if p.ToolCall != nil {
					name = p.ToolCall.Name
				}
				tasks.setWaits(waitsOnTasks(name))
				setStatus(toolLabel(name))
			case completion.PhaseToolCompleted:
				tasks.setWaits(false)
				// the view of a call shows up as soon as the call is done, see completion.Tool.View, and a call without
				// a view counts as well: a sub-agent whose result is missing looks as if it still works
				if p.ToolCall == nil || p.ToolResult == nil {
					return
				}
				live = withToolResult(live, *p.ToolResult)
				publish()
			}
		}

		xsync.Go(func() error {
			defer cancel()
			defer finishActive()

			out, err := work(runEnv{subject: wnd.Subject(), ctx: ctx, onProgress: onProgress, onEvent: onEvent, onUsage: onUsage})
			stopped := err != nil && (errors.Is(err, context.Canceled) || ctx.Err() != nil)
			if out.pending == nil {
				cancelTasks(key)
			}

			// before the chat forgets the run, otherwise it would attach to its own finished run for a moment
			finishActive()

			wnd.Post(func() {
				busy.Set(false)
				status.Set("")
				cancelRun.Set(nil)
				turnLimit.Set(out.limited || (prevLimited && !out.answered))
				if err != nil {
					if out.progressed {
						// Keep what already happened (tools with side effects) visible.
						history.Set(out.history)
						compacted.Set(out.compacted)
						pending.Set(out.pending)
						pendingRev.Set(out.revision)
					} else {
						history.Set(prevHistory)
						if rollback != nil {
							rollback()
						}
					}

					if stopped {
						alert.ShowBannerMessage(wnd, alert.Message{
							Title:   "Angehalten",
							Message: "Die KI wurde angehalten. Was bis dahin erledigt war, bleibt erhalten.",
							Intent:  alert.IntentWarning,
						})
						return
					}

					// no failure: the conversation offers to continue, see turnLimitView
					if errors.Is(err, completion.TurnLimitExceeded) {
						return
					}

					showTurnError(err)
					return
				}

				if out.pending == nil {
					showStopHint(wnd, lastStop)
				}
				u := out.usage
				subMu.Lock()
				sub := subUsage
				subMu.Unlock()
				slog.Info("uicompletion chat usage",
					slog.String("session", string(sessionID.Get())),
					slog.Int("input_tokens", u.InputTokens),
					slog.Int("output_tokens", u.OutputTokens),
					slog.Int("cache_read_tokens", u.CacheReadTokens),
					slog.Int("cache_write_tokens", u.CacheWriteTokens),
					slog.Int("sub_input_tokens", sub.InputTokens),
					slog.Int("sub_output_tokens", sub.OutputTokens),
				)
				history.Set(out.history)
				compacted.Set(out.compacted)
				pending.Set(out.pending)
				pendingRev.Set(out.revision)
			})
			return nil
		}, func(err error) {
			if err != nil {
				cancelTasks(key)
				finishActive()
				wnd.Post(func() {
					busy.Set(false)
					status.Set("")
					cancelRun.Set(nil)
					history.Set(prevHistory)
					turnLimit.Set(prevLimited)
					if rollback != nil {
						rollback()
					}
					showTurnError(err)
				})
			}
		})
	}

	// fromSession converts what a run persisted into a turn outcome. A failed run returns the zero session if it
	// changed nothing; it does not need to be told from the length of its history, because a compaction may change
	// a conversation without adding anything.
	fromSession := func(s session.Session, err error) (turnOutcome, error) {
		if err != nil && s.ID == "" {
			return turnOutcome{}, err
		}
		return turnOutcome{history: s.Messages, pending: s.Pending, revision: s.PendingRevision, usage: s.Usage, progressed: true, limited: s.TurnLimited, answered: true}, err
	}

	// fromOutcome converts the outcome of a chat without History, which nothing persists.
	fromOutcome := func(out completion.Outcome, err error) (turnOutcome, error) {
		res := turnOutcome{history: out.History, pending: out.Suspended, usage: out.Usage, progressed: out.Progressed, answered: out.Turns > 0}
		res.limited = errors.Is(err, completion.TurnLimitExceeded)
		res.progressed = res.progressed || res.limited
		if out.Conversation != nil {
			res.history, res.compacted = out.Conversation, out.History
		}
		return res, err
	}

	submit := func() {
		question := strings.TrimSpace(prompt.Get())
		// A turn needs either text or at least one attached file.
		stagedFiles := staged.Get()
		if (question == "" && len(stagedFiles) == 0) || busy.Get() || pending.Get() != nil || microphone.active() {
			return
		}

		if receivingStaged(stagedFiles) {
			// the button is disabled, but the enter key is not
			return
		}

		cfg := resolveTurn()
		situation := currentAgent().resolveSituation()

		// Ensure a persisted session exists (History only). Created lazily on the first message and tagged so
		// the history dialog lists only matching conversations.
		sid := sessionID.Get()
		createdNow := false
		if opts.History && sid == "" {
			// no title yet, the first meaningful turn is summarized into one, see autoTitle
			// without a model of the agent, the session gets the one of its first turn, see withModel
			created, err := opts.Sessions.Create(wnd.Subject(), session.CreateOptions{
				Model:        cfg.model,
				System:       cfg.system,
				ProviderHint: string(prov.Identity()),
				Tags:         opts.Tags,
			})
			if err != nil {
				alert.ShowBannerError(wnd, err)
				return
			}
			sid = created.ID
			sessionID.Set(sid)
			createdNow = true
		}

		prevHistory := history.Get()
		short := compacted.Get()
		// Optimistic user bubble: the attached files and the typed text.
		optimisticInput := optimisticContent(stagedFiles)
		if question != "" {
			optimisticInput = append(optimisticInput, completion.Text{Text: question})
		}
		optimistic := append(slices.Clone(prevHistory), completion.Message{
			Role:    completion.User,
			Content: optimisticInput,
		})
		prompt.Set("")
		staged.Set(nil)
		notice.Set(turnNotice{})

		rollback := func() {
			if prompt.Get() == "" {
				prompt.Set(question)
			}
			staged.Set(stagedFiles)

			// A conversation whose first turn failed before anything was stored would stay in the history as an
			// empty one, which nobody can use. It is deleted again, also to release what it uploaded, and the
			// next send creates a new one.
			if createdNow && sessionID.Get() == sid {
				sessionID.Set("")
				discardEmptySession(wnd.Subject(), opts.Sessions, sid)
			}
		}

		key := taskKey(sid)
		execute(key, optimistic, rollback, func(run runEnv) (turnOutcome, error) {
			subject := run.subject
			cfg, err := withModel(cfg, run)
			if err != nil {
				return turnOutcome{}, err
			}

			tools, beforeFinish, release := runTools(cfg, sid, key, run, true)
			defer release()

			// Build the user turn content: any attached files (uploaded/inlined here on the background
			// goroutine) followed by the typed text.
			var target uploadTarget
			if len(stagedFiles) > 0 {
				if cfg.media == nil {
					cfg.media = completion.MediaOf(subject, comps, cfg.model)
				}
				target = uploadTargetFor(cfg.media)
			}

			input, err := buildUploadContent(subject, target, uploadOwner(sid), stagedFiles, opts.OnAttach)
			if err != nil {
				return turnOutcome{}, err
			}
			if question != "" {
				input = append(input, completion.Text{Text: question})
			}

			if opts.History {
				ao := appendOptions(cfg, sid, run, tools, beforeFinish)
				ao.Input = input
				ao.Situation = situation
				updated, err := opts.Sessions.Append(subject, sid, ao)
				if err == nil {
					autoTitle(subject, comps, opts.Sessions, updated, title)
				}
				return fromSession(updated, err)
			}

			// Transient chat: run the agentic loop directly over the history plus the real
			// (attachment-aware) user turn, without persisting anything.
			read := prevHistory
			if short != nil {
				read = short
			}
			turn := []completion.Message{{Role: completion.User, Content: completion.WithSituation(read, input, situation)}}
			return fromOutcome(completion.Start(subject, comps, runOptions(cfg, short, prevHistory, turn, run, tools, beforeFinish)))
		})
	}

	resolve := func(resolutions []completion.Resolution) {
		cont := pending.Get()
		if cont == nil || busy.Get() {
			return
		}
		cfg := resolveTurn()
		situation := currentAgent().resolveSituation()
		sid := sessionID.Get()
		rev := pendingRev.Get()
		prevHistory := history.Get()
		short := compacted.Get()

		optimistic := slices.Clone(prevHistory)
		if answers := optimisticAnswers(cont, resolutions); len(answers.Content) > 0 {
			optimistic = append(optimistic, answers)
		}
		pending.Set(nil)
		rollback := func() {
			pending.Set(cont)
			pendingRev.Set(rev)
		}

		key := taskKey(sid)
		execute(key, optimistic, rollback, func(run runEnv) (turnOutcome, error) {
			subject := run.subject
			cfg, err := withModel(cfg, run)
			if err != nil {
				return turnOutcome{}, err
			}

			tools, beforeFinish, release := runTools(cfg, sid, key, run, false)
			defer release()

			if opts.History {
				ao := appendOptions(cfg, sid, run, tools, beforeFinish)
				// The model of a pending run is fixed; the session knows it.
				ao.Model = ""
				ao.Situation = situation
				updated, err := opts.Sessions.Resolve(subject, sid, session.ResolveOptions{
					Run:         ao,
					Revision:    rev,
					Resolutions: resolutions,
				})
				if err == nil {
					autoTitle(subject, comps, opts.Sessions, updated, title)
				}
				return fromSession(updated, err)
			}

			ro := runOptions(cfg, short, prevHistory, nil, run, tools, beforeFinish)
			ro.Situation = situation
			return fromOutcome(completion.Continue(subject, comps, ro, *cont, resolutions))
		})
	}

	// continueRun starts a new run on a conversation whose last run ended at its turn limit, without any input of
	// the user. At most one run results: a second click finds the chat busy, a second tab a run it attaches to
	// or a turn limit which is not there any more. A run which fails before the model answers keeps the offer.
	continueRun := func() {
		if !turnLimit.Get() || busy.Get() || pending.Get() != nil {
			return
		}

		sid := sessionID.Get()
		if _, running := activeRuns.Get(sid); opts.History && running {
			// the next rendering attaches to it
			turnLimit.Set(false)
			return
		}

		cfg := resolveTurn()
		situation := currentAgent().resolveSituation()
		rev := pendingRev.Get()
		prevHistory := history.Get()
		short := compacted.Get()
		input := []completion.Content{completion.Text{Text: completion.TurnLimitPrompt}}
		notice.Set(turnNotice{})

		key := taskKey(sid)
		execute(key, slices.Clone(prevHistory), nil, func(run runEnv) (turnOutcome, error) {
			subject := run.subject
			cfg, err := withModel(cfg, run)
			if err != nil {
				return turnOutcome{}, err
			}

			tools, beforeFinish, release := runTools(cfg, sid, key, run, true)
			defer release()

			if opts.History {
				ao := appendOptions(cfg, sid, run, tools, beforeFinish)
				ao.Input = input
				ao.Situation = situation
				ao.ContinueRevision = rev
				updated, err := opts.Sessions.Append(subject, sid, ao)
				if errors.Is(err, session.ErrNoTurnLimit) {
					// continued elsewhere, which is no failure: this chat shows the conversation as it is now
					if reloaded, ok := reloadSession(subject, opts.Sessions, sid); ok {
						return fromSession(reloaded, nil)
					}
				}
				if err == nil {
					autoTitle(subject, comps, opts.Sessions, updated, title)
				}
				return fromSession(updated, err)
			}

			read := prevHistory
			if short != nil {
				read = short
			}
			turn := []completion.Message{{Role: completion.User, Content: completion.WithSituation(read, input, situation)}}
			return fromOutcome(completion.Start(subject, comps, runOptions(cfg, short, prevHistory, turn, run, tools, beforeFinish)))
		})
	}

	dismiss := func() {
		cont := pending.Get()
		if cont == nil || busy.Get() {
			return
		}

		if !opts.History {
			dismissed, err := completion.Dismiss(history.Get(), *cont)
			if err != nil {
				alert.ShowBannerError(wnd, err)
				return
			}
			if short := compacted.Get(); short != nil {
				dismissedShort, err := completion.Dismiss(short, *cont)
				if err != nil {
					alert.ShowBannerError(wnd, err)
					return
				}
				compacted.Set(dismissedShort)
			}
			history.Set(dismissed)
			pending.Set(nil)
			// The user moved on; background tasks of the abandoned question are of no use any more.
			registry.Cancel(taskKey(""))
			return
		}

		// Dismiss waits for the lock of the session, which a run in another window may hold for long, so it
		// must not block the event loop of this window.
		subject := wnd.Subject()
		sid := sessionID.Get()
		rev := pendingRev.Get()
		busy.Set(true)
		status.Set("… die Rückfrage wird verworfen")
		xsync.Go(func() error {
			updated, err := opts.Sessions.Dismiss(subject, sid, rev)
			wnd.Post(func() {
				busy.Set(false)
				status.Set("")
				if err != nil {
					alert.ShowBannerError(wnd, err)
					// The session may have moved on elsewhere (e.g. another tab); show its current state.
					if reloaded, ok := reloadSession(subject, opts.Sessions, sid); ok {
						applySession(reloaded)
					}
					return
				}
				applySession(updated)
			})
			return nil
		}, nil)
	}

	// stop cancels the run in flight, including the provider request, and the background tasks of the
	// conversation. What already happened is kept. It also stops a run of this conversation which another chat
	// started, see attached.
	stop := func() {
		if c := cancelRun.Get(); c != nil {
			c()
		}
		if run := attached.Get(); run != nil {
			run.cancel()
		}
		if opts.Delegation != nil && opts.Delegation.BackgroundTasks {
			registry.Cancel(taskKey(sessionID.Get()))
		}
		status.Set("… die KI wird angehalten")
	}

	hv := historyView{toolView: func(call completion.ToolCall, result completion.ToolResult) core.View {
		if fn := toolViews[call.Name]; fn != nil {
			return fn(wnd, call.Arguments, toolResultJSON(result))
		}
		return nil
	}, live: board.get().snapshot(), now: time.Now(), files: attachmentsOf(prov)}
	if opts.History {
		hv.openChild = func(id session.ID) {
			childID.Set(id)
			showChild.Set(true)
		}
	}
	if turnLimit.Get() && !busy.Get() {
		hv.trailing = turnLimitView(continueRun, prompt.ID())
	}

	var footer core.View
	// A pending decision takes precedence over the input: the run waits on it, so offering the input field
	// instead would look like the assistant had simply stopped responding. Its cards follow the conversation.
	cont := pending.Get()
	if cont != nil {
		hv.trailing, footer = renderDecisions(wnd, cont, pendingRev.Get(), busy.Get(), resolve, dismiss)
	}

	conversation := conversationView(wnd, history.Get(),
		"Stell mir eine Frage, um die Unterhaltung zu beginnen.", height, hv)

	if cont == nil {
		busyLabel := status.Get()
		if busyLabel == "" {
			busyLabel = "… die KI arbeitet"
		}
		var chips core.View
		if uploadEnabled {
			chips = stagedChips(wnd, staged, busy.Get())
		}
		mic := microphone.view(busy.Get())

		footer = ui.VStack(
			ui.If(busy.Get(), busyLine(busyLabel)),
			ui.If(notice.Get() != turnNotice{}, noticeView(notice.Get())),
			ui.If(chips != nil, chips),
			ui.TextField("Nachricht", prompt.Get()).
				ID(microphone.inputID()).
				InputValue(prompt).
				Lines(2).
				FullWidth().
				// the spoken text is appended to what is there, so nothing must be typed meanwhile
				Disabled(busy.Get() || microphone.transcribing()).
				KeydownEnter(submit),
			// the microphone takes the whole row, as long as it is active
			ui.IfElse(microphone.active(), ui.HStack(mic).FullWidth(), ui.HStack(
				ui.If(uploadEnabled, attachButton(wnd, attach, busy.Get())),
				ui.Spacer(),
				mic,
				// The keys keep a click, which refers to a former tree: the field sends its value when it loses the
				// focus right before the click on "Senden", and a running answer renders the window all the time.
				ui.IfElse(busy.Get(),
					ui.SecondaryButton(stop).PreIcon(icons.Stop).Title("Stopp").Enabled(cancelRun.Get() != nil || attached.Get() != nil).Key("stop", prompt.ID()),
					ui.SecondaryButton(microphone.unlessDoubleClick(submit)).PreIcon(icons.PaperPlane).Title("Senden").Enabled(!receivingStaged(staged.Get())).Key("send", prompt.ID()),
				),
			).Gap(ui.L8).FullWidth().Alignment(ui.Center)),
			// below the buttons, a narrow panel would squeeze it between them
			ui.If(uploadEnabled && opts.UploadHint != "", ui.Text(opts.UploadHint).Font(ui.Small)),
		).Gap(ui.L8).FullWidth().Alignment(ui.Leading)
	}

	// Agent picker only when more than one agent is configured.
	var picker core.View
	if len(agentsList) > 1 {
		type opt = dropdown.Option[string]
		options := make([]opt, 0, len(agentsList))
		for _, a := range agentsList {
			label := a.Name
			if label == "" {
				label = a.ID
			}
			options = append(options, opt{Value: a.ID, Label: label})
		}
		picker = dropdown.Dropdown("Agent", options, selectedAgent.Get()).
			InputValue(selectedAgent).
			Disabled(busy.Get()).
			Frame(ui.Frame{}.FullWidth())
	}

	// History restore dialog and action row (History only): browse/restore a previous conversation and start
	// a fresh one. Both are disabled while a run is in flight so we never swap the history under a running
	// loop. "Neuer Chat" just detaches from the current session (and clears the view); the next submit lazily
	// creates a new one. A pending question stays in the old session and can be picked up from the history.
	var restoreDialog core.View
	var historyActions core.View
	if opts.History {
		// files picked for one conversation must never be sent with another one
		restoreDialog = historyDialog(wnd, opts.Sessions, opts.Tags, title, showHistory, func(id session.ID) {
			// the conversation may have a run; the run comes first, see opened
			run, _ := activeRuns.Get(id)
			s, ok := reloadSession(wnd.Subject(), opts.Sessions, id)
			if !ok {
				// deleted meanwhile
				return
			}
			applySession(s)
			opened.Set(run)
			staged.Set(nil)
			status.Set("")
		}, func(id session.ID) {
			// the open conversation is gone, so start a new one
			if sessionID.Get() == id {
				applySession(session.Session{})
				staged.Set(nil)
				status.Set("")
			}
		})

		historyActions = ui.HStack(
			ui.TertiaryButton(func() {
				showHistory.Set(true)
			}).PreIcon(icons.Clock).Title("Verlauf").Enabled(!busy.Get()),
			ui.TertiaryButton(func() {
				applySession(session.Session{})
				staged.Set(nil)
				notice.Set(turnNotice{})
				status.Set("")
			}).PreIcon(icons.Edit).Title("Neuer Chat").Enabled(!busy.Get() && (sessionID.Get() != "" || len(history.Get()) > 0)),
			ui.Spacer(),
		).Gap(ui.L4).FullWidth().Alignment(ui.Center)
	}

	var subDialog core.View
	if opts.History {
		subDialog = childDialog(wnd, opts.Sessions, hv.files, childID, showChild)
	}

	chat := ui.VStack(
		ui.If(restoreDialog != nil, restoreDialog),
		ui.If(subDialog != nil, subDialog),
		ui.If(historyActions != nil, historyActions),
		ui.If(picker != nil, picker),
		conversation,
		footer,
	).Gap(ui.L8).
		Alignment(ui.Leading).
		// the conversation shrinks, when the floating panel is limited by the height of the screen, see chatFrame
		Frame(ui.Frame{Width: ui.Full, MinHeight: "0dp"})
	if !uploadEnabled {
		return chat
	}

	return ui.FileDropArea(chat, attach).
		Label("Dateien hier ablegen, um sie anzuhängen").
		// a pending decision takes the place of the input and of its attachments
		Disabled(busy.Get() || cont != nil).
		Frame(ui.Frame{Width: ui.Full, MinHeight: "0dp"})
}

// withToolResult appends the result of a call to the history, like the loop does: the results of the calls of a
// model turn follow in a single user message.
func withToolResult(history []completion.Message, res completion.ToolResult) []completion.Message {
	if n := len(history); n > 0 && history[n-1].Role == completion.User && len(history[n-1].Content) > 0 {
		if _, ok := history[n-1].Content[0].(completion.ToolResult); ok {
			last := history[n-1]
			last.Content = append(slices.Clone(last.Content), res)
			return append(history[:n-1:n-1], last)
		}
	}

	return append(history, completion.Message{Role: completion.User, Content: []completion.Content{res}})
}

// turnLimitView tells below the last step, that a run reached its turn limit, and offers to continue it. It stands in
// the conversation, because this is no failure of the run.
func turnLimitView(continueRun func(), promptID string) core.View {
	return ui.VStack(
		ui.Text("Die Höchstzahl der Schritte ist erreicht. Was bis hierhin erledigt wurde, bleibt erhalten.").Font(ui.BodySmall),
		ui.SecondaryButton(continueRun).PreIcon(icons.Play).Title("Fortsetzen").Key("continue", promptID),
	).Gap(ui.L8).
		Alignment(ui.Leading).
		FullWidth().
		BackgroundColor(ui.M3).
		Border(ui.Border{}.Radius(ui.L8)).
		Padding(ui.Padding{}.All(ui.L8))
}

// turnNotice is the reason, why a turn has been refused, see noticeView.
type turnNotice struct {
	Title   string
	Message string
}

// noticeView shows a refused turn as a plain hint above the input, unlike a failure, which is a banner.
func noticeView(n turnNotice) core.View {
	return ui.VStack(
		ui.If(n.Title != "", ui.Text(n.Title).Font(ui.TitleSmall)),
		ui.If(n.Message != "", ui.Text(n.Message).Font(ui.BodySmall)),
	).Gap(ui.L4).
		Alignment(ui.Leading).
		FullWidth().
		BackgroundColor(ui.M3).
		Border(ui.Border{}.Radius(ui.L8)).
		Padding(ui.Padding{}.All(ui.L8))
}

// discardEmptySession deletes the session in the background, if it still holds no message.
func discardEmptySession(subject auth.Subject, sessions session.UseCases, id session.ID) {
	go func() {
		optSession, err := sessions.FindByID(subject, id)
		if err != nil || optSession.IsNone() {
			return
		}

		if s := optSession.Unwrap(); len(s.Messages) > 0 || s.Pending != nil {
			return
		}

		if err := sessions.Delete(subject, id); err != nil {
			slog.Error("cannot delete the empty session of a failed turn", "session", id, "err", err)
		}
	}()
}

// activeRun is a run of a persisted conversation which still works, see activeRuns.
type activeRun struct {
	id session.ID
	// seq tells the runs of one session apart
	seq    uint64
	cancel context.CancelFunc
	// done is closed when the run is over and has persisted what it did
	done chan struct{}

	// board knows what the delegated tasks of the run do, see taskBoard
	board *taskBoard

	mu sync.Mutex
	// live is the whole conversation as far as the run got. A run persists it only when it ends or waits on the
	// user, thus this is the only place which knows the message that started the run and its steps so far.
	live []completion.Message
	// version counts the states of live
	version uint64
	// changed is closed and replaced by every new state of live and whenever the tasks of the run moved on
	changed chan struct{}
}

func newActiveRun(id session.ID, cancel context.CancelFunc, live []completion.Message, board *taskBoard) *activeRun {
	return &activeRun{id: id, seq: activeRunSeq.Add(1), cancel: cancel, done: make(chan struct{}), board: board, live: live, changed: make(chan struct{})}
}

// publish replaces how far the run got and wakes up whoever follows it.
func (r *activeRun) publish(live []completion.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.live = live
	r.version++
	r.wake()
}

// touch wakes up whoever follows the run, because its tasks moved on, see taskBoard.
func (r *activeRun) touch() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wake()
}

func (r *activeRun) wake() {
	close(r.changed)
	r.changed = make(chan struct{})
}

// state returns how far the run got, which must not be modified, its version and the channel which announces the
// next state.
func (r *activeRun) state() ([]completion.Message, uint64, <-chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.live, r.version, r.changed
}

var activeRunSeq atomic.Uint64

// activeRuns holds the runs of persisted conversations which still work, by session id. A chat which shows
// such a conversation, e.g. after a reload or in another tab, shows how far the run got, follows it and can stop it.
var activeRuns concurrent.RWMap[session.ID, *activeRun]

// findResumable returns the newest session of the subject which waits on a user decision and belongs to
// exactly this chat context: created by the subject, same provider and exactly the same tags, see
// [session.Session.ResumableBy]. Sessions of other contexts are never picked up; the history dialog still offers
// them.
//
// It asks [session.UseCases.FindResumable], which reads the heads of the waiting sessions of the subject instead of
// every session, see [session.Heads]. Only use cases assembled without it are read through FindAll.
func findResumable(subject auth.Subject, sessions session.UseCases, tags []string, providerHint string) *session.Session {
	if subject == nil || !subject.Valid() {
		return nil
	}

	opts := session.FindResumableOptions{Tags: tags, ProviderHint: providerHint}
	if sessions.FindResumable != nil {
		found, err := sessions.FindResumable(subject, opts)
		if err != nil || found.IsNone() {
			return nil
		}

		s := found.Unwrap()
		return &s
	}

	if sessions.FindAll == nil {
		return nil
	}

	var best *session.Session
	for s, err := range sessions.FindAll(subject, session.FindAllOptions{Tags: tags}) {
		if err != nil {
			return nil
		}
		if !s.ResumableBy(subject.ID(), opts) {
			continue
		}
		if best == nil || s.UpdatedAt > best.UpdatedAt {
			s := s
			best = &s
		}
	}
	return best
}

// defaultModel returns the first model the provider lists, which is its default, with the media types it reads, see
// [completion.MediaOf]. The id is empty, if the provider lists none or fails. Listing the models has no context of its
// own and may take until the timeout of the provider, thus the end of ctx ends the wait for it, which is the only error.
func defaultModel(ctx context.Context, subject auth.Subject, comps completion.Completions) (model.Model, error) {
	found := make(chan model.Model, 1)
	xsync.Go(func() error {
		found <- firstModel(subject, comps)
		return nil
	}, func(err error) {
		if err != nil {
			found <- model.Model{}
		}
	})

	select {
	case <-ctx.Done():
		return model.Model{}, ctx.Err()
	case mdl := <-found:
		if mdl.Media == nil {
			mdl.Media = completion.DefaultMedia()
		}

		return mdl, nil
	}
}

// firstModel returns the first model the provider lists, or the zero model.
func firstModel(subject auth.Subject, comps completion.Completions) model.Model {
	models := comps.Models(subject)
	if models == nil {
		return model.Model{}
	}

	for m, err := range models {
		if err != nil {
			return model.Model{}
		}

		return m
	}

	return model.Model{}
}

// reloadSession loads a session, e.g. after a failed run persisted a partial trace.
func reloadSession(subject auth.Subject, sessions session.UseCases, id session.ID) (session.Session, bool) {
	if sessions.FindByID == nil || id == "" {
		return session.Session{}, false
	}
	opt, err := sessions.FindByID(subject, id)
	if err != nil || opt.IsNone() {
		return session.Session{}, false
	}
	return opt.Unwrap(), true
}

// showStopHint tells the user when the final answer did not end regularly, instead of letting it look like the
// assistant simply stopped.
func showStopHint(wnd core.Window, stop completion.StopReason) {
	switch stop {
	case completion.StopMaxTokens:
		alert.ShowBannerMessage(wnd, alert.Message{
			Title:   "Antwort abgeschnitten",
			Message: "Die Antwort hat die maximale Länge erreicht und ist unvollständig. Bitte die Frage enger fassen oder die maximale Antwortlänge erhöhen.",
			Intent:  alert.IntentWarning,
		})
	case completion.StopRefusal:
		alert.ShowBannerMessage(wnd, alert.Message{
			Title:   "Anfrage abgelehnt",
			Message: "Das Modell hat die Beantwortung dieser Anfrage abgelehnt.",
			Intent:  alert.IntentWarning,
		})
	}
}
