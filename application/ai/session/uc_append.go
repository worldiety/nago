// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package session

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"go.wdy.de/nago/application/ai/completion"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/xtime"
)

// NewAppend returns an [Append] use case.
//
// It performs a read-modify-write cycle guarded by the session's keyed lock: load the session, append the new
// user turn, run the completion against the supplied [completion.Completions] (agentic via [completion.Run]
// when tools are given, otherwise a single [completion.Completions.Complete]), append the produced messages,
// update the accumulated usage and timestamp, persist and return the updated session.
//
// The potentially long-running provider call happens while the per-session lock is held so that a concurrent
// Append on the SAME session cannot build on a stale history; operations on other sessions are unaffected.
// Callers should run Append off the UI thread.
func NewAppend(locks *locker, repo Repository, ledger *usageLedger) Append {
	return func(subject auth.Subject, id ID, opts AppendOptions) (Session, error) {
		if opts.Completions == nil {
			return Session{}, fmt.Errorf("session: AppendOptions.Completions must not be nil")
		}

		if len(opts.Input) == 0 {
			return Session{}, fmt.Errorf("session: AppendOptions.Input must not be empty")
		}

		release, err := locks.lock(opts.Context, id)
		if err != nil {
			return Session{}, fmt.Errorf("run cancelled: %w", err)
		}
		defer release()

		optSession, err := repo.FindByID(id)
		if err != nil {
			return Session{}, fmt.Errorf("cannot load session: %w", err)
		}

		if optSession.IsNone() {
			return Session{}, fmt.Errorf("session %q does not exist", id)
		}

		// Resource-scoped authorization: the subject needs PermAppend globally or as an instance grant.
		// A denied audit is reported like a missing session so foreign sessions are not revealed.
		if err := subject.AuditResource(Namespace, rebacInstance(id), PermAppend); err != nil {
			return Session{}, fmt.Errorf("session %q does not exist", id)
		}

		session := optSession.Unwrap()
		subject = withSession(repo, subject, session)

		mdl := opts.Model
		if mdl == "" {
			mdl = session.Model
		}
		if mdl == "" {
			return Session{}, fmt.Errorf("session: no model set (neither on the session nor in AppendOptions)")
		}

		// System prompt: a per-turn override wins over the session's fixed prompt. This lets callers rebuild
		// a fresh system prompt each turn (e.g. embedding the currently rendered domain model). The override
		// is transient and never persisted on the session.
		system := session.System
		if opts.System != "" {
			system = opts.System
		}

		// Build the request history: what the model reads plus the new user turn, which the whole conversation
		// gets as well. The turn begins with the situation of the user, if it changed since the model read it last.
		persisted, conversation := session.forModel()
		input := completion.WithSituation(persisted, opts.Input, opts.Situation)
		userMsg := completion.WithProvider([]completion.Message{{Role: completion.User, Content: input}}, opts.Provider)[0]
		history := append(slices.Clone(completion.WithProvider(persisted, session.ProviderHint)), userMsg)
		if conversation != nil {
			conversation = append(slices.Clone(completion.WithProvider(conversation, session.ProviderHint)), userMsg)
		}

		baseOpts := completion.Options{
			Model:          mdl,
			System:         system,
			Messages:       history,
			MaxTokens:      opts.MaxTokens,
			Temperature:    opts.Temperature,
			Thinking:       opts.Thinking,
			ThinkingBudget: opts.ThinkingBudget,
			ServerTools:    opts.ServerTools,
		}

		if session.Pending != nil {
			return Session{}, ErrPendingDecision
		}

		if opts.ContinueRevision != 0 && (!session.TurnLimited || session.PendingRevision != opts.ContinueRevision) {
			return Session{}, ErrNoTurnLimit
		}

		if len(opts.Tools) == 0 && !opts.Agentic {
			ctx := opts.Context
			if ctx == nil {
				ctx = context.Background()
			}

			res, cerr := opts.Completions.Complete(ctx, subject, baseOpts)
			if cerr != nil {
				return Session{}, fmt.Errorf("completion failed: %w", cerr)
			}
			if opts.OnUsage != nil {
				opts.OnUsage(res.Usage)
			}
			// A single turn: our request history plus the assistant answer.
			if len(res.Message.Content) > 0 {
				history = append(history, res.Message)
				if conversation != nil {
					conversation = append(conversation, res.Message)
				}
			}
			return saveOutcome(repo, ledger, session, mdl, completion.Outcome{Result: res, History: history, Conversation: conversation, Usage: res.Usage})
		}

		// Agentic loop: the outcome carries the full trace (starting from our history) including all
		// intermediate tool calls and tool results, and possibly a suspension on a user decision.
		out, rerr := completion.Start(subject, opts.Completions, runOptions(baseOpts, conversation, opts))
		if rerr != nil {
			return persistFailure(repo, ledger, session, mdl, out, rerr)
		}

		return saveOutcome(repo, ledger, session, mdl, out)
	}
}

