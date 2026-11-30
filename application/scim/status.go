// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package scim

import (
	"slices"
	"sync"
	"time"
)

// maxEntries limits the kept errors and conflicts.
const maxEntries = 20

// Failure is a request, which the server has answered with an error.
type Failure struct {
	At     time.Time
	Method string
	Path   string
	Status int
	Detail string
}

// Conflict is a person, whom the server has refused to link to an existing account, see [CreateUser].
type Conflict struct {
	At       time.Time
	UserName string
	Email    string
	Detail   string
}

// Status of the provisioning for the administrators. It lives in memory only and starts empty with every start of
// the instance.
type Status struct {
	mutex       sync.Mutex
	lastRequest time.Time
	failures    []Failure
	conflicts   []Conflict
}

func NewStatus() *Status {
	return &Status{}
}

// Request notes the time of a request.
func (s *Status) Request(at time.Time) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.lastRequest = at
}

// Fail notes a failed request.
func (s *Status) Fail(f Failure) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.failures = appendBounded(s.failures, f)
}

// Conflict notes a refused link.
func (s *Status) Conflict(c Conflict) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	// the directory repeats a refused request in every cycle, the latest one is enough
	s.conflicts = slices.DeleteFunc(s.conflicts, func(old Conflict) bool {
		return old.UserName == c.UserName
	})

	s.conflicts = appendBounded(s.conflicts, c)
}

// Resolve forgets the conflict of the user name, e.g. after the account has been linked.
func (s *Status) Resolve(userName string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.conflicts = slices.DeleteFunc(s.conflicts, func(old Conflict) bool {
		return old.UserName == userName
	})
}

// LastRequest returns the time of the latest request or the zero time.
func (s *Status) LastRequest() time.Time {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.lastRequest
}

// Failures returns the latest failed requests, newest first.
func (s *Status) Failures() []Failure {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	res := slices.Clone(s.failures)
	slices.Reverse(res)
	return res
}

// Conflicts returns the refused links, newest first.
func (s *Status) Conflicts() []Conflict {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	res := slices.Clone(s.conflicts)
	slices.Reverse(res)
	return res
}

func appendBounded[T any](list []T, v T) []T {
	list = append(list, v)
	if len(list) > maxEntries {
		list = slices.Delete(list, 0, len(list)-maxEntries)
	}

	return list
}
