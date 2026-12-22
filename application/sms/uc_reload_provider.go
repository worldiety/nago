// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package sms

import (
	"log/slog"
	"sync"

	"go.wdy.de/nago/application/group"
	"go.wdy.de/nago/application/secret"
	"go.wdy.de/nago/application/sms/provider"
	"go.wdy.de/nago/application/sms/provider/spryng"
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/auth"
	"go.wdy.de/nago/pkg/std/concurrent"
)

// newReloadProvider creates the use case, which calls reloaded afterwards, because messages may wait for a provider.
func newReloadProvider(m *concurrent.RWMap[provider.ID, provider.Provider], findSecrets secret.FindGroupSecrets, reloaded func()) ReloadProvider {
	// every event about a secret reloads concurrently, and the latest one must win
	var mutex sync.Mutex

	return func(subject auth.Subject, opts ReloadProviderOptions) error {
		if err := subject.Audit(PermReloadProvider); err != nil {
			return err
		}

		mutex.Lock()
		defer mutex.Unlock()

		next := map[provider.ID]provider.Provider{}
		complete := true
		for sec, err := range findSecrets(user.SU(), group.System) {
			if err != nil {
				slog.Error("failed to load credential", "err", err.Error())
				complete = false
				continue
			}

			var prov provider.Provider
			switch cfg := sec.Credentials.(type) {
			case spryng.Settings:
				prov = spryng.NewProvider(provider.ID(sec.ID), cfg)
			}

			if prov == nil {
				continue
			}

			next[prov.Identity()] = prov
		}

		if !complete {
			// nobody knows whether the missing ones are gone, so keep them
			for id, prov := range m.All() {
				if _, ok := next[id]; !ok {
					next[id] = prov
				}
			}
		}

		m.Replace(next)
		reloaded()

		return nil
	}
}