// runOptions builds the agentic run configuration of an [Append] or [Resolve].
func runOptions(base completion.Options, conversation []completion.Message, opts AppendOptions) completion.RunOptions {
	return completion.RunOptions{
		Options:          base,
		Conversation:     conversation,
		Tools:            opts.Tools,
		MaxTurns:         opts.MaxTurns,
		MaxCompactions:   opts.MaxCompactions,
		OnProgress:       opts.OnProgress,
		FileUploader:     opts.FileUploader,
		Provider:         opts.Provider,
		OnBeforeToolCall: opts.OnBeforeToolCall,
		ConfirmMutating:  opts.ConfirmMutating,
		ConfirmMarked:    opts.ConfirmMarked,
		Context:          opts.Context,
		OnUsage:          opts.OnUsage,
		BeforeFinish:     opts.BeforeFinish,
	}
}

// saveOutcome stores the history of a finished or suspended run.
func saveOutcome(repo Repository, ledger *usageLedger, session Session, mdl model.ID, out completion.Outcome) (Session, error) {
	session.keep(out)
	session.Model = mdl
	session.TurnLimited = false
	session.Usage = session.Usage.Add(out.Usage)
	session.SubUsage = session.SubUsage.Add(ledger.drain(session.ID))
	session.UpdatedAt = xtime.Now()
	session.Pending = out.Suspended
	if out.Suspended != nil {
		session.PendingRevision++
	}

	if err := repo.Save(session); err != nil {
		return Session{}, fmt.Errorf("cannot persist session: %w", err)
	}

	return session, nil
}

// persistFailure keeps what a failed run already did and returns the persisted session. Tools that ran may have had
// side effects, so the session must reflect them and a follow-up question builds on them. The history of a failed
// run never contains a tool_use without its tool_result. A run which failed without any progress changes nothing
// and returns the zero session, but still books the usage of the completions it paid for, e.g. a truncated answer
// whose repetition was stopped. A run which ended at its turn limit is always kept and offers to continue it.
func persistFailure(repo Repository, ledger *usageLedger, session Session, mdl model.ID, out completion.Outcome, runErr error) (Session, error) {
	limited := errors.Is(runErr, completion.TurnLimitExceeded)
	if !out.Progressed && !limited {
		sub := ledger.drain(session.ID)
		if !out.Usage.IsZero() || !sub.IsZero() {
			session.Usage = session.Usage.Add(out.Usage)
			session.SubUsage = session.SubUsage.Add(sub)
			session.UpdatedAt = xtime.Now()
			if err := repo.Save(session); err != nil {
				return Session{}, fmt.Errorf("completion run failed: %w (and cannot persist its usage: %v)", runErr, err)
			}
		}

		return Session{}, fmt.Errorf("completion run failed: %w", runErr)
	}

	session.keep(out)
	session.Model = mdl
	session.Usage = session.Usage.Add(out.Usage)
	session.SubUsage = session.SubUsage.Add(ledger.drain(session.ID))
	session.Pending = nil
	session.UpdatedAt = xtime.Now()
	// a run which failed before the model answered, e.g. after a compaction, did not continue anything
	session.TurnLimited = limited || (session.TurnLimited && out.Turns == 0)
	if limited {
		session.PendingRevision++
	}
	if err := repo.Save(session); err != nil {
		return Session{}, fmt.Errorf("completion run failed: %w (and cannot persist partial session: %v)", runErr, err)
	}

	return session, fmt.Errorf("completion run failed: %w", runErr)
}
