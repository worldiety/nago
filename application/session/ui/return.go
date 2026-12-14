// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package uisession

import (
	"net/url"
	"strings"

	"go.wdy.de/nago/application/session"
	"go.wdy.de/nago/presentation/core"
	"go.wdy.de/nago/presentation/proto"
)

// returnKey is the parameter of [Pages.Login] with the page, to which the sign-in leads, see [ReturnTo].
const returnKey = "return"

// ReturnTo returns the values for [Pages.Login], so that the sign-in, also a single sign-on, leads back to the page
// at path with the given values instead of the start page:
//
//	wnd.Navigation().ForwardTo(pages.Login, uisession.ReturnTo(wnd.Path(), wnd.Values()))
//
// For the start page without values, there is nothing to return to.
func ReturnTo(path core.NavigationPath, values core.Values) core.Values {
	target := string(path)
	if query := values.URLEncode(); query != "" {
		target += "?" + query
	}

	if target == "." {
		return nil
	}

	return core.Values{returnKey: target}
}

// returnTarget returns the target of [ReturnTo] from the values of a login page. It is empty without a valid one.
func returnTarget(values core.Values) string {
	target := values[returnKey]
	if _, _, ok := parseReturnTarget(target); !ok {
		return ""
	}

	return target
}

// parseReturnTarget returns the page and the values of a target of [ReturnTo]. Without a valid one, it returns false.
//
// security note: anyone can write the address of the login page. Thus, only a page of this application is a target and
// never another address, which would turn the login page into an open redirect.
func parseReturnTarget(target string) (core.NavigationPath, core.Values, bool) {
	if len(target) > session.MaxReturnTo {
		return "", nil, false
	}

	target, fragment, _ := strings.Cut(target, "#")
	path, query, _ := strings.Cut(target, "?")
	if id := proto.RootViewID(path); path == "" || !id.Valid() || id.IsWildcard() {
		return "", nil, false
	}

	params, err := url.ParseQuery(query)
	if err != nil {
		return "", nil, false
	}

	res := make(core.Values, len(params))
	for key := range params {
		res[key] = params.Get(key)
	}

	if fragment != "" {
		res["#"] = fragment // see core.Values.URLEncode
	}

	return core.NavigationPath(path), res, true
}

// forwardToReturnTarget leads to the page of the target or to the start page without a valid one.
func forwardToReturnTarget(wnd core.Window, target string) {
	path, values, ok := parseReturnTarget(target)
	if !ok {
		path, values = ".", nil
	}

	wnd.Navigation().ForwardTo(path, values)
}
