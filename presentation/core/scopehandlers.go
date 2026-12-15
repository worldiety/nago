// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package core

import (
	"encoding/json"
	"fmt"
	"go.wdy.de/nago/logging"
	"log/slog"
	"maps"
	"time"

	"go.wdy.de/nago/pkg/std"
	"go.wdy.de/nago/presentation/proto"
)

// only for event loop
func (s *Scope) handleEvent(t proto.NagoEvent) {

	switch evt := t.(type) {
	case *proto.UpdateStateValueRequested:
		s.handleSetPropertyValueRequested(evt)
	case *proto.UpdateStateValues2Requested:
		s.handleSetPropertyValues2Requested(evt)
	case *proto.FunctionCallRequested:
		s.handleFunctionCallRequested(evt)
	case *proto.RootViewAllocationRequested:
		s.handleNewComponentRequested(evt)
	case *proto.RootViewRenderingRequested:
		s.handleComponentInvalidationRequested(evt)
	case *proto.ScopeConfigurationChangeRequested:
		s.handleConfigurationRequested(evt)
	case *proto.RootViewDestructionRequested:
		s.handleComponentDestructionRequested(evt)
	case *proto.ScopeDestructionRequested:
		s.handleScopeDestructionRequested(evt)
	case *proto.SessionAssigned:
		s.handleSessionAssigned(evt)
	case *proto.Ping:
	// do nothing, we already applied our keep-alive-tick
	case *proto.WindowInfoChanged:
		s.handleWindowInfoChanged(evt)
	case *proto.CallResolved:
		s.handleCallResolved(evt)
	default:
		slog.Error("unexpected event type in scope processing", slog.String("type", fmt.Sprintf("%T", evt)))
	}
}

func (s *Scope) handleWindowInfoChanged(evt *proto.WindowInfoChanged) {
	s.updateWindowInfo(newWindowInfo(evt.WindowInfo))
}

// newWindowInfo takes the window info of the frontend. The configuration of the scope and each change of the window
// carry it, and both take it from here, so that none of them loses a field, as the configuration once lost the user
// agent until the window changed.
func newWindowInfo(winfo proto.WindowInfo) WindowInfo {
	return WindowInfo{
		UserAgent:         UserAgent(winfo.UserAgent),
		Width:             DP(winfo.Width),
		Height:            DP(winfo.Height),
		Density:           Density(winfo.Density),
		SizeClass:         WindowSizeClass(winfo.SizeClass),
		ColorScheme:       ColorScheme(winfo.ColorScheme),
		SystemColorScheme: ColorScheme(winfo.SystemColorScheme),
	}
}

func (s *Scope) handleCallResolved(evt *proto.CallResolved) {
	if s.allocatedRootView.IsNone() {
		s.Publish(&proto.ErrorRootViewAllocationRequired{RID: evt.GetRID()})
		return
	}

	alloc := s.allocatedRootView.Unwrap()

	if evt.CallPtr.IsZero() {
		return
	}

	cb, ok := alloc.asyncCallbacks.Get(evt.CallPtr)
	switch evt.Ret.(type) {
	case *proto.InputEvent, *proto.GostrictReceived:
		if !ok {
			// events which were already in flight while the listener has been removed, which is expected
			return
		}
	}

	if !ok {
		if fn, ok := s.tabCalls[evt.CallPtr]; ok {
			delete(s.tabCalls, evt.CallPtr)
			fn(evt)
			return
		}

		// e.g. a late answer for a call of a former window or a call which has been resolved already. The
		// pointers are unique within the scope, thus it can never hit a call of the current window.
		slog.Debug("async callback not found", slog.Any("evt", evt))
		return
	}

	if !cb.repeatable {
		alloc.asyncCallbacks.Delete(evt.CallPtr)
	}

	cb.fn(evt.Ret)
}

func (s *Scope) handleScopeDestructionRequested(evt *proto.ScopeDestructionRequested) {
	// a repeated request must not remove a newer scope of the same id
	if s.destroyed.Load() {
		return
	}

	if s.app == nil || !s.app.DestroyScope(s.id) {
		s.Destroy()
	}
}

