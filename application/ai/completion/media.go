// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package completion

import (
	"slices"
	"strings"

	"go.wdy.de/nago/application/ai/file"
	"go.wdy.de/nago/application/ai/model"
	"go.wdy.de/nago/auth"
)

// DefaultMedia returns the media types of a model, which declares none, see [model.Model.Media]: the images and PDFs,
// which every provider with files took before the declaration existed.
func DefaultMedia() []file.Type {
	return []file.Type{file.PNG, file.JPEG, file.GIF, file.PDF}
}

// MediaOf returns the media types, which the model reads as an attachment: its declaration, see
// [model.Model.Media], or [DefaultMedia], if it declares nothing, is not listed or the models cannot be listed. An
// empty id is the first listed model, which is the default of a provider. It lists the models of the provider,
// which may be a request, thus call it once per turn or tool call and not while rendering.
func MediaOf(subject auth.Subject, comps Completions, id model.ID) []file.Type {
	if comps == nil {
		return DefaultMedia()
	}

	models := comps.Models(subject)
	if models == nil {
		return DefaultMedia()
	}

	for m, err := range models {
		if err != nil {
			break
		}

		if id != "" && m.ID != id {
			continue
		}

		if m.Media == nil {
			break
		}

		return slices.Clone(m.Media)
	}

	return DefaultMedia()
}

// typeList lists media types for the model, e.g. "image/png, image/jpeg or application/pdf", or "no files".
func typeList(types []file.Type) string {
	if len(types) == 0 {
		return "no files"
	}

	names := make([]string, len(types))
	for i, t := range types {
		names[i] = string(t)
	}

	if len(names) == 1 {
		return names[0]
	}

	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}
