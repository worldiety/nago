// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package token

import (
	"go.wdy.de/nago/application/user"
	"go.wdy.de/nago/pkg/xtime"
)

// ClientAuthorized is published after a client has got a token, which a user allowed in the browser, see
// [RedeemSecret]. The application tells the user by mail, because the request may have come from someone else. It is
// not published for a token, which a user creates on their own, see [CreateUserToken].
type ClientAuthorized struct {
	ID   ID
	User user.ID
	// Name is the one of the token, which the client gave itself, see [ClientName]. It proves nothing.
	Name       string
	ValidUntil xtime.Date
}