func (s *Scope) handleSetPropertyValueRequested(evt *proto.UpdateStateValueRequested) {
	if s.allocatedRootView.IsNone() {
		s.Publish(&proto.ErrorRootViewAllocationRequired{RID: evt.GetRID()})
		return
	}

	alloc := s.allocatedRootView.Unwrap()

	// Without a state, there is nothing to set, but the callback is called anyway: the frontend sends the enter key
	// of a text field like this, even if the field has no InputValue state.
	if !evt.StatePointer.IsZero() {
		state, ok := alloc.states[evt.StatePointer]
		if !ok {
			// the state has been removed from the tree in the meantime, so the frontend shows a stale tree
			s.discardStale("state", evt.StatePointer, evt.RID)
			return
		}

		if err := state.parse(string(evt.Value)); err != nil {
			slog.Error("invalid property value", slog.Any("evt", evt), slog.String("property-type", fmt.Sprintf("%T", state)))
			s.Publish(&proto.ErrorOccurred{
				RID:     evt.RID,
				Message: proto.Str(fmt.Sprintf("cannot set property: invalid property value: %d", evt.StatePointer)),
			})
		}
	}

	if evt.FunctionPointer.IsZero() {
		return
	}

	s.handleFunctionCallRequested(&proto.FunctionCallRequested{
		RID: evt.RID,
		Ptr: evt.FunctionPointer,
	})
}

func (s *Scope) handleSetPropertyValues2Requested(evt *proto.UpdateStateValues2Requested) {
	if s.allocatedRootView.IsNone() {
		s.Publish(&proto.ErrorRootViewAllocationRequired{RID: evt.GetRID()})
		return
	}

	// think about refactoring into a common code branch, however, the casual branch above is much
	// leaner and faster and requires less allocations

	alloc := s.allocatedRootView.Unwrap()

	type stateToSet struct {
		ptr proto.Ptr
		val proto.Str
	}

	var states []stateToSet
	if !evt.StatePtr0.IsZero() {
		states = append(states, stateToSet{
			ptr: evt.StatePtr0,
			val: evt.Value0,
		})
	}

	if !evt.StatePtr1.IsZero() {
		states = append(states, stateToSet{
			ptr: evt.StatePtr1,
			val: evt.Value1,
		})
	}

	if len(states) == 0 {
		return
	}

	// resolve all states first, so that a stale request changes nothing at all
	properties := make([]Property, len(states))
	for idx, stateHolder := range states {
		state, ok := alloc.states[stateHolder.ptr]
		if !ok {
			// the state has been removed from the tree in the meantime, so the frontend shows a stale tree
			s.discardStale("state", stateHolder.ptr, evt.RID)
			return
		}

		properties[idx] = state
	}

	for idx, stateHolder := range states {
		state := properties[idx]
		if err := state.parse(string(stateHolder.val)); err != nil {
			slog.Error("invalid property0 value", slog.Any("evt", evt), slog.String("property-type", fmt.Sprintf("%T", state)))
			s.Publish(&proto.ErrorOccurred{
				RID:     evt.RID,
				Message: proto.Str(fmt.Sprintf("cannot set property %d: invalid property value: %v", idx, stateHolder.val)),
			})
		}
	}

	if evt.FunctionPointer.IsZero() {
		return
	}

	s.handleFunctionCallRequested(&proto.FunctionCallRequested{
		RID: evt.RID,
		Ptr: evt.FunctionPointer,
	})
}

