// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package model

import "go.wdy.de/nago/application/ai/file"

type ID string
type Model struct {
	ID                 ID      `json:"id,omitempty"`
	Name               string  `json:"name,omitempty"`
	Description        string  `json:"description,omitempty"`
	DefaultTemperature float64 `json:"default_temperature,omitempty"`

	// Media are the media types, which the model reads as an attachment, e.g. images and PDFs. Text is always
	// given to a model as text and needs no entry. Nil means, that the provider declares nothing, then the images
	// and PDFs apply, which every provider with files took before the declaration existed, see
	// completion.MediaOf. An empty, non-nil list means no attachments at all.
	Media []file.Type `json:"media,omitzero"`
}

func (m Model) Identity() ID {
	return m.ID
}

func (m Model) WithIdentity(id ID) Model {
	m.ID = id
	return m
}

func (m Model) String() string {
	return m.Name + " (" + string(m.ID) + ")" + "\n" + m.Description
}
