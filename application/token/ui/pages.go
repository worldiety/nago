// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uitoken

import (
	uiuser "go.wdy.de/nago/application/user/ui"
	"go.wdy.de/nago/presentation/core"
)

// EntryMyTokens is the entry of the account view, which opens [Pages.MyTokens].
const EntryMyTokens uiuser.AccountEntryID = "nago-account-tokens"

type Pages struct {
	Tokens   core.NavigationPath
	MyTokens core.NavigationPath
}