func (s *Scope) handleFunctionCallRequested(evt *proto.FunctionCallRequested) {
	if s.allocatedRootView.IsNone() {
		s.Publish(&proto.ErrorRootViewAllocationRequired{
			RID: evt.RID,
		})

		return
	}

	alloc := s.allocatedRootView.Unwrap()
	fn := alloc.resolveCallback(evt.Ptr, time.Now())
	if fn == nil {
		// Callbacks are only valid for the tree rendered last, so this is a call from a stale tree, e.g. the
		// second click of a double click. It is never redirected to whatever is at the same position now,
		// see [MountKeyedCallback] for the only exception.
		s.discardStale("callback", evt.Ptr, evt.RID)
		return
	}

	fn()
	// The render which this call causes follows right now, thus the tree is superseded by its own call, whatever
	// the call took. A further call of the tree is then the second click of a double click.
	alloc.callbacks.calledAt = time.Now()
}

// staleWarnCount is the amount of stale requests within staleWarnInterval, which causes a warning.
const (
	staleWarnCount    = 3
	staleWarnInterval = 10 * time.Second
)

// discardStale accounts a request which refers to a callback or state of an outdated tree. A single stale
// request is normal, e.g. the second click of a double click. However, if they pile up, the window likely
// renders all the time, so that the user cannot hit anything. The frontend may even have discarded our last
// render, thus render again with the RID of this request, so that it catches up.
// Only for the event loop.
func (s *Scope) discardStale(kind string, ptr proto.Ptr, rid proto.RID) {
	s.dirty = true
	s.staleCalls.Add(1)
	s.staleRID = rid

	now := time.Now()
	if now.Sub(s.staleSince) > staleWarnInterval {
		s.staleSince = now
		s.staleCount = 0
	}

	s.staleCount++
	if s.staleCount == staleWarnCount {
		slog.Warn("discarded repeated requests of stale trees, the window renders too often, e.g. because a view changes a state during each render", "scope", logging.Secret(string(s.id)), "kind", kind, "ptr", ptr, "rid", rid, "count", s.staleCount, "within", staleWarnInterval)
		return
	}

	slog.Debug("discarded request of stale tree", "scope", logging.Secret(string(s.id)), "kind", kind, "ptr", ptr, "rid", rid)
}

// StaleCalls returns the amount of requests which have been discarded, because they referred to a callback or
// state of an outdated tree. See also [State.Set].
func (s *Scope) StaleCalls() int64 {
	return s.staleCalls.Load()
}

func (s *Scope) handleNewComponentRequested(evt *proto.RootViewAllocationRequested) {
	if s.allocatedRootView.IsSome() {
		rv := s.allocatedRootView.Unwrap()
		// this is a fast path optimization to avoid re-allocation of already present root views, e.g.
		// just because a query parameter or anchor has changed
		if rv.factory == evt.Factory {
			//fmt.Println("reuse existing root view")
			values := newValuesFromProto(evt.Values)
			if old := rv.values.Load(); old == nil || !maps.Equal(*old, values) {
				// the same route shows another item now, so a key like ("delete", "") means something else
				rv.discardKeys()
			}
			rv.values.Store(&values)
			s.updateWindowInfo(s.windowInfo)
			s.updateLanguage(string(evt.Locale))
			return
		}
	}

	s.destroyView()
	s.updateWindowInfo(s.windowInfo)
	s.updateLanguage(string(evt.Locale))
	if session := s.virtualSession.Load(); session != nil {
		_ = (*session).User() // trigger a potential session refresh every render
	}

	window := newScopeWindow(s, evt.Factory, newValuesFromProto(evt.Values))
	fac := s.factories[evt.Factory]
	if fac == nil {
		// slow fallback, maybe a wildcard route
		for rootViewID, factory := range s.factories {
			if rootViewID.IsWildcard() && rootViewID.Matches(evt.Factory) {
				fac = factory
				break
			}
		}
	}

	if fac == nil {
		slog.Error("frontend requested unknown factory", slog.String("path", string(evt.Factory)), slog.Int("requestId", int(evt.RID)))
		fac = s.factories["_"]
		if fac == nil {
			s.Publish(&proto.ErrorOccurred{
				RID:     evt.RID,
				Message: proto.Str(fmt.Sprintf("factory %s not found", evt.Factory)),
			})
			return
		}
	}

	window.setFactory(fac)
	s.allocatedRootView = std.Some(window)

	// an allocation without rendering does not make sense, just perform in the same cycle
	renderTree := s.render(evt.RID, window)
	s.Publish(renderTree)

}

func (s *Scope) handleComponentInvalidationRequested(evt *proto.RootViewRenderingRequested) {
	if s.allocatedRootView.IsNone() {
		s.Publish(&proto.ErrorRootViewAllocationRequired{RID: evt.GetRID()})
		return
	}

	alloc := s.allocatedRootView.Unwrap()

	if alloc.destroyed.Load() {
		return
	}

	renderTree := s.render(evt.RID, alloc)
	s.Publish(renderTree)
}

func convertColorSetToMap(colorSet ColorSet) proto.NamedColors {
	// expensive but simple variant of going typesafe to arbitrary, but this only happens once per frontend instantiation
	var res proto.NamedColors
	buf, err := json.Marshal(colorSet)
	if err != nil {
		panic(fmt.Errorf("unreachable: %w", err))
	}

	err = json.Unmarshal(buf, &res)
	if err != nil {
		panic(fmt.Errorf("unreachable: %w", err))
	}

	return res
}

func (s *Scope) handleConfigurationRequested(evt *proto.ScopeConfigurationChangeRequested) {
	s.updateWindowInfo(newWindowInfo(evt.WindowInfo))
	s.updateLanguage(string(evt.AcceptLanguage))
	s.publishConfiguration(evt.RID)
}

// publishConfiguration sends the themes, fonts and other settings of the application, which the frontend applies.
// Only for the event loop.
func (s *Scope) publishConfiguration(rid proto.RID) {
	themes := proto.Themes{
		Dark: proto.Theme{
			Colors: proto.NamespacedColors{},
		},
		Light: proto.Theme{
			Colors: proto.NamespacedColors{},
		},
	}

	for scheme, m := range s.app.colorSetsSnapshot() {
		for name, set := range m {
			switch scheme {
			case Dark:
				themes.Dark.Colors[proto.NamespaceName(name)] = convertColorSetToMap(set)
			case Light:
				themes.Light.Colors[proto.NamespaceName(name)] = convertColorSetToMap(set)
			default:
				panic("implement me")
			}
		}
	}
	configuredFonts := s.app.fonts.Load()
	if configuredFonts == nil {
		configuredFonts = &Fonts{}
	}

	fonts := proto.Fonts{
		DefaultFontFace: proto.Str(configuredFonts.DefaultFont),
	}

	for _, face := range configuredFonts.Faces {
		fonts.Faces = append(fonts.Faces, proto.FontFace{
			Family: proto.Str(face.Family),
			Style:  proto.Str(face.Style),
			Weight: proto.Str(face.Weight),
			Source: proto.URI(face.Source),
		})
	}

	s.Publish(&proto.ScopeConfigurationChanged{
		ApplicationID:      proto.Str(s.app.id),
		ApplicationName:    proto.Str(s.app.name),
		ApplicationVersion: proto.Str(s.app.version),
		AppIcon:            proto.URI(s.app.appIcon),
		AvailableLocales:   proto.Locales{"de", "en"}, //TODO
		ActiveLocale:       proto.Locale(s.locale.String()),
		Themes:             themes,
		RID:                rid,
		Fonts:              fonts,
		Instance:           proto.Str(s.app.Instance()),
	})
}

func (s *Scope) handleComponentDestructionRequested(evt *proto.RootViewDestructionRequested) {
	if s.allocatedRootView.IsNone() {
		// already destroyed, just ignore that
		return
	}

	s.destroyView()

}

func (s *Scope) destroyView() {
	if s.allocatedRootView.IsNone() {
		//slog.Error("no root view to destroy, ignoring")
		return
	}

	alloc := s.allocatedRootView.Unwrap()
	alloc.destroy()
	s.allocatedRootView = std.None[*scopeWindow]()
	s.clearFiles()
}
